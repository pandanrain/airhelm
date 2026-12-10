package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func TestSessionSyncPairingFlow(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	doJSON := func(method, path, token, body string, wantCode int, out any) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "airhelm.example.com"
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != wantCode {
			t.Fatalf("%s %s status=%d want=%d body=%s", method, path, rec.Code, wantCode, rec.Body.String())
		}
		if out != nil {
			var env struct {
				Code int             `json:"code"`
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("decode envelope: %v (%s)", err, rec.Body.String())
			}
			if err := json.Unmarshal(env.Data, out); err != nil {
				t.Fatalf("decode data: %v (%s)", err, string(env.Data))
			}
		}
		return rec
	}

	// 1. Unauthenticated sync start is rejected.
	doJSON(http.MethodPost, "/api/agent/pair/sync/start", "", `{}`, http.StatusUnauthorized, nil)

	// 2. Pair two devices on source browser, rename one, and save a watched project.
	devReq1, _ := json.Marshal(proto.PairStartRequest{DeviceID: "dev-a", Hostname: "mac-a.local"})
	req1 := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", bytes.NewReader(devReq1))
	req1.Header.Set("Authorization", "Bearer dev-secret-aaaaaaaaaaaaaaaa")
	rec1 := httptest.NewRecorder()
	mux.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("pair start 1 failed: %d %s", rec1.Code, rec1.Body.String())
	}
	var env1 struct{ Data proto.PairStartResponse }
	_ = json.Unmarshal(rec1.Body.Bytes(), &env1)

	var confirm1 proto.PairConfirmResponse
	doJSON(http.MethodPost, "/api/agent/pair/confirm", "", `{"code":"`+env1.Data.Code+`","label":"Safari"}`, http.StatusOK, &confirm1)
	srcToken := confirm1.SessionToken
	if srcToken == "" {
		t.Fatalf("expected source session token")
	}

	devReq2, _ := json.Marshal(proto.PairStartRequest{DeviceID: "dev-b", Hostname: "mac-b.local"})
	req2 := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", bytes.NewReader(devReq2))
	req2.Header.Set("Authorization", "Bearer dev-secret-bbbbbbbbbbbbbbbb")
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	var env2 struct{ Data proto.PairStartResponse }
	_ = json.Unmarshal(rec2.Body.Bytes(), &env2)
	doJSON(http.MethodPost, "/api/agent/pair/confirm", srcToken, `{"code":"`+env2.Data.Code+`"}`, http.StatusOK, nil)
	doJSON(http.MethodPost, "/api/agent/pair/rename", srcToken, `{"deviceId":"dev-b","name":"主力开发机"}`, http.StatusOK, nil)

	srcSess := srv.pairing.GetSessionSnapshot(confirm1.SessionID)
	if _, err := srv.broker.updateSessionProject(srcSess.projectKey("dev-a"), "governance", true); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.broker.updateSessionProject(srcSess.projectKey("dev-b"), "web-app", true); err != nil {
		t.Fatal(err)
	}

	// 3. Generate one-time sync code from source session.
	var syncStart proto.PairSyncStartResponse
	doJSON(http.MethodPost, "/api/agent/pair/sync/start", srcToken, `{}`, http.StatusOK, &syncStart)
	if syncStart.Code == "" || syncStart.ShortCode == "" || syncStart.DeviceCount != 2 {
		t.Fatalf("unexpected syncStart response: %+v", syncStart)
	}
	if !strings.HasPrefix(syncStart.SyncURL, "https://airhelm.example.com/?pair=") {
		t.Fatalf("unexpected syncUrl: %q", syncStart.SyncURL)
	}
	if !strings.HasPrefix(syncStart.QRDataURL, "data:image/png;base64,") {
		t.Fatalf("expected QR PNG data URL, got %q", syncStart.QRDataURL)
	}

	// 4. New browser previews sync code using shortCode.
	var info proto.PairInfoResponse
	doJSON(http.MethodGet, "/api/agent/pair/info?code="+syncStart.ShortCode, "", "", http.StatusOK, &info)
	if info.Kind != "sync" || info.DeviceCount != 2 || info.Confirmed || len(info.DeviceNames) != 2 {
		t.Fatalf("unexpected pair info for sync: %+v", info)
	}

	// 5. New browser confirms sync -> gets its own session with both devices, custom names, and watched projects.
	var syncConfirm proto.PairConfirmResponse
	confRec := doJSON(http.MethodPost, "/api/agent/pair/confirm", "", `{"code":"`+syncStart.ShortCode+`","label":"Dock App"}`, http.StatusOK, &syncConfirm)
	if syncConfirm.SessionID == "" || syncConfirm.SessionID == confirm1.SessionID {
		t.Fatalf("expected distinct synced session ID, got %q vs %q", syncConfirm.SessionID, confirm1.SessionID)
	}
	if syncConfirm.SessionToken == "" || len(syncConfirm.Devices) != 2 {
		t.Fatalf("expected 2 synced devices and session token, got %+v", syncConfirm)
	}
	if syncConfirm.Devices[1].Name != "主力开发机" {
		t.Fatalf("expected custom device name preserved, got %+v", syncConfirm.Devices[1])
	}
	if len(confRec.Result().Cookies()) == 0 {
		t.Fatalf("expected session cookie set on sync confirm")
	}

	dstSess := srv.pairing.GetSessionSnapshot(syncConfirm.SessionID)
	if got := srv.broker.GetSessionProjects(dstSess.projectKey("dev-a")); len(got) != 1 || got[0] != "governance" {
		t.Fatalf("expected dev-a projects synced, got %v", got)
	}
	if got := srv.broker.GetSessionProjects(dstSess.projectKey("dev-b")); len(got) != 1 || got[0] != "web-app" {
		t.Fatalf("expected dev-b projects synced, got %v", got)
	}

	// 6. Sync code is single-use.
	doJSON(http.MethodPost, "/api/agent/pair/confirm", "", `{"code":"`+syncStart.Code+`"}`, http.StatusBadRequest, nil)

	// 7. Revoking a device on new session does not touch source session.
	doJSON(http.MethodPost, "/api/agent/pair/revoke", syncConfirm.SessionToken, `{"deviceId":"dev-a"}`, http.StatusOK, nil)
	var srcCheck proto.SessionStatusResponse
	doJSON(http.MethodGet, "/api/agent/session", srcToken, "", http.StatusOK, &srcCheck)
	if len(srcCheck.Devices) != 2 {
		t.Fatalf("expected source session unaffected by revoke on synced session, got %d", len(srcCheck.Devices))
	}
}

