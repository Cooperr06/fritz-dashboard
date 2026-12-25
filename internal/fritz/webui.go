package fritz

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	zeroSID           = "0000000000000000"
	maxWebUIBodyBytes = 2 << 20 // 2 MiB
	maxPBKDF2Iter     = 1_000_000
)

// ErrInvalidCredentials indicates the FRITZ!Box rejected the username/password.
var ErrInvalidCredentials = errors.New("fritz: invalid credentials")

// BlockedError indicates the FRITZ!Box login cooldown (<BlockTime>) is active.
type BlockedError struct {
	BlockTime int
}

func (e *BlockedError) Error() string {
	return fmt.Sprintf("fritz: login blocked for %d seconds", e.BlockTime)
}

// LoginResult carries the verified username and granted rights from login_sid.lua.
type LoginResult struct {
	Username string
	Rights   []string
}

type sessionInfoXML struct {
	SID       string `xml:"SID"`
	Challenge string `xml:"Challenge"`
	BlockTime int    `xml:"BlockTime"`
	Rights    struct {
		Names  []string `xml:"Name"`
		Access []int    `xml:"Access"`
	} `xml:"Rights"`
}

func (s *sessionInfoXML) grantedRights() []string {
	out := make([]string, 0, len(s.Rights.Names))
	for i, name := range s.Rights.Names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if i < len(s.Rights.Access) && s.Rights.Access[i] <= 0 {
			continue
		}
		out = append(out, name)
	}
	return out
}

// WebUIClient handles login_sid.lua?version=2 verification and optional ecoStat polling.
type WebUIClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewWebUIClient constructs a WebUI client targeting baseURL (e.g., "http://fritz.box").
func NewWebUIClient(baseURL string, tlsFingerprint string, skipVerify bool, timeout time.Duration) *WebUIClient {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	tr := &http.Transport{
		TLSClientConfig:     TLSConfig(tlsFingerprint, skipVerify),
		MaxIdleConns:        8,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     60 * time.Second,
	}
	trimmedBase := strings.TrimRight(baseURL, "/")
	baseParsed, baseErr := url.Parse(trimmedBase)
	expectedHost := ""
	expectedPort := -1
	baseScheme := ""
	if baseErr == nil && baseParsed != nil {
		expectedHost = baseParsed.Hostname()
		baseScheme = strings.ToLower(baseParsed.Scheme)
		expectedPort = effectivePort(baseParsed)
	}
	return &WebUIClient{
		baseURL: trimmedBase,
		httpClient: &http.Client{
			Transport: tr,
			Timeout:   timeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if baseErr != nil || expectedHost == "" || expectedPort <= 0 {
					return fmt.Errorf("%w: WebUI base URL is invalid", ErrSSRFBlocked)
				}
				if len(via) >= maxRedirects {
					return fmt.Errorf("%w: too many redirects", ErrSSRFBlocked)
				}
				if req.URL == nil {
					return fmt.Errorf("%w: nil redirect URL", ErrSSRFBlocked)
				}
				scheme := strings.ToLower(req.URL.Scheme)
				if scheme != "http" && scheme != "https" {
					return fmt.Errorf("%w: WebUI redirect disallowed scheme %q", ErrSSRFBlocked, req.URL.Scheme)
				}
				if baseScheme == "https" && scheme == "http" {
					return fmt.Errorf("%w: WebUI redirect HTTPS to HTTP downgrade blocked", ErrSSRFBlocked)
				}
				if req.URL.User != nil {
					return fmt.Errorf("%w: userinfo not permitted in redirect", ErrSSRFBlocked)
				}
				if !strings.EqualFold(req.URL.Hostname(), expectedHost) {
					return fmt.Errorf("%w: WebUI redirect to foreign host blocked", ErrSSRFBlocked)
				}
				if effectivePort(req.URL) != expectedPort {
					return fmt.Errorf("%w: WebUI redirect port change blocked", ErrSSRFBlocked)
				}
				return nil
			},
		},
	}
}

