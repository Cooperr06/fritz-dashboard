package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	CookieSecureAuto  = "auto"
	CookieSecureTrue  = "true"
	CookieSecureFalse = "false"
)

// Config holds all runtime configuration parsed from environment variables.
type Config struct {
	ListenAddr string
	DBPath     string

	FritzHost                  string
	FritzTR064Port             int
	FritzIGDPort               int
	FritzWebUIURL              string
	FritzTLSFingerprint        string
	FritzTLSInsecureSkipVerify bool
	FritzCollectorUser         string
	FritzCollectorPass         string
	FritzEnableWebUIMetrics    bool
	FritzRequiredRights        []string
	FritzAllowedUsers          []string

	SessionSecret  string
	SessionIdleTTL time.Duration
	SessionMaxTTL  time.Duration
	CookieSecure   string
	TrustedProxies []netip.Prefix

	PollFastInterval     time.Duration
	PollFastIdleInterval time.Duration
	PollMediumInterval   time.Duration
	PollSlowInterval     time.Duration
	PollRareInterval     time.Duration

	RetentionRawDays        int
	RetentionTrafficRawDays int
	RetentionRollup5mDays   int
	RetentionRollup1hDays   int
	RetentionLogDays        int

	LogLevel string
}

// Load reads configuration from the process environment.
func Load() (*Config, error) {
	return LoadFrom(os.LookupEnv)
}

