package fritz

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	maxFetchBytes = 10 << 20 // 10 MiB
	maxRedirects  = 3
)

// ErrSSRFBlocked is returned when FetchPath rejects a URL or redirect due to SSRF policy.
var ErrSSRFBlocked = errors.New("fritz: FetchPath blocked by SSRF policy")

func newSSRFGuardedClient(tr http.RoundTripper, expectedHost string, timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("%w: too many redirects", ErrSSRFBlocked)
			}
			return validateFetchURL(req.URL, expectedHost)
		},
	}
}

func validateFetchURL(u *url.URL, expectedHost string) error {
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
	if !strings.EqualFold(u.Hostname(), expectedHost) {
		return fmt.Errorf("%w: host %q does not match expected %q", ErrSSRFBlocked, u.Hostname(), expectedHost)
	}
	return nil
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
			if err := validateFetchURL(&url.URL{Scheme: base.Scheme, Host: parsed.Host, User: parsed.User}, c.host); err != nil {
				return nil, err
			}
		}
		target = base.ResolveReference(parsed)
	}

	if err := validateFetchURL(target, c.host); err != nil {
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
