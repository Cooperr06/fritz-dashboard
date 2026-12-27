package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"fritz-dashboard/internal/auth"
	"fritz-dashboard/internal/collector"
	"fritz-dashboard/internal/config"
	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
)

func setupTestServer(t *testing.T) (*httptest.Server, *store.Store, *collector.Hub, *atomic.Int32) {
	t.Helper()
	var routerLogouts atomic.Int32

	mockRouter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("logout") == "1" {
			routerLogouts.Add(1)
			_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID></SessionInfo>`))
			return
		}
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID><Challenge>12345678</Challenge><BlockTime>0</BlockTime></SessionInfo>`))
			return
		}
		_ = r.ParseForm()
		switch r.FormValue("username") {
		case "admin":
			if strings.HasPrefix(r.FormValue("response"), "12345678-") {
				_, _ = w.Write([]byte(`<SessionInfo><SID>1111222233334444</SID><Rights><Name>BoxAdmin</Name><Access>2</Access></Rights></SessionInfo>`))
				return
			}
		case "limited":
			_, _ = w.Write([]byte(`<SessionInfo><SID>5555666677778888</SID><Rights><Name>Phone</Name><Access>2</Access></Rights></SessionInfo>`))
			return
		case "blocked":
			_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID><BlockTime>12</BlockTime></SessionInfo>`))
			return
		}
		_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID><BlockTime>0</BlockTime></SessionInfo>`))
	}))
	t.Cleanup(mockRouter.Close)

	cfg := &config.Config{
		ListenAddr:          ":0",
		DBPath:              filepath.Join(t.TempDir(), "api.db"),
		FritzHost:           "127.0.0.1",
		FritzWebUIURL:       mockRouter.URL,
		FritzRequiredRights: []string{"BoxAdmin", "App"},
		SessionSecret:       "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		SessionIdleTTL:      time.Hour,
		SessionMaxTTL:       24 * time.Hour,
		CookieSecure:        config.CookieSecureAuto,
		TrustedProxies:      []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")},
		PollFastInterval:    10 * time.Second,
		PollMediumInterval:  30 * time.Second,
		PollSlowInterval:    60 * time.Second,
		PollRareInterval:    300 * time.Second,
	}

	st, err := store.Open(context.Background(), cfg.DBPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// Seed a tiny bit of telemetry to verify responses & zero-leak when unauthenticated.
	now := time.Now().Unix()
	_ = st.InsertTrafficSample(context.Background(), store.TrafficSample{
		TS: now, DownBPS: 12000000, UpBPS: 2400000, PrioDefaultBPS: 12000000,
	})
	_ = st.SaveSnapshot(context.Background(), "device", []byte(`{"model":"FRITZ!Box Test","fritz_os":"8.02","update_available":false,"uptime_seconds":1000}`), now)
	_ = st.SaveSnapshot(context.Background(), "wan", []byte(`{"status":"Connected","provider":"ISP","uptime_seconds":500,"ipv4":"198.51.100.1","dns_ipv4":["192.0.2.1"],"dns_ipv6":[],"port_mappings":[]}`), now)
	_, _ = st.UpsertDeviceLogs(context.Background(), []store.DeviceLogInput{
		{TS: now, RawTime: "24.12.26 10:00:00", Category: "internet", Message: "Link up"},
	}, now)

	hub := collector.NewHub()
	wui := fritz.NewWebUIClient(mockRouter.URL, "", true, 5*time.Second)
	authMgr := auth.NewManager(cfg, st, wui)
	col := collector.New(cfg, nil, nil, st, hub, nil)

	distFS := fstest.MapFS{
		"index.html":    {Data: []byte("<html><body>SPA</body></html>")},
		".gitkeep":      {Data: []byte("secret-marker")},
		"sub/.env":      {Data: []byte("SECRET=1")},
		"assets/app.js": {Data: []byte("console.log('ok');")},
	}

	srv := NewServer(st, col, hub, authMgr, distFS, nil)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, st, hub, &routerLogouts
}