// LoadFrom reads and validates configuration using the supplied lookup function.
func LoadFrom(lookup func(string) (string, bool)) (*Config, error) {
	var errs []error
	cfg := &Config{}

	getStr := func(key, def string) string {
		if v, ok := lookup(key); ok {
			return strings.TrimSpace(v)
		}
		return def
	}

	getInt := func(key string, def int) int {
		v, ok := lookup(key)
		if !ok || strings.TrimSpace(v) == "" {
			return def
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: invalid integer %q: %w", key, v, err))
			return def
		}
		return n
	}

	getBool := func(key string, def bool) bool {
		v, ok := lookup(key)
		if !ok || strings.TrimSpace(v) == "" {
			return def
		}
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: invalid boolean %q: %w", key, v, err))
			return def
		}
		return b
	}

	getDuration := func(key string, def time.Duration) time.Duration {
		v, ok := lookup(key)
		if !ok || strings.TrimSpace(v) == "" {
			return def
		}
		d, err := time.ParseDuration(strings.TrimSpace(v))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: invalid duration %q: %w", key, v, err))
			return def
		}
		return d
	}

	cfg.ListenAddr = getStr("LISTEN_ADDR", ":8080")
	if _, _, err := net.SplitHostPort(cfg.ListenAddr); err != nil {
		errs = append(errs, fmt.Errorf("LISTEN_ADDR: invalid host:port %q: %w", cfg.ListenAddr, err))
	}

	cfg.DBPath = getStr("DB_PATH", "/data/fritz-dashboard.db")
	if cfg.DBPath == "" {
		errs = append(errs, errors.New("DB_PATH: must not be empty"))
	}

	rawHost := getStr("FRITZ_HOST", "fritz.box")
	cfg.FritzHost = sanitizeHost(rawHost)
	if cfg.FritzHost == "" {
		errs = append(errs, errors.New("FRITZ_HOST: must not be empty"))
	}

	cfg.FritzTR064Port = getInt("FRITZ_TR064_PORT", 49443)
	if cfg.FritzTR064Port < 1 || cfg.FritzTR064Port > 65535 {
		errs = append(errs, fmt.Errorf("FRITZ_TR064_PORT: must be between 1 and 65535, got %d", cfg.FritzTR064Port))
	}

	cfg.FritzIGDPort = getInt("FRITZ_IGD_PORT", 49000)
	if cfg.FritzIGDPort < 1 || cfg.FritzIGDPort > 65535 {
		errs = append(errs, fmt.Errorf("FRITZ_IGD_PORT: must be between 1 and 65535, got %d", cfg.FritzIGDPort))
	}

	defaultWebUI := "http://" + formatHostForURL(cfg.FritzHost)
	rawWebUI := getStr("FRITZ_WEBUI_URL", defaultWebUI)
	if rawWebUI == "" {
		rawWebUI = defaultWebUI
	}
	u, err := url.Parse(rawWebUI)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, fmt.Errorf("FRITZ_WEBUI_URL: must be a valid http:// or https:// URL, got %q", rawWebUI))
	} else {
		cfg.FritzWebUIURL = strings.TrimRight(u.String(), "/")
	}

	rawFP := getStr("FRITZ_TLS_FINGERPRINT", "")
	if rawFP != "" {
		fp, err := NormalizeFingerprint(rawFP)
		if err != nil {
			errs = append(errs, fmt.Errorf("FRITZ_TLS_FINGERPRINT: %w", err))
		} else {
			cfg.FritzTLSFingerprint = fp
		}
	}

	cfg.FritzTLSInsecureSkipVerify = getBool("FRITZ_TLS_INSECURE_SKIP_VERIFY", true)

	cfg.FritzCollectorUser = getStr("FRITZ_COLLECTOR_USER", "")
	if cfg.FritzCollectorUser == "" {
		errs = append(errs, errors.New("FRITZ_COLLECTOR_USER: required and must not be empty"))
	}

	if v, ok := lookup("FRITZ_COLLECTOR_PASS"); ok {
		cfg.FritzCollectorPass = v
	}
	if cfg.FritzCollectorPass == "" {
		errs = append(errs, errors.New("FRITZ_COLLECTOR_PASS: required and must not be empty"))
	}

	cfg.FritzEnableWebUIMetrics = getBool("FRITZ_ENABLE_WEBUI_METRICS", true)

	if v, ok := lookup("FRITZ_REQUIRED_RIGHTS"); ok {
		cfg.FritzRequiredRights = parseCSV(v)
	} else {
		cfg.FritzRequiredRights = []string{"BoxAdmin", "App"}
	}

	if v, ok := lookup("FRITZ_ALLOWED_USERS"); ok {
		cfg.FritzAllowedUsers = parseCSV(v)
	}

	if v, ok := lookup("SESSION_SECRET"); ok {
		cfg.SessionSecret = v
	}
	if cfg.SessionSecret == "" {
		errs = append(errs, errors.New("SESSION_SECRET: required and must not be empty"))
	} else {
		if len(cfg.SessionSecret) < 32 {
			errs = append(errs, fmt.Errorf("SESSION_SECRET: must be at least 32 bytes long, got %d", len(cfg.SessionSecret)))
		}
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(cfg.SessionSecret)), "change-me") {
			errs = append(errs, errors.New("SESSION_SECRET: must not use a placeholder starting with \"change-me\""))
		}
	}

	if v, ok := lookup("TRUSTED_PROXIES"); ok && strings.TrimSpace(v) != "" {
		proxies, err := parseTrustedProxies(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("TRUSTED_PROXIES: %w", err))
		} else {
			cfg.TrustedProxies = proxies
		}
	}

	cfg.SessionIdleTTL = getDuration("SESSION_IDLE_TTL", 12*time.Hour)
	if cfg.SessionIdleTTL <= 0 {
		errs = append(errs, fmt.Errorf("SESSION_IDLE_TTL: must be > 0, got %s", cfg.SessionIdleTTL))
	}

	cfg.SessionMaxTTL = getDuration("SESSION_MAX_TTL", 168*time.Hour)
	if cfg.SessionMaxTTL <= 0 {
		errs = append(errs, fmt.Errorf("SESSION_MAX_TTL: must be > 0, got %s", cfg.SessionMaxTTL))
	}
	if cfg.SessionIdleTTL > 0 && cfg.SessionMaxTTL > 0 && cfg.SessionIdleTTL > cfg.SessionMaxTTL {
		errs = append(errs, fmt.Errorf("SESSION_IDLE_TTL (%s) must not exceed SESSION_MAX_TTL (%s)", cfg.SessionIdleTTL, cfg.SessionMaxTTL))
	}

	cfg.CookieSecure = strings.ToLower(getStr("COOKIE_SECURE", CookieSecureAuto))
	switch cfg.CookieSecure {
	case CookieSecureAuto, CookieSecureTrue, CookieSecureFalse:
	default:
		errs = append(errs, fmt.Errorf("COOKIE_SECURE: must be one of auto, true, false; got %q", cfg.CookieSecure))
	}

	cfg.PollFastInterval = getDuration("POLL_FAST_INTERVAL", 10*time.Second)
	if cfg.PollFastInterval <= 0 {
		errs = append(errs, fmt.Errorf("POLL_FAST_INTERVAL: must be > 0, got %s", cfg.PollFastInterval))
	}
	cfg.PollFastIdleInterval = getDuration("POLL_FAST_IDLE_INTERVAL", 60*time.Second)
	if cfg.PollFastIdleInterval <= 0 {
		errs = append(errs, fmt.Errorf("POLL_FAST_IDLE_INTERVAL: must be > 0, got %s", cfg.PollFastIdleInterval))
	}
	if cfg.PollFastInterval > 0 && cfg.PollFastIdleInterval > 0 && cfg.PollFastIdleInterval < cfg.PollFastInterval {
		errs = append(errs, fmt.Errorf("POLL_FAST_IDLE_INTERVAL (%s) must not be less than POLL_FAST_INTERVAL (%s)", cfg.PollFastIdleInterval, cfg.PollFastInterval))
	}
	cfg.PollMediumInterval = getDuration("POLL_MEDIUM_INTERVAL", 30*time.Second)
	if cfg.PollMediumInterval <= 0 {
		errs = append(errs, fmt.Errorf("POLL_MEDIUM_INTERVAL: must be > 0, got %s", cfg.PollMediumInterval))
	}
	cfg.PollSlowInterval = getDuration("POLL_SLOW_INTERVAL", 60*time.Second)
	if cfg.PollSlowInterval <= 0 {
		errs = append(errs, fmt.Errorf("POLL_SLOW_INTERVAL: must be > 0, got %s", cfg.PollSlowInterval))
	}
	cfg.PollRareInterval = getDuration("POLL_RARE_INTERVAL", 300*time.Second)
	if cfg.PollRareInterval <= 0 {
		errs = append(errs, fmt.Errorf("POLL_RARE_INTERVAL: must be > 0, got %s", cfg.PollRareInterval))
	}

	cfg.RetentionRawDays = getInt("RETENTION_RAW_DAYS", 14)
	if cfg.RetentionRawDays <= 0 {
		errs = append(errs, fmt.Errorf("RETENTION_RAW_DAYS: must be positive, got %d", cfg.RetentionRawDays))
	}
	cfg.RetentionTrafficRawDays = getInt("RETENTION_TRAFFIC_RAW_DAYS", 7)
	if cfg.RetentionTrafficRawDays <= 0 {
		errs = append(errs, fmt.Errorf("RETENTION_TRAFFIC_RAW_DAYS: must be positive, got %d", cfg.RetentionTrafficRawDays))
	}
	cfg.RetentionRollup5mDays = getInt("RETENTION_ROLLUP_5M_DAYS", 90)
	if cfg.RetentionRollup5mDays <= 0 {
		errs = append(errs, fmt.Errorf("RETENTION_ROLLUP_5M_DAYS: must be positive, got %d", cfg.RetentionRollup5mDays))
	}
	cfg.RetentionRollup1hDays = getInt("RETENTION_ROLLUP_1H_DAYS", 365)
	if cfg.RetentionRollup1hDays <= 0 {
		errs = append(errs, fmt.Errorf("RETENTION_ROLLUP_1H_DAYS: must be positive, got %d", cfg.RetentionRollup1hDays))
	}
	cfg.RetentionLogDays = getInt("RETENTION_LOG_DAYS", 180)
	if cfg.RetentionLogDays <= 0 {
		errs = append(errs, fmt.Errorf("RETENTION_LOG_DAYS: must be positive, got %d", cfg.RetentionLogDays))
	}

	cfg.LogLevel = strings.ToLower(getStr("LOG_LEVEL", "info"))
	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, fmt.Errorf("LOG_LEVEL: must be one of debug, info, warn, error; got %q", cfg.LogLevel))
	}

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return cfg, nil
}

