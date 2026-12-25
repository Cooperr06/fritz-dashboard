package auth

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fritz-dashboard/internal/config"
	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
)

type stubVerifier struct {
	fn func(ctx context.Context, user, pass string) (*fritz.LoginResult, error)
}

func (s stubVerifier) VerifyLogin(ctx context.Context, user, pass string) (*fritz.LoginResult, error) {
	return s.fn(ctx, user, pass)
}

func newTestManager(t *testing.T, trusted []netip.Prefix, verifier Authenticator) (*Manager, *store.Store) {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg := &config.Config{
		SessionSecret:       "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		SessionIdleTTL:      10 * time.Minute,
		SessionMaxTTL:       time.Hour,
		CookieSecure:        config.CookieSecureAuto,
		TrustedProxies:      trusted,
		FritzRequiredRights: []string{"BoxAdmin"},
	}
	return NewManager(cfg, st, verifier), st
}

func TestClientIPAndTrustedProxies(t *testing.T) {
	trusted := []netip.Prefix{
		netip.MustParsePrefix("127.0.0.1/32"),
		netip.MustParsePrefix("198.51.100.0/24"),
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "203.0.113.10:54321"
	req.Header.Set("X-Forwarded-For", "192.0.2.50")
	if got := ClientIP(req, trusted); got != "203.0.113.10" {
		t.Fatalf("untrusted RemoteAddr must ignore XFF: got %q", got)
	}
	if IsTrustedProxy(req.RemoteAddr, trusted) {
		t.Fatalf("expected 203.0.113.10 to be untrusted")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.RemoteAddr = "127.0.0.1:40000"
	// Spoofed leftmost IP, real client IP, internal trusted hop.
	req2.Header.Set("X-Forwarded-For", "192.0.2.99, 203.0.113.42, 198.51.100.5")
	if got := ClientIP(req2, trusted); got != "203.0.113.42" {
		t.Fatalf("expected rightmost untrusted IP 203.0.113.42, got %q", got)
	}
	if !IsTrustedProxy(req2.RemoteAddr, trusted) {
		t.Fatalf("expected 127.0.0.1 to be trusted")
	}
}

func TestShouldSecureCookieRespectsTrustedProxies(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	mgr, _ := newTestManager(t, trusted, nil)

	untrusted := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	untrusted.RemoteAddr = "203.0.113.10:1234"
	untrusted.Header.Set("X-Forwarded-Proto", "https")
	if mgr.shouldSecureCookie(untrusted) {
		t.Fatalf("must not trust X-Forwarded-Proto from untrusted RemoteAddr")
	}

	fromProxy := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	fromProxy.RemoteAddr = "127.0.0.1:1234"
	fromProxy.Header.Set("X-Forwarded-Proto", "https")
	if !mgr.shouldSecureCookie(fromProxy) {
		t.Fatalf("expected Secure cookie when X-Forwarded-Proto=https from trusted proxy")
	}

	directTLS := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	directTLS.RemoteAddr = "203.0.113.10:1234"
	directTLS.TLS = &tls.ConnectionState{}
	if !mgr.shouldSecureCookie(directTLS) {
		t.Fatalf("expected Secure cookie on direct TLS request")
	}
}

func TestRateLimiterFailuresOnlyGlobalCapAndBoundedMap(t *testing.T) {
	now := time.Unix(1700000000, 0)
	lim := NewRateLimiter(3, 5*time.Minute)
	lim.globalMaxHits = 5
	lim.maxKeys = 4
	lim.nowFn = func() time.Time { return now }

	// Check alone does not charge attempts.
	for i := 0; i < 10; i++ {
		if ok, _ := lim.Check("192.0.2.1"); !ok {
			t.Fatalf("Check must not charge attempts (iter %d)", i)
		}
	}

	// 3 failures block the IP.
	lim.RecordFailure("192.0.2.1")
	lim.RecordFailure("192.0.2.1")
	lim.RecordFailure("192.0.2.1")
	if ok, retry := lim.Check("192.0.2.1"); ok || retry <= 0 {
		t.Fatalf("expected 192.0.2.1 blocked after 3 failures, got ok=%v retry=%d", ok, retry)
	}
	// Another IP is still allowed until global cap (5) is reached.
	if ok, _ := lim.Check("192.0.2.2"); !ok {
		t.Fatalf("expected 192.0.2.2 allowed before global cap")
	}
	lim.RecordFailure("192.0.2.2")
	lim.RecordFailure("192.0.2.3")
	if ok, retry := lim.Check("192.0.2.4"); ok || retry <= 0 {
		t.Fatalf("expected global cap to block 192.0.2.4, got ok=%v retry=%d", ok, retry)
	}

	// Bounded map eviction.
	lim2 := NewRateLimiter(10, 5*time.Minute)
	lim2.globalMaxHits = 100
	lim2.maxKeys = 3
	lim2.nowFn = func() time.Time { return now }
	for i := 0; i < 10; i++ {
		lim2.RecordFailure(fmt.Sprintf("192.0.2.%d", i))
	}
	if len(lim2.attempts) > 3 {
		t.Fatalf("expected map capped at 3, got %d", len(lim2.attempts))
	}

	// After window expires, IP is allowed again.
	now = now.Add(6 * time.Minute)
	if ok, _ := lim.Check("192.0.2.1"); !ok {
		t.Fatalf("expected 192.0.2.1 allowed after window expiry")
	}
}

func TestHandleLoginChargesOnlyInvalidCredentials(t *testing.T) {
	mgr, _ := newTestManager(t, nil, stubVerifier{
		fn: func(_ context.Context, user, pass string) (*fritz.LoginResult, error) {
			if pass == "ok" {
				return &fritz.LoginResult{Username: user, Rights: []string{"BoxAdmin"}}, nil
			}
			return nil, fritz.ErrInvalidCredentials
		},
	})
	// Set small per-IP limit to verify successful logins never consume quota.
	mgr.limiter = NewRateLimiter(2, 5*time.Minute)

	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"admin","password":"ok"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "192.0.2.10:1234"
		rec := httptest.NewRecorder()
		mgr.HandleLogin(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("valid login %d returned %d", i, rec.Code)
		}
	}

	// Non-JSON Content-Type must be rejected with 415 (login CSRF protection).
	csrfReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`username=admin&password=ok`))
	csrfReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	csrfReq.RemoteAddr = "192.0.2.10:1234"
	csrfRec := httptest.NewRecorder()
	mgr.HandleLogin(csrfRec, csrfReq)
	if csrfRec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("non-JSON login returned %d, want 415", csrfRec.Code)
	}

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"admin","password":"bad"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "192.0.2.10:1234"
		rec := httptest.NewRecorder()
		mgr.HandleLogin(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("bad login %d returned %d, want 401", i, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"admin","password":"ok"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "192.0.2.10:1234"
	rec := httptest.NewRecorder()
	mgr.HandleLogin(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after 2 failed logins, got %d", rec.Code)
	}
}

func TestBackgroundRefreshValidateSessionAndIdempotentLogout(t *testing.T) {
	mgr, st := newTestManager(t, nil, nil)
	ctx := context.Background()

	rawToken := "tok-background-refresh-test"
	hash := mgr.hashToken(rawToken)
	oldSeen := time.Now().Add(-5 * time.Minute).Unix()
	origExp := oldSeen + int64(mgr.cfg.SessionIdleTTL.Seconds())

	if err := st.CreateSession(ctx, store.Session{
		TokenHash: hash,
		Username:  "admin",
		Rights:    "BoxAdmin",
		CreatedAt: oldSeen,
		LastSeen:  oldSeen,
		ExpiresAt: origExp,
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// Background refresh must NOT touch last_seen.
	bgReq := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	bgReq.Header.Set("X-Fritz-Background-Refresh", "1")
	bgReq.AddCookie(&http.Cookie{Name: CookieName, Value: rawToken})
	bgRec := httptest.NewRecorder()
	mgr.HandleMe(bgRec, bgReq)
	if bgRec.Code != http.StatusOK {
		t.Fatalf("background /me = %d, want 200", bgRec.Code)
	}
	sessAfterBG, _ := st.GetSession(ctx, hash)
	if sessAfterBG.LastSeen != oldSeen {
		t.Fatalf("background refresh extended last_seen: got %d, want %d", sessAfterBG.LastSeen, oldSeen)
	}

	// ValidateSession must succeed without extending last_seen.
	if !mgr.ValidateSession(ctx, rawToken) {
		t.Fatalf("expected ValidateSession to return true")
	}
	sessAfterVal, _ := st.GetSession(ctx, hash)
	if sessAfterVal.LastSeen != oldSeen {
		t.Fatalf("ValidateSession extended last_seen: got %d, want %d", sessAfterVal.LastSeen, oldSeen)
	}

	// Normal request SHOULD touch last_seen (since 5m >= 60s touchInterval).
	fgReq := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	fgReq.AddCookie(&http.Cookie{Name: CookieName, Value: rawToken})
	fgRec := httptest.NewRecorder()
	mgr.HandleMe(fgRec, fgReq)
	if fgRec.Code != http.StatusOK {
		t.Fatalf("foreground /me = %d, want 200", fgRec.Code)
	}
	sessAfterFG, _ := st.GetSession(ctx, hash)
	if sessAfterFG.LastSeen <= oldSeen {
		t.Fatalf("expected foreground refresh to extend last_seen beyond %d, got %d", oldSeen, sessAfterFG.LastSeen)
	}

	// Idempotent logout WITHOUT cookie returns 200 and clears cookie.
	loReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	loRec := httptest.NewRecorder()
	mgr.HandleLogout(loRec, loReq)
	if loRec.Code != http.StatusOK {
		t.Fatalf("logout without cookie = %d, want 200", loRec.Code)
	}
	foundClear := false
	for _, c := range loRec.Result().Cookies() {
		if c.Name == CookieName && c.MaxAge < 0 {
			foundClear = true
		}
	}
	if !foundClear {
		t.Fatalf("expected logout to emit clearing cookie (MaxAge < 0)")
	}
}

func TestDBErrorReturns500(t *testing.T) {
	mgr, st := newTestManager(t, nil, nil)
	_ = st.Close() // Force SQLite errors.

	req := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: "any-token"})
	rec := httptest.NewRecorder()
	mgr.HandleMe(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("HandleMe on DB error = %d, want 500", rec.Code)
	}

	called := false
	h := mgr.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req)
	if called || rec2.Code != http.StatusInternalServerError {
		t.Fatalf("RequireAuth on DB error = %d called=%v, want 500 false", rec2.Code, called)
	}
	if errors.Is(context.Background().Err(), context.Canceled) {
		t.Fatal("unreachable")
	}
}
