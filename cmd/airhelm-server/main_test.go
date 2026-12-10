package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	agentserver "github.com/pandanrain/airhelm/server"
	agentweb "github.com/pandanrain/airhelm/web"
)

func TestServerAndWebRouteMounting(t *testing.T) {
	dir := t.TempDir()
	srv := agentserver.New(agentserver.Config{DataDir: dir, BinDir: dir})
	defer srv.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	srv.RegisterRoutes(mux)
	agentweb.RegisterRoutes(mux, nil)

	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/healthz", http.StatusOK},
		{http.MethodGet, "/readyz", http.StatusOK},
		{http.MethodGet, "/", http.StatusOK},
		{http.MethodGet, "/api/agent/status", http.StatusOK},
		{http.MethodGet, "/api/agent/tasks", http.StatusUnauthorized},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.want {
			t.Fatalf("%s %s = %d, want %d", tc.method, tc.path, rec.Code, tc.want)
		}
	}
}
