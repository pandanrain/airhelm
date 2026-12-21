package main

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"testing"

	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/proto"
)

func TestRequestPairStartWithEnrollPromptRetriesInInviteMode(t *testing.T) {
	origDo := doDeviceRequestFunc
	origMode := fetchServerEnrollModeFunc
	origPrompt := promptEnrollTokenFunc
	t.Cleanup(func() {
		doDeviceRequestFunc = origDo
		fetchServerEnrollModeFunc = origMode
		promptEnrollTokenFunc = origPrompt
		_ = os.Unsetenv("AIRHELM_ENROLL_TOKEN")
	})

	_ = os.Unsetenv("AIRHELM_ENROLL_TOKEN")
	calls := 0
	doDeviceRequestFunc = func(method, rawURL, deviceID, secret string, body any) (int, []byte, error) {
		calls++
		tok := os.Getenv("AIRHELM_ENROLL_TOKEN")
		if tok == "ENROLL-OK-123" {
			return http.StatusOK, []byte(`{"code":0,"data":{"code":"abc","shortCode":"1234-5678"}}`), nil
		}
		return http.StatusUnauthorized, []byte(`{"code":401,"message":"需要 Enroll Token"}`), nil
	}
	fetchServerEnrollModeFunc = func(serverURL string) string { return "invite" }
	promptCalls := 0
	promptEnrollTokenFunc = func(out io.Writer, serverURL string, attempt int) (string, bool) {
		promptCalls++
		if attempt == 1 {
			return "WRONG-TOK", true
		}
		return "ENROLL-OK-123", true
	}

	var buf bytes.Buffer
	dc := &creds.DeviceCreds{DeviceID: "dev-1", DeviceSecret: "sec-1", Hostname: "mac"}
	code, _, err := requestPairStartWithEnrollPrompt(&buf, "https://airhelm.example.com", dc, proto.PairStartRequest{DeviceID: "dev-1", Hostname: "mac"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if calls != 3 || promptCalls != 2 {
		t.Fatalf("calls=%d promptCalls=%d, want 3 and 2", calls, promptCalls)
	}
	if got := os.Getenv("AIRHELM_ENROLL_TOKEN"); got != "" {
		t.Fatalf("AIRHELM_ENROLL_TOKEN should be cleared after success, got %q", got)
	}
}

func TestRequestPairStartWithEnrollPromptNonInteractiveStops(t *testing.T) {
	origDo := doDeviceRequestFunc
	origMode := fetchServerEnrollModeFunc
	origPrompt := promptEnrollTokenFunc
	t.Cleanup(func() {
		doDeviceRequestFunc = origDo
		fetchServerEnrollModeFunc = origMode
		promptEnrollTokenFunc = origPrompt
	})

	calls := 0
	doDeviceRequestFunc = func(method, rawURL, deviceID, secret string, body any) (int, []byte, error) {
		calls++
		return http.StatusUnauthorized, []byte(`{"code":401,"message":"invite mode"}`), nil
	}
	fetchServerEnrollModeFunc = func(serverURL string) string { return "invite" }
	promptEnrollTokenFunc = func(out io.Writer, serverURL string, attempt int) (string, bool) {
		return "", false
	}

	var buf bytes.Buffer
	dc := &creds.DeviceCreds{DeviceID: "dev-1", DeviceSecret: "sec-1", Hostname: "mac"}
	code, _, err := requestPairStartWithEnrollPrompt(&buf, "https://airhelm.example.com", dc, proto.PairStartRequest{DeviceID: "dev-1", Hostname: "mac"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", code)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}
