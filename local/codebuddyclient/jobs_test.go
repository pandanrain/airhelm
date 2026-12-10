package codebuddyclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestJobsLifecycleAndEvents(t *testing.T) {
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("fixture-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-token" || r.Header.Get("X-CodeBuddy-Request") != "1" {
			t.Error("missing CodeBuddy request headers")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var data any
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/jobs":
			data = map[string]any{"jobs": []Job{{ID: "job", SessionID: "session", Status: "stopped"}}}
		case "GET /api/v1/jobs/events":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: snapshot\ndata: {}\n\nevent: keepalive\ndata: {}\n\nevent: changed\ndata: {}\n\n"))
			return
		case "POST /api/v1/jobs/resume":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if r.URL.Query().Get("cwd") != "/work" || body["sessionId"] != "session" {
				t.Errorf("wrong resume parameters: %v", body)
			}
			data = Job{ID: "resumed", SessionID: "session", Alive: true, Status: "idle"}
		case "POST /api/v1/jobs/resumed/reply":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			data = map[string]bool{"delivered": body["text"] == "accepted"}
		case "POST /api/v1/jobs/resumed/stop":
			data = map[string]bool{"stopped": true}
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer server.Close()
	if _, err := NewJobsClient("http://192.0.2.1", tokenFile); err == nil {
		t.Fatal("non-loopback endpoint accepted")
	}
	api, err := NewJobsClient(server.URL, tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if jobs, err := api.List(ctx); err != nil || len(jobs) != 1 || jobs[0].SessionID != "session" {
		t.Fatalf("wrong jobs: %v, %v", jobs, err)
	}
	resumed, err := api.Resume(ctx, "session", "/work")
	if err != nil {
		t.Fatal(err)
	}
	if err := api.Reply(ctx, resumed.ID, "rejected"); err == nil {
		t.Fatal("unconfirmed reply accepted")
	}
	if err := api.Reply(ctx, resumed.ID, "accepted"); err != nil {
		t.Fatal(err)
	}
	if err := api.Stop(ctx, resumed.ID); err != nil {
		t.Fatal(err)
	}
	changes := 0
	if err := api.Watch(ctx, func() { changes++ }); err != nil || changes != 2 {
		t.Fatalf("event stream changes = %d, error = %v", changes, err)
	}
}
