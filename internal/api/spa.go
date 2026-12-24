package api

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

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
		base := path.Base(clean)
		// Never expose .gitkeep or hidden dotfiles.
		if base == ".gitkeep" || (strings.HasPrefix(base, ".") && base != ".") {
			http.NotFound(w, r)
			return
		}

		rel := strings.TrimPrefix(clean, "/")
		if rel == "" {
			rel = "index.html"
		}

		if info, err := fs.Stat(s.distFS, rel); err == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}

		// SPA fallback to index.html for client-side routes.
		if data, err := fs.ReadFile(s.distFS, "index.html"); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}

		http.NotFound(w, r)
	})
}
