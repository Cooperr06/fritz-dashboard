package config

import (
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func baseEnv() map[string]string {
	return map[string]string{
		"FRITZ_COLLECTOR_USER": "monitor",
		"FRITZ_COLLECTOR_PASS": "test-pass",
		"SESSION_SECRET":       "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}
}

func mapLookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := LoadFrom(mapLookup(baseEnv()))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.ListenAddr != ":8080" {
		t.Fatalf("ListenAddr = %q, want :8080", cfg.ListenAddr)
	}
	if cfg.DBPath != "/data/fritz-dashboard.db" {
		t.Fatalf("DBPath = %q", cfg.DBPath)
	}
	if cfg.FritzHost != "fritz.box" {
		t.Fatalf("FritzHost = %q", cfg.FritzHost)
	}
	if cfg.FritzTR064Port != 49443 || cfg.FritzIGDPort != 49000 {
		t.Fatalf("unexpected ports: %d, %d", cfg.FritzTR064Port, cfg.FritzIGDPort)
	}
	if cfg.FritzWebUIURL != "http://fritz.box" {
		t.Fatalf("FritzWebUIURL = %q", cfg.FritzWebUIURL)
	}
	if !cfg.FritzTLSInsecureSkipVerify || !cfg.FritzEnableWebUIMetrics {
		t.Fatalf("expected default true flags")
	}
	if len(cfg.FritzRequiredRights) != 2 || cfg.FritzRequiredRights[0] != "BoxAdmin" || cfg.FritzRequiredRights[1] != "App" {
		t.Fatalf("FritzRequiredRights = %#v", cfg.FritzRequiredRights)
	}
	if len(cfg.FritzAllowedUsers) != 0 {
		t.Fatalf("FritzAllowedUsers = %#v, want empty", cfg.FritzAllowedUsers)
	}
	if cfg.SessionIdleTTL != 12*time.Hour || cfg.SessionMaxTTL != 168*time.Hour {
		t.Fatalf("unexpected TTLs: %s, %s", cfg.SessionIdleTTL, cfg.SessionMaxTTL)
	}
	if cfg.CookieSecure != "auto" {
		t.Fatalf("CookieSecure = %q", cfg.CookieSecure)
	}
	if cfg.PollFastInterval != 10*time.Second || cfg.PollFastIdleInterval != 60*time.Second || cfg.PollMediumInterval != 30*time.Second ||
		cfg.PollSlowInterval != 60*time.Second || cfg.PollRareInterval != 300*time.Second {
		t.Fatalf("unexpected poll intervals")
	}
	if cfg.RetentionRawDays != 14 || cfg.RetentionTrafficRawDays != 7 ||
		cfg.RetentionRollup5mDays != 90 || cfg.RetentionRollup1hDays != 365 || cfg.RetentionLogDays != 180 {
		t.Fatalf("unexpected retention days")
	}
	if cfg.SlogLevel() != slog.LevelInfo {
		t.Fatalf("SlogLevel = %v", cfg.SlogLevel())
	}
}

func TestLoadRequiredAndEmptyRights(t *testing.T) {
	_, err := LoadFrom(mapLookup(map[string]string{}))
	if err == nil {
		t.Fatalf("expected error for missing required vars")
	}
	for _, key := range []string{"FRITZ_COLLECTOR_USER", "FRITZ_COLLECTOR_PASS", "SESSION_SECRET"} {
		if !strings.Contains(err.Error(), key) {
			t.Fatalf("expected error to mention %s, got %v", key, err)
		}
	}

	env := baseEnv()
	env["FRITZ_REQUIRED_RIGHTS"] = ""
	env["FRITZ_ALLOWED_USERS"] = " alice , bob , "
	env["FRITZ_HOST"] = "https://router.local/"
	env["FRITZ_WEBUI_URL"] = "https://router.local:443/"
	env["FRITZ_TLS_FINGERPRINT"] = "SHA256:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99"
	env["LOG_LEVEL"] = "debug"

	cfg, err := LoadFrom(mapLookup(env))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg.FritzRequiredRights) != 0 {
		t.Fatalf("expected empty FritzRequiredRights when explicitly empty, got %#v", cfg.FritzRequiredRights)
	}
	if len(cfg.FritzAllowedUsers) != 2 || cfg.FritzAllowedUsers[0] != "alice" || cfg.FritzAllowedUsers[1] != "bob" {
		t.Fatalf("FritzAllowedUsers = %#v", cfg.FritzAllowedUsers)
	}
	if cfg.FritzHost != "router.local" {
		t.Fatalf("FritzHost = %q, want router.local", cfg.FritzHost)
	}
	if cfg.FritzWebUIURL != "https://router.local:443" {
		t.Fatalf("FritzWebUIURL = %q", cfg.FritzWebUIURL)
	}
	wantFP := "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899"
	if cfg.FritzTLSFingerprint != wantFP {
		t.Fatalf("FritzTLSFingerprint = %q, want %q", cfg.FritzTLSFingerprint, wantFP)
	}
	if cfg.SlogLevel() != slog.LevelDebug {
		t.Fatalf("SlogLevel = %v", cfg.SlogLevel())
	}
}

