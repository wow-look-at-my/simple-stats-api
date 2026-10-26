// API holds the dependencies shared by the HTTP handlers.

package api

import (
	"net/http"

	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// API holds the dependencies shared by the HTTP handlers.
type API struct {
	reg *metrics.Registry
}

// NewRouter builds the HTTP handler for the given registry.
func NewRouter(reg *metrics.Registry) http.Handler {
	a := &API{reg: reg}

	mux := http.NewServeMux()

	// Redirect chain: / -> /api -> /api/v1 -> /api/v1/stats.json
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/api", http.StatusFound)
	})
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/api/v1", http.StatusFound)
	})
	mux.HandleFunc("/api/v1", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/api/v1/stats.json", http.StatusMovedPermanently)
	})

	mux.HandleFunc("/api/v1/health.json", a.Health)
	mux.HandleFunc("/api/v1/stats.json", a.Stats)
	mux.HandleFunc("/api/v1/stats.schema.json", a.Schema)

	return corsMiddleware(mux)
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "*")
		w.Header().Set("Access-Control-Allow-Headers", "*")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