func TestAPIAuthFlowEndpointsSSEAndSPA(t *testing.T) {
	ts, st, hub, routerLogouts := setupTestServer(t)
	client := ts.Client()

	// 1. Public healthz + security headers.
	resp, err := client.Get(ts.URL + "/api/healthz")
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok"`) {
		t.Fatalf("healthz = %d %s", resp.StatusCode, body)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("X-Frame-Options") != "DENY" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("missing security headers: %v", resp.Header)
	}

	// 2. Every protected route must return 401 with zero router data.
	protected := []string{
		"/api/auth/me",
		"/api/overview",
		"/api/internet",
		"/api/dsl",
		"/api/network",
		"/api/network/device?mac=02:00:00:00:00:10",
		"/api/wifi",
		"/api/system",
		"/api/logs",
		"/api/telephony",
		"/api/smarthome",
		"/api/stream",
	}
	for _, p := range protected {
		r, err := client.Get(ts.URL + p)
		if err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}
		b, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET %s = %d, want 401", p, r.StatusCode)
		}
		if strings.Contains(string(b), "198.51.100.1") || strings.Contains(string(b), "FRITZ!Box Test") {
			t.Fatalf("telemetry leaked on unauthenticated GET %s: %s", p, b)
		}
	}

	// 3. Login error codes: 400, 401, 403, 429.
	postLogin := func(payload string, xff string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/login", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("login request failed: %v", err)
		}
		return res
	}

	r400 := postLogin(`{"username":""}`, "192.0.2.1")
	_ = r400.Body.Close()
	if r400.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty creds = %d, want 400", r400.StatusCode)
	}

	r401 := postLogin(`{"username":"nobody","password":"bad"}`, "192.0.2.2")
	_ = r401.Body.Close()
	if r401.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad creds = %d, want 401", r401.StatusCode)
	}

	r403 := postLogin(`{"username":"limited","password":"ok"}`, "192.0.2.3")
	_ = r403.Body.Close()
	if r403.StatusCode != http.StatusForbidden {
		t.Fatalf("insufficient rights = %d, want 403", r403.StatusCode)
	}

	r429 := postLogin(`{"username":"blocked","password":"ok"}`, "192.0.2.4")
	b429, _ := io.ReadAll(r429.Body)
	_ = r429.Body.Close()
	if r429.StatusCode != http.StatusTooManyRequests || r429.Header.Get("Retry-After") != "12" || !strings.Contains(string(b429), `"retry_after_seconds":12`) {
		t.Fatalf("blocked login = %d hdr=%q body=%s", r429.StatusCode, r429.Header.Get("Retry-After"), b429)
	}

	// 4. Successful login verifies cookie flags & immediate router logout.
	r200 := postLogin(`{"username":"admin","password":"ok"}`, "192.0.2.5")
	_ = r200.Body.Close()
	if r200.StatusCode != http.StatusOK {
		t.Fatalf("valid login = %d, want 200", r200.StatusCode)
	}
	var sessionCookie *http.Cookie
	for _, c := range r200.Cookies() {
		if c.Name == auth.CookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected cookie attributes: %+v", sessionCookie)
	}
	if routerLogouts.Load() < 2 {
		t.Fatalf("expected immediate router logout=1 calls, got %d", routerLogouts.Load())
	}

	authGet := func(path string) (*http.Response, []byte) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(sessionCookie)
		r, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		b, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		return r, b
	}

	// 5. All authenticated GET routes return 200 valid JSON.
	for _, p := range []string{
		"/api/auth/me",
		"/api/overview",
		"/api/internet?range=24h",
		"/api/dsl?range=24h",
		"/api/network?range=24h",
		"/api/wifi?range=24h",
		"/api/system?range=24h",
		"/api/logs?category=all&limit=10&offset=0",
		"/api/telephony",
		"/api/smarthome",
	} {
		r, b := authGet(p)
		if r.StatusCode != http.StatusOK {
			t.Fatalf("auth GET %s = %d body=%s", p, r.StatusCode, b)
		}
		if !json.Valid(b) {
			t.Fatalf("auth GET %s returned invalid JSON: %s", p, b)
		}
	}

	// 6. Verify overview traffic.history, qos.ds 2-element format, wifi_other, and device detail endpoint.
	_, ovBody := authGet("/api/overview")
	var ovJSON struct {
		Traffic struct {
			History []json.RawMessage `json:"history"`
			QoS     struct {
				DS []int64 `json:"ds"`
				US []int64 `json:"us"`
			} `json:"qos"`
		} `json:"traffic"`
		Clients struct {
			WifiOther int `json:"wifi_other"`
		} `json:"clients"`
	}
	if err := json.Unmarshal(ovBody, &ovJSON); err != nil {
		t.Fatalf("unmarshal overview: %v", err)
	}
	if ovJSON.Traffic.History == nil {
		t.Fatalf("expected traffic.history array in overview response")
	}
	if len(ovJSON.Traffic.QoS.DS) != 2 || len(ovJSON.Traffic.QoS.US) != 4 {
		t.Fatalf("unexpected qos shapes: ds=%v us=%v", ovJSON.Traffic.QoS.DS, ovJSON.Traffic.QoS.US)
	}

	// Unauthenticated device detail request must return 401.
	if resp, err := client.Get(ts.URL + "/api/network/device?mac=02:00:00:00:00:10"); err != nil {
		t.Fatalf("unauth device detail: %v", err)
	} else {
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unauth device detail = %d, want 401", resp.StatusCode)
		}
	}
	if r, _ := authGet("/api/network/device"); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing mac = %d, want 400", r.StatusCode)
	}
	if r, _ := authGet("/api/network/device?mac=02:00:00:99:99:99"); r.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown mac = %d, want 404", r.StatusCode)
	}

	// Seed snapshots + client_state and verify device detail 200 and accurate last_seen.
	now := time.Now().Unix()
	_ = st.SaveSnapshot(context.Background(), "hosts", []byte(`[
		{"mac":"02:00:00:00:00:10","name":"workstation","ip":"192.0.2.10","active":true,"interface":"Wi-Fi","band":"5GHz","speed_mbps":866,"last_seen":`+fmt.Sprint(now)+`},
		{"mac":"02:00:00:00:00:20","name":"dormant-tablet","ip":"192.0.2.20","active":false,"interface":"Wi-Fi","band":"","speed_mbps":0,"last_seen":0}
	]`), now)
	_ = st.SaveSnapshot(context.Background(), "mesh", []byte(`{
		"available":true,
		"nodes":[
			{"id":"m","name":"FRITZ!Box","role":"master","ip":"192.0.2.1","mac":"02:00:00:00:00:01","depth":0},
			{"id":"w","name":"workstation","role":"client","ip":"192.0.2.10","mac":"02:00:00:00:00:10","depth":1}
		],
		"links":[{"source":"m","target":"w","type":"wifi","band":"5GHz","rx_mbps":866,"tx_mbps":780,"signal_percent":85}]
	}`), now)
	rDev, bDev := authGet("/api/network/device?mac=02:00:00:00:00:10")
	if rDev.StatusCode != http.StatusOK ||
		!strings.Contains(string(bDev), `"workstation"`) ||
		!strings.Contains(string(bDev), `"in_mesh":true`) ||
		!strings.Contains(string(bDev), `"role":"client"`) ||
		!strings.Contains(string(bDev), `"role":"master"`) {
		t.Fatalf("device detail = %d body=%s", rDev.StatusCode, bDev)
	}
	rDormant, bDormant := authGet("/api/network/device?mac=02:00:00:00:00:20")
	if rDormant.StatusCode != http.StatusOK || !strings.Contains(string(bDormant), `"last_seen":0`) {
		t.Fatalf("dormant device detail = %d body=%s", rDormant.StatusCode, bDormant)
	}

	// 7. Invalid range/category return 400.
	if r, _ := authGet("/api/internet?range=99y"); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid range = %d, want 400", r.StatusCode)
	}
	if r, _ := authGet("/api/logs?category=bogus"); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid category = %d, want 400", r.StatusCode)
	}

	// 7. Unknown /api/ route returns 404 when authenticated.
	if r, _ := authGet("/api/does-not-exist"); r.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown api route = %d, want 404", r.StatusCode)
	}

	// 8. SSE stream emits connected + published traffic event.
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/stream", nil)
	sseReq.AddCookie(sessionCookie)
	sseResp, err := client.Do(sseReq)
	if err != nil {
		t.Fatalf("SSE open: %v", err)
	}
	defer sseResp.Body.Close()
	if !strings.HasPrefix(sseResp.Header.Get("Content-Type"), "text/event-stream") || sseResp.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("unexpected SSE headers: %v", sseResp.Header)
	}

	reader := bufio.NewReader(sseResp.Body)
	var seenConnected, seenTraffic bool
	// Publish a traffic event right after reading the connected header.
	for i := 0; i < 10 && (!seenConnected || !seenTraffic); i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		if strings.Contains(line, "event: connected") {
			seenConnected = true
			hub.Publish(collector.Event{Type: "traffic", Data: []byte(`{"ts":1,"down_bps":100,"up_bps":50}`)})
		}
		if strings.Contains(line, "event: traffic") {
			seenTraffic = true
		}
	}
	if !seenConnected || !seenTraffic {
		t.Fatalf("SSE missing events: connected=%v traffic=%v", seenConnected, seenTraffic)
	}

	// 9. Logout invalidates session and is idempotent without a cookie.
	loNoCookie, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/logout", bytes.NewReader(nil))
	loNoResp, err := client.Do(loNoCookie)
	if err != nil {
		t.Fatalf("logout without cookie: %v", err)
	}
	_ = loNoResp.Body.Close()
	if loNoResp.StatusCode != http.StatusOK {
		t.Fatalf("logout without cookie = %d, want 200", loNoResp.StatusCode)
	}

	loReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/logout", bytes.NewReader(nil))
	loReq.AddCookie(sessionCookie)
	loResp, err := client.Do(loReq)
	if err != nil {
		t.Fatalf("logout: %v", err)
	}
	_ = loResp.Body.Close()
	if loResp.StatusCode != http.StatusOK {
		t.Fatalf("logout = %d, want 200", loResp.StatusCode)
	}
	if r, _ := authGet("/api/overview"); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", r.StatusCode)
	}

	// 10. SPA fallback serves index.html with CSP & Cache-Control, handles HEAD, and blocks dotfiles in any segment.
	spaResp, _ := client.Get(ts.URL + "/internet")
	spaBody, _ := io.ReadAll(spaResp.Body)
	_ = spaResp.Body.Close()
	if spaResp.StatusCode != http.StatusOK || !strings.Contains(string(spaBody), "SPA") {
		t.Fatalf("SPA fallback failed: %d %s", spaResp.StatusCode, spaBody)
	}
	if !strings.Contains(spaResp.Header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatalf("missing CSP header on /: %v", spaResp.Header)
	}
	if spaResp.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("expected no-cache on SPA HTML, got %q", spaResp.Header.Get("Cache-Control"))
	}
	headResp, _ := client.Head(ts.URL + "/internet")
	headBody, _ := io.ReadAll(headResp.Body)
	_ = headResp.Body.Close()
	if headResp.StatusCode != http.StatusOK || len(headBody) != 0 {
		t.Fatalf("HEAD /internet = %d body=%d bytes", headResp.StatusCode, len(headBody))
	}
	assetResp, _ := client.Get(ts.URL + "/assets/app.js")
	_ = assetResp.Body.Close()
	if !strings.Contains(assetResp.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("expected immutable cache-control on /assets/*, got %q", assetResp.Header.Get("Cache-Control"))
	}
	gkResp, _ := client.Get(ts.URL + "/.gitkeep")
	gkBody, _ := io.ReadAll(gkResp.Body)
	_ = gkResp.Body.Close()
	if gkResp.StatusCode != http.StatusNotFound || strings.Contains(string(gkBody), "secret-marker") {
		t.Fatalf(".gitkeep must not be served: %d %s", gkResp.StatusCode, gkBody)
	}
	subDotResp, _ := client.Get(ts.URL + "/sub/.env")
	_ = subDotResp.Body.Close()
	if subDotResp.StatusCode != http.StatusNotFound {
		t.Fatalf("nested dotfile /sub/.env must return 404, got %d", subDotResp.StatusCode)
	}

	// 11. H1: Hub.Close() unblocks active SSE stream cleanly.
	r2 := postLogin(`{"username":"admin","password":"ok"}`, "192.0.2.6")
	_ = r2.Body.Close()
	var cookie2 *http.Cookie
	for _, c := range r2.Cookies() {
		if c.Name == auth.CookieName {
			cookie2 = c
		}
	}
	sseCtx2, sseCancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer sseCancel2()
	sseReq2, _ := http.NewRequestWithContext(sseCtx2, http.MethodGet, ts.URL+"/api/stream", nil)
	sseReq2.AddCookie(cookie2)
	sseResp2, err := client.Do(sseReq2)
	if err != nil {
		t.Fatalf("SSE2 open: %v", err)
	}
	defer sseResp2.Body.Close()
	hub.Close()
	done := make(chan struct{})
	go func() {
		_, _ = io.ReadAll(sseResp2.Body)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("Hub.Close() did not unblock SSE stream")
	}

	// 12. H3: ValidateSession rejects deleted/revoked session token.
	// 13. C1: nil hub returns 503 before writing SSE headers.
	nilHubSrv := NewServer(st, nil, nil, nil, nil, nil)
	rec503 := httptest.NewRecorder()
	nilHubSrv.handleStream(rec503, httptest.NewRequest(http.MethodGet, "/api/stream", nil))
	if rec503.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil hub /api/stream = %d, want 503", rec503.Code)
	}
}

