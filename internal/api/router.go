package api

import (
	"net/http"
)

// NewRouter creates the HTTP router with all routes
func NewRouter() http.Handler {
	mux := http.NewServeMux()

	// Redirects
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

	// API endpoints
	mux.HandleFunc("/api/v1/health.json", HealthHandler)
	mux.HandleFunc("/api/v1/stats.json", StatsHandler)
	mux.HandleFunc("/api/v1/stats.schema.json", SchemaHandler)

	// Wrap with CORS middleware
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
