package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

func testRouter() http.Handler {
	return NewRouter(metrics.NewRegistry(metrics.DefaultConfig()))
}

func TestRouterRedirects(t *testing.T) {
	router := testRouter()
	tests := []struct {
		path       string
		wantCode   int
		wantTarget string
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
		assert.Equal(t, tc.wantTarget, w.Header().Get("Location"))
	}
}

func TestRouterCORS(t *testing.T) {
	router := testRouter()
	req := httptest.NewRequest(http.MethodOptions, "/api/v1/health.json", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, "*", w.Header().Get("Access-Control-Allow-Origin"))
	assert.Equal(t, "*", w.Header().Get("Access-Control-Allow-Methods"))
}

func TestRouterHealthEndpoint(t *testing.T) {
	router := testRouter()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health.json", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestRouterStatsEndpoint(t *testing.T) {
	router := testRouter()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/stats.json", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestRouterNotFound(t *testing.T) {
	router := testRouter()
	req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}
