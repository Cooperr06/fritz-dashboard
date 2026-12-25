package fritz

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

type digestChallenge struct {
	Realm     string
	Nonce     string
	Opaque    string
	Algorithm string
	Qop       string
	Stale     bool
	nc        uint32
}

// digestClient wraps an http.Client with stateful HTTP Digest authentication
// supporting MD5, MD5-sess, SHA-256, SHA-256-sess, qop="auth", and RFC 2069 no-qop.
type digestClient struct {
	httpClient *http.Client
	username   string
	password   string

	mu        sync.Mutex
	challenge *digestChallenge
}

func newDigestClient(hc *http.Client, username, password string) *digestClient {
	return &digestClient{
		httpClient: hc,
		username:   username,
		password:   password,
	}
}

// do executes an HTTP request using cached Digest credentials when available,
// retrying once automatically on HTTP 401 (including stale="true").
func (d *digestClient) do(req *http.Request, body []byte) (*http.Response, error) {
	// First attempt: use cached challenge if present.
	d.mu.Lock()
	ch := d.challenge
	var authHeader string
	if ch != nil {
		var err error
		authHeader, err = d.buildAuthHeaderLocked(req.Method, req.URL.RequestURI(), ch)
		if err != nil {
			d.mu.Unlock()
			return nil, err
		}
	}
	d.mu.Unlock()

	if body != nil {
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.ContentLength = int64(len(body))
	}
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}

	// Drain and close initial 401 response before retrying.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()

	wwwAuth := resp.Header.Values("WWW-Authenticate")
	newCh, ok := selectDigestChallenge(wwwAuth)
	if !ok {
		return nil, fmt.Errorf("fritz: 401 response without supported Digest challenge")
	}

	d.mu.Lock()
	d.challenge = newCh
	retryAuth, err := d.buildAuthHeaderLocked(req.Method, req.URL.RequestURI(), d.challenge)
	d.mu.Unlock()
	if err != nil {
		return nil, err
	}

	retryReq := req.Clone(req.Context())
	if body != nil {
		retryReq.Body = io.NopCloser(bytes.NewReader(body))
		retryReq.ContentLength = int64(len(body))
	}
	retryReq.Header.Set("Authorization", retryAuth)

	return d.httpClient.Do(retryReq)
}

func selectDigestChallenge(headers []string) (*digestChallenge, bool) {
	var best *digestChallenge
	bestRank := -1

	for _, h := range headers {
		trimmed := strings.TrimSpace(h)
		if len(trimmed) < 7 || !strings.EqualFold(trimmed[:7], "digest ") {
			continue
		}
		params := parseAuthParams(trimmed[7:])
		ch := &digestChallenge{
			Realm:     params["realm"],
			Nonce:     params["nonce"],
			Opaque:    params["opaque"],
			Algorithm: params["algorithm"],
			Qop:       pickQop(params["qop"]),
			Stale:     strings.EqualFold(params["stale"], "true"),
		}
		if ch.Algorithm == "" {
			ch.Algorithm = "MD5"
		}
		if ch.Nonce == "" {
			continue
		}
		rank := digestAlgorithmRank(ch.Algorithm)
		if rank < 0 {
			continue
		}
		if rank > bestRank {
			best = ch
			bestRank = rank
		}
	}
	if best == nil {
		return nil, false
	}
	return best, true
}

func digestAlgorithmRank(alg string) int {
	switch strings.ToUpper(strings.TrimSpace(alg)) {
	case "SHA-256-SESS":
		return 3
	case "SHA-256":
		return 2
	case "MD5-SESS":
		return 1
	case "MD5":
		return 0
	default:
		return -1
	}
}

func pickQop(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	for _, part := range strings.Split(raw, ",") {
		if strings.EqualFold(strings.TrimSpace(part), "auth") {
			return "auth"
		}
	}
	return ""
}

// parseAuthParams parses comma-separated key="value" or key=token HTTP auth parameters.
func parseAuthParams(s string) map[string]string {
	out := make(map[string]string)
	i := 0
	n := len(s)
	for i < n {
		// Skip whitespace and commas.
		for i < n && (s[i] == ' ' || s[i] == '\t' || s[i] == ',') {
			i++
		}
		if i >= n {
			break
		}
		kStart := i
		for i < n && s[i] != '=' && s[i] != ',' && s[i] != ' ' {
			i++
		}
		key := strings.ToLower(strings.TrimSpace(s[kStart:i]))
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= n || s[i] != '=' {
			for i < n && s[i] != ',' {
				i++
			}
			continue
		}
		i++ // skip '='
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		var val string
		if i < n && s[i] == '"' {
			i++
			var b strings.Builder
			for i < n && s[i] != '"' {
				if s[i] == '\\' && i+1 < n {
					i++
				}
				b.WriteByte(s[i])
				i++
			}
			if i < n && s[i] == '"' {
				i++
			}
			val = b.String()
		} else {
			vStart := i
			for i < n && s[i] != ',' {
				i++
			}
			val = strings.TrimSpace(s[vStart:i])
		}
		if key != "" {
			out[key] = val
		}
	}
	return out
}

