package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRouterRedirects(t *testing.T) {
	router := NewRouter()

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

		if w.Code != tc.wantCode {
			t.Errorf("%s: expected %d, got %d", tc.path, tc.wantCode, w.Code)
		}
		if loc := w.Header().Get("Location"); loc != tc.wantTarget {
			t.Errorf("%s: expected Location %s, got %s", tc.path, tc.wantTarget, loc)
		}
	}
}

func TestRouterCORS(t *testing.T) {
	router := NewRouter()

	req := httptest.NewRequest(http.MethodOptions, "/api/v1/health.json", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("expected 204 for OPTIONS, got %d", w.Code)
	}
	if origin := w.Header().Get("Access-Control-Allow-Origin"); origin != "*" {
		t.Errorf("expected CORS origin *, got %s", origin)
	}
	if methods := w.Header().Get("Access-Control-Allow-Methods"); methods != "*" {
		t.Errorf("expected CORS methods *, got %s", methods)
	}
}

func TestRouterHealthEndpoint(t *testing.T) {
	router := NewRouter()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health.json", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestRouterNotFound(t *testing.T) {
	router := NewRouter()

	req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", w.Code)
	}
}
