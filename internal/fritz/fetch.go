package fritz

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxFetchBytes = 10 << 20 // 10 MiB
	maxRedirects  = 3
	dnsCacheTTL   = 60 * time.Second
)

// ErrSSRFBlocked is returned when FetchPath rejects a URL or redirect due to SSRF policy.
var ErrSSRFBlocked = errors.New("fritz: FetchPath blocked by SSRF policy")

type fetchPolicy struct {
	expectedHost string
	baseScheme   string
	tr064Port    int
	igdPort      int
	webUIScheme  string
	webUIPort    int
	allowedPorts map[int]struct{}

	mu         sync.Mutex
	cachedIPs  map[netip.Addr]struct{}
	cacheUntil time.Time
	lookupFn   func(string) ([]net.IP, error)
}

func newFetchPolicy(expectedHost, baseScheme string, tr064Port, igdPort int, webUIURL string) *fetchPolicy {
	ports := map[int]struct{}{
		80:  {},
		443: {},
	}
	if tr064Port > 0 {
		ports[tr064Port] = struct{}{}
	}
	if igdPort > 0 {
		ports[igdPort] = struct{}{}
	}
	webScheme := ""
	webPort := 0
	if webUIURL != "" {
		if u, err := url.Parse(webUIURL); err == nil {
			webScheme = strings.ToLower(u.Scheme)
			if p := effectivePort(u); p > 0 {
				webPort = p
				ports[p] = struct{}{}
			}
		}
	}
	return &fetchPolicy{
		expectedHost: strings.TrimSpace(expectedHost),
		baseScheme:   strings.ToLower(baseScheme),
		tr064Port:    tr064Port,
		igdPort:      igdPort,
		webUIScheme:  webScheme,
		webUIPort:    webPort,
		allowedPorts: ports,
		lookupFn:     net.LookupIP,
	}
}

func effectivePort(u *url.URL) int {
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			return -1
		}
		return n
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return 443
	case "http":
		return 80
	default:
		return -1
	}
}

func (p *fetchPolicy) hostMatches(candidate string) bool {
	cand := strings.TrimSpace(candidate)
	if cand == "" {
		return false
	}
	if strings.EqualFold(cand, p.expectedHost) {
		return true
	}
	candAddr, err := netip.ParseAddr(cand)
	if err != nil {
		return false
	}
	candAddr = candAddr.Unmap()

	// If expectedHost is already an IP, compare directly.
	if expAddr, err := netip.ParseAddr(p.expectedHost); err == nil {
		return candAddr == expAddr.Unmap()
	}

	// Allow matching a briefly cached resolved IP of expectedHost (e.g., NewCallListURL returning router IP).
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Now().After(p.cacheUntil) || p.cachedIPs == nil {
		ips, err := p.lookupFn(p.expectedHost)
		m := make(map[netip.Addr]struct{}, len(ips))
		if err == nil {
			for _, ip := range ips {
				if addr, ok := netip.AddrFromSlice(ip); ok {
					m[addr.Unmap()] = struct{}{}
				}
			}
		}
		p.cachedIPs = m
		p.cacheUntil = time.Now().Add(dnsCacheTTL)
	}
	_, ok := p.cachedIPs[candAddr]
	return ok
}

func (p *fetchPolicy) validate(u *url.URL) error {
	if u == nil {
		return fmt.Errorf("%w: nil URL", ErrSSRFBlocked)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: disallowed scheme %q", ErrSSRFBlocked, u.Scheme)
	}
	if u.User != nil {
		return fmt.Errorf("%w: userinfo not permitted in URL", ErrSSRFBlocked)
	}
	port := effectivePort(u)
	if port <= 0 {
		return fmt.Errorf("%w: invalid port in URL", ErrSSRFBlocked)
	}
	if _, ok := p.allowedPorts[port]; !ok {
		return fmt.Errorf("%w: disallowed port %d", ErrSSRFBlocked, port)
	}
	if !p.hostMatches(u.Hostname()) {
		return fmt.Errorf("%w: host %q does not match expected %q", ErrSSRFBlocked, u.Hostname(), p.expectedHost)
	}
	// Disallow HTTP downgrade from HTTPS base unless explicitly matching configured HTTP IGD or WebUI endpoint.
	if p.baseScheme == "https" && scheme == "http" {
		matchesIGD := p.igdPort > 0 && port == p.igdPort
		matchesWebUI := p.webUIScheme == "http" && p.webUIPort > 0 && port == p.webUIPort
		if !matchesIGD && !matchesWebUI {
			return fmt.Errorf("%w: HTTP downgrade to port %d not permitted", ErrSSRFBlocked, port)
		}
	}
	return nil
}

func newSSRFGuardedClient(tr http.RoundTripper, policy *fetchPolicy, timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("%w: too many redirects", ErrSSRFBlocked)
			}
			return policy.validate(req.URL)
		},
	}
}

func validateFetchURL(u *url.URL, expectedHost string) error {
	port := effectivePort(u)
	if port <= 0 {
		port = 443
	}
	p := newFetchPolicy(expectedHost, "https", port, 49000, "")
	return p.validate(u)
}

// FetchPath fetches a secondary XML/JSON path returned by TR-064 (e.g., host list,
// mesh list, WLAN device list, call list) with strict SSRF validation on both
// the target URL and any HTTP redirects.
func (c *TR064Client) FetchPath(ctx context.Context, rawPath string) ([]byte, error) {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return nil, fmt.Errorf("%w: empty path", ErrSSRFBlocked)
	}

	parsed, err := url.Parse(rawPath)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid URL %q: %v", ErrSSRFBlocked, rawPath, err)
	}

	base, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, err
	}

	target := parsed
	if !parsed.IsAbs() {
		// Reject scheme-relative URLs like "//evil.example/foo".
		if parsed.Host != "" {
			if err := c.validateTarget(&url.URL{Scheme: base.Scheme, Host: parsed.Host, User: parsed.User}); err != nil {
				return nil, err
			}
		}
		target = base.ResolveReference(parsed)
	}

	if err := c.validateTarget(target); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.fetcher.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fritz: FetchPath HTTP %d for %s", resp.StatusCode, target.Path)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFetchBytes))
	if err != nil {
		return nil, fmt.Errorf("fritz: FetchPath read body: %w", err)
	}
	return data, nil
}

func (c *TR064Client) validateTarget(target *url.URL) error {
	if c.fetcher != nil && c.fetcher.CheckRedirect != nil {
		req := &http.Request{URL: target}
		return c.fetcher.CheckRedirect(req, nil)
	}
	return validateFetchURL(target, c.host)
}
