package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func TestAgentUpdateRoutesAndHeartbeat(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)
	const device = "mac-a"
	const other = "mac-b"
	const secret = "device-a-secret-0123456789abcdef"
	const otherSecret = "device-b-secret-0123456789abcdef"
	start, err := srv.pairing.StartPair(device, "mac-a.local")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := srv.pairing.ConfirmPair(start.Code, "phone", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, auth, deviceID string, body []byte, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/api/agent"+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		if deviceID != "" {
			req.Header.Set("X-Agent-Device-ID", deviceID)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, rec.Code, status, rec.Body)
		}
		return rec.Body.Bytes()
	}
	beat := func(id, auth string, agent *proto.AgentRuntimeInfo, ack ...proto.ActionACK) proto.HeartbeatResponse {
		t.Helper()
		body, err := json.Marshal(proto.HeartbeatRequest{DeviceID: id, AgentRuntime: agent, CompletedActions: ack})
		if err != nil {
			t.Fatal(err)
		}
		raw := request(http.MethodPost, "/heartbeat", auth, id, body, http.StatusOK)
		var response proto.HeartbeatResponse
		if err := json.Unmarshal(raw, &response); err != nil {
			t.Fatal(err)
		}
		return response
	}

	endpoint := "/devices/update?deviceId=" + device
	request(http.MethodGet, endpoint, "", "", nil, http.StatusUnauthorized)
	request(http.MethodPost, "/devices/update?deviceId="+other, token, "", []byte("{}"), http.StatusNotFound)
	beat(device, secret, nil)
	request(http.MethodPost, endpoint, token, "", []byte("{}"), http.StatusConflict)
	original := proto.AgentRuntimeInfo{BootID: "first", Revision: "old", OS: "darwin", Arch: "arm64"}
	beat(device, secret, &original)
	request(http.MethodPost, endpoint, token, "", []byte("{}"), http.StatusConflict) // missing release

	order := proto.AgentUpdateOrder{ID: "order", Revision: "new", SHA256: "digest", ExpiresAt: time.Now().Add(time.Minute)}
	record := agentUpdateRecord{Order: order, BootID: original.BootID, Status: "queued"}
	if err := srv.broker.saveAgentUpdateLocked(device, record); err != nil {
		t.Fatal(err)
	}
	foreign := beat(other, otherSecret, &original, proto.ActionACK{ID: order.ID, Action: proto.AgentUpdateAction, Status: "FAILED"})
	if foreign.AgentUpdate != nil || srv.broker.agentUpdates[device].Status != "queued" {
		t.Fatal("another device received or modified the update")
	}
	got := beat(device, secret, &original)
	if got.AgentUpdate == nil || got.AgentUpdate.ID != order.ID || got.AgentUpdate.Revision != order.Revision {
		t.Fatalf("targeted update missing: %+v", got)
	}
	beat(device, secret, &original, proto.ActionACK{ID: order.ID, Action: proto.AgentUpdateAction, Status: "ACKED"})
	if srv.broker.agentUpdates[device].Status != "restarting" {
		t.Fatal("installation acknowledgement should wait for the new process")
	}
	if err := srv.broker.loadAgentUpdates(); err != nil || srv.broker.agentUpdates[device].Status != "restarting" {
		t.Fatalf("update status not persisted: %v", err)
	}

	updated := original
	updated.BootID = "second"
	updated.Revision = order.Revision
	beat(device, secret, &updated)
	raw := request(http.MethodGet, endpoint, token, "", nil, http.StatusOK)
	var result struct{ Data agentUpdateStatus }
	if err := json.Unmarshal(raw, &result); err != nil || result.Data.Status != "succeeded" || result.Data.Revision != order.Revision {
		t.Fatalf("new runtime did not confirm completion: %s (%v)", raw, err)
	}

	record.Order.ExpiresAt = time.Now().Add(-time.Minute)
	if err := srv.broker.saveAgentUpdateLocked(device, record); err != nil {
		t.Fatal(err)
	}
	if response := beat(device, secret, &original); response.AgentUpdate != nil || srv.broker.agentUpdates[device].Status != "failed" {
		t.Fatal("expired update was delivered")
	}
}

