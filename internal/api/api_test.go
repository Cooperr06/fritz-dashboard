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
		"index.html": {Data: []byte("<html><body>SPA</body></html>")},
		".gitkeep":   {Data: []byte("secret-marker")},
		"app.js":     {Data: []byte("console.log('ok');")},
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

	// 6. Verify overview traffic.history and device detail endpoint.
	_, ovBody := authGet("/api/overview")
	var ovJSON struct {
		Traffic struct {
			History []json.RawMessage `json:"history"`
		} `json:"traffic"`
	}
	if err := json.Unmarshal(ovBody, &ovJSON); err != nil {
		t.Fatalf("unmarshal overview: %v", err)
	}
	if ovJSON.Traffic.History == nil {
		t.Fatalf("expected traffic.history array in overview response")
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
	if rDev.StatusCode != http.StatusOK || !strings.Contains(string(bDev), `"workstation"`) || !strings.Contains(string(bDev), `"in_mesh":true`) {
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

	// 9. Logout invalidates session.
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

	// 10. SPA fallback serves index.html and NEVER serves .gitkeep.
	spaResp, _ := client.Get(ts.URL + "/internet")
	spaBody, _ := io.ReadAll(spaResp.Body)
	_ = spaResp.Body.Close()
	if spaResp.StatusCode != http.StatusOK || !strings.Contains(string(spaBody), "SPA") {
		t.Fatalf("SPA fallback failed: %d %s", spaResp.StatusCode, spaBody)
	}
	gkResp, _ := client.Get(ts.URL + "/.gitkeep")
	gkBody, _ := io.ReadAll(gkResp.Body)
	_ = gkResp.Body.Close()
	if gkResp.StatusCode != http.StatusNotFound || strings.Contains(string(gkBody), "secret-marker") {
		t.Fatalf(".gitkeep must not be served: %d %s", gkResp.StatusCode, gkBody)
	}
}
