package fritz

import (
	"context"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func soapOK(action string, fields map[string]string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:`)
	b.WriteString(action)
	b.WriteString(`Response xmlns:u="urn:test">`)
	for k, v := range fields {
		b.WriteString(`<` + k + `>` + v + `</` + k + `>`)
	}
	b.WriteString(`</u:` + action + `Response></s:Body></s:Envelope>`)
	return b.String()
}

func soapFaultXML(code int, desc string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnPError</faultstring><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>%d</errorCode><errorDescription>%s</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`, code, desc)
}

func hostAndPort(t *testing.T, serverURL string) (string, int) {
	t.Helper()
	u, err := url.Parse(serverURL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	return u.Hostname(), p
}

func TestAllowlistRejectsMutatingWithoutRequest(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	host, port := hostAndPort(t, srv.URL)
	tr := NewTR064Client(host, port, "u", "p", "", true, 5*time.Second)

	forbidden := [][2]string{
		{"urn:dslforum-org:service:DeviceConfig:1", "Reboot"},
		{"urn:dslforum-org:service:DeviceConfig:1", "FactoryReset"},
		{"urn:dslforum-org:service:WLANConfiguration:1", "SetEnable"},
		{"urn:dslforum-org:service:WLANConfiguration:1", "SetSecurityKeys"},
		{"urn:dslforum-org:service:WANPPPConnection:1", "ForceTermination"},
		{"urn:dslforum-org:service:WANPPPConnection:1", "AddPortMapping"},
		{"urn:dslforum-org:service:WANPPPConnection:1", "DeletePortMapping"},
		{"urn:dslforum-org:service:Hosts:1", "X_AVM-DE_WakeOnLANByMACAddress"},
		{"urn:dslforum-org:service:X_AVM-DE_Homeauto:1", "SetSwitch"},
		{"urn:dslforum-org:service:X_AVM-DE_Homeauto:1", "SetHkrTSoll"},
	}
	for _, tc := range forbidden {
		_, err := tr.Call(context.Background(), "/upnp/control/test", tc[0], tc[1])
		if !errors.Is(err, ErrActionNotAllowed) {
			t.Fatalf("%s#%s: got err=%v, want ErrActionNotAllowed", tc[0], tc[1], err)
		}
	}

	igd := NewIGDClient(host, port, 5*time.Second)
	if _, err := igd.Call(context.Background(), "/igdupnp/control/test", "urn:schemas-upnp-org:service:WANIPConnection:2", "AddPortMapping"); !errors.Is(err, ErrActionNotAllowed) {
		t.Fatalf("IGD AddPortMapping: got err=%v, want ErrActionNotAllowed", err)
	}

	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP requests for rejected actions, got %d", hits.Load())
	}
}

func TestParseOnlineMonitorAndDSL(t *testing.T) {
	om := ParseOnlineMonitor(map[string]string{
		"Newmax_ds":            "12500000",
		"Newmax_us":            "5000000",
		"Newds_current_bps":    "384928,450139,100000",
		"Newus_current_bps":    "12500, 9999",
		"Newmc_current_bps":    "100,200",
		"Newprio_realtime_bps": "50,60",
		"Newprio_high_bps":     "1000,2000",
		"Newprio_default_bps":  "bad,100",
		"Newprio_low_bps":      "",
	})
	if om.DownBPS != 384928*8 {
		t.Fatalf("DownBPS = %d, want %d", om.DownBPS, 384928*8)
	}
	if om.UpBPS != 12500*8 {
		t.Fatalf("UpBPS = %d, want %d", om.UpBPS, 12500*8)
	}
	if om.MaxDownBPS != 12500000*8 || om.MaxUpBPS != 5000000*8 {
		t.Fatalf("unexpected max bps: %d, %d", om.MaxDownBPS, om.MaxUpBPS)
	}
	if om.PrioRealtimeBPS != 50*8 || om.PrioHighBPS != 1000*8 || om.PrioDefaultBPS != 0 || om.PrioLowBPS != 0 {
		t.Fatalf("unexpected QoS values: %+v", om)
	}

	dsl := ParseDSLInfo(map[string]string{
		"NewEnable":                "1",
		"NewStatus":                "Up",
		"NewDownstreamCurrRate":    "100000",
		"NewUpstreamCurrRate":      "40000",
		"NewDownstreamNoiseMargin": "95",
		"NewUpstreamNoiseMargin":   "82",
		"NewDownstreamAttenuation": "123",
		"NewUpstreamAttenuation":   "147",
		"NewDownstreamPower":       "134",
		"NewUpstreamPower":         "118",
	})
	if dsl.SNRDownDB != 9.5 || dsl.SNRUpDB != 8.2 || dsl.AttnDownDB != 12.3 || dsl.AttnUpDB != 14.7 || dsl.PowerDownDBM != 13.4 || dsl.PowerUpDBM != 11.8 {
		t.Fatalf("unexpected DSL scaling: %+v", dsl)
	}
}

