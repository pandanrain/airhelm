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
