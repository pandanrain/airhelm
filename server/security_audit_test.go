package server

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandanrain/airhelm/proto"
)

func TestSecurity_DownloadBinaryRejectsPathTraversal(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(filepath.Join(binDir, "dist"), 0755); err != nil {
		t.Fatal(err)
	}
	secretFile := filepath.Join(tmp, "secret.yaml")
	if err := os.WriteFile(secretFile, []byte("bootstrap_secret: super-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "dist", "airhelm-linux-amd64"), []byte("ELF-BIN"), 0755); err != nil {
		t.Fatal(err)
	}

	srv := New(Config{DataDir: filepath.Join(tmp, "data"), BinDir: binDir})
	defer func() { _ = srv.Close() }()
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	traversalURLs := []string{
		"/downloads/airhelm?os=x&arch=/../../../secret.yaml",
		"/downloads/airhelm?os=..&arch=amd64",
		"/downloads/airhelm?os=windows&arch=amd64",
		"/downloads/airhelm?os=darwin&arch=../../secret.yaml",
	}
	for _, u := range traversalURLs {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, u, nil)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("GET %s = %d (body=%q), want 400", u, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "super-secret") {
			t.Fatalf("GET %s leaked secret content", u)
		}
	}

	// Legitimate binary download succeeds.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/downloads/airhelm?os=linux&arch=amd64", nil)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "ELF-BIN" {
		t.Fatalf("valid download = %d %q, want 200 ELF-BIN", rec.Code, rec.Body.String())
	}
}

func TestSecurity_PairGrantRejectsCrossDeviceIDOR(t *testing.T) {
	tmp := t.TempDir()
	srv := New(Config{DataDir: filepath.Join(tmp, "data"), BinDir: filepath.Join(tmp, "bin")})
	defer func() { _ = srv.Close() }()
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	victimSecret := "victim-secret-token-1234567890"
	attackerSecret := "attacker-secret-token-1234567890"

	// Register victim & attacker devices via heartbeat.
	for _, dev := range []struct{ id, sec string }{
		{"dev-victim", victimSecret},
		{"dev-attacker", attackerSecret},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewBufferString(`{"deviceId":"`+dev.id+`"}`))
		req.Header.Set("X-Agent-Device-ID", dev.id)
		req.Header.Set("Authorization", "Bearer "+dev.sec)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("register %s failed: %d %s", dev.id, rec.Code, rec.Body.String())
		}
	}

	// Victim creates a share session.
	grant := &proto.DeviceGrant{Role: "share", ApprovalCeiling: "read-only"}
	startResp, err := srv.pairing.StartPairWithGrant("dev-victim", "victim-host", grant)
	if err != nil {
		t.Fatal(err)
	}
	_, confirmResp, err := srv.pairing.ConfirmPair(startResp.ShortCode, "shared-browser", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Attacker tries to elevate victim's share session by passing deviceId=dev-victim while authenticating as dev-attacker.
	body := `{"sessionId":"` + confirmResp.SessionID + `","deviceId":"dev-victim","approvalCeiling":"auto"}`
	req := httptest.NewRequest(http.MethodPost, "/api/agent/pair/grant", bytes.NewBufferString(body))
	req.Header.Set("X-Agent-Device-ID", "dev-attacker")
	req.Header.Set("Authorization", "Bearer "+attackerSecret)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-device HandlePairGrant = %d (%s), want 403", rec.Code, rec.Body.String())
	}
}

func TestSecurity_DeleteTaskAssetsRejectsCrossDeviceAndReservedIDs(t *testing.T) {
	tmp := t.TempDir()
	srv := New(Config{DataDir: filepath.Join(tmp, "data"), BinDir: filepath.Join(tmp, "bin")})
	defer func() { _ = srv.Close() }()
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	devASecret := "device-a-secret-token-1234567890"
	devBSecret := "device-b-secret-token-1234567890"

	hbA := `{"deviceId":"dev-a","tasks":[{"id":"task-a-1","title":"A","repoName":"repo-a","status":"RUNNING"}]}`
	reqA := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewBufferString(hbA))
	reqA.Header.Set("X-Agent-Device-ID", "dev-a")
	reqA.Header.Set("Authorization", "Bearer "+devASecret)
	recA := httptest.NewRecorder()
	mux.ServeHTTP(recA, reqA)
	if recA.Code != http.StatusOK {
		t.Fatalf("heartbeat A = %d %s", recA.Code, recA.Body.String())
	}

	reqB := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewBufferString(`{"deviceId":"dev-b"}`))
	reqB.Header.Set("X-Agent-Device-ID", "dev-b")
	reqB.Header.Set("Authorization", "Bearer "+devBSecret)
	recB := httptest.NewRecorder()
	mux.ServeHTTP(recB, reqB)
	if recB.Code != http.StatusOK {
		t.Fatalf("heartbeat B = %d %s", recB.Code, recB.Body.String())
	}

	// Device B cannot delete Device A's task assets.
	delCross := httptest.NewRequest(http.MethodPost, "/api/agent/assets/delete?taskId=task-a-1", nil)
	delCross.Header.Set("X-Agent-Device-ID", "dev-b")
	delCross.Header.Set("Authorization", "Bearer "+devBSecret)
	recCross := httptest.NewRecorder()
	mux.ServeHTTP(recCross, delCross)
	if recCross.Code != http.StatusForbidden {
		t.Fatalf("cross-device asset delete = %d, want 403", recCross.Code)
	}

	// Reserved room_/temp IDs are rejected.
	for _, badID := range []string{"room_abc", "temp", "../escape"} {
		delBad := httptest.NewRequest(http.MethodPost, "/api/agent/assets/delete?taskId="+badID, nil)
		delBad.Header.Set("X-Agent-Device-ID", "dev-a")
		delBad.Header.Set("Authorization", "Bearer "+devASecret)
		recBad := httptest.NewRecorder()
		mux.ServeHTTP(recBad, delBad)
		if recBad.Code != http.StatusBadRequest {
			t.Fatalf("delete taskId=%q = %d, want 400", badID, recBad.Code)
		}
	}

	// Device A can delete its own task assets.
	delOwn := httptest.NewRequest(http.MethodPost, "/api/agent/assets/delete?taskId=task-a-1", nil)
	delOwn.Header.Set("X-Agent-Device-ID", "dev-a")
	delOwn.Header.Set("Authorization", "Bearer "+devASecret)
	recOwn := httptest.NewRecorder()
	mux.ServeHTTP(recOwn, delOwn)
	if recOwn.Code != http.StatusOK {
		t.Fatalf("own-device asset delete = %d (%s), want 200", recOwn.Code, recOwn.Body.String())
	}
}