func TestEmbeddedGitHubUpdateFlow(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir(), AllowGitHubUpdate: true})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const device = "mac-embedded"
	const secret = "embedded-secret-0123456789abcdef"
	start, err := srv.pairing.StartPair(device, "mac-embedded.local")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := srv.pairing.ConfirmPair(start.Code, "web", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	postHB := func(rt proto.AgentRuntimeInfo, ack ...proto.ActionACK) proto.HeartbeatResponse {
		body, _ := json.Marshal(proto.HeartbeatRequest{DeviceID: device, AgentRuntime: &rt, CompletedActions: ack})
		req := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("X-Agent-Device-ID", device)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("heartbeat status = %d: %s", rec.Code, rec.Body.String())
		}
		var out proto.HeartbeatResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}

	rt1 := proto.AgentRuntimeInfo{BootID: "boot-1", Revision: "rev-1", OS: "darwin", Arch: "arm64"}
	postHB(rt1)

	req := httptest.NewRequest(http.MethodPost, "/api/agent/devices/update?deviceId="+device, bytes.NewReader([]byte("{}")))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected AllowGitHubUpdate POST to succeed, got %d: %s", rec.Code, rec.Body.String())
	}

	hb := postHB(rt1)
	if hb.AgentUpdate == nil || hb.AgentUpdate.Revision != "github:latest" {
		t.Fatalf("expected github:latest order, got %+v", hb.AgentUpdate)
	}
	postHB(rt1, proto.ActionACK{ID: hb.AgentUpdate.ID, Action: proto.AgentUpdateAction, Status: "ACKED"})

	rt2 := proto.AgentRuntimeInfo{BootID: "boot-2", Revision: "rev-2", OS: "darwin", Arch: "arm64"}
	postHB(rt2)

	getReq := httptest.NewRequest(http.MethodGet, "/api/agent/devices/update?deviceId="+device, nil)
	getReq.Header.Set("Authorization", "Bearer "+token)
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, getReq)
	var statusResp struct{ Data agentUpdateStatus }
	_ = json.Unmarshal(getRec.Body.Bytes(), &statusResp)
	if statusResp.Data.Status != "succeeded" {
		t.Fatalf("expected succeeded after restart, got %+v", statusResp.Data)
	}
}

func TestEmbeddedGitHubUpToDateClearsStaleFailure(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir(), AllowGitHubUpdate: true})
	srv.githubLatestTag = "v1.1.7"
	srv.githubLatestAt = time.Now()
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const device = "mac-up-to-date"
	const secret = "embedded-secret-0123456789abcdef"
	start, err := srv.pairing.StartPair(device, "mac-up-to-date.local")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := srv.pairing.ConfirmPair(start.Code, "web", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Register device on 1.1.7 and simulate a stale failed update record.
	hbBody, _ := json.Marshal(proto.HeartbeatRequest{
		DeviceID:     device,
		AgentRuntime: &proto.AgentRuntimeInfo{Version: "1.1.7", BootID: "boot-117", Revision: "3b1d89dce71f", OS: "darwin", Arch: "arm64"},
	})
	hbReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbBody))
	hbReq.Header.Set("Authorization", "Bearer "+secret)
	hbReq.Header.Set("X-Agent-Device-ID", device)
	hbRec := httptest.NewRecorder()
	mux.ServeHTTP(hbRec, hbReq)
	if hbRec.Code != http.StatusOK {
		t.Fatalf("heartbeat status = %d: %s", hbRec.Code, hbRec.Body.String())
	}

	srv.broker.mu.Lock()
	srv.broker.agentUpdates[device] = agentUpdateRecord{
		Order:  proto.AgentUpdateOrder{ID: "stale-1", Revision: "github:latest", ExpiresAt: time.Now().Add(time.Minute)},
		BootID: "boot-117",
		Status: "failed",
		Error:  "GitHub Release 暂未发布 airhelm-darwin-arm64.tar.gz (HTTP 302)",
	}
	srv.broker.mu.Unlock()

	getReq := httptest.NewRequest(http.MethodGet, "/api/agent/devices/update?deviceId="+device, nil)
	getReq.Header.Set("Authorization", "Bearer "+token)
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, getReq)
	var statusResp struct{ Data agentUpdateStatus }
	_ = json.Unmarshal(getRec.Body.Bytes(), &statusResp)
	if statusResp.Data.Status != "up_to_date" || statusResp.Data.LatestVersion != "v1.1.7" || statusResp.Data.Error != "" {
		t.Fatalf("expected up_to_date with cleared error, got %+v", statusResp.Data)
	}

	postReq := httptest.NewRequest(http.MethodPost, "/api/agent/devices/update?deviceId="+device, bytes.NewReader([]byte("{}")))
	postReq.Header.Set("Authorization", "Bearer "+token)
	postReq.Header.Set("Content-Type", "application/json")
	postRec := httptest.NewRecorder()
	mux.ServeHTTP(postRec, postReq)
	var postResp struct{ Data agentUpdateStatus }
	_ = json.Unmarshal(postRec.Body.Bytes(), &postResp)
	if postResp.Data.Status != "up_to_date" {
		t.Fatalf("expected POST to short-circuit with up_to_date, got %+v", postResp.Data)
	}

	// Verify no update order was queued on heartbeat.
	hbReq2 := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbBody))
	hbReq2.Header.Set("Authorization", "Bearer "+secret)
	hbReq2.Header.Set("X-Agent-Device-ID", device)
	hbRec2 := httptest.NewRecorder()
	mux.ServeHTTP(hbRec2, hbReq2)
	var hbOut proto.HeartbeatResponse
	_ = json.Unmarshal(hbRec2.Body.Bytes(), &hbOut)
	if hbOut.AgentUpdate != nil {
		t.Fatalf("expected no queued update when already up_to_date, got %+v", hbOut.AgentUpdate)
	}
}