func TestDigestAuthVariants(t *testing.T) {
	cases := []struct {
		name      string
		algorithm string
		qop       string
		sendStale bool
	}{
		{"MD5 qop auth", "MD5", `"auth"`, false},
		{"MD5 no qop", "MD5", "", false},
		{"SHA-256 qop auth", "SHA-256", `"auth"`, false},
		{"SHA-256 no qop", "SHA-256", "", false},
		{"SHA-256 stale retry", "SHA-256", `"auth"`, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			const (
				realm = "HTTPS Access"
				user  = "monitor"
				pass  = "s3cr3t"
			)
			var callCount atomic.Int32
			var seenNC []string

			hashFn := func(s string) string {
				if strings.HasPrefix(tc.algorithm, "SHA-256") {
					sum := sha256.Sum256([]byte(s))
					return hex.EncodeToString(sum[:])
				}
				sum := md5.Sum([]byte(s))
				return hex.EncodeToString(sum[:])
			}

			nonce := "nonce1"
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := callCount.Add(1)
				auth := r.Header.Get("Authorization")
				if auth == "" {
					hdr := fmt.Sprintf(`Digest realm="%s", nonce="%s", algorithm=%s, opaque="op1"`, realm, nonce, tc.algorithm)
					if tc.qop != "" {
						hdr += ", qop=" + tc.qop
					}
					w.Header().Set("WWW-Authenticate", hdr)
					w.WriteHeader(http.StatusUnauthorized)
					return
				}

				params := parseAuthParams(strings.TrimPrefix(auth, "Digest "))
				if params["opaque"] != "op1" {
					t.Errorf("missing opaque")
				}
				ha1 := hashFn(fmt.Sprintf("%s:%s:%s", user, realm, pass))
				ha2 := hashFn(fmt.Sprintf("%s:%s", r.Method, r.URL.RequestURI()))
				var want string
				if params["qop"] != "" {
					seenNC = append(seenNC, params["nc"])
					want = hashFn(fmt.Sprintf("%s:%s:%s:%s:%s:%s", ha1, params["nonce"], params["nc"], params["cnonce"], params["qop"], ha2))
				} else {
					want = hashFn(fmt.Sprintf("%s:%s:%s", ha1, params["nonce"], ha2))
				}
				if params["response"] != want {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}

				if tc.sendStale && n == 3 {
					nonce = "nonce2"
					w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm="%s", nonce="%s", algorithm=%s, qop="auth", opaque="op1", stale="true"`, realm, nonce, tc.algorithm))
					w.WriteHeader(http.StatusUnauthorized)
					return
				}

				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), "GetInfo") {
					t.Errorf("SOAP body lost on retry: %q", string(body))
				}
				w.Header().Set("Content-Type", "text/xml")
				_, _ = w.Write([]byte(soapOK("GetInfo", map[string]string{"NewModelName": "FRITZ!Box Test"})))
			}))
			defer srv.Close()

			host, port := hostAndPort(t, srv.URL)
			client := NewTR064Client(host, port, user, pass, "", true, 5*time.Second)

			res, err := client.Call(context.Background(), "/upnp/control/deviceinfo", svcDeviceInfo, "GetInfo")
			if err != nil {
				t.Fatalf("first call failed: %v", err)
			}
			if res["NewModelName"] != "FRITZ!Box Test" {
				t.Fatalf("unexpected model: %q", res["NewModelName"])
			}

			// Second call reuses cached nonce (and triggers stale retry in stale test).
			if _, err := client.Call(context.Background(), "/upnp/control/deviceinfo", svcDeviceInfo, "GetInfo"); err != nil {
				t.Fatalf("second call failed: %v", err)
			}
			if tc.qop != "" && len(seenNC) >= 2 && seenNC[0] == seenNC[1] {
				t.Fatalf("expected incrementing nc, got %v", seenNC)
			}
		})
	}
}

func TestTLSLegacyFingerprintPinning(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(soapOK("GetInfo", map[string]string{"NewModelName": "Pinned"})))
	}))
	defer srv.Close()

	sum := sha256.Sum256(srv.TLS.Certificates[0].Certificate[0])
	goodFP := hex.EncodeToString(sum[:])
	badFP := strings.Repeat("0", 64)

	host, port := hostAndPort(t, srv.URL)

	good := NewTR064Client(host, port, "u", "p", goodFP, false, 5*time.Second)
	res, err := good.Call(context.Background(), "/upnp/control/deviceinfo", svcDeviceInfo, "GetInfo")
	if err != nil {
		t.Fatalf("expected valid pinned TLS cert to succeed: %v", err)
	}
	if res["NewModelName"] != "Pinned" {
		t.Fatalf("unexpected response: %v", res)
	}

	bad := NewTR064Client(host, port, "u", "p", badFP, true, 5*time.Second)
	if _, err := bad.Call(context.Background(), "/upnp/control/deviceinfo", svcDeviceInfo, "GetInfo"); err == nil {
		t.Fatalf("expected mismatched TLS fingerprint to fail even when skipVerify=true")
	}
}

func TestWebUILoginV2V1BlockAndLogout(t *testing.T) {
	const (
		salt1Hex = "01020304"
		salt2Hex = "05060708"
		user     = "admin"
		pass     = "pässword"
		sid      = "abcdef0123456789"
	)

	salt1, _ := hex.DecodeString(salt1Hex)
	salt2, _ := hex.DecodeString(salt2Hex)
	h1, _ := pbkdf2.Key(sha256.New, pass, salt1, 2, 32)
	h2, _ := pbkdf2.Key(sha256.New, string(h1), salt2, 3, 32)
	wantV2 := salt2Hex + "$" + hex.EncodeToString(h2)

	t.Run("v2 PBKDF2 and immediate logout", func(t *testing.T) {
		var loggedOut atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Query().Get("logout") == "1" {
				if r.URL.Query().Get("sid") == sid {
					loggedOut.Store(true)
				}
				_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID><BlockTime>0</BlockTime></SessionInfo>`))
				return
			}
			if r.Method == http.MethodGet {
				fmt.Fprintf(w, `<SessionInfo><SID>0000000000000000</SID><Challenge>2$2$%s$3$%s</Challenge><BlockTime>0</BlockTime></SessionInfo>`, salt1Hex, salt2Hex)
				return
			}
			_ = r.ParseForm()
			if r.FormValue("username") == user && r.FormValue("response") == wantV2 {
				fmt.Fprintf(w, `<SessionInfo><SID>%s</SID><Challenge></Challenge><BlockTime>0</BlockTime><Rights><Name>BoxAdmin</Name><Access>2</Access><Name>Phone</Name><Access>0</Access></Rights></SessionInfo>`, sid)
				return
			}
			_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID><BlockTime>0</BlockTime></SessionInfo>`))
		}))
		defer srv.Close()

		wui := NewWebUIClient(srv.URL, "", true, 5*time.Second)
		res, err := wui.VerifyLogin(context.Background(), user, pass)
		if err != nil {
			t.Fatalf("VerifyLogin failed: %v", err)
		}
		if len(res.Rights) != 1 || res.Rights[0] != "BoxAdmin" {
			t.Fatalf("Rights = %v, want [BoxAdmin]", res.Rights)
		}
		if !loggedOut.Load() {
			t.Fatalf("expected immediate logout=1 call for temporary SID")
		}
	})

	t.Run("v1 MD5 fallback with non-latin char", func(t *testing.T) {
		ch := "12345678"
		pw := "ab€" // € > 255 -> mapped to '.'
		var buf []byte
		for _, r := range ch + "-" + pw {
			if r > 255 {
				r = '.'
			}
			b := make([]byte, 2)
			binary.LittleEndian.PutUint16(b, uint16(r))
			buf = append(buf, b...)
		}
		sum := md5.Sum(buf)
		wantV1 := ch + "-" + hex.EncodeToString(sum[:])

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Query().Get("logout") == "1" {
				_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID></SessionInfo>`))
				return
			}
			if r.Method == http.MethodGet {
				fmt.Fprintf(w, `<SessionInfo><SID>0000000000000000</SID><Challenge>%s</Challenge><BlockTime>0</BlockTime></SessionInfo>`, ch)
				return
			}
			_ = r.ParseForm()
			if r.FormValue("response") == wantV1 {
				fmt.Fprintf(w, `<SessionInfo><SID>%s</SID><Rights><Name>App</Name><Access>2</Access></Rights></SessionInfo>`, sid)
				return
			}
			_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID></SessionInfo>`))
		}))
		defer srv.Close()

		wui := NewWebUIClient(srv.URL, "", true, 5*time.Second)
		res, err := wui.VerifyLogin(context.Background(), user, pw)
		if err != nil {
			t.Fatalf("v1 login failed: %v", err)
		}
		if len(res.Rights) != 1 || res.Rights[0] != "App" {
			t.Fatalf("unexpected rights: %v", res.Rights)
		}
	})

	t.Run("BlockTime propagation", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID><Challenge>abc</Challenge><BlockTime>15</BlockTime></SessionInfo>`))
		}))
		defer srv.Close()

		wui := NewWebUIClient(srv.URL, "", true, 5*time.Second)
		_, err := wui.VerifyLogin(context.Background(), user, pass)
		var be *BlockedError
		if !errors.As(err, &be) || be.BlockTime != 15 {
			t.Fatalf("got err=%v, want BlockedError{15}", err)
		}
	})
}