func TestSessionPrefsSyncAndPeerRevoke(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	doJSON := func(method, path, token, body string, wantCode int, out any) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "airhelm.example.com"
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != wantCode {
			t.Fatalf("%s %s status=%d want=%d body=%s", method, path, rec.Code, wantCode, rec.Body.String())
		}
		if out != nil {
			var env struct {
				Data json.RawMessage `json:"data"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &env)
			_ = json.Unmarshal(env.Data, out)
		}
	}

	// Pair device and verify runtime revision enrichment on session devices.
	devReq, _ := json.Marshal(proto.PairStartRequest{DeviceID: "dev-1", Hostname: "mac-1.local"})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", bytes.NewReader(devReq))
	req.Header.Set("Authorization", "Bearer dev-secret-1111111111111111")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var startEnv struct{ Data proto.PairStartResponse }
	_ = json.Unmarshal(rec.Body.Bytes(), &startEnv)

	var c1 proto.PairConfirmResponse
	doJSON(http.MethodPost, "/api/agent/pair/confirm", "", `{"code":"`+startEnv.Data.Code+`","label":"Safari"}`, http.StatusOK, &c1)

	srv.broker.mu.Lock()
	srv.broker.agentRuntimes["dev-1"] = proto.AgentRuntimeInfo{Revision: "abcdef123456", BootID: "boot-1", OS: "darwin", Arch: "arm64"}
	srv.broker.mu.Unlock()

	var sessStatus proto.SessionStatusResponse
	doJSON(http.MethodGet, "/api/agent/session", c1.SessionToken, "", http.StatusOK, &sessStatus)
	if len(sessStatus.Devices) != 1 || sessStatus.Devices[0].Revision != "abcdef123456" {
		t.Fatalf("expected revision enriched on session devices, got %+v", sessStatus.Devices)
	}

	// Save session preferences, then sync to a second browser and verify prefs copy over.
	doJSON(http.MethodPost, "/api/agent/prefs", c1.SessionToken, `{"prefs":{"platformFilter":"codex","preferredEngine":"codex"}}`, http.StatusOK, nil)

	var syncStart proto.PairSyncStartResponse
	doJSON(http.MethodPost, "/api/agent/pair/sync/start", c1.SessionToken, `{}`, http.StatusOK, &syncStart)

	var c2 proto.PairConfirmResponse
	doJSON(http.MethodPost, "/api/agent/pair/confirm", "", `{"code":"`+syncStart.ShortCode+`","label":"Dock App"}`, http.StatusOK, &c2)

	var prefsResp struct {
		Prefs map[string]any `json:"prefs"`
	}
	doJSON(http.MethodGet, "/api/agent/prefs", c2.SessionToken, "", http.StatusOK, &prefsResp)
	if prefsResp.Prefs["platformFilter"] != "codex" || prefsResp.Prefs["preferredEngine"] != "codex" {
		t.Fatalf("expected synced prefs on new browser, got %+v", prefsResp.Prefs)
	}

	// List peer sessions from c2 and revoke c1.
	var listResp struct {
		Sessions []proto.PairedSessionSummary `json:"sessions"`
	}
	doJSON(http.MethodGet, "/api/agent/pair/list", c2.SessionToken, "", http.StatusOK, &listResp)
	if len(listResp.Sessions) != 2 {
		t.Fatalf("expected 2 peer sessions, got %+v", listResp.Sessions)
	}
	if !listResp.Sessions[0].Current || listResp.Sessions[0].SessionID != c2.SessionID {
		t.Fatalf("expected current session first, got %+v", listResp.Sessions)
	}

	doJSON(http.MethodPost, "/api/agent/pair/revoke", c2.SessionToken, `{"sessionId":"`+c1.SessionID+`"}`, http.StatusOK, nil)

	var c1Check proto.SessionStatusResponse
	doJSON(http.MethodGet, "/api/agent/session", c1.SessionToken, "", http.StatusOK, &c1Check)
	if c1Check.Authenticated {
		t.Fatalf("expected c1 session revoked")
	}
	var c2Check proto.SessionStatusResponse
	doJSON(http.MethodGet, "/api/agent/session", c2.SessionToken, "", http.StatusOK, &c2Check)
	if !c2Check.Authenticated {
		t.Fatalf("expected c2 session to remain authenticated")
	}
}

func TestHomeSSEEvents(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	ts := httptest.NewServer(mux)
	defer ts.Close()

	// Bind one device + session.
	pReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/agent/pair/start", strings.NewReader(`{"deviceId":"dev-sse","hostname":"MacBook-SSE"}`))
	pReq.Header.Set("Authorization", "Bearer dev-secret-sse-11111111111")
	pReq.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(pReq)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pair/start status=%d", resp.StatusCode)
	}
	var startResp struct {
		Data proto.PairStartResponse `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&startResp)
	_ = resp.Body.Close()

	resp, err = http.Post(ts.URL+"/api/agent/pair/confirm", "application/json", strings.NewReader(`{"code":"`+startResp.Data.ShortCode+`","label":"SSE Browser"}`))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pair/confirm status=%d", resp.StatusCode)
	}
	var confirmResp struct {
		Data proto.PairConfirmResponse `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&confirmResp)
	_ = resp.Body.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	sseReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/agent/events", nil)
	sseReq.Header.Set("Authorization", "Bearer "+confirmResp.Data.SessionToken)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatal(err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 SSE response, got %d", sseResp.StatusCode)
	}

	reader := bufio.NewReader(sseResp.Body)
	readLine := func() string {
		line, readErr := reader.ReadString('\n')
		if readErr != nil {
			t.Fatalf("sse read error: %v", readErr)
		}
		return line
	}

	// Initial ready event.
	if line := readLine(); !strings.Contains(line, "event: ready") {
		t.Fatalf("expected ready event, got %q", line)
	}
	_ = readLine() // data
	_ = readLine() // blank

	srv.broker.NotifyHomeEvent("dev-sse", "tasks")
	if line := readLine(); !strings.Contains(line, "event: refresh") {
		t.Fatalf("expected refresh event, got %q", line)
	}
	dataLine := readLine()
	if !strings.Contains(dataLine, `"reason":"tasks"`) || !strings.Contains(dataLine, `"deviceId":"dev-sse"`) {
		t.Fatalf("unexpected refresh payload: %q", dataLine)
	}
}