// VerifyLogin authenticates username/password live against login_sid.lua?version=2
// and immediately invalidates the temporary router SID with logout=1.
func (w *WebUIClient) VerifyLogin(ctx context.Context, username, password string) (*LoginResult, error) {
	info, err := w.login(ctx, username, password)
	if err != nil {
		return nil, err
	}
	sid := info.SID
	defer func() {
		logoutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = w.logout(logoutCtx, sid)
	}()

	return &LoginResult{
		Username: username,
		Rights:   info.grantedRights(),
	}, nil
}

func (w *WebUIClient) login(ctx context.Context, username, password string) (*sessionInfoXML, error) {
	chInfo, err := w.getSessionInfo(ctx, "")
	if err != nil {
		return nil, err
	}
	if chInfo.BlockTime > 0 {
		return nil, &BlockedError{BlockTime: chInfo.BlockTime}
	}
	if chInfo.Challenge == "" {
		return nil, errors.New("fritz: empty challenge from login_sid.lua")
	}

	response, err := computeChallengeResponse(chInfo.Challenge, password)
	if err != nil {
		return nil, err
	}

	form := url.Values{}
	form.Set("username", username)
	form.Set("response", response)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.baseURL+"/login_sid.lua?version=2", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := w.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fritz: login_sid.lua returned HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp.Body, maxWebUIBodyBytes, "login_sid.lua")
	if err != nil {
		return nil, err
	}

	var result sessionInfoXML
	if err := NewXMLDecoder(bytes.NewReader(body)).Decode(&result); err != nil {
		return nil, fmt.Errorf("fritz: decode login_sid.lua response: %w", err)
	}
	if result.SID == "" || result.SID == zeroSID {
		if result.BlockTime > 0 {
			return nil, &BlockedError{BlockTime: result.BlockTime}
		}
		return nil, ErrInvalidCredentials
	}
	return &result, nil
}

func (w *WebUIClient) getSessionInfo(ctx context.Context, query string) (*sessionInfoXML, error) {
	endpoint := w.baseURL + "/login_sid.lua?version=2"
	if query != "" {
		endpoint += "&" + query
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := w.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fritz: login_sid.lua returned HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp.Body, maxWebUIBodyBytes, "login_sid.lua")
	if err != nil {
		return nil, err
	}
	var info sessionInfoXML
	if err := NewXMLDecoder(bytes.NewReader(body)).Decode(&info); err != nil {
		return nil, fmt.Errorf("fritz: decode login_sid.lua XML: %w", err)
	}
	return &info, nil
}

func (w *WebUIClient) logout(ctx context.Context, sid string) error {
	if sid == "" || sid == zeroSID {
		return nil
	}
	_, err := w.getSessionInfo(ctx, "logout=1&sid="+url.QueryEscape(sid))
	return err
}

func computeChallengeResponse(challenge, password string) (string, error) {
	if strings.HasPrefix(challenge, "2$") {
		return computePBKDF2Response(challenge, password)
	}
	return computeMD5Response(challenge, password), nil
}

// computePBKDF2Response implements FRITZ!OS v2 PBKDF2-HMAC-SHA256 challenge-response.
// Format: 2$iter1$salt1$iter2$salt2. Raw hash1 bytes are fed into round 2.
func computePBKDF2Response(challenge, password string) (string, error) {
	parts := strings.Split(challenge, "$")
	if len(parts) != 5 || parts[0] != "2" {
		return "", fmt.Errorf("fritz: malformed v2 challenge %q", challenge)
	}
	iter1, err := strconv.Atoi(parts[1])
	if err != nil || iter1 <= 0 || iter1 > maxPBKDF2Iter {
		return "", fmt.Errorf("fritz: invalid iter1 in v2 challenge")
	}
	salt1, err := hex.DecodeString(parts[2])
	if err != nil {
		return "", fmt.Errorf("fritz: invalid salt1 hex in v2 challenge: %w", err)
	}
	iter2, err := strconv.Atoi(parts[3])
	if err != nil || iter2 <= 0 || iter2 > maxPBKDF2Iter {
		return "", fmt.Errorf("fritz: invalid iter2 in v2 challenge")
	}
	salt2, err := hex.DecodeString(parts[4])
	if err != nil {
		return "", fmt.Errorf("fritz: invalid salt2 hex in v2 challenge: %w", err)
	}

	hash1, err := pbkdf2.Key(sha256.New, password, salt1, iter1, 32)
	if err != nil {
		return "", fmt.Errorf("fritz: pbkdf2 round 1: %w", err)
	}
	// Pass raw hash1 bytes into round 2 (NOT hex-encoded).
	hash2, err := pbkdf2.Key(sha256.New, string(hash1), salt2, iter2, 32)
	if err != nil {
		return "", fmt.Errorf("fritz: pbkdf2 round 2: %w", err)
	}
	return parts[4] + "$" + hex.EncodeToString(hash2), nil
}

