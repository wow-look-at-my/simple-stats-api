package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"github.com/wow-look-at-my/testify/assert"
)

func TestRouterRedirects(t *testing.T) {
	router := NewRouter()

	tests := []struct {
		path		string
		wantCode	int
		wantTarget	string
	}{
		{"/", http.StatusFound, "/api"},
		{"/api", http.StatusFound, "/api/v1"},
		{"/api/v1", http.StatusMovedPermanently, "/api/v1/stats.json"},
	}

	for _, tc := range tests {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, tc.wantCode, w.Code)

		loc := w.Header().Get("Location")
		assert.Equal(t, tc.wantTarget, loc)

	}
}

func TestRouterCORS(t *testing.T) {
	router := NewRouter()

	req := httptest.NewRequest(http.MethodOptions, "/api/v1/health.json", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNoContent, w.Code)

	origin := w.Header().Get("Access-Control-Allow-Origin")
	assert.Equal(t, "*", origin)

	methods := w.Header().Get("Access-Control-Allow-Methods")
	assert.Equal(t, "*", methods)

}

func TestRouterHealthEndpoint(t *testing.T) {
	router := NewRouter()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health.json", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

}

func TestRouterNotFound(t *testing.T) {
	router := NewRouter()

	req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)

}