func TestEcoStatReuseReauthAndClose(t *testing.T) {
	var logins atomic.Int32
	var logouts atomic.Int32
	var ecoCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login_sid.lua" {
			if r.URL.Query().Get("logout") == "1" {
				logouts.Add(1)
				_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID></SessionInfo>`))
				return
			}
			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID><Challenge>12345678</Challenge><BlockTime>0</BlockTime></SessionInfo>`))
				return
			}
			n := logins.Add(1)
			fmt.Fprintf(w, `<SessionInfo><SID>sid-%d</SID><BlockTime>0</BlockTime></SessionInfo>`, n)
			return
		}
		if r.URL.Path == "/data.lua" {
			n := ecoCalls.Add(1)
			if n == 2 {
				// Simulate expired SID forcing single re-auth.
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if n == 1 {
				// FRITZ!OS 8.x nested series layout.
				_, _ = w.Write([]byte(`{"data":{"cpuutil":{"series":[[22,19],[10,12]]},"cputemp":{"series":[[57,56]]},"ramusage":{"series":[[44,43],[18,17],[38,40]]}}}`))
				return
			}
			// FRITZ!OS 7.x flat layout with missing temp.
			_, _ = w.Write([]byte(`{"data":{"cpuutil":{"series":[15,14]},"ramusage":{"strict":40,"cache":20,"free":40}}}`))
			return
		}
	}))
	defer srv.Close()

	wui := NewWebUIClient(srv.URL, "", true, 5*time.Second)
	eco := NewEcoStatClient(wui, "collector", "secret")

	s1, err := eco.FetchEcoStat(context.Background())
	if err != nil {
		t.Fatalf("first ecoStat failed: %v", err)
	}
	if s1.CPUPct == nil || *s1.CPUPct != 22 || s1.CPUTempC == nil || *s1.CPUTempC != 57 || s1.RAMStrict == nil || *s1.RAMStrict != 44 || s1.RAMCache == nil || *s1.RAMCache != 18 || s1.RAMFree == nil || *s1.RAMFree != 38 {
		t.Fatalf("unexpected s1: %+v", s1)
	}

	s2, err := eco.FetchEcoStat(context.Background())
	if err != nil {
		t.Fatalf("second ecoStat (after 403 re-auth) failed: %v", err)
	}
	if s2.CPUPct == nil || *s2.CPUPct != 15 || s2.CPUTempC != nil || s2.RAMStrict == nil || *s2.RAMStrict != 40 {
		t.Fatalf("unexpected s2: %+v", s2)
	}
	if logins.Load() != 2 {
		t.Fatalf("expected 2 logins (initial + 403 re-auth), got %d", logins.Load())
	}
	if logouts.Load() != 1 {
		t.Fatalf("expected 1 best-effort logout of old SID before re-auth, got %d", logouts.Load())
	}

	if err := eco.Close(context.Background()); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if logouts.Load() != 2 {
		t.Fatalf("expected 2 total logouts (old SID + Close), got %d", logouts.Load())
	}
}

