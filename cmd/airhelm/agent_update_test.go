package main

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/pandanrain/airhelm/proto"
)

func TestDownloadAgentReleaseRejectsInvalidChecksum(t *testing.T) {
	relay := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/downloads/airhelm" || r.URL.Query().Get("os") != runtime.GOOS || r.URL.Query().Get("arch") != runtime.GOARCH {
			t.Errorf("unexpected release request: %s", r.URL)
		}
		_, _ = w.Write([]byte(strings.Repeat("x", 1<<20)))
	}))
	defer relay.Close()
	order := proto.AgentUpdateOrder{Revision: "target", SHA256: strings.Repeat("0", 64)}
	path, err := downloadAgentRelease(relay.Client(), relay.URL, order)
	if path != "" || err == nil || !strings.Contains(err.Error(), "校验") {
		t.Fatalf("mismatched release was accepted: %q %v", path, err)
	}
	if _, err := downloadAgentRelease(relay.Client(), strings.Replace(relay.URL, "https:", "http:", 1), order); err == nil {
		t.Fatal("cleartext release accepted")
	}
}