func TestSecurity_WebPushBlocksLoopbackSSRFAndHidesUpstreamBody(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "airhelm-server.db")
	st, err := openBrokerSQLiteStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	mgr := newWebPushManager(st)

	uaPriv, _ := ecdh.P256().GenerateKey(rand.Reader)
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("INTERNAL_SECRET_RESPONSE_BODY"))
	}))
	defer ts.Close()

	sub := webPushSubscription{
		Endpoint:  ts.URL + "/push/internal",
		SessionID: "sess-1",
		P256dh:    base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
		Auth:      base64.RawURLEncoding.EncodeToString(authSecret),
	}

	// Default safe HTTP client must refuse dialing loopback addresses.
	_, err = mgr.Send(t.Context(), sub, webPushPayload{Title: "Test", Body: "SSRF"}, "normal")
	if err == nil || !strings.Contains(err.Error(), "disallowed address") {
		t.Fatalf("expected loopback SSRF to be blocked, got err=%v", err)
	}

	// Even when reaching a push service, upstream response body must not be echoed in returned error.
	mgr.httpClient = ts.Client()
	_, err = mgr.Send(t.Context(), sub, webPushPayload{Title: "Test", Body: "NoEcho"}, "normal")
	if err == nil {
		t.Fatal("expected error on HTTP 500")
	}
	if strings.Contains(err.Error(), "INTERNAL_SECRET_RESPONSE_BODY") {
		t.Fatalf("upstream response body leaked in error: %v", err)
	}
}

func TestSecurity_DoctorRefreshRejectsGET(t *testing.T) {
	tmp := t.TempDir()
	srv := New(Config{DataDir: filepath.Join(tmp, "data"), BinDir: filepath.Join(tmp, "bin")})
	defer func() { _ = srv.Close() }()
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/agent/doctor/refresh", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/agent/doctor/refresh = %d, want 405", rec.Code)
	}
}

func TestSecurity_AssetViewPrivateCacheAndSVGSandbox(t *testing.T) {
	tmp := t.TempDir()
	store := NewLocalAssetStore(filepath.Join(tmp, "assets"))
	key, _, err := store.UploadDirect(t.Context(), "task-1", "xss.svg", []byte(`<svg onload="alert(1)"/>`), "image/svg+xml")
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Config{
		DataDir:    filepath.Join(tmp, "data"),
		BinDir:     filepath.Join(tmp, "bin"),
		AssetStore: store,
	})
	defer func() { _ = srv.Close() }()
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	devSecret := "device-svg-secret-token-12345678"
	hbBody := `{"deviceId":"dev-svg","tasks":[{"id":"task-1","title":"SVG","repoName":"repo-a","status":"RUNNING","attachments":[{"key":"` + key + `","name":"xss.svg"}]}]}`
	hb := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewBufferString(hbBody))
	hb.Header.Set("X-Agent-Device-ID", "dev-svg")
	hb.Header.Set("Authorization", "Bearer "+devSecret)
	hbRec := httptest.NewRecorder()
	mux.ServeHTTP(hbRec, hb)
	if hbRec.Code != http.StatusOK {
		t.Fatalf("heartbeat = %d", hbRec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/agent/assets/view?key="+key, nil)
	req.Header.Set("X-Agent-Device-ID", "dev-svg")
	req.Header.Set("Authorization", "Bearer "+devSecret)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET svg = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.HasPrefix(rec.Header().Get("Cache-Control"), "private") {
		t.Fatalf("Cache-Control = %q, want private", rec.Header().Get("Cache-Control"))
	}
	if rec.Header().Get("Content-Security-Policy") != "sandbox" {
		t.Fatalf("CSP = %q, want sandbox", rec.Header().Get("Content-Security-Policy"))
	}
	if rec.Header().Get("Content-Disposition") != "attachment" {
		t.Fatalf("Content-Disposition = %q, want attachment", rec.Header().Get("Content-Disposition"))
	}
}