// computeMD5Response implements legacy FRITZ!OS v1 challenge-response (UTF-16LE MD5).
// Unicode code points > 255 are replaced with '.' per AVM specification.
func computeMD5Response(challenge, password string) string {
	combined := challenge + "-" + password
	var buf bytes.Buffer
	for _, r := range combined {
		if r > 255 {
			r = '.'
		}
		_ = binary.Write(&buf, binary.LittleEndian, uint16(r))
	}
	sum := md5.Sum(buf.Bytes())
	return challenge + "-" + hex.EncodeToString(sum[:])
}

// EcoStatSample holds optional CPU, RAM, and temperature metrics from data.lua?page=ecoStat.
type EcoStatSample struct {
	CPUPct    *float64
	CPUTempC  *float64
	RAMStrict *float64
	RAMCache  *float64
	RAMFree   *float64
}

// EcoStatClient reuses a single authenticated WebUI SID to poll read-only ecoStat metrics.
type EcoStatClient struct {
	webUI *WebUIClient
	user  string
	pass  string

	mu  sync.Mutex
	sid string
}

// NewEcoStatClient creates an EcoStatClient reusing a single SID for collector metrics.
func NewEcoStatClient(webUI *WebUIClient, user, pass string) *EcoStatClient {
	return &EcoStatClient{
		webUI: webUI,
		user:  user,
		pass:  pass,
	}
}

// FetchEcoStat fetches the latest ecoStat sample, lazily logging in and re-authenticating once on 403/invalid SID.
func (e *EcoStatClient) FetchEcoStat(ctx context.Context) (*EcoStatSample, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.sid == "" {
		info, err := e.webUI.login(ctx, e.user, e.pass)
		if err != nil {
			return nil, err
		}
		e.sid = info.SID
	}

	body, status, err := e.postEcoStat(ctx, e.sid)
	if err != nil {
		return nil, err
	}
	if status == http.StatusForbidden || status == http.StatusUnauthorized || looksLikeInvalidSID(body) {
		oldSID := e.sid
		e.sid = ""
		if oldSID != "" {
			logoutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = e.webUI.logout(logoutCtx, oldSID)
			cancel()
		}

		// Re-authenticate once with a fresh SID.
		info, err := e.webUI.login(ctx, e.user, e.pass)
		if err != nil {
			return nil, err
		}
		e.sid = info.SID
		body, status, err = e.postEcoStat(ctx, e.sid)
		if err != nil {
			return nil, err
		}
		if status == http.StatusForbidden || status == http.StatusUnauthorized || looksLikeInvalidSID(body) || status < 200 || status >= 300 {
			newSID := e.sid
			e.sid = ""
			if newSID != "" {
				logoutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_ = e.webUI.logout(logoutCtx, newSID)
				cancel()
			}
			if status == http.StatusForbidden || status == http.StatusUnauthorized {
				return nil, fmt.Errorf("fritz: ecoStat unauthorized (HTTP %d)", status)
			}
			if status < 200 || status >= 300 {
				return nil, fmt.Errorf("fritz: ecoStat returned HTTP %d", status)
			}
			return nil, errors.New("fritz: ecoStat invalid session after re-authentication")
		}
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("fritz: ecoStat returned HTTP %d", status)
	}

	return ParseEcoStatJSON(body)
}