func TestSSESessionRevocationAndImmediateDelivery(t *testing.T) {
	ts, _, hub, _ := setupTestServer(t)
	client := ts.Client()

	// Login to get a session cookie.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/login", strings.NewReader(`{"username":"admin","password":"ok"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "192.0.2.50")
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	_ = res.Body.Close()
	var cookie *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == auth.CookieName {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatalf("missing session cookie")
	}

	// C1: open SSE, publish as soon as SubscriberCount > 0 (proving Subscribe runs before/with connected).
	sseCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/stream", nil)
	sseReq.AddCookie(cookie)

	go func() {
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			if hub.SubscriberCount() > 0 {
				hub.Publish(collector.Event{Type: "traffic", Data: []byte(`{"ts":99,"down_bps":123,"up_bps":45}`)})
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()

	sseResp, err := client.Do(sseReq)
	if err != nil {
		t.Fatalf("SSE open: %v", err)
	}
	defer sseResp.Body.Close()

	reader := bufio.NewReader(sseResp.Body)
	var seenTraffic bool
	for i := 0; i < 12 && !seenTraffic; i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		if strings.Contains(line, `"down_bps":123`) {
			seenTraffic = true
		}
	}
	if !seenTraffic {
		t.Fatalf("C1: did not receive immediately published SSE traffic event")
	}

	// Revoke session via logout and confirm subsequent /api/stream returns 401.
	loReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/logout", nil)
	loReq.AddCookie(cookie)
	loResp, err := client.Do(loReq)
	if err != nil {
		t.Fatalf("logout: %v", err)
	}
	_ = loResp.Body.Close()

	revReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/stream", nil)
	revReq.AddCookie(cookie)
	revResp, err := client.Do(revReq)
	if err != nil {
		t.Fatalf("revoked stream req: %v", err)
	}
	_ = revResp.Body.Close()
	if revResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked session /api/stream = %d, want 401", revResp.StatusCode)
	}
}

func TestRecoverMiddlewareAndDeviceDBError(t *testing.T) {
	panicHandler := securityHeaders(recoverMiddleware(NewServer(nil, nil, nil, nil, nil, nil).log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})))
	rec := httptest.NewRecorder()
	panicHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/overview", nil))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"internal_error"`) {
		t.Fatalf("recoverMiddleware = %d body=%s", rec.Code, rec.Body.String())
	}

	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "closed.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	_ = st.Close()
	srv := NewServer(st, nil, nil, nil, nil, nil)
	rec2 := httptest.NewRecorder()
	srv.handleNetworkDevice(rec2, httptest.NewRequest(http.MethodGet, "/api/network/device?mac=02:00:00:00:00:10", nil))
	if rec2.Code != http.StatusInternalServerError {
		t.Fatalf("handleNetworkDevice on DB error = %d, want 500", rec2.Code)
	}
}

type stubCollectorStatus struct {
	health []collector.TierHealth
	dsl    bool
	eco    bool
}

func (s stubCollectorStatus) Health() []collector.TierHealth { return s.health }
func (s stubCollectorStatus) DSLAvailable() bool             { return s.dsl }
func (s stubCollectorStatus) EcoStatAvailable() bool         { return s.eco }

func TestDIPTypedNilDependenciesAndCollectorStatusStub(t *testing.T) {
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "dip.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	var typedNilCol *collector.Collector
	var typedNilHub *collector.Hub

	// Typed-nil hub must normalize to nil and return 503 without panicking.
	srvNil := NewServer(st, typedNilCol, typedNilHub, nil, nil, nil)
	recStream := httptest.NewRecorder()
	srvNil.handleStream(recStream, httptest.NewRequest(http.MethodGet, "/api/stream", nil))
	if recStream.Code != http.StatusServiceUnavailable {
		t.Fatalf("typed-nil hub /api/stream = %d, want 503", recStream.Code)
	}
	recSysNil := httptest.NewRecorder()
	srvNil.handleSystem(recSysNil, httptest.NewRequest(http.MethodGet, "/api/system?range=24h", nil))
	if recSysNil.Code != http.StatusOK {
		t.Fatalf("typed-nil collector /api/system = %d, want 200 body=%s", recSysNil.Code, recSysNil.Body.String())
	}

	// Verify /api/healthz stays 200 even when auth is nil, while protected /api/overview fails closed (503).
	recHealth := httptest.NewRecorder()
	srvNil.Handler().ServeHTTP(recHealth, httptest.NewRequest(http.MethodGet, "/api/healthz", nil))
	if recHealth.Code != http.StatusOK {
		t.Fatalf("/api/healthz with nil auth = %d, want 200", recHealth.Code)
	}
	recOvNoAuth := httptest.NewRecorder()
	srvNil.Handler().ServeHTTP(recOvNoAuth, httptest.NewRequest(http.MethodGet, "/api/overview", nil))
	if recOvNoAuth.Code != http.StatusServiceUnavailable {
		t.Fatalf("/api/overview with nil auth = %d, want 503", recOvNoAuth.Code)
	}

	// Lightweight CollectorStatus stub drives health and availability flags.
	now := time.Now().Unix()
	cpu := 33.5
	_ = st.InsertBoxResourceSample(context.Background(), store.BoxResourceSample{TS: now, CPUPct: &cpu})
	stubCol := stubCollectorStatus{
		health: []collector.TierHealth{{Tier: "fast", IntervalSeconds: 10, Status: "ok"}},
		dsl:    true,
		eco:    false,
	}
	srvStub := NewServer(st, stubCol, typedNilHub, nil, nil, nil)

	recSys := httptest.NewRecorder()
	srvStub.handleSystem(recSys, httptest.NewRequest(http.MethodGet, "/api/system?range=24h", nil))
	if recSys.Code != http.StatusOK {
		t.Fatalf("stub /api/system = %d body=%s", recSys.Code, recSys.Body.String())
	}
	var sysResp struct {
		Collectors []collector.TierHealth `json:"collectors"`
		Resources  struct {
			Available bool `json:"available"`
		} `json:"resources"`
	}
	if err := json.Unmarshal(recSys.Body.Bytes(), &sysResp); err != nil {
		t.Fatalf("unmarshal /api/system: %v", err)
	}
	if len(sysResp.Collectors) != 1 || sysResp.Collectors[0].Tier != "fast" || sysResp.Collectors[0].Status != "ok" {
		t.Fatalf("unexpected collectors health: %+v", sysResp.Collectors)
	}
	if sysResp.Resources.Available {
		t.Fatalf("expected resources.available == false when CollectorStatus.EcoStatAvailable() is false")
	}

	recDSL := httptest.NewRecorder()
	srvStub.handleDSL(recDSL, httptest.NewRequest(http.MethodGet, "/api/dsl?range=24h", nil))
	if recDSL.Code != http.StatusOK {
		t.Fatalf("stub /api/dsl = %d body=%s", recDSL.Code, recDSL.Body.String())
	}
	var dslResp struct {
		Available bool `json:"available"`
	}
	if err := json.Unmarshal(recDSL.Body.Bytes(), &dslResp); err != nil {
		t.Fatalf("unmarshal /api/dsl: %v", err)
	}
	if !dslResp.Available {
		t.Fatalf("expected /api/dsl available == true from CollectorStatus stub")
	}
}