// SlogLevel returns the configured slog.Level.
func (c *Config) SlogLevel() slog.Level {
	switch strings.ToLower(c.LogLevel) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// NormalizeFingerprint strips optional SHA256: prefix, colons, and whitespace,
// then validates a 64-character hexadecimal SHA-256 digest and returns it lowercase.
func NormalizeFingerprint(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if len(s) >= 7 && strings.EqualFold(s[:7], "sha256:") {
		s = s[7:]
	}
	s = strings.ReplaceAll(s, ":", "")
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "\t", "")
	s = strings.ToLower(s)
	if len(s) != 64 {
		return "", fmt.Errorf("expected 64 hex characters for SHA-256 fingerprint, got %d", len(s))
	}
	if _, err := hex.DecodeString(s); err != nil {
		return "", fmt.Errorf("invalid hex SHA-256 fingerprint: %w", err)
	}
	return s, nil
}

func sanitizeHost(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			return u.Hostname()
		}
	}
	s = strings.TrimRight(s, "/")
	if idx := strings.IndexByte(s, '/'); idx != -1 {
		s = s[:idx]
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		s = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
	} else if host, _, err := net.SplitHostPort(s); err == nil && host != "" {
		s = host
	}
	return strings.TrimSpace(s)
}

func formatHostForURL(host string) string {
	h := strings.TrimSpace(host)
	if ip := net.ParseIP(h); ip != nil && ip.To4() == nil {
		return "[" + h + "]"
	}
	return h
}

func parseTrustedProxies(raw string) ([]netip.Prefix, error) {
	items := parseCSV(raw)
	out := make([]netip.Prefix, 0, len(items))
	for _, item := range items {
		if strings.Contains(item, "/") {
			pfx, err := netip.ParsePrefix(item)
			if err != nil {
				return nil, fmt.Errorf("invalid CIDR %q: %w", item, err)
			}
			out = append(out, pfx.Masked())
			continue
		}
		addr, err := netip.ParseAddr(item)
		if err != nil {
			return nil, fmt.Errorf("invalid IP address %q: %w", item, err)
		}
		addr = addr.Unmap()
		bits := 32
		if addr.Is6() {
			bits = 128
		}
		out = append(out, netip.PrefixFrom(addr, bits))
	}
	return out, nil
}

func parseCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
