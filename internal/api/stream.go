package api

import (
	"fmt"
	"net/http"
	"time"

	"fritz-dashboard/internal/auth"
)

const sseHeartbeatInterval = 25 * time.Second

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	if s.hub == nil {
		writeError(w, http.StatusServiceUnavailable, "event stream unavailable", "stream_unavailable")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported", "streaming_unsupported")
		return
	}

	var rawToken string
	if c, err := r.Cookie(auth.CookieName); err == nil {
		rawToken = c.Value
	}

	// Subscribe BEFORE writing headers so no events are missed between connected and subscribe.
	ch, unsub := s.hub.Subscribe()
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	_, _ = fmt.Fprintf(w, "event: connected\ndata: {\"ts\":%d}\n\n", time.Now().Unix())
	flusher.Flush()

	ticker := time.NewTicker(sseHeartbeatInterval)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, ev.Data)
			if err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if s.auth != nil && !s.auth.ValidateSession(ctx, rawToken) {
				return
			}
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