func TestDevicesMeshPathIPHistoryPortMappingsAndLogSorting(t *testing.T) {
	ts, st, _, _ := setupTestServer(t)
	client := ts.Client()
	ctx := context.Background()
	now := time.Now().Unix()

	// Unauthenticated GET /api/devices must return 401.
	if resp, err := client.Get(ts.URL + "/api/devices"); err != nil {
		t.Fatalf("unauth GET /api/devices: %v", err)
	} else {
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unauth GET /api/devices = %d, want 401", resp.StatusCode)
		}
	}

	// Authenticate.
	loginReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/login", strings.NewReader(`{"username":"admin","password":"ok"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("X-Forwarded-For", "192.0.2.90")
	loginResp, err := client.Do(loginReq)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	_ = loginResp.Body.Close()
	var sessionCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == auth.CookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatalf("missing session cookie")
	}

	authGet := func(path string) (*http.Response, []byte) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(sessionCookie)
		r, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		b, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		return r, b
	}

	// Seed 3-hop mesh: master --(LAN 0/0)--> rep1 --(Wi-Fi 1200/900)--> rep2 --(Wi-Fi 433/300)--> leaf.
	_ = st.SaveSnapshot(ctx, "hosts", []byte(`[
		{"mac":"02:00:00:00:00:01","name":"FRITZ!Box","ip":"192.0.2.1","active":true,"interface":"LAN","speed_mbps":1000,"last_seen":`+fmt.Sprint(now)+`},
		{"mac":"02:00:00:00:00:02","name":"Repeater-1","ip":"192.0.2.2","active":true,"interface":"LAN","speed_mbps":1000,"last_seen":`+fmt.Sprint(now)+`},
		{"mac":"02:00:00:00:00:03","name":"Repeater-2","ip":"192.0.2.3","active":true,"interface":"Wi-Fi","band":"5GHz","speed_mbps":1200,"last_seen":`+fmt.Sprint(now)+`},
		{"mac":"02:00:00:00:00:10","name":"Leaf-TV","ip":"192.0.2.10","active":true,"interface":"Wi-Fi","band":"5GHz","speed_mbps":433,"first_seen":`+fmt.Sprint(now-3600)+`,"last_seen":`+fmt.Sprint(now)+`},
		{"mac":"02:00:00:00:00:11","name":"Guest-Phone","ip":"192.0.2.11","active":true,"interface":"Wi-Fi","guest":true,"last_seen":`+fmt.Sprint(now)+`},
		{"mac":"02:00:00:00:00:12","name":"VPN-Laptop","ip":"192.0.2.12","active":true,"interface":"Other","vpn":true,"last_seen":`+fmt.Sprint(now)+`},
		{"mac":"02:00:00:00:00:13","name":"Old-Tablet","ip":"192.0.2.13","active":false,"interface":"Wi-Fi","last_seen":`+fmt.Sprint(now-86400)+`},
		{"mac":"02:00:00:00:00:14","name":"Dormant-Server","ip":"192.0.2.20","active":false,"interface":"LAN","last_seen":`+fmt.Sprint(now-1000)+`},
		{"mac":"02:00:00:00:00:15","name":"Active-Server","ip":"192.0.2.20","active":true,"interface":"LAN","last_seen":`+fmt.Sprint(now)+`}
	]`), now)
	_ = st.SaveSnapshot(ctx, "mesh", []byte(`{
		"available":true,
		"nodes":[
			{"id":"m","name":"FRITZ!Box","role":"master","ip":"192.0.2.1","mac":"02:00:00:00:00:01","depth":0},
			{"id":"r1","name":"Repeater-1","role":"slave","ip":"192.0.2.2","mac":"02:00:00:00:00:02","depth":1},
			{"id":"r2","name":"Repeater-2","role":"slave","ip":"192.0.2.3","mac":"02:00:00:00:00:03","depth":2},
			{"id":"leaf","name":"Leaf-TV","role":"client","ip":"192.0.2.10","mac":"02:00:00:00:00:10","depth":3}
		],
		"links":[
			{"source":"m","target":"r1","type":"lan","band":"","rx_mbps":0,"tx_mbps":0,"signal_percent":0},
			{"source":"r1","target":"r2","type":"wifi","band":"5GHz","rx_mbps":1200,"tx_mbps":900,"signal_percent":88},
			{"source":"r2","target":"leaf","type":"wifi","band":"5GHz","rx_mbps":433,"tx_mbps":300,"signal_percent":62}
		]
	}`), now)
	_ = st.SaveSnapshot(ctx, "wan", []byte(`{
		"status":"Connected",
		"provider":"ISP",
		"ipv4":"198.51.100.1",
		"dns_ipv4":["192.0.2.1"],
		"dns_ipv6":[],
		"port_mappings":[
			{"enabled":true,"protocol":"TCP","external_port":443,"internal_client":"192.0.2.20","internal_port":443,"description":"HTTPS","lease_duration":0},
			{"enabled":true,"protocol":"UDP","external_port":51820,"internal_client":"192.0.2.250","internal_port":51820,"description":"Unknown","lease_duration":0}
		]
	}`), now)

	// Persist an old IP for Leaf-TV so current IP gets prepended and old IP is retained.
	if err := st.UpsertClientIPs(ctx, map[string]string{"02:00:00:00:00:10": "192.0.2.99"}, now-5*86400); err != nil {
		t.Fatalf("UpsertClientIPs: %v", err)
	}

	// 1. GET /api/devices
	rDevs, bDevs := authGet("/api/devices")
	if rDevs.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/devices = %d body=%s", rDevs.StatusCode, bDevs)
	}
	var devsResp struct {
		Hosts []struct {
			MAC             string `json:"mac"`
			ViaName         string `json:"via_name"`
			ViaMAC          string `json:"via_mac"`
			ViaRole         string `json:"via_role"`
			HopCount        *int   `json:"hop_count"`
			EffectiveRXMbps int    `json:"effective_rx_mbps"`
			EffectiveTXMbps int    `json:"effective_tx_mbps"`
		} `json:"hosts"`
		Summary struct {
			Total   int `json:"total"`
			Active  int `json:"active"`
			Offline int `json:"offline"`
			LAN     int `json:"lan"`
			WiFi    int `json:"wifi"`
			Guest   int `json:"guest"`
			VPN     int `json:"vpn"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(bDevs, &devsResp); err != nil {
		t.Fatalf("unmarshal /api/devices: %v", err)
	}
	if devsResp.Summary.Total != 9 || devsResp.Summary.Active != 7 || devsResp.Summary.Offline != 2 ||
		devsResp.Summary.LAN != 3 || devsResp.Summary.WiFi != 2 || devsResp.Summary.Guest != 1 || devsResp.Summary.VPN != 1 {
		t.Fatalf("unexpected summary: %+v", devsResp.Summary)
	}
	var foundLeaf bool
	for _, h := range devsResp.Hosts {
		if h.MAC == "02:00:00:00:00:10" {
			foundLeaf = true
			if h.ViaName != "Repeater-2" || h.ViaMAC != "02:00:00:00:00:03" || h.ViaRole != "slave" ||
				h.HopCount == nil || *h.HopCount != 3 || h.EffectiveRXMbps != 433 || h.EffectiveTXMbps != 300 {
				t.Fatalf("unexpected leaf enrichment: %+v", h)
			}
		}
	}
	if !foundLeaf {
		t.Fatalf("leaf host missing from /api/devices")
	}

	// 2. GET /api/network/device?mac=... multi-hop path & ip_history
	rLeaf, bLeaf := authGet("/api/network/device?mac=02:00:00:00:00:10")
	if rLeaf.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/network/device = %d body=%s", rLeaf.StatusCode, bLeaf)
	}
	var leafResp struct {
		Mesh struct {
			InMesh          bool `json:"in_mesh"`
			HopCount        int  `json:"hop_count"`
			EffectiveRXMbps int  `json:"effective_rx_mbps"`
			EffectiveTXMbps int  `json:"effective_tx_mbps"`
			Path            []struct {
				From struct {
					ID string `json:"id"`
				} `json:"from"`
				To struct {
					ID string `json:"id"`
				} `json:"to"`
				Type   string `json:"type"`
				RXMbps int    `json:"rx_mbps"`
				TXMbps int    `json:"tx_mbps"`
			} `json:"path"`
		} `json:"mesh"`
		IPHistory []store.ClientIPHistoryEntry `json:"ip_history"`
	}
	if err := json.Unmarshal(bLeaf, &leafResp); err != nil {
		t.Fatalf("unmarshal leaf device: %v", err)
	}
	if !leafResp.Mesh.InMesh || leafResp.Mesh.HopCount != 3 || len(leafResp.Mesh.Path) != 3 {
		t.Fatalf("unexpected mesh path: %+v", leafResp.Mesh)
	}
	if leafResp.Mesh.Path[0].From.ID != "m" || leafResp.Mesh.Path[0].To.ID != "r1" ||
		leafResp.Mesh.Path[2].From.ID != "r2" || leafResp.Mesh.Path[2].To.ID != "leaf" {
		t.Fatalf("path not ordered root-to-device: %+v", leafResp.Mesh.Path)
	}
	// Bottleneck must ignore 0/0 LAN hop and pick 433/300.
	if leafResp.Mesh.EffectiveRXMbps != 433 || leafResp.Mesh.EffectiveTXMbps != 300 {
		t.Fatalf("unexpected bottleneck rates: rx=%d tx=%d", leafResp.Mesh.EffectiveRXMbps, leafResp.Mesh.EffectiveTXMbps)
	}
	if len(leafResp.IPHistory) != 2 || !leafResp.IPHistory[0].Current || leafResp.IPHistory[0].IP != "192.0.2.10" || leafResp.IPHistory[1].IP != "192.0.2.99" || leafResp.IPHistory[1].Current {
		t.Fatalf("unexpected ip_history: %+v", leafResp.IPHistory)
	}

	// Device known only by ip_history must return 200 (not 404).
	if err := st.UpsertClientIPs(ctx, map[string]string{"02:00:00:00:00:FE": "192.0.2.200"}, now-86400); err != nil {
		t.Fatalf("UpsertClientIPs history-only: %v", err)
	}
	rHistOnly, bHistOnly := authGet("/api/network/device?mac=02:00:00:00:00:FE")
	if rHistOnly.StatusCode != http.StatusOK || !strings.Contains(string(bHistOnly), `"192.0.2.200"`) {
		t.Fatalf("history-only device = %d body=%s", rHistOnly.StatusCode, bHistOnly)
	}

	// 3. GET /api/internet port_mappings enrichment (prefers active host).
	rInet, bInet := authGet("/api/internet?range=24h")
	if rInet.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/internet = %d body=%s", rInet.StatusCode, bInet)
	}
	var inetResp struct {
		PortMappings []struct {
			ExternalPort   int    `json:"external_port"`
			InternalClient string `json:"internal_client"`
			DeviceMAC      string `json:"device_mac"`
			DeviceName     string `json:"device_name"`
		} `json:"port_mappings"`
	}
	if err := json.Unmarshal(bInet, &inetResp); err != nil {
		t.Fatalf("unmarshal /api/internet: %v", err)
	}
	if len(inetResp.PortMappings) != 2 {
		t.Fatalf("expected 2 port mappings, got %+v", inetResp.PortMappings)
	}
	if inetResp.PortMappings[0].DeviceMAC != "02:00:00:00:00:15" || inetResp.PortMappings[0].DeviceName != "Active-Server" {
		t.Fatalf("expected Active-Server match, got %+v", inetResp.PortMappings[0])
	}
	if inetResp.PortMappings[1].DeviceMAC != "" || inetResp.PortMappings[1].DeviceName != "" {
		t.Fatalf("expected unmatched mapping empty, got %+v", inetResp.PortMappings[1])
	}

	// 4. GET /api/logs sorting & invalid_sort.
	_, _ = st.UpsertDeviceLogs(ctx, []store.DeviceLogInput{
		{TS: now - 10, RawTime: "24.12.26 09:59:50", Category: "wifi", Message: "Zeta"},
		{TS: now - 5, RawTime: "24.12.26 09:59:55", Category: "system", Message: "Alpha"},
	}, now)
	rSort, bSort := authGet("/api/logs?sort_by=category&sort_dir=asc&q=e")
	if rSort.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/logs sorted = %d body=%s", rSort.StatusCode, bSort)
	}
	var logsResp struct {
		Entries []store.DeviceLogRow `json:"entries"`
	}
	if err := json.Unmarshal(bSort, &logsResp); err != nil {
		t.Fatalf("unmarshal /api/logs: %v", err)
	}
	if len(logsResp.Entries) < 2 || logsResp.Entries[0].Category > logsResp.Entries[1].Category {
		t.Fatalf("expected ascending categories, got %+v", logsResp.Entries)
	}
	rBadSort, bBadSort := authGet("/api/logs?sort_by=drop_table")
	if rBadSort.StatusCode != http.StatusBadRequest || !strings.Contains(string(bBadSort), `"invalid_sort"`) {
		t.Fatalf("bad sort_by = %d body=%s", rBadSort.StatusCode, bBadSort)
	}
	rBadDir, bBadDir := authGet("/api/logs?sort_dir=sideways")
	if rBadDir.StatusCode != http.StatusBadRequest || !strings.Contains(string(bBadDir), `"invalid_sort"`) {
		t.Fatalf("bad sort_dir = %d body=%s", rBadDir.StatusCode, bBadDir)
	}
}

func TestTraceMeshPathEdgeCases(t *testing.T) {
	// 1. Cycle guard: a -> b -> c -> a.
	cycleNodes := map[string]collector.TopologyNode{
		"a": {ID: "a", Name: "A", MAC: "02:00:00:00:00:0A", IP: "192.0.2.1"},
		"b": {ID: "b", Name: "B", MAC: "02:00:00:00:00:0B", IP: "192.0.2.2"},
		"c": {ID: "c", Name: "C", MAC: "02:00:00:00:00:0C", IP: "192.0.2.3"},
	}
	cycleLinks := []collector.TopologyLink{
		{Source: "a", Target: "b", Type: "wifi", RXMbps: 500, TXMbps: 400},
		{Source: "b", Target: "c", Type: "wifi", RXMbps: 300, TXMbps: 200},
		{Source: "c", Target: "a", Type: "wifi", RXMbps: 100, TXMbps: 50},
	}
	hops, count, effRX, effTX := traceMeshPath("c", cycleNodes, cycleLinks)
	if count != 2 || len(hops) != 2 || effRX != 300 || effTX != 200 {
		t.Fatalf("cycle traceMeshPath = count=%d len=%d rx=%d tx=%d", count, len(hops), effRX, effTX)
	}
	incomingCycle := map[string]collector.TopologyLink{"b": cycleLinks[0], "c": cycleLinks[1], "a": cycleLinks[2]}
	sCount, sRX, sTX := traceMeshSummary("c", incomingCycle)
	if sCount != count || sRX != effRX || sTX != effTX {
		t.Fatalf("cycle traceMeshSummary = (%d,%d,%d), want (%d,%d,%d)", sCount, sRX, sTX, count, effRX, effTX)
	}

	// 2. >32 hop guard: chain of 40 nodes (39 links).
	deepNodes := make(map[string]collector.TopologyNode, 40)
	deepLinks := make([]collector.TopologyLink, 0, 39)
	incomingDeep := make(map[string]collector.TopologyLink, 39)
	for i := 0; i < 40; i++ {
		id := fmt.Sprintf("n%d", i)
		deepNodes[id] = collector.TopologyNode{ID: id, Name: id}
		if i > 0 {
			lnk := collector.TopologyLink{
				Source: fmt.Sprintf("n%d", i-1),
				Target: id,
				Type:   "wifi",
				RXMbps: 1000 - i*10,
				TXMbps: 900 - i*10,
			}
			deepLinks = append(deepLinks, lnk)
			incomingDeep[id] = lnk
		}
	}
	dHops, dCount, dRX, dTX := traceMeshPath("n39", deepNodes, deepLinks)
	if dCount != 32 || len(dHops) != 32 || dRX != 610 || dTX != 510 {
		t.Fatalf("deep traceMeshPath = count=%d len=%d rx=%d tx=%d", dCount, len(dHops), dRX, dTX)
	}
	dsCount, dsRX, dsTX := traceMeshSummary("n39", incomingDeep)
	if dsCount != 32 || dsRX != 610 || dsTX != 510 {
		t.Fatalf("deep traceMeshSummary = (%d,%d,%d), want (32,610,510)", dsCount, dsRX, dsTX)
	}

	// 3. Missing node handling.
	partialNodes := map[string]collector.TopologyNode{
		"orphan": {ID: "orphan", Name: "Orphan"},
	}
	partialLinks := []collector.TopologyLink{
		{Source: "missing", Target: "orphan", Type: "lan", RXMbps: 1000, TXMbps: 1000},
	}
	mHops, mCount, mRX, mTX := traceMeshPath("orphan", partialNodes, partialLinks)
	if mHops == nil || mCount != 0 || len(mHops) != 0 || mRX != 0 || mTX != 0 {
		t.Fatalf("missing source node traceMeshPath = hops=%v count=%d rx=%d tx=%d", mHops, mCount, mRX, mTX)
	}
	uHops, uCount, uRX, uTX := traceMeshPath("unknown", partialNodes, partialLinks)
	if uHops == nil || uCount != 0 || len(uHops) != 0 || uRX != 0 || uTX != 0 {
		t.Fatalf("unknown target node traceMeshPath = hops=%v count=%d rx=%d tx=%d", uHops, uCount, uRX, uTX)
	}
}

func TestNetworkDeviceEdgeCases(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "dev_edges.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	now := time.Now().Unix()
	staleFirst := now - 10*86400
	staleLast := now - 5*86400

	_ = st.SaveSnapshot(ctx, "hosts", []byte(`[
		{"mac":"02:00:00:00:00:55","name":"Offline-Unsaved","ip":"192.0.2.55","active":false,"interface":"Wi-Fi","first_seen":`+fmt.Sprint(staleFirst)+`,"last_seen":`+fmt.Sprint(staleLast)+`},
		{"mac":"02:00:00:00:00:56","name":"Offline-Saved","ip":"192.0.2.56","active":false,"interface":"Wi-Fi","first_seen":`+fmt.Sprint(staleFirst)+`,"last_seen":`+fmt.Sprint(staleLast)+`},
		{"mac":"02:00:00:00:00:66","name":"Active-Fresh-IP","ip":"192.0.2.66","active":true,"interface":"LAN","first_seen":`+fmt.Sprint(staleFirst)+`,"last_seen":`+fmt.Sprint(staleLast)+`}
	]`), now)
	_ = st.SaveSnapshot(ctx, "wlan", []byte(`{
		"radios":[],
		"stations":[{"mac":"02:00:00:00:00:77","ip":"192.0.2.77","name":"Station-Only","band":"5GHz","signal_dbm":-55,"speed_mbps":866}]
	}`), now)
	_ = st.SaveSnapshot(ctx, "wan", []byte(`{
		"status":"Connected",
		"provider":"ISP",
		"ipv4":"198.51.100.1",
		"dns_ipv4":[],
		"dns_ipv6":[],
		"port_mappings":[
			{"enabled":true,"protocol":"TCP","external_port":8443,"internal_client":"192.0.2.77","internal_port":8443,"description":"StationSvc","lease_duration":0}
		]
	}`), now)
	_ = st.SaveSnapshot(ctx, "mesh", []byte(`{"available":true,"nodes":[],"links":[]}`), now)

	// Persist stale IP for offline host 02:00:00:00:00:56.
	if err := st.UpsertClientIPs(ctx, map[string]string{"02:00:00:00:00:56": "192.0.2.56"}, staleLast); err != nil {
		t.Fatalf("UpsertClientIPs: %v", err)
	}

	srv := NewServer(st, nil, nil, nil, nil, nil)
	getDevice := func(mac string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.handleNetworkDevice(rec, httptest.NewRequest(http.MethodGet, "/api/network/device?mac="+mac, nil))
		return rec
	}

	// 1. Offline host with unsaved stale IP must NOT synthesize a current entry.
	recOff1 := getDevice("02:00:00:00:00:55")
	if recOff1.Code != http.StatusOK {
		t.Fatalf("offline unsaved = %d body=%s", recOff1.Code, recOff1.Body.String())
	}
	var off1Resp struct {
		IPHistory []store.ClientIPHistoryEntry `json:"ip_history"`
		Mesh      struct {
			Path     json.RawMessage `json:"path"`
			Children json.RawMessage `json:"children"`
		} `json:"mesh"`
	}
	if err := json.Unmarshal(recOff1.Body.Bytes(), &off1Resp); err != nil {
		t.Fatalf("unmarshal off1: %v", err)
	}
	if len(off1Resp.IPHistory) != 0 {
		t.Fatalf("offline unsaved host must have empty ip_history, got %+v", off1Resp.IPHistory)
	}
	if string(off1Resp.Mesh.Path) != "[]" || string(off1Resp.Mesh.Children) != "[]" {
		t.Fatalf("expected non-nil empty mesh slices, got path=%s children=%s", off1Resp.Mesh.Path, off1Resp.Mesh.Children)
	}

	// 2. Offline host with saved stale IP must NOT mark it current: true.
	recOff2 := getDevice("02:00:00:00:00:56")
	if recOff2.Code != http.StatusOK {
		t.Fatalf("offline saved = %d body=%s", recOff2.Code, recOff2.Body.String())
	}
	var off2Resp struct {
		IPHistory []store.ClientIPHistoryEntry `json:"ip_history"`
	}
	if err := json.Unmarshal(recOff2.Body.Bytes(), &off2Resp); err != nil {
		t.Fatalf("unmarshal off2: %v", err)
	}
	if len(off2Resp.IPHistory) != 1 || off2Resp.IPHistory[0].Current {
		t.Fatalf("offline saved host must not mark stale IP current, got %+v", off2Resp.IPHistory)
	}

	// 3. Active host with fresh unsaved IP gets FirstSeen == LastSeen == now (not stale host.FirstSeen or 0).
	beforeReq := time.Now().Unix()
	recAct := getDevice("02:00:00:00:00:66")
	afterReq := time.Now().Unix()
	if recAct.Code != http.StatusOK {
		t.Fatalf("active fresh = %d body=%s", recAct.Code, recAct.Body.String())
	}
	var actResp struct {
		IPHistory []store.ClientIPHistoryEntry `json:"ip_history"`
	}
	if err := json.Unmarshal(recAct.Body.Bytes(), &actResp); err != nil {
		t.Fatalf("unmarshal active: %v", err)
	}
	if len(actResp.IPHistory) != 1 || !actResp.IPHistory[0].Current || actResp.IPHistory[0].IP != "192.0.2.66" {
		t.Fatalf("unexpected active fresh ip_history: %+v", actResp.IPHistory)
	}
	entry := actResp.IPHistory[0]
	if entry.FirstSeen != entry.LastSeen || entry.FirstSeen < beforeReq || entry.FirstSeen > afterReq || entry.FirstSeen == staleFirst {
		t.Fatalf("expected synthesized entry timestamps at [%d..%d], got %+v", beforeReq, afterReq, entry)
	}

	// 4. Station-only device (host == nil) matches port mappings by currentIP and synthesizes current IP.
	recSt := getDevice("02:00:00:00:00:77")
	if recSt.Code != http.StatusOK {
		t.Fatalf("station-only = %d body=%s", recSt.Code, recSt.Body.String())
	}
	var stResp struct {
		Host         *collector.EnrichedHost      `json:"host"`
		PortMappings []fritz.PortMapping          `json:"port_mappings"`
		IPHistory    []store.ClientIPHistoryEntry `json:"ip_history"`
	}
	if err := json.Unmarshal(recSt.Body.Bytes(), &stResp); err != nil {
		t.Fatalf("unmarshal station-only: %v", err)
	}
	if stResp.Host != nil {
		t.Fatalf("expected host == nil for station-only device")
	}
	if len(stResp.PortMappings) != 1 || stResp.PortMappings[0].ExternalPort != 8443 || stResp.PortMappings[0].InternalClient != "192.0.2.77" {
		t.Fatalf("expected port mapping match for station-only currentIP, got %+v", stResp.PortMappings)
	}
	if len(stResp.IPHistory) != 1 || !stResp.IPHistory[0].Current || stResp.IPHistory[0].IP != "192.0.2.77" || stResp.IPHistory[0].FirstSeen == 0 || stResp.IPHistory[0].FirstSeen != stResp.IPHistory[0].LastSeen {
		t.Fatalf("unexpected station-only ip_history: %+v", stResp.IPHistory)
	}
}

func TestDevicesAndDetailMatchMeshInterfaceMACs(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "iface_macs.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	now := time.Now().Unix()
	_ = st.SaveSnapshot(ctx, "hosts", []byte(`[
		{"mac":"02:00:00:00:00:21","name":"Mesh-Client","ip":"192.0.2.21","active":true,"interface":"Wi-Fi","band":"5GHz","speed_mbps":433,"last_seen":`+fmt.Sprint(now)+`}
	]`), now)
	// Host MAC 02:00:00:00:00:21 appears only in TopologyNode.MACs (secondary interface MAC),
	// distinct from primary TopologyNode.MAC (02:00:00:00:00:20).
	_ = st.SaveSnapshot(ctx, "mesh", []byte(`{
		"available":true,
		"nodes":[
			{"id":"m","name":"FRITZ!Box","role":"master","ip":"192.0.2.1","mac":"02:00:00:00:00:01","depth":0},
			{"id":"r1","name":"Repeater-1","role":"slave","ip":"192.0.2.2","mac":"02:00:00:00:00:10","macs":["02:00:00:00:00:10","02:00:00:00:00:11"],"depth":1},
			{"id":"c1","name":"Mesh-Client","role":"client","ip":"192.0.2.21","mac":"02:00:00:00:00:20","macs":["02:00:00:00:00:20","02:00:00:00:00:21"],"depth":2}
		],
		"links":[
			{"source":"m","target":"r1","type":"wifi","band":"5GHz","rx_mbps":1200,"tx_mbps":900,"signal_percent":88},
			{"source":"r1","target":"c1","type":"wifi","band":"5GHz","rx_mbps":433,"tx_mbps":300,"signal_percent":70}
		]
	}`), now)

	srv := NewServer(st, nil, nil, nil, nil, nil)

	recDevs := httptest.NewRecorder()
	srv.handleDevices(recDevs, httptest.NewRequest(http.MethodGet, "/api/devices", nil))
	if recDevs.Code != http.StatusOK {
		t.Fatalf("handleDevices = %d body=%s", recDevs.Code, recDevs.Body.String())
	}
	var devsResp struct {
		Hosts []struct {
			MAC             string `json:"mac"`
			ViaName         string `json:"via_name"`
			ViaMAC          string `json:"via_mac"`
			HopCount        *int   `json:"hop_count"`
			EffectiveRXMbps int    `json:"effective_rx_mbps"`
			EffectiveTXMbps int    `json:"effective_tx_mbps"`
		} `json:"hosts"`
	}
	if err := json.Unmarshal(recDevs.Body.Bytes(), &devsResp); err != nil {
		t.Fatalf("unmarshal devices: %v", err)
	}
	if len(devsResp.Hosts) != 1 {
		t.Fatalf("expected 1 host, got %+v", devsResp.Hosts)
	}
	h := devsResp.Hosts[0]
	if h.ViaName != "Repeater-1" || h.ViaMAC != "02:00:00:00:00:10" || h.HopCount == nil || *h.HopCount != 2 || h.EffectiveRXMbps != 433 || h.EffectiveTXMbps != 300 {
		t.Fatalf("unexpected device mesh enrichment via interface MAC: %+v", h)
	}

	recDet := httptest.NewRecorder()
	srv.handleNetworkDevice(recDet, httptest.NewRequest(http.MethodGet, "/api/network/device?mac=02:00:00:00:00:21", nil))
	if recDet.Code != http.StatusOK {
		t.Fatalf("handleNetworkDevice = %d body=%s", recDet.Code, recDet.Body.String())
	}
	var detResp struct {
		Mesh struct {
			InMesh          bool              `json:"in_mesh"`
			HopCount        int               `json:"hop_count"`
			EffectiveRXMbps int               `json:"effective_rx_mbps"`
			EffectiveTXMbps int               `json:"effective_tx_mbps"`
			Path            []json.RawMessage `json:"path"`
		} `json:"mesh"`
	}
	if err := json.Unmarshal(recDet.Body.Bytes(), &detResp); err != nil {
		t.Fatalf("unmarshal detail: %v", err)
	}
	if !detResp.Mesh.InMesh || len(detResp.Mesh.Path) != 2 || detResp.Mesh.HopCount != 2 || detResp.Mesh.EffectiveRXMbps != 433 || detResp.Mesh.EffectiveTXMbps != 300 {
		t.Fatalf("unexpected detail mesh object via interface MAC: %+v", detResp.Mesh)
	}
}

func TestHandleInternetAndOverviewSanitizeLegacyMixedIPv4IPv6Snapshot(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "wan_sanitize.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	now := time.Now().Unix()
	_ = st.SaveSnapshot(ctx, "wan", []byte(`{
		"status":"Connected",
		"ipv4":"2001:db8::42",
		"gateway":"2001:db8::1",
		"dns_ipv4":["2001:db8::53","192.0.2.53","0.0.0.0"],
		"ipv6":"",
		"dns_ipv6":["::"],
		"port_mappings":[]
	}`), now)

	srv := NewServer(st, nil, nil, nil, nil, nil)

	recNet := httptest.NewRecorder()
	srv.handleInternet(recNet, httptest.NewRequest(http.MethodGet, "/api/internet?range=24h", nil))
	if recNet.Code != http.StatusOK {
		t.Fatalf("handleInternet = %d body=%s", recNet.Code, recNet.Body.String())
	}
	var netResp struct {
		Addressing struct {
			IPv4    string   `json:"ipv4"`
			Gateway string   `json:"gateway"`
			DNSIPv4 []string `json:"dns_ipv4"`
			IPv6    string   `json:"ipv6"`
			DNSIPv6 []string `json:"dns_ipv6"`
		} `json:"addressing"`
	}
	if err := json.Unmarshal(recNet.Body.Bytes(), &netResp); err != nil {
		t.Fatalf("unmarshal internet: %v", err)
	}
	addr := netResp.Addressing
	if addr.IPv4 != "" || addr.Gateway != "" || addr.IPv6 != "2001:db8::42" {
		t.Fatalf("unexpected sanitized addressing: %+v", addr)
	}
	if len(addr.DNSIPv4) != 1 || addr.DNSIPv4[0] != "192.0.2.53" {
		t.Fatalf("dns_ipv4 = %v, want [192.0.2.53]", addr.DNSIPv4)
	}
	if len(addr.DNSIPv6) != 1 || addr.DNSIPv6[0] != "2001:db8::53" {
		t.Fatalf("dns_ipv6 = %v, want [2001:db8::53]", addr.DNSIPv6)
	}

	recOv := httptest.NewRecorder()
	srv.handleOverview(recOv, httptest.NewRequest(http.MethodGet, "/api/overview", nil))
	if recOv.Code != http.StatusOK {
		t.Fatalf("handleOverview = %d body=%s", recOv.Code, recOv.Body.String())
	}
	var ovResp struct {
		Internet struct {
			IPv4 string `json:"ipv4"`
		} `json:"internet"`
	}
	if err := json.Unmarshal(recOv.Body.Bytes(), &ovResp); err != nil {
		t.Fatalf("unmarshal overview: %v", err)
	}
	if ovResp.Internet.IPv4 != "" {
		t.Fatalf("overview internet.ipv4 = %q, want empty", ovResp.Internet.IPv4)
	}
}

func TestExtendedAPIContractFields(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ext_api.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	now := time.Now().Unix()
	_ = st.SaveSnapshot(ctx, "wan", []byte(`{
		"status":"Connected",
		"connection_type":"IP_Routed",
		"access_type":"DSL",
		"physical_link_status":"Up",
		"last_connection_error":"ERROR_NONE",
		"nat_enabled":true,
		"dslite_active":true,
		"provider":"Example ISP",
		"ipv4":"198.51.100.1",
		"gateway":"198.51.100.254",
		"dns_ipv4":["192.0.2.1"],
		"ipv6":"2001:db8::1",
		"ipv6_status":"Connected",
		"ipv6_uptime_seconds":600,
		"ipv6_prefix":"2001:db8:1::/56",
		"dns_ipv6":["2001:db8::53"],
		"ipv6_firewall_enabled":true,
		"ipv6_inbound_pinhole_allowed":false,
		"ddns_enabled":true,
		"ddns_provider":"example-ddns",
		"ddns_domain":"router.example.test",
		"ddns_status":"updated",
		"ddns_status_ipv4":"updated",
		"ddns_status_ipv6":"idle",
		"ddns_mode":"ddns_v4",
		"remote_access_enabled":true,
		"remote_access_port":443,
		"lets_encrypt_enabled":true,
		"lets_encrypt_state":"installed",
		"myfritz_enabled":true,
		"myfritz_state":"registered",
		"myfritz_dyndns_name":"router.myfritz.test",
		"myfritz_registered":true,
		"fallback_mode":"Automatic",
		"fallback_active":false,
		"fallback_primary":"DSL",
		"fallback_secondary":"LTE",
		"port_mappings":[]
	}`), now)
	_ = st.SaveSnapshot(ctx, "dsl", []byte(`{
		"available":true,
		"status":"Up",
		"modulation":"VDSL2",
		"profile":"17a",
		"data_path":"Fast",
		"power_down_dbm":13.4,
		"power_up_dbm":11.8,
		"atur_vendor":"AVM",
		"atur_country":"0400",
		"diagnose_state":"NO_ERROR",
		"cable_nok_distance":5
	}`), now)
	_ = st.SaveSnapshot(ctx, "lan_dhcp", []byte(`{
		"ports":[],
		"bytes_rx":100,
		"bytes_tx":200,
		"packets_rx":11,
		"packets_tx":22,
		"dhcp_enabled":true,
		"dhcp_relay":false,
		"dns_servers":"192.0.2.1",
		"min_ip":"192.0.2.10",
		"max_ip":"192.0.2.100",
		"subnet_mask":"255.255.255.0",
		"gateway":"192.0.2.1",
		"domain":"fritz.box"
	}`), now)
	_ = st.SaveSnapshot(ctx, "wlan", []byte(`{
		"radios":[{
			"id":1,
			"band":"5GHz",
			"enabled":true,
			"ssid":"HomeNet",
			"bssid":"02:00:00:00:00:01",
			"channel":36,
			"auto_channel":true,
			"standard":"ax",
			"security":"WPA3",
			"max_bit_rate":"2400",
			"mac_filter_enabled":true,
			"user_isolation":false,
			"wps_mode":"pbc",
			"wps_status":"inactive",
			"iptv_optimized":true,
			"width_mhz":160
		}],
		"stations":[{
			"mac":"02:00:00:00:00:10",
			"name":"Laptop",
			"ip":"192.0.2.10",
			"band":"5GHz",
			"signal_percent":85,
			"rx_mbps":1200,
			"tx_mbps":1200,
			"channel_width":160
		}]
	}`), now)
	_ = st.SaveSnapshot(ctx, "device", []byte(`{
		"model":"FRITZ!Box Test",
		"manufacturer":"AVM",
		"hardware_rev":"259",
		"fritz_os":"8.55",
		"update_available":true,
		"available_version":"8.60",
		"update_state":"UpdateAvailable",
		"auto_update_mode":"check",
		"build_type":"release",
		"last_fw_version":"8.02",
		"uptime_seconds":1234,
		"local_time":"2026-12-27T12:00:00+01:00",
		"timezone":"Europe/Berlin",
		"ntp_server":"pool.ntp.org",
		"ntp_server_2":"time.example.test",
		"daylight_savings_used":true,
		"nas_enabled":true,
		"ftp_enabled":true,
		"ftp_status":"Enabled",
		"smb_enabled":false,
		"ftp_wan_enabled":false,
		"ftp_wan_ssl_only":true,
		"ftp_wan_port":49152,
		"services":{
			"upnp_enabled":true,
			"upnp_media_server":false,
			"webdav_enabled":true,
			"webdav_mountpoint":"Cloud",
			"two_factor_enabled":true,
			"remote_access_enabled":true,
			"lets_encrypt_enabled":true,
			"lets_encrypt_state":"installed",
			"tr069_upgrades_managed":false,
			"tr069_periodic_inform":true
		},
		"homeplug_devices":[{
			"mac":"02:00:00:00:00:77",
			"active":true,
			"name":"PLC-1",
			"model":"FRITZ!Powerline 1260",
			"update_available":true
		}]
	}`), now)
	_ = st.SaveSnapshot(ctx, "telephony", []byte(`{
		"available":true,
		"numbers":[],
		"dect_handsets":[{"id":1,"name":"Handset 1","model":"FRITZ!Fon","status":"connected","update_available":true}],
		"clients":[{"phone_name":"Desk","internal_number":"**620","external_registration":"0"}],
		"deflections":[{"id":0,"enabled":true,"type":"fromNumber","number":"03000001","deflection_to_number":"03000002","mode":"eImmediately"}],
		"tam":[],
		"calls":[]
	}`), now)
	_ = st.SaveSnapshot(ctx, "smarthome", []byte(`{
		"available":true,
		"devices":[{
			"ain":"00000 0000001",
			"name":"Thermo",
			"type":"thermostat",
			"product_name":"FRITZ!DECT 302",
			"firmware_version":"05.12",
			"manufacturer":"AVM",
			"present":true,
			"switch_state":"on",
			"switch_mode":"AUTO",
			"switch_lock":true,
			"comfort_temp_c":22.0,
			"eco_temp_c":16.0
		}]
	}`), now)

	srv := NewServer(st, nil, nil, nil, nil, nil)
	check := func(name string, fn http.HandlerFunc, target string, wantSubstrings ...string) {
		t.Helper()
		rec := httptest.NewRecorder()
		fn(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d body=%s", name, rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, sub := range wantSubstrings {
			if !strings.Contains(body, sub) {
				t.Errorf("%s missing %s in body=%s", name, sub, body)
			}
		}
	}

	check("/api/internet", srv.handleInternet, "/api/internet?range=24h",
		`"connection_type":"IP_Routed"`, `"access_type":"DSL"`, `"physical_link_status":"Up"`,
		`"last_connection_error":"ERROR_NONE"`, `"nat_enabled":true`, `"dslite_active":true`,
		`"ipv6_status":"Connected"`, `"ipv6_uptime_seconds":600`, `"ipv6_inbound_pinhole_allowed":false`,
		`"status_ipv4":"updated"`, `"status_ipv6":"idle"`, `"mode":"ddns_v4"`,
		`"dyndns_name":"router.myfritz.test"`, `"device_registered":true`,
		`"remote_access":{`, `"lets_encrypt_state":"installed"`, `"port":443`,
		`"fallback_protection":{`, `"secondary_access":"LTE"`,
	)
	check("/api/dsl", srv.handleDSL, "/api/dsl?range=24h",
		`"status":"Up"`, `"modulation":"VDSL2"`, `"profile":"17a"`, `"data_path":"Fast"`,
		`"power_down_dbm":13.4`, `"power_up_dbm":11.8`, `"atur_vendor":"AVM"`, `"atur_country":"0400"`,
		`"diagnose_state":"NO_ERROR"`, `"cable_nok_distance":5`,
	)
	check("/api/network", srv.handleNetwork, "/api/network?range=24h",
		`"packets_rx":11`, `"packets_tx":22`,
		`"dns_servers":"192.0.2.1"`, `"dhcp_relay":false`,
		`"powerline":[{`, `"02:00:00:00:00:77"`,
	)
	check("/api/wifi", srv.handleWiFi, "/api/wifi?range=24h",
		`"max_bit_rate":"2400"`, `"mac_filter_enabled":true`, `"user_isolation":false`,
		`"wps_mode":"pbc"`, `"wps_status":"inactive"`, `"iptv_optimized":true`,
		`"channel_width":160`,
	)
	check("/api/system", srv.handleSystem, "/api/system?range=24h",
		`"manufacturer":"AVM"`, `"available_version":"8.60"`, `"update_state":"UpdateAvailable"`,
		`"auto_update_mode":"check"`, `"build_type":"release"`, `"last_fw_version":"8.02"`,
		`"ntp_server_2":"time.example.test"`, `"daylight_savings_used":true`,
		`"ftp_enabled":true`, `"ftp_status":"Enabled"`, `"smb_enabled":false`,
		`"ftp_wan_enabled":false`, `"ftp_wan_ssl_only":true`, `"ftp_wan_port":49152`,
		`"services":{`, `"upnp_enabled":true`, `"upnp_media_server":false`,
		`"webdav_enabled":true`, `"webdav_mountpoint":"Cloud"`, `"two_factor_enabled":true`,
		`"tr069_upgrades_managed":false`, `"tr069_periodic_inform":true`,
	)
	check("/api/telephony", srv.handleTelephony, "/api/telephony",
		`"update_available":true`, `"clients":[{`, `"phone_name":"Desk"`,
		`"deflections":[{`, `"deflection_to_number":"03000002"`,
	)
	check("/api/smarthome", srv.handleSmartHome, "/api/smarthome",
		`"firmware_version":"05.12"`, `"manufacturer":"AVM"`,
		`"switch_mode":"AUTO"`, `"switch_lock":true`,
		`"comfort_temp_c":22`, `"eco_temp_c":16`,
	)
}
