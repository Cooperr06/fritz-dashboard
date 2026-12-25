package api

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"reflect"
	"runtime/debug"
	"strings"
	"time"
)

// Server wires HTTP routes, auth middleware, SSE streaming, and embedded SPA serving.
type Server struct {
	store     APIStore
	collector CollectorStatus
	hub       StreamHub
	auth      SessionAuthenticator
	distFS    fs.FS
	log       *slog.Logger
	handler   http.Handler
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map, reflect.Func, reflect.Chan:
		return rv.IsNil()
	default:
		return false
	}
}

// NewServer constructs an api.Server with all routes and security middleware.
func NewServer(st APIStore, col CollectorStatus, hub StreamHub, authMgr SessionAuthenticator, distFS fs.FS, log *slog.Logger) *Server {
	if isNil(st) {
		st = nil
	}
	if isNil(col) {
		col = nil
	}
	if isNil(hub) {
		hub = nil
	}
	if isNil(authMgr) {
		authMgr = nil
	}
	if log == nil {
		log = slog.Default()
	}
	s := &Server{
		store:     st,
		collector: col,
		hub:       hub,
		auth:      authMgr,
		distFS:    distFS,
		log:       log,
	}

	root := http.NewServeMux()

	// Public API endpoints (logout is idempotent and clears cookie even without a valid session).
	root.HandleFunc("GET /api/healthz", s.handleHealthz)

	// Strictly authenticated API routes.
	protected := http.NewServeMux()
	protected.HandleFunc("GET /api/overview", s.handleOverview)
	protected.HandleFunc("GET /api/internet", s.handleInternet)
	protected.HandleFunc("GET /api/dsl", s.handleDSL)
	protected.HandleFunc("GET /api/network", s.handleNetwork)
	protected.HandleFunc("GET /api/network/device", s.handleNetworkDevice)
	protected.HandleFunc("GET /api/devices", s.handleDevices)
	protected.HandleFunc("GET /api/wifi", s.handleWiFi)
	protected.HandleFunc("GET /api/system", s.handleSystem)
	protected.HandleFunc("GET /api/logs", s.handleLogs)
	protected.HandleFunc("GET /api/telephony", s.handleTelephony)
	protected.HandleFunc("GET /api/smarthome", s.handleSmartHome)
	protected.HandleFunc("GET /api/stream", s.handleStream)
	protected.HandleFunc("/", s.handleAPINotFound)

	if s.auth != nil {
		root.HandleFunc("POST /api/auth/login", s.auth.HandleLogin)
		root.HandleFunc("POST /api/auth/logout", s.auth.HandleLogout)
		root.HandleFunc("GET /api/auth/me", s.auth.HandleMe)
		root.Handle("/api/", s.auth.RequireAuth(protected))
	} else {
		root.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusServiceUnavailable, "authentication unavailable", "auth_unavailable")
		})
	}

	// Embedded SPA static files and client-side route fallback.
	root.Handle("/", s.spaHandler())

	s.handler = securityHeaders(recoverMiddleware(s.log, root))
	return s
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	return s.handler
}

func recoverMiddleware(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Error("http handler panic recovered",
					"panic", rec,
					"method", r.Method,
					"path", r.URL.Path,
					"stack", string(debug.Stack()),
				)
				writeError(w, http.StatusInternalServerError, "internal server error", "internal_error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; font-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if r.URL.Path == "/api/stream" {
				h.Set("Cache-Control", "no-cache")
			} else {
				h.Set("Cache-Control", "no-store")
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleAPINotFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "not found", "not_found")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg, code string) {
	writeJSON(w, status, map[string]string{
		"error": msg,
		"code":  code,
	})
}

func parseRangeParam(raw string) (string, int64, bool) {
	r := strings.TrimSpace(raw)
	if r == "" {
		r = "24h"
	}
	var dur time.Duration
	switch r {
	case "1h":
		dur = time.Hour
	case "6h":
		dur = 6 * time.Hour
	case "24h":
		dur = 24 * time.Hour
	case "7d":
		dur = 7 * 24 * time.Hour
	case "30d":
		dur = 30 * 24 * time.Hour
	case "90d":
		dur = 90 * 24 * time.Hour
	default:
		return "", 0, false
	}
	return r, int64(dur.Seconds()), true
}
