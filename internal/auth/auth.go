package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"fritz-dashboard/internal/config"
	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
)

const (
	// CookieName is the HttpOnly session cookie issued by fritz-dashboard.
	CookieName = "fritz_dash_session"

	touchInterval = 60 * time.Second
)

// Authenticator abstracts live FRITZ!Box login verification for testing.
type Authenticator interface {
	VerifyLogin(ctx context.Context, username, password string) (*fritz.LoginResult, error)
}

// SessionInfo is attached to authenticated request contexts.
type SessionInfo struct {
	TokenHash string
	Username  string
	Rights    []string
	CreatedAt int64
	LastSeen  int64
	ExpiresAt int64
}

type ctxKey struct{}

// FromContext returns the authenticated SessionInfo from ctx, if present.
func FromContext(ctx context.Context) (*SessionInfo, bool) {
	s, ok := ctx.Value(ctxKey{}).(*SessionInfo)
	return s, ok && s != nil
}

// Manager handles session cookies, HMAC-SHA256 token hashing, rate limiting, and middleware.
type Manager struct {
	cfg     *config.Config
	store   *store.Store
	auth    Authenticator
	limiter *RateLimiter
	secret  []byte
	log     *slog.Logger
}

// NewManager constructs a session manager.
func NewManager(cfg *config.Config, st *store.Store, verifier Authenticator) *Manager {
	return &Manager{
		cfg:     cfg,
		store:   st,
		auth:    verifier,
		limiter: NewRateLimiter(10, 5*time.Minute),
		secret:  []byte(cfg.SessionSecret),
		log:     slog.Default(),
	}
}

// SetLogger configures the structured logger used by Manager.
func (m *Manager) SetLogger(log *slog.Logger) {
	if log != nil {
		m.log = log
	}
}

func (m *Manager) hashToken(rawToken string) string {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(rawToken))
	return hex.EncodeToString(mac.Sum(nil))
}

func (m *Manager) shouldSecureCookie(r *http.Request) bool {
	switch m.cfg.CookieSecure {
	case config.CookieSecureTrue:
		return true
	case config.CookieSecureFalse:
		return false
	default: // auto
		if r.TLS != nil {
			return true
		}
		if IsTrustedProxy(r.RemoteAddr, m.cfg.TrustedProxies) {
			if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
				first := strings.TrimSpace(strings.Split(proto, ",")[0])
				return strings.EqualFold(first, "https")
			}
		}
		return false
	}
}

func (m *Manager) setSessionCookie(w http.ResponseWriter, r *http.Request, rawToken string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    rawToken,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   m.shouldSecureCookie(r),
	})
}

func (m *Manager) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	m.setSessionCookie(w, r, "", -1)
}

func (m *Manager) isAuthorized(username string, grantedRights []string) bool {
	if len(m.cfg.FritzAllowedUsers) > 0 {
		allowed := false
		for _, u := range m.cfg.FritzAllowedUsers {
			if strings.EqualFold(u, username) {
				allowed = true
				break
			}
		}
		if !allowed {
			return false
		}
	}

	if len(m.cfg.FritzRequiredRights) == 0 {
		return true
	}
	for _, reqRight := range m.cfg.FritzRequiredRights {
		for _, got := range grantedRights {
			if strings.EqualFold(reqRight, got) {
				return true
			}
		}
	}
	return false
}

// HandleLogin processes POST /api/auth/login.
func (m *Manager) HandleLogin(w http.ResponseWriter, r *http.Request) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeJSONError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json", "unsupported_media_type", 0)
		return
	}

	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body", "bad_request", 0)
		return
	}
	username := strings.TrimSpace(body.Username)
	if username == "" || body.Password == "" {
		writeJSONError(w, http.StatusBadRequest, "username and password are required", "missing_credentials", 0)
		return
	}

	ip := ClientIP(r, m.cfg.TrustedProxies)
	if ok, retryAfter := m.limiter.Check(ip); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeJSONError(w, http.StatusTooManyRequests, "too many login attempts; please wait", "blocked", retryAfter)
		return
	}

	res, err := m.auth.VerifyLogin(r.Context(), username, body.Password)
	if err != nil {
		var blocked *fritz.BlockedError
		if errors.As(err, &blocked) {
			w.Header().Set("Retry-After", strconv.Itoa(blocked.BlockTime))
			writeJSONError(w, http.StatusTooManyRequests, "FRITZ!Box login throttled", "blocked", blocked.BlockTime)
			return
		}
		if errors.Is(err, fritz.ErrInvalidCredentials) {
			m.limiter.RecordFailure(ip)
			writeJSONError(w, http.StatusUnauthorized, "invalid username or password", "invalid_credentials", 0)
			return
		}
		writeJSONError(w, http.StatusBadGateway, "failed to verify credentials against FRITZ!Box", "upstream_error", 0)
		return
	}

	if !m.isAuthorized(res.Username, res.Rights) {
		writeJSONError(w, http.StatusForbidden, "user lacks required FRITZ!Box permissions", "forbidden", 0)
		return
	}

	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to generate session token", "internal_error", 0)
		return
	}
	rawToken := hex.EncodeToString(rawBytes)
	tokenHash := m.hashToken(rawToken)

	now := time.Now().Unix()
	expiresAt := now + int64(m.cfg.SessionIdleTTL.Seconds())
	maxExpires := now + int64(m.cfg.SessionMaxTTL.Seconds())
	if expiresAt > maxExpires {
		expiresAt = maxExpires
	}

	rights := res.Rights
	if rights == nil {
		rights = []string{}
	}
	if err := m.store.CreateSession(r.Context(), store.Session{
		TokenHash: tokenHash,
		Username:  res.Username,
		Rights:    strings.Join(rights, ","),
		CreatedAt: now,
		LastSeen:  now,
		ExpiresAt: expiresAt,
	}); err != nil {
		m.log.Error("failed to create session", "err", err)
		writeJSONError(w, http.StatusInternalServerError, "failed to persist session", "internal_error", 0)
		return
	}

	m.setSessionCookie(w, r, rawToken, int(m.cfg.SessionMaxTTL.Seconds()))
	writeJSON(w, http.StatusOK, map[string]any{
		"username": res.Username,
		"rights":   rights,
	})
}