func (e *EcoStatClient) postEcoStat(ctx context.Context, sid string) ([]byte, int, error) {
	form := url.Values{}
	form.Set("xhr", "1")
	form.Set("sid", sid)
	form.Set("page", "ecoStat")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.webUI.baseURL+"/data.lua", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := e.webUI.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	body, err := readLimitedBody(resp.Body, maxWebUIBodyBytes, "ecoStat")
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

// Close explicitly logs out the cached WebUI SID on graceful shutdown.
func (e *EcoStatClient) Close(ctx context.Context) error {
	e.mu.Lock()
	sid := e.sid
	e.sid = ""
	e.mu.Unlock()
	if sid == "" {
		return nil
	}
	return e.webUI.logout(ctx, sid)
}

func looksLikeInvalidSID(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return true
	}
	// If the router returned HTML login redirect instead of JSON, the SID expired.
	if trimmed[0] == '<' {
		return true
	}
	// Check JSON logout / zero-SID responses (e.g. {"pid":"logout"}).
	if trimmed[0] == '{' {
		var probe struct {
			PID string `json:"pid"`
			SID string `json:"sid"`
		}
		if err := json.Unmarshal(trimmed, &probe); err == nil {
			if strings.EqualFold(strings.TrimSpace(probe.PID), "logout") {
				return true
			}
			if probe.SID == zeroSID {
				return true
			}
		}
	}
	return false
}

// ParseEcoStatJSON defensively extracts cpuutil, cputemp, and ramusage across FRITZ!OS 7.x and 8.x formats.
// Newest samples appear at index 0 of each series array.
func ParseEcoStatJSON(data []byte) (*EcoStatSample, error) {
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("fritz: decode ecoStat JSON: %w", err)
	}
	payload := root
	if d, ok := root["data"].(map[string]any); ok {
		payload = d
	}

	sample := &EcoStatSample{}

	if cpu, ok := payload["cpuutil"].(map[string]any); ok {
		sample.CPUPct = firstSeriesNumber(cpu["series"], 0)
		if sample.CPUPct == nil {
			sample.CPUPct = asFloatPtr(cpu["current"])
		}
	}
	if temp, ok := payload["cputemp"].(map[string]any); ok {
		sample.CPUTempC = firstSeriesNumber(temp["series"], 0)
		if sample.CPUTempC == nil {
			sample.CPUTempC = asFloatPtr(temp["current"])
		}
	}
	if ram, ok := payload["ramusage"].(map[string]any); ok {
		if strict := firstSeriesNumber(ram["series"], 0); strict != nil {
			sample.RAMStrict = strict
		}
		if cache := firstSeriesNumber(ram["series"], 1); cache != nil {
			sample.RAMCache = cache
		}
		if free := firstSeriesNumber(ram["series"], 2); free != nil {
			sample.RAMFree = free
		}
		// Fallback for flat key layouts in some FRITZ!OS builds.
		if sample.RAMStrict == nil {
			sample.RAMStrict = asFloatPtr(ram["strict"])
		}
		if sample.RAMCache == nil {
			sample.RAMCache = asFloatPtr(ram["cache"])
		}
		if sample.RAMFree == nil {
			sample.RAMFree = asFloatPtr(ram["free"])
		}
	}

	// Ensure even a single numeric series works for cpuutil/cputemp when not nested.
	if sample.CPUPct == nil {
		sample.CPUPct = asFloatPtr(payload["cpuutil"])
	}
	if sample.CPUTempC == nil {
		sample.CPUTempC = asFloatPtr(payload["cputemp"])
	}

	return sample, nil
}

// firstSeriesNumber reads series[idx][0] (nested array-of-arrays) or series[0] when idx==0 (flat array).
func firstSeriesNumber(raw any, idx int) *float64 {
	arr, ok := raw.([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	if idx < len(arr) {
		if sub, ok := arr[idx].([]any); ok {
			if len(sub) > 0 {
				return asFloatPtr(sub[0])
			}
			return nil
		}
	}
	if idx == 0 {
		return asFloatPtr(arr[0])
	}
	return nil
}

func asFloatPtr(v any) *float64 {
	switch x := v.(type) {
	case float64:
		f := x
		return &f
	case int:
		f := float64(x)
		return &f
	case int64:
		f := float64(x)
		return &f
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return nil
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil
		}
		return &f
	default:
		return nil
	}
}
