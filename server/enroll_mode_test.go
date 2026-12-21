package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pandanrain/airhelm/proto"
)

func TestHandleGetSessionIncludesEnrollMode(t *testing.T) {
	for _, tc := range []struct {
		name     string
		mode     string
		expected string
	}{
		{name: "invite", mode: "invite", expected: "invite"},
		{name: "open", mode: "open", expected: "open"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := New(Config{
				DataDir:    t.TempDir(),
				EnrollMode: tc.mode,
			})
			defer srv.Close()

			req := httptest.NewRequest(http.MethodGet, "/api/agent/session", nil)
			rec := httptest.NewRecorder()
			srv.HandleGetSession(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
			}
			var out struct {
				Code int                         `json:"code"`
				Data proto.SessionStatusResponse `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if out.Data.EnrollMode != tc.expected {
				t.Fatalf("enrollMode = %q, want %q", out.Data.EnrollMode, tc.expected)
			}
		})
	}
}

func TestHandleInstallScriptInjectsEnrollMode(t *testing.T) {
	srv := New(Config{
		DataDir:    t.TempDir(),
		EnrollMode: "invite",
	})
	defer srv.Close()

	req := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
	req.Host = "127.0.0.1:6790"
	rec := httptest.NewRecorder()
	srv.HandleInstallScript(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `DEFAULT_ENROLL_MODE="${AIRHELM_ENROLL_MODE:-invite}"`) {
		t.Fatalf("expected DEFAULT_ENROLL_MODE=\"${AIRHELM_ENROLL_MODE:-invite}\" in install.sh output")
	}
	if !strings.Contains(body, `DEFAULT_SERVER="${AIRHELM_SERVER:-http://127.0.0.1:6790}"`) {
		t.Fatalf("expected DEFAULT_SERVER in install.sh output")
	}
}

func TestHandlePairStartInviteModeMessage(t *testing.T) {
	srv := New(Config{
		DataDir:    t.TempDir(),
		EnrollMode: "invite",
	})
	defer srv.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", strings.NewReader(`{"deviceId":"dev-unreg","hostname":"mac"}`))
	req.Header.Set("Authorization", "Bearer invalid-secret-1234567890")
	rec := httptest.NewRecorder()
	srv.HandlePairStart(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "invite") || !strings.Contains(rec.Body.String(), "Enroll Token") {
		t.Fatalf("expected invite mode guidance in 401 body, got: %s", rec.Body.String())
	}
}