func TestEcoStatLogsOutNewSIDOnRetryFailure(t *testing.T) {
	var logins atomic.Int32
	var logouts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login_sid.lua" {
			if r.URL.Query().Get("logout") == "1" {
				logouts.Add(1)
				_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID></SessionInfo>`))
				return
			}
			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID><Challenge>12345678</Challenge><BlockTime>0</BlockTime></SessionInfo>`))
				return
			}
			n := logins.Add(1)
			fmt.Fprintf(w, `<SessionInfo><SID>sid-%d</SID><BlockTime>0</BlockTime></SessionInfo>`, n)
			return
		}
		if r.URL.Path == "/data.lua" {
			// Always return HTML login redirect (invalid SID).
			_, _ = w.Write([]byte(`<html><body>Login</body></html>`))
		}
	}))
	defer srv.Close()

	wui := NewWebUIClient(srv.URL, "", true, 5*time.Second)
	eco := NewEcoStatClient(wui, "collector", "secret")

	if _, err := eco.FetchEcoStat(context.Background()); err == nil {
		t.Fatalf("expected error on persistent invalid SID")
	}
	if logins.Load() != 2 {
		t.Fatalf("expected 2 logins, got %d", logins.Load())
	}
	if logouts.Load() != 2 {
		t.Fatalf("expected both old and new SIDs logged out, got %d logouts", logouts.Load())
	}
}

func TestFetchPathSSRFProtection(t *testing.T) {
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("evil"))
	}))
	defer evil.Close()
	evilURL, _ := url.Parse(evil.URL)
	evilCrossHost := "http://localhost:" + evilURL.Port() + "/steal"

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte("ok"))
		case "/redir":
			http.Redirect(w, r, evilCrossHost, http.StatusFound)
		}
	}))
	defer srv.Close()

	host, port := hostAndPort(t, srv.URL)
	tr := NewTR064Client(host, port, "u", "p", "", true, 5*time.Second)

	body, err := tr.FetchPath(context.Background(), "/ok")
	if err != nil || string(body) != "ok" {
		t.Fatalf("expected valid relative path to succeed, got %q, %v", string(body), err)
	}

	for _, bad := range []string{
		evilCrossHost,
		"http://evil.example/steal",
		"file:///etc/passwd",
		"//evil.example/x",
		"https://user:pass@" + host + "/ok",
		"/redir",
	} {
		if _, err := tr.FetchPath(context.Background(), bad); !errors.Is(err, ErrSSRFBlocked) {
			t.Fatalf("FetchPath(%q): got err=%v, want ErrSSRFBlocked", bad, err)
		}
	}
}

func TestISO88591XMLDecoding(t *testing.T) {
	// "Büro-Gerät" encoded in ISO-8859-1.
	isoHost := []byte("<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?><List><Item><Index>1</Index><HostName>B\xfcro-Ger\xe4t</HostName><MACAddress>02:00:00:00:00:10</MACAddress><IPAddress>192.0.2.10</IPAddress><Active>1</Active><InterfaceType>Ethernet</InterfaceType></Item></List>")
	hosts, err := ParseHostListXML(isoHost)
	if err != nil {
		t.Fatalf("ParseHostListXML failed: %v", err)
	}
	if len(hosts) != 1 || hosts[0].HostName != "Büro-Gerät" {
		t.Fatalf("unexpected decoded hostname: %+v", hosts)
	}

	isoCalls := []byte("<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?><root><Call><Id>1</Id><Type>1</Type><Caller>03000001</Caller><Name>M\xfcller</Name><Date>24.12.26 14:30</Date><Duration>00:05</Duration></Call></root>")
	calls, err := ParseCallListXML(isoCalls)
	if err != nil {
		t.Fatalf("ParseCallListXML failed: %v", err)
	}
	if len(calls) != 1 || calls[0].Name != "Müller" {
		t.Fatalf("unexpected decoded call name: %+v", calls)
	}

	isoWin1252 := []byte("<?xml version=\"1.0\" encoding=\"windows-1252\"?><List><Item><Index>1</Index><HostName>Caf\xe9 \x80</HostName></Item></List>")
	wHosts, err := ParseHostListXML(isoWin1252)
	if err != nil {
		t.Fatalf("windows-1252 ParseHostListXML failed: %v", err)
	}
	if len(wHosts) != 1 || wHosts[0].HostName != "Café €" {
		t.Fatalf("unexpected windows-1252 hostname: %+v", wHosts)
	}
}

func TestHomeautoFault713(t *testing.T) {
	for _, stopAt := range []int{0, 2} {
		t.Run(fmt.Sprintf("stop_at_%d", stopAt), func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				idx := 0
				for i := 0; i < 5; i++ {
					if strings.Contains(string(b), fmt.Sprintf("<NewIndex>%d</NewIndex>", i)) {
						idx = i
						break
					}
				}
				if idx >= stopAt {
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = w.Write([]byte(soapFaultXML(713, "SpecifiedArrayIndexInvalid")))
					return
				}
				_, _ = w.Write([]byte(soapOK("GetGenericDeviceInfos", map[string]string{
					"NewAIN":                  fmt.Sprintf("00000 000000%d", idx+1),
					"NewDeviceName":           fmt.Sprintf("Plug %d", idx+1),
					"NewPresent":              "CONNECTED",
					"NewSwitchIsEnabled":      "ENABLED",
					"NewSwitchState":          "ON",
					"NewMultimeterIsEnabled":  "ENABLED",
					"NewMultimeterPower":      "1234",
					"NewMultimeterEnergy":     "5678",
					"NewTemperatureIsEnabled": "ENABLED",
					"NewTemperatureCelsius":   "215",
				})))
			}))
			defer srv.Close()

			host, port := hostAndPort(t, srv.URL)
			client := NewClient(NewTR064Client(host, port, "u", "p", "", true, 5*time.Second), NewIGDClient(host, port, 5*time.Second))
			devices, _, err := client.GetHomeautoDevices(context.Background())
			if err != nil {
				t.Fatalf("expected clean exit on fault 713, got error: %v", err)
			}
			if len(devices) != stopAt {
				t.Fatalf("got %d devices, want %d", len(devices), stopAt)
			}
			if stopAt > 0 {
				d := devices[0]
				if d.PowerW == nil || *d.PowerW != 12.34 || d.EnergyKWh == nil || *d.EnergyKWh != 5.678 || d.TempC == nil || *d.TempC != 21.5 {
					t.Fatalf("unexpected scaling on Homeauto device: %+v", d)
				}
			}
		})
	}

	hkrOff := ParseHomeautoDevice(map[string]string{
		"NewAIN":               "00000 0000099",
		"NewHkrIsEnabled":      "ENABLED",
		"NewHkrSetTemperature": "253",
	})
	if hkrOff.HKRState != "OFF" || hkrOff.TargetTempC != nil {
		t.Fatalf("expected HKR OFF, got %+v", hkrOff)
	}
	hkrTemp := ParseHomeautoDevice(map[string]string{
		"NewAIN":               "00000 0000100",
		"NewHkrIsEnabled":      "ENABLED",
		"NewHkrSetTemperature": "42",
	})
	if hkrTemp.TargetTempC == nil || *hkrTemp.TargetTempC != 21.0 {
		t.Fatalf("expected HKR 21.0C, got %+v", hkrTemp)
	}
}