func (d *digestClient) buildAuthHeaderLocked(method, uri string, ch *digestChallenge) (string, error) {
	algUpper := strings.ToUpper(ch.Algorithm)
	var hashFn func(string) string
	switch algUpper {
	case "MD5", "MD5-SESS":
		hashFn = func(s string) string {
			sum := md5.Sum([]byte(s))
			return hex.EncodeToString(sum[:])
		}
	case "SHA-256", "SHA-256-SESS":
		hashFn = func(s string) string {
			sum := sha256.Sum256([]byte(s))
			return hex.EncodeToString(sum[:])
		}
	default:
		return "", fmt.Errorf("fritz: unsupported digest algorithm %q", ch.Algorithm)
	}

	ha1 := hashFn(fmt.Sprintf("%s:%s:%s", d.username, ch.Realm, d.password))
	ha2 := hashFn(fmt.Sprintf("%s:%s", method, uri))

	if ch.Qop == "auth" || strings.HasSuffix(algUpper, "-SESS") {
		cnonceBytes := make([]byte, 8)
		if _, err := rand.Read(cnonceBytes); err != nil {
			return "", fmt.Errorf("fritz: generate cnonce: %w", err)
		}
		cnonce := hex.EncodeToString(cnonceBytes)

		if strings.HasSuffix(algUpper, "-SESS") {
			ha1 = hashFn(fmt.Sprintf("%s:%s:%s", ha1, ch.Nonce, cnonce))
		}

		ch.nc++
		nc := fmt.Sprintf("%08x", ch.nc)
		var resp string
		if ch.Qop == "auth" {
			resp = hashFn(fmt.Sprintf("%s:%s:%s:%s:%s:%s", ha1, ch.Nonce, nc, cnonce, ch.Qop, ha2))
		} else {
			resp = hashFn(fmt.Sprintf("%s:%s:%s", ha1, ch.Nonce, ha2))
		}

		parts := []string{
			fmt.Sprintf(`username="%s"`, escapeQuoted(d.username)),
			fmt.Sprintf(`realm="%s"`, escapeQuoted(ch.Realm)),
			fmt.Sprintf(`nonce="%s"`, escapeQuoted(ch.Nonce)),
			fmt.Sprintf(`uri="%s"`, escapeQuoted(uri)),
			fmt.Sprintf(`algorithm=%s`, algUpper),
			fmt.Sprintf(`response="%s"`, resp),
		}
		if ch.Qop == "auth" {
			parts = append(parts,
				fmt.Sprintf(`qop=%s`, ch.Qop),
				fmt.Sprintf(`nc=%s`, nc),
				fmt.Sprintf(`cnonce="%s"`, cnonce),
			)
		} else if strings.HasSuffix(algUpper, "-SESS") {
			parts = append(parts, fmt.Sprintf(`cnonce="%s"`, cnonce))
		}
		if ch.Opaque != "" {
			parts = append(parts, fmt.Sprintf(`opaque="%s"`, escapeQuoted(ch.Opaque)))
		}
		return "Digest " + strings.Join(parts, ", "), nil
	}

	// RFC 2069 legacy mode without qop.
	resp := hashFn(fmt.Sprintf("%s:%s:%s", ha1, ch.Nonce, ha2))
	parts := []string{
		fmt.Sprintf(`username="%s"`, escapeQuoted(d.username)),
		fmt.Sprintf(`realm="%s"`, escapeQuoted(ch.Realm)),
		fmt.Sprintf(`nonce="%s"`, escapeQuoted(ch.Nonce)),
		fmt.Sprintf(`uri="%s"`, escapeQuoted(uri)),
		fmt.Sprintf(`algorithm=%s`, algUpper),
		fmt.Sprintf(`response="%s"`, resp),
	}
	if ch.Opaque != "" {
		parts = append(parts, fmt.Sprintf(`opaque="%s"`, escapeQuoted(ch.Opaque)))
	}
	return "Digest " + strings.Join(parts, ", "), nil
}

func escapeQuoted(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}
