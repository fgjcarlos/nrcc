package server

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// SPAHandler returns an HTTP handler that serves an SPA from embedded files
func SPAHandler(fsys embed.FS) http.Handler {
	sub, err := fs.Sub(fsys, "frontend/dist")
	if err != nil {
		// Return a handler that serves a placeholder if embed fails
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := strings.TrimPrefix(r.URL.Path, "/")
			if path == "api" || strings.HasPrefix(path, "api/") {
				model.RespondError(w, http.StatusNotFound, "API_ROUTE_NOT_FOUND", "API endpoint not found")
				return
			}
			http.Error(w, "SPA files not found", http.StatusNotFound)
		})
	}

	return spaFileHandler(sub)
}

// spaFileHandler serves the built SPA from sub, falling back to index.html
// for client-side routes.
func spaFileHandler(sub fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Clean the path
		path := strings.TrimPrefix(r.URL.Path, "/")

		// Try to serve the file as-is
		f, err := sub.Open(path)
		if err == nil {
			_ = f.Close()
			setSPACacheHeaders(w, path)
			fileServer.ServeHTTP(w, r)
			return
		}

		// API typos must never fall through to the SPA index. A 200 HTML
		// response looks successful to browser clients and was the root cause
		// of several controls silently doing nothing.
		if path == "api" || strings.HasPrefix(path, "api/") {
			model.RespondError(w, http.StatusNotFound, "API_ROUTE_NOT_FOUND", "API endpoint not found")
			return
		}

		// Fallback to index.html for SPA routing
		r2 := r.WithContext(r.Context())
		r2.URL.Path = "/"
		setSPACacheHeaders(w, "")
		fileServer.ServeHTTP(w, r2)
	})
}

// setSPACacheHeaders makes the browser revalidate index.html on every load,
// so an upgraded binary is picked up at once, while the content-hashed files
// under assets/ are cached for a year: a new build gives them new names.
func setSPACacheHeaders(w http.ResponseWriter, path string) {
	if strings.HasPrefix(path, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
}