func TestParseDeviceLog(t *testing.T) {
	raw := "24.12.26 10:00:01 Internetverbindung wurde erfolgreich hergestellt.\n" +
		"24.12.26 10:01:02 WLAN-Anmeldung ist fehlgeschlagen.\n" +
		"24.12.26 10:02:03 Internettelefonie mit 03000001 war nicht erfolgreich.\n" +
		"24.12.26 10:03:04 USB-Speicher angeschlossen.\n" +
		"24.12.26 10:04:05 System started.\n"
	entries := ParseDeviceLog(raw)
	if len(entries) != 5 {
		t.Fatalf("got %d entries, want 5", len(entries))
	}
	want := []string{"internet", "wifi", "telephony", "usb", "system"}
	for i, w := range want {
		if entries[i].Category != w {
			t.Fatalf("entry %d category = %q, want %q (msg=%q)", i, entries[i].Category, w, entries[i].Message)
		}
	}

	cases := map[string]string{
		"Settings updated automatically.":                                 "system",
		"Configuration changed locally by user.":                          "system",
		"Anmeldung der Internetrufnummer 03000001 war nicht erfolgreich.": "telephony",
		"Anmeldung beim VoIP-Anbieter fehlgeschlagen.":                    "telephony",
		"WLAN-Anmeldung am Repeater fehlgeschlagen (5-GHz-Band).":         "wifi",
		"Anmeldung an der FRITZ!Box Benutzeroberfläche von IP-Adresse.":   "system",
		"Incoming call answered.":                                         "telephony",
	}
	for msg, wantCat := range cases {
		if got := ClassifyLogCategory(msg); got != wantCat {
			t.Fatalf("ClassifyLogCategory(%q) = %q, want %q", msg, got, wantCat)
		}
	}
}

