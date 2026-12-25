package api

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

func hasDotSegment(cleanPath string) bool {
	for _, seg := range strings.Split(cleanPath, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

func (s *Server) spaHandler() http.Handler {
	if s.distFS == nil {
		return http.NotFoundHandler()
	}
	fileServer := http.FileServer(http.FS(s.distFS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		clean := path.Clean("/" + r.URL.Path)
		// Never expose .gitkeep or hidden dotfiles in any path segment.
		if hasDotSegment(clean) {
			http.NotFound(w, r)
			return
		}

		rel := strings.TrimPrefix(clean, "/")
		if rel == "" {
			rel = "index.html"
		}

		if info, err := fs.Stat(s.distFS, rel); err == nil && !info.IsDir() {
			if strings.HasPrefix(clean, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else if rel == "index.html" {
				w.Header().Set("Cache-Control", "no-cache")
			}
			fileServer.ServeHTTP(w, r)
			return
		}

		// SPA fallback to index.html for client-side routes.
		if data, err := fs.ReadFile(s.distFS, "index.html"); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_, _ = w.Write(data)
			}
			return
		}

		http.NotFound(w, r)
	})
}