// HandleMe processes GET /api/auth/me.
func (m *Manager) HandleMe(w http.ResponseWriter, r *http.Request) {
	sess, err := m.authenticateRequest(r)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "session store error", "internal_error", 0)
		return
	}
	if sess == nil {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "unauthorized", 0)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"username":   sess.Username,
		"rights":     sess.Rights,
		"expires_at": time.Unix(sess.ExpiresAt, 0).UTC().Format(time.RFC3339),
	})
}

// HandleLogout processes POST /api/auth/logout idempotently with or without a valid cookie.
func (m *Manager) HandleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		if err := m.store.DeleteSession(r.Context(), m.hashToken(c.Value)); err != nil {
			m.log.Warn("failed to delete session on logout", "err", err)
		}
	}
	m.clearSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// RequireAuth middleware rejects unauthenticated requests with 401 JSON
// and returns 500 JSON on session store failures.
func (m *Manager) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, err := m.authenticateRequest(r)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "session store error", "internal_error", 0)
			return
		}
		if sess == nil {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized", "unauthorized", 0)
			return
		}
		ctx := context.WithValue(r.Context(), ctxKey{}, sess)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ValidateSession checks whether rawToken still maps to an active, unexpired
// session without extending last_seen. Intended for SSE heartbeat re-validation.
func (m *Manager) ValidateSession(ctx context.Context, rawToken string) bool {
	if rawToken == "" {
		return false
	}
	tokenHash := m.hashToken(rawToken)
	sess, err := m.store.GetSession(ctx, tokenHash)
	if err != nil {
		m.log.Warn("failed to load session for validation", "err", err)
		return false
	}
	if sess == nil {
		return false
	}
	now := time.Now().Unix()
	maxExpires := sess.CreatedAt + int64(m.cfg.SessionMaxTTL.Seconds())
	idleExpires := sess.LastSeen + int64(m.cfg.SessionIdleTTL.Seconds())
	if now >= sess.ExpiresAt || now >= maxExpires || now >= idleExpires {
		if err := m.store.DeleteSession(ctx, tokenHash); err != nil {
			m.log.Warn("failed to delete expired session", "err", err)
		}
		return false
	}
	return true
}

func (m *Manager) authenticateRequest(r *http.Request) (*SessionInfo, error) {
	cookie, err := r.Cookie(CookieName)
	if err != nil || cookie.Value == "" {
		return nil, nil
	}
	tokenHash := m.hashToken(cookie.Value)
	sess, err := m.store.GetSession(r.Context(), tokenHash)
	if err != nil {
		m.log.Error("failed to query session", "err", err)
		return nil, err
	}
	if sess == nil {
		return nil, nil
	}

	now := time.Now().Unix()
	maxExpires := sess.CreatedAt + int64(m.cfg.SessionMaxTTL.Seconds())
	idleExpires := sess.LastSeen + int64(m.cfg.SessionIdleTTL.Seconds())
	if now >= sess.ExpiresAt || now >= maxExpires || now >= idleExpires {
		if err := m.store.DeleteSession(r.Context(), tokenHash); err != nil {
			m.log.Warn("failed to delete expired session", "err", err)
		}
		return nil, nil
	}

	background := r.Header.Get("X-Fritz-Background-Refresh") == "1"
	if !background && now-sess.LastSeen >= int64(touchInterval.Seconds()) {
		newExpires := now + int64(m.cfg.SessionIdleTTL.Seconds())
		if newExpires > maxExpires {
			newExpires = maxExpires
		}
		if err := m.store.TouchSession(r.Context(), tokenHash, now, newExpires); err != nil {
			m.log.Warn("failed to touch session", "err", err)
		} else {
			sess.LastSeen = now
			sess.ExpiresAt = newExpires
		}
	}

	var rights []string
	if strings.TrimSpace(sess.Rights) != "" {
		for _, p := range strings.Split(sess.Rights, ",") {
			if t := strings.TrimSpace(p); t != "" {
				rights = append(rights, t)
			}
		}
	}
	if rights == nil {
		rights = []string{}
	}
	slices.Sort(rights)
	return &SessionInfo{
		TokenHash: sess.TokenHash,
		Username:  sess.Username,
		Rights:    rights,
		CreatedAt: sess.CreatedAt,
		LastSeen:  sess.LastSeen,
		ExpiresAt: sess.ExpiresAt,
	}, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg, code string, retryAfter int) {
	payload := map[string]any{
		"error": msg,
		"code":  code,
	}
	if retryAfter > 0 {
		payload["retry_after_seconds"] = retryAfter
	}
	writeJSON(w, status, payload)
}