func TestAdditionalSecurityAndParserFixes(t *testing.T) {
	// M6: PBKDF2 iteration cap.
	if _, err := computePBKDF2Response("2$2000000$01020304$1$05060708", "pw"); err == nil {
		t.Fatalf("expected error for excessive PBKDF2 iterations")
	}

	// M6: WebUI cross-host redirect blocked.
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("evil"))
	}))
	defer evil.Close()
	evilURL, _ := url.Parse(evil.URL)
	evilCrossHost := "http://localhost:" + evilURL.Port() + "/steal"
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evilCrossHost, http.StatusFound)
	}))
	defer redir.Close()
	wui := NewWebUIClient(redir.URL, "", true, 5*time.Second)
	if _, err := wui.VerifyLogin(context.Background(), "u", "p"); !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("expected WebUI redirect blocked with ErrSSRFBlocked, got %v", err)
	}

	// M6: TR-064 HTTP downgrade blocked.
	policy := newFetchPolicy("fritz.box", "https", 49443, 49000, "https://fritz.box")
	if err := policy.validate(&url.URL{Scheme: "http", Host: "fritz.box:80", Path: "/x"}); !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("expected HTTP downgrade blocked, got %v", err)
	}

	// M8: Homeauto INVALID fields must remain nil.
	inv := ParseHomeautoDevice(map[string]string{
		"NewAIN":                  "00000 0000098",
		"NewMultimeterIsEnabled":  "ENABLED",
		"NewMultimeterPower":      "INVALID",
		"NewMultimeterEnergy":     "INVALID",
		"NewTemperatureIsEnabled": "ENABLED",
		"NewTemperatureCelsius":   "INVALID",
	})
	if inv.PowerW != nil || inv.EnergyKWh != nil || inv.TempC != nil {
		t.Fatalf("expected nil for INVALID Homeauto fields, got %+v", inv)
	}

	// M9: singleByteUTF8Reader with small buffer must drain pending bytes before EOF.
	r := &singleByteUTF8Reader{r: strings.NewReader("\xe4\xf6\xfc"), win1252: false}
	var out []byte
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			out = append(out, buf[:n]...)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("unexpected read err: %v", err)
		}
	}
	if string(out) != "äöü" {
		t.Fatalf("singleByteUTF8Reader got %q, want %q", string(out), "äöü")
	}

	// Digest: prefer SHA-256 over MD5, include cnonce on -SESS without qop.
	ch, ok := selectDigestChallenge([]string{
		`Digest realm="R", nonce="n1", algorithm=MD5`,
		`Digest realm="R", nonce="n2", algorithm=SHA-256-sess`,
	})
	if !ok || !strings.EqualFold(ch.Algorithm, "SHA-256-sess") {
		t.Fatalf("expected SHA-256-sess selected, got %+v ok=%v", ch, ok)
	}
	dc := newDigestClient(http.DefaultClient, "u", "p")
	hdr, err := dc.buildAuthHeaderLocked(http.MethodPost, "/upnp/control/deviceinfo", ch)
	if err != nil || !strings.Contains(hdr, `cnonce="`) {
		t.Fatalf("expected cnonce in -SESS header without qop, got %q err=%v", hdr, err)
	}

	// H8: APType=guest & no phantom 6GHz.
	if got := normalizeWLANBand(3, "", ""); got != "" {
		t.Fatalf("expected empty band when idx=3 has no band/channel, got %q", got)
	}
	srvWLAN := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sa := r.Header.Get("SOAPAction")
		switch {
		case strings.Contains(sa, "WLANConfiguration:1#GetInfo"):
			_, _ = w.Write([]byte(soapOK("GetInfo", map[string]string{"NewEnable": "1", "NewSSID": "GuestNet", "NewChannel": "6"})))
		case strings.Contains(sa, "WLANConfiguration:1#X_AVM-DE_GetWLANExtInfo"):
			_, _ = w.Write([]byte(soapOK("X_AVM-DE_GetWLANExtInfo", map[string]string{"NewX_AVM-DE_APType": "guest"})))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(soapFaultXML(401, "Invalid Action")))
		}
	}))
	defer srvWLAN.Close()
	wh, wp := hostAndPort(t, srvWLAN.URL)
	wc := NewClient(NewTR064Client(wh, wp, "u", "p", "", true, 5*time.Second), NewIGDClient(wh, wp, 5*time.Second))
	radios, err := wc.GetWLANRadios(context.Background())
	if err != nil || len(radios) != 1 || !radios[0].IsGuest {
		t.Fatalf("expected 1 guest radio, got radios=%+v err=%v", radios, err)
	}

	// H8: all radios failing with transient non-404 error returns error.
	srvErr := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srvErr.Close()
	eh, ep := hostAndPort(t, srvErr.URL)
	ec := NewClient(NewTR064Client(eh, ep, "u", "p", "", true, 5*time.Second), NewIGDClient(eh, ep, 5*time.Second))
	if _, err := ec.GetWLANRadios(context.Background()); err == nil {
		t.Fatalf("expected error when all WLAN probes fail with 500")
	}

	// M4: ResolveRouterLocation parses offset when TZ unset.
	t.Setenv("TZ", "")
	loc := ResolveRouterLocation("2026-12-24T12:00:00+01:00")
	_, off := time.Date(2026, 12, 24, 12, 0, 0, 0, loc).Zone()
	if off != 3600 {
		t.Fatalf("ResolveRouterLocation offset = %d, want 3600", off)
	}

	// WebUIClient.CheckRedirect: fail closed on invalid base URL, port change, and HTTPS->HTTP downgrade.
	badBaseWUI := NewWebUIClient("://invalid", "", true, 5*time.Second)
	if err := badBaseWUI.httpClient.CheckRedirect(&http.Request{URL: &url.URL{Scheme: "http", Host: "fritz.box"}}, nil); !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("expected invalid base URL redirect blocked, got %v", err)
	}
	httpsWUI := NewWebUIClient("https://fritz.box:443", "", true, 5*time.Second)
	if err := httpsWUI.httpClient.CheckRedirect(&http.Request{URL: &url.URL{Scheme: "http", Host: "fritz.box:443"}}, nil); !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("expected HTTPS->HTTP redirect blocked, got %v", err)
	}
	if err := httpsWUI.httpClient.CheckRedirect(&http.Request{URL: &url.URL{Scheme: "https", Host: "fritz.box:8443"}}, nil); !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("expected port-changing redirect blocked, got %v", err)
	}

	// looksLikeInvalidSID detects JSON logout and zero SID responses.
	if !looksLikeInvalidSID([]byte(`{"pid":"logout"}`)) {
		t.Fatalf("expected {\"pid\":\"logout\"} treated as invalid SID")
	}
	if !looksLikeInvalidSID([]byte(`{"sid":"0000000000000000"}`)) {
		t.Fatalf("expected zero SID JSON treated as invalid SID")
	}
	if looksLikeInvalidSID([]byte(`{"data":{"cpuutil":{"series":[10]}}}`)) {
		t.Fatalf("valid ecoStat JSON must not be treated as invalid SID")
	}

	// ParseVoIPNumbersXML leaves empty Status empty.
	nums, err := ParseVoIPNumbersXML(`<List><Item><Number>03000001</Number><Type>sip</Type></Item></List>`)
	if err != nil || len(nums) != 1 || nums[0].Status != "" {
		t.Fatalf("ParseVoIPNumbersXML empty status = %+v err=%v", nums, err)
	}

	// readLimitedBody returns explicit error on oversized body instead of silently truncating.
	if _, err := readLimitedBody(strings.NewReader("123456"), 5, "test"); err == nil {
		t.Fatalf("expected error for oversized body")
	}

	// GetHomeautoDevices returns error on non-713 fault at i > 0.
	srvHA := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "<NewIndex>0</NewIndex>") {
			_, _ = w.Write([]byte(soapOK("GetGenericDeviceInfos", map[string]string{
				"NewAIN":        "00000 0000001",
				"NewDeviceName": "Plug 1",
				"NewPresent":    "CONNECTED",
			})))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(soapFaultXML(500, "InternalFailure")))
	}))
	defer srvHA.Close()
	hh, hp := hostAndPort(t, srvHA.URL)
	hc := NewClient(NewTR064Client(hh, hp, "u", "p", "", true, 5*time.Second), NewIGDClient(hh, hp, 5*time.Second))
	if devs, avail, err := hc.GetHomeautoDevices(context.Background()); err == nil || len(devs) != 1 || !avail {
		t.Fatalf("expected partial devs + error on non-713 at i=1, got devs=%+v avail=%v err=%v", devs, avail, err)
	}
}

