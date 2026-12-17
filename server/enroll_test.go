package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pandanrain/airhelm/proto"
)

func TestEnrollTokenGateAndAdminRevoke(t *testing.T) {
	const devAdmin = "mac-admin"
	const secretAdmin = "secret-admin-0123456789abcdef0123"
	const devB = "mac-teammate-b"
	const secretB = "secret-teammate-b-0123456789abcdef"
	const devStranger = "mac-stranger"
	const secretStranger = "secret-stranger-0123456789abcdef01"

	srv := New(Config{
		DataDir:        t.TempDir(),
		BinDir:         t.TempDir(),
		EnrollMode:     "invite",
		AdminDeviceIDs: []string{devAdmin},
	})
	defer srv.Close()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	// 0. Unconfigured stranger must NOT be auto-promoted even when devices map is empty
	strangerFirst, _ := json.Marshal(proto.PairStartRequest{DeviceID: devStranger, Hostname: "Stranger"})
	sfReq := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", bytes.NewReader(strangerFirst))
	sfReq.Header.Set("X-Agent-Device-ID", devStranger)
	sfReq.Header.Set("Authorization", "Bearer "+secretStranger)
	sfRec := httptest.NewRecorder()
	mux.ServeHTTP(sfRec, sfReq)
	if sfRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when empty server has invite mode and unconfigured device tries TOFU, got %d", sfRec.Code)
	}

	// 1. Configured admin device registers and pairs -> becomes admin
	tokenAdmin := pairTestDeviceAndSession(t, mux, devAdmin, "Admin-Mac", secretAdmin, "管理员")

	sessReq := httptest.NewRequest(http.MethodGet, "/api/agent/session", nil)
	sessReq.Header.Set("Authorization", "Bearer "+tokenAdmin)
	sessRec := httptest.NewRecorder()
	mux.ServeHTTP(sessRec, sessReq)
	var sessResp struct {
		Data proto.SessionStatusResponse `json:"data"`
	}
	_ = json.Unmarshal(sessRec.Body.Bytes(), &sessResp)
	if !sessResp.Data.IsAdmin {
		t.Fatalf("expected first paired session to be admin, got %+v", sessResp.Data)
	}

	// 2. Stranger without enroll token must be rejected on pair/start and heartbeat
	strangerStart, _ := json.Marshal(proto.PairStartRequest{DeviceID: devStranger, Hostname: "Stranger"})
	sReq := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", bytes.NewReader(strangerStart))
	sReq.Header.Set("X-Agent-Device-ID", devStranger)
	sReq.Header.Set("Authorization", "Bearer "+secretStranger)
	sRec := httptest.NewRecorder()
	mux.ServeHTTP(sRec, sReq)
	if sRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for uninvited device pair/start, got %d", sRec.Code)
	}

	hbStranger, _ := json.Marshal(proto.HeartbeatRequest{DeviceID: devStranger, Hostname: "Stranger"})
	hbSReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbStranger))
	hbSReq.Header.Set("X-Agent-Device-ID", devStranger)
	hbSReq.Header.Set("Authorization", "Bearer "+secretStranger)
	hbSRec := httptest.NewRecorder()
	mux.ServeHTTP(hbSRec, hbSReq)
	if hbSRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for uninvited device heartbeat, got %d", hbSRec.Code)
	}

	// 3. Admin issues a one-time enroll token
	enrBody, _ := json.Marshal(proto.CreateEnrollTokenRequest{Label: "测试B", TTLMinutes: 10})
	enrReq := httptest.NewRequest(http.MethodPost, "/api/agent/admin/enroll-tokens", bytes.NewReader(enrBody))
	enrReq.Header.Set("Authorization", "Bearer "+tokenAdmin)
	enrRec := httptest.NewRecorder()
	mux.ServeHTTP(enrRec, enrReq)
	if enrRec.Code != http.StatusOK {
		t.Fatalf("create enroll token failed: %d %s", enrRec.Code, enrRec.Body.String())
	}
	var enrResp struct {
		Data proto.CreateEnrollTokenResponse `json:"data"`
	}
	_ = json.Unmarshal(enrRec.Body.Bytes(), &enrResp)
	if enrResp.Data.Token == "" {
		t.Fatalf("expected non-empty enroll token")
	}
	oneTimeToken := enrResp.Data.Token

	// 4. Teammate B uses the one-time token on pair/start -> succeeds and pairs
	bStart, _ := json.Marshal(proto.PairStartRequest{DeviceID: devB, Hostname: "Mac-B"})
	bReq := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", bytes.NewReader(bStart))
	bReq.Header.Set("X-Agent-Device-ID", devB)
	bReq.Header.Set("Authorization", "Bearer "+secretB)
	bReq.Header.Set("X-Agent-Enroll-Token", oneTimeToken)
	bRec := httptest.NewRecorder()
	mux.ServeHTTP(bRec, bReq)
	if bRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for teammate B with valid enroll token, got %d %s", bRec.Code, bRec.Body.String())
	}
	var bStartResp struct {
		Data proto.PairStartResponse `json:"data"`
	}
	_ = json.Unmarshal(bRec.Body.Bytes(), &bStartResp)

	cBody, _ := json.Marshal(proto.PairConfirmRequest{Code: bStartResp.Data.Code, Label: "测试B"})
	cReq := httptest.NewRequest(http.MethodPost, "/api/agent/pair/confirm", bytes.NewReader(cBody))
	cRec := httptest.NewRecorder()
	mux.ServeHTTP(cRec, cReq)
	var cResp struct {
		Data proto.PairConfirmResponse `json:"data"`
	}
	_ = json.Unmarshal(cRec.Body.Bytes(), &cResp)
	tokenB := cResp.Data.SessionToken

	// 5. Reusing the burned token for stranger device must fail (401)
	sReq2 := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", bytes.NewReader(strangerStart))
	sReq2.Header.Set("X-Agent-Device-ID", devStranger)
	sReq2.Header.Set("Authorization", "Bearer "+secretStranger)
	sReq2.Header.Set("X-Agent-Enroll-Token", oneTimeToken)
	sRec2 := httptest.NewRecorder()
	mux.ServeHTTP(sRec2, sReq2)
	if sRec2.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when reusing burned enroll token, got %d", sRec2.Code)
	}

	// 6. Teammate B heartbeats WITHOUT enroll token succeed using its own DeviceSecret
	hbB, _ := json.Marshal(proto.HeartbeatRequest{DeviceID: devB, Hostname: "Mac-B"})
	hbBReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbB))
	hbBReq.Header.Set("X-Agent-Device-ID", devB)
	hbBReq.Header.Set("Authorization", "Bearer "+secretB)
	hbBRec := httptest.NewRecorder()
	mux.ServeHTTP(hbBRec, hbBReq)
	if hbBRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for registered device B without enroll token, got %d %s", hbBRec.Code, hbBRec.Body.String())
	}

	// 7. Non-admin teammate B cannot access admin endpoints
	nonAdminReq := httptest.NewRequest(http.MethodGet, "/api/agent/admin/devices", nil)
	nonAdminReq.Header.Set("Authorization", "Bearer "+tokenB)
	nonAdminRec := httptest.NewRecorder()
	mux.ServeHTTP(nonAdminRec, nonAdminReq)
	if nonAdminRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin calling admin endpoint, got %d", nonAdminRec.Code)
	}

	// 8. Admin revokes device B -> device B's next heartbeat is rejected (401)
	kickBody, _ := json.Marshal(proto.AdminRevokeDeviceRequest{DeviceID: devB})
	kickReq := httptest.NewRequest(http.MethodPost, "/api/agent/admin/devices/revoke", bytes.NewReader(kickBody))
	kickReq.Header.Set("Authorization", "Bearer "+tokenAdmin)
	kickRec := httptest.NewRecorder()
	mux.ServeHTTP(kickRec, kickReq)
	if kickRec.Code != http.StatusOK {
		t.Fatalf("admin revoke device failed: %d %s", kickRec.Code, kickRec.Body.String())
	}

	hbBReqAfter := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbB))
	hbBReqAfter.Header.Set("X-Agent-Device-ID", devB)
	hbBReqAfter.Header.Set("Authorization", "Bearer "+secretB)
	hbBRecAfter := httptest.NewRecorder()
	mux.ServeHTTP(hbBRecAfter, hbBReqAfter)
	if hbBRecAfter.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after admin revoked device B, got %d", hbBRecAfter.Code)
	}
}

func TestInstallScriptEndpoint(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	defer srv.Close()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
	req.Host = "relay.example.com"
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /install.sh = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `DEFAULT_SERVER="${AIRHELM_SERVER:-https://relay.example.com}"`) {
		t.Fatalf("expected prefilled DEFAULT_SERVER in install script")
	}
	if !strings.Contains(body, "https://github.com/${REPO}/releases/latest/download/${archive}") {
		t.Fatalf("expected GitHub Release download URL in install script")
	}

	// Host header injection must be ignored
	badReq := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
	badReq.Host = `evil.com";id;#`
	badRec := httptest.NewRecorder()
	mux.ServeHTTP(badRec, badReq)
	if strings.Contains(badRec.Body.String(), "evil.com") {
		t.Fatalf("malicious Host header leaked into install script")
	}
}