func TestLoadValidationErrors(t *testing.T) {
	cases := map[string]map[string]string{
		"bad listen addr":           {"LISTEN_ADDR": "not-a-hostport"},
		"empty db path":             {"DB_PATH": "   "},
		"bad tr064 port":            {"FRITZ_TR064_PORT": "70000"},
		"bad igd port":              {"FRITZ_IGD_PORT": "0"},
		"bad webui url scheme":      {"FRITZ_WEBUI_URL": "ftp://fritz.box"},
		"bad fingerprint len":       {"FRITZ_TLS_FINGERPRINT": "abcd"},
		"bad fingerprint hex":       {"FRITZ_TLS_FINGERPRINT": strings.Repeat("z", 64)},
		"short session secret":      {"SESSION_SECRET": "too-short-secret"},
		"whitespace session secret": {"SESSION_SECRET": strings.Repeat(" ", 32)},
		"placeholder secret":        {"SESSION_SECRET": "Change-Me-0123456789abcdef0123456789abcdef"},
		"bad trusted proxy ip":      {"TRUSTED_PROXIES": "not-an-ip"},
		"bad trusted proxy cidr":    {"TRUSTED_PROXIES": "192.0.2.0/99"},
		"idle exceeds max ttl":      {"SESSION_IDLE_TTL": "48h", "SESSION_MAX_TTL": "24h"},
		"bad cookie secure":         {"COOKIE_SECURE": "maybe"},
		"zero poll interval":        {"POLL_FAST_INTERVAL": "0s"},
		"zero idle poll interval":   {"POLL_FAST_IDLE_INTERVAL": "0s"},
		"idle less than fast":       {"POLL_FAST_INTERVAL": "20s", "POLL_FAST_IDLE_INTERVAL": "10s"},
		"negative retention":        {"RETENTION_LOG_DAYS": "-1"},
		"bad log level":             {"LOG_LEVEL": "trace"},
		"bad bool":                  {"FRITZ_ENABLE_WEBUI_METRICS": "nope"},
	}

	for name, overrides := range cases {
		t.Run(name, func(t *testing.T) {
			env := baseEnv()
			for k, v := range overrides {
				env[k] = v
			}
			if _, err := LoadFrom(mapLookup(env)); err == nil {
				t.Fatalf("expected error for %s", name)
			}
		})
	}
}

func TestTrustedProxiesAndHostSanitization(t *testing.T) {
	env := baseEnv()
	env["TRUSTED_PROXIES"] = "127.0.0.1, ::1, 198.51.100.0/24"
	env["FRITZ_HOST"] = "router.local:49443"
	cfg, err := LoadFrom(mapLookup(env))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.FritzHost != "router.local" {
		t.Fatalf("FritzHost = %q, want router.local", cfg.FritzHost)
	}
	if cfg.FritzWebUIURL != "http://router.local" {
		t.Fatalf("FritzWebUIURL = %q, want http://router.local", cfg.FritzWebUIURL)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("127.0.0.1/32"),
		netip.MustParsePrefix("::1/128"),
		netip.MustParsePrefix("198.51.100.0/24"),
	}
	if len(cfg.TrustedProxies) != len(want) {
		t.Fatalf("TrustedProxies = %v, want %v", cfg.TrustedProxies, want)
	}
	for i := range want {
		if cfg.TrustedProxies[i] != want[i] {
			t.Fatalf("TrustedProxies[%d] = %v, want %v", i, cfg.TrustedProxies[i], want[i])
		}
	}

	if got := formatHostForURL("2001:db8::1"); got != "[2001:db8::1]" {
		t.Fatalf("formatHostForURL IPv6 = %q", got)
	}
	if got := formatHostForURL("router.local:443"); got != "router.local:443" {
		t.Fatalf("formatHostForURL host:port = %q (must not bracket non-IPv6)", got)
	}
	if got := formatHostForURL("192.0.2.1"); got != "192.0.2.1" {
		t.Fatalf("formatHostForURL IPv4 = %q", got)
	}
}