func TestNormalizeMAC(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"0", ""},
		{"", ""},
		{"   ", ""},
		{"00:00:00:00:00:00", ""},
		{"00-00-00-00-00-00", ""},
		{"000000000000", ""},
		{"aa-bb-cc-dd-ee-ff", "AA:BB:CC:DD:EE:FF"},
		{"aabbccddeeff", "AA:BB:CC:DD:EE:FF"},
		{"  02:00:00:aa:bb:cc  ", "02:00:00:AA:BB:CC"},
		{"invalid", ""},
		{"02:00:00:00:00:0G", ""},
		{"02:00:00:00:00", ""},
		{"02:00:00:00:00:01:02", ""},
	}
	for _, tc := range cases {
		if got := NormalizeMAC(tc.in); got != tc.want {
			t.Errorf("NormalizeMAC(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseMeshListJSONFritzOS855Fields(t *testing.T) {
	payload := []byte(`{
		"schema_version": "4.10",
		"nodes": [
			{
				"uid": "n-master",
				"device_name": "",
				"device_friendly_name": "FRITZ!Box Master",
				"device_model": "FRITZ!Box Test",
				"device_mac_address": "0",
				"ip_address": " 192.0.2.1 ",
				"is_meshed": true,
				"mesh_role": "master",
				"node_interfaces": [
					{"uid": "if-lan", "type": "LAN", "name": "LAN:1", "mac_address": "02-00-00-00-00-01"},
					{"uid": "if-zero", "type": "WLAN", "name": "AP:2G:0", "mac_address": "00:00:00:00:00:00"}
				]
			},
			{
				"uid": "n-client",
				"device_name": "Living Room TV",
				"device_mac_address": "02-00-00-00-00-ab",
				"device_ip_address": "192.0.2.10",
				"is_meshed": false,
				"mesh_role": "unknown",
				"node_interfaces": [
					{"uid": "if-c", "type": "WLAN", "name": "STA", "mac_address": "0200000000ac"}
				]
			},
			{
				"uid": "n-legacy",
				"device_name": "Legacy Node",
				"device_mac": "02:00:00:00:00:ef",
				"is_meshed": true,
				"mesh_role": "slave"
			}
		]
	}`)

	ml, err := ParseMeshListJSON(payload)
	if err != nil {
		t.Fatalf("ParseMeshListJSON: %v", err)
	}
	if ml.SchemaVersion != "4.10" || len(ml.Nodes) != 3 {
		t.Fatalf("unexpected mesh list header: version=%q len=%d", ml.SchemaVersion, len(ml.Nodes))
	}

	master := ml.Nodes[0]
	if master.DeviceMAC != "" || master.DeviceFriendlyName != "FRITZ!Box Master" || master.IPAddress != "192.0.2.1" {
		t.Fatalf("unexpected master node: %+v", master)
	}
	if master.NodeInterfaces[0].MACAddress != "02:00:00:00:00:01" || master.NodeInterfaces[1].MACAddress != "" {
		t.Fatalf("unexpected master interface MACs: %+v", master.NodeInterfaces)
	}

	client := ml.Nodes[1]
	if client.DeviceMAC != "02:00:00:00:00:AB" || client.IPAddress != "192.0.2.10" || client.MeshRole != "unknown" {
		t.Fatalf("unexpected client node: %+v", client)
	}
	if client.NodeInterfaces[0].MACAddress != "02:00:00:00:00:AC" {
		t.Fatalf("unexpected client interface MAC: %+v", client.NodeInterfaces)
	}

	legacy := ml.Nodes[2]
	if legacy.DeviceMAC != "02:00:00:00:00:EF" || legacy.MeshRole != "slave" {
		t.Fatalf("unexpected legacy node: %+v", legacy)
	}
}

func TestGetWANInfoSeparatesIPv4AndIPv6AndSupportsWANIPConn1(t *testing.T) {
	equalSlices := func(a, b []string) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}

	t.Run("IGD2 WANIPConn1 with mixed NewDNSServers", func(t *testing.T) {
		trSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sa := r.Header.Get("SOAPAction")
			switch {
			case strings.Contains(sa, "WANPPPConnection:1#GetInfo"):
				_, _ = io.WriteString(w, soapOK("GetInfo", map[string]string{
					"NewConnectionStatus":  "Connected",
					"NewConnectionType":    "IP_Routed",
					"NewUptime":            "1234",
					"NewExternalIPAddress": "198.51.100.10",
					"NewRemoteIPAddress":   "198.51.100.1",
					"NewDNSServers":        "2001:db8::53, 192.0.2.53, 2001:db8::54",
				}))
			case strings.Contains(sa, "X_AVM-DE_GetActiveProvider"):
				_, _ = io.WriteString(w, soapOK("X_AVM-DE_GetActiveProvider", map[string]string{
					"NewX_AVM-DE_Provider": "Example ISP",
				}))
			case strings.Contains(sa, "GetPortMappingNumberOfEntries"):
				_, _ = io.WriteString(w, soapOK("GetPortMappingNumberOfEntries", map[string]string{
					"NewPortMappingNumberOfEntries": "0",
				}))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer trSrv.Close()

		igdSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/igd2upnp/control/WANIPConn2" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			sa := r.Header.Get("SOAPAction")
			switch {
			case r.URL.Path == "/igd2upnp/control/WANIPConn1" && strings.Contains(sa, "X_AVM_DE_GetExternalIPv6Address"):
				_, _ = io.WriteString(w, soapOK("X_AVM_DE_GetExternalIPv6Address", map[string]string{
					"NewExternalIPv6Address": "2001:db8:1::10",
				}))
			case r.URL.Path == "/igd2upnp/control/WANIPConn1" && strings.Contains(sa, "X_AVM_DE_GetIPv6Prefix"):
				_, _ = io.WriteString(w, soapOK("X_AVM_DE_GetIPv6Prefix", map[string]string{
					"NewIPv6Prefix":   "2001:db8:2::",
					"NewPrefixLength": "56",
				}))
			case r.URL.Path == "/igd2upnp/control/WANIPConn1" && strings.Contains(sa, "X_AVM_DE_GetDNSServer"):
				_, _ = io.WriteString(w, soapOK("X_AVM_DE_GetDNSServer", map[string]string{
					"NewIPv4DNSServer1": "192.0.2.1",
					"NewIPv4DNSServer2": "192.0.2.2",
				}))
			case r.URL.Path == "/igd2upnp/control/WANIPConn1" && strings.Contains(sa, "X_AVM_DE_GetIPv6DNSServer"):
				_, _ = io.WriteString(w, soapOK("X_AVM_DE_GetIPv6DNSServer", map[string]string{
					"NewIPv6DNSServer1": "2001:db8::1",
					"NewIPv6DNSServer2": "2001:db8::2",
				}))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer igdSrv.Close()

		trHost, trPort := hostAndPort(t, trSrv.URL)
		igdHost, igdPort := hostAndPort(t, igdSrv.URL)
		cli := NewClient(
			NewTR064Client(trHost, trPort, "u", "p", "", true, 5*time.Second),
			NewIGDClient(igdHost, igdPort, 5*time.Second),
		)

		info, err := cli.GetWANInfo(context.Background())
		if err != nil {
			t.Fatalf("GetWANInfo: %v", err)
		}
		if info.IPv4 != "198.51.100.10" {
			t.Fatalf("IPv4 = %q, want 198.51.100.10", info.IPv4)
		}
		if info.Gateway != "198.51.100.1" {
			t.Fatalf("Gateway = %q, want 198.51.100.1", info.Gateway)
		}
		if !equalSlices(info.DNSIPv4, []string{"192.0.2.1", "192.0.2.2"}) {
			t.Fatalf("DNSIPv4 = %v, want [192.0.2.1 192.0.2.2]", info.DNSIPv4)
		}
		if info.IPv6 != "2001:db8:1::10" {
			t.Fatalf("IPv6 = %q, want 2001:db8:1::10", info.IPv6)
		}
		if info.IPv6Prefix != "2001:db8:2::/56" {
			t.Fatalf("IPv6Prefix = %q, want 2001:db8:2::/56", info.IPv6Prefix)
		}
		if !equalSlices(info.DNSIPv6, []string{"2001:db8::1", "2001:db8::2"}) {
			t.Fatalf("DNSIPv6 = %v, want [2001:db8::1 2001:db8::2]", info.DNSIPv6)
		}
	})

	t.Run("IPv6 in NewExternalIPAddress and NewDNSServers with AddonInfos fallback", func(t *testing.T) {
		var sawConn1, sawConn2 atomic.Bool
		trSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sa := r.Header.Get("SOAPAction")
			switch {
			case strings.Contains(sa, "WANPPPConnection:1#GetInfo"):
				_, _ = io.WriteString(w, soapOK("GetInfo", map[string]string{
					"NewConnectionStatus":  "Connected",
					"NewConnectionType":    "IP_Routed",
					"NewUptime":            "500",
					"NewExternalIPAddress": "2001:db8::99",
					"NewDefaultGateway":    "2001:db8::1",
					"NewDNSServers":        "2001:db8::53, 2001:db8::54",
				}))
			case strings.Contains(sa, "X_AVM-DE_GetAddonInfos"):
				_, _ = io.WriteString(w, soapOK("X_AVM-DE_GetAddonInfos", map[string]string{
					"NewDNSServer1": "192.0.2.53",
					"NewDNSServer2": "0.0.0.0",
				}))
			case strings.Contains(sa, "GetPortMappingNumberOfEntries"):
				_, _ = io.WriteString(w, soapOK("GetPortMappingNumberOfEntries", map[string]string{
					"NewPortMappingNumberOfEntries": "0",
				}))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer trSrv.Close()

		igdSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/igd2upnp/control/WANIPConn1" {
				sawConn1.Store(true)
			}
			if r.URL.Path == "/igd2upnp/control/WANIPConn2" {
				sawConn2.Store(true)
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer igdSrv.Close()

		trHost, trPort := hostAndPort(t, trSrv.URL)
		igdHost, igdPort := hostAndPort(t, igdSrv.URL)
		cli := NewClient(
			NewTR064Client(trHost, trPort, "u", "p", "", true, 5*time.Second),
			NewIGDClient(igdHost, igdPort, 5*time.Second),
		)

		info, err := cli.GetWANInfo(context.Background())
		if err != nil {
			t.Fatalf("GetWANInfo: %v", err)
		}
		if !sawConn1.Load() || !sawConn2.Load() {
			t.Fatalf("expected WANIPConn1 then WANIPConn2 fallback (conn1=%v conn2=%v)", sawConn1.Load(), sawConn2.Load())
		}
		if info.IPv4 != "" {
			t.Fatalf("IPv4 = %q, want empty", info.IPv4)
		}
		if info.Gateway != "" {
			t.Fatalf("Gateway = %q, want empty", info.Gateway)
		}
		if info.IPv6 != "2001:db8::99" {
			t.Fatalf("IPv6 = %q, want 2001:db8::99", info.IPv6)
		}
		if !equalSlices(info.DNSIPv4, []string{"192.0.2.53"}) {
			t.Fatalf("DNSIPv4 = %v, want [192.0.2.53]", info.DNSIPv4)
		}
		if !equalSlices(info.DNSIPv6, []string{"2001:db8::53", "2001:db8::54"}) {
			t.Fatalf("DNSIPv6 = %v, want [2001:db8::53 2001:db8::54]", info.DNSIPv6)
		}
	})
}
