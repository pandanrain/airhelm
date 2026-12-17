package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/pandanrain/airhelm/proto"
)

func pairTestDeviceAndSession(t *testing.T, mux *http.ServeMux, deviceID, hostname, secret, label string) string {
	t.Helper()

	startBody, _ := json.Marshal(proto.PairStartRequest{DeviceID: deviceID, Hostname: hostname})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", bytes.NewReader(startBody))
	req.Header.Set("X-Agent-Device-ID", deviceID)
	req.Header.Set("Authorization", "Bearer "+secret)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("pair start failed for %s: %d %s", deviceID, rec.Code, rec.Body.String())
	}
	var startResp struct {
		Data proto.PairStartResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &startResp); err != nil {
		t.Fatalf("decode pair start: %v", err)
	}

	confirmBody, _ := json.Marshal(proto.PairConfirmRequest{Code: startResp.Data.Code, Label: label})
	cReq := httptest.NewRequest(http.MethodPost, "/api/agent/pair/confirm", bytes.NewReader(confirmBody))
	cRec := httptest.NewRecorder()
	mux.ServeHTTP(cRec, cReq)
	if cRec.Code != http.StatusOK {
		t.Fatalf("pair confirm failed for %s: %d %s", deviceID, cRec.Code, cRec.Body.String())
	}
	var confirmResp struct {
		Data proto.PairConfirmResponse `json:"data"`
	}
	if err := json.Unmarshal(cRec.Body.Bytes(), &confirmResp); err != nil {
		t.Fatalf("decode pair confirm: %v", err)
	}

	// Send initial heartbeat so device is marked online
	hbBody, _ := json.Marshal(proto.HeartbeatRequest{
		DeviceID:       deviceID,
		Hostname:       hostname,
		AvailableRepos: []string{"repo-" + deviceID},
	})
	hbReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbBody))
	hbReq.Header.Set("X-Agent-Device-ID", deviceID)
	hbReq.Header.Set("Authorization", "Bearer "+secret)
	hbRec := httptest.NewRecorder()
	mux.ServeHTTP(hbRec, hbReq)
	if hbRec.Code != http.StatusOK {
		t.Fatalf("heartbeat failed for %s: %d %s", deviceID, hbRec.Code, hbRec.Body.String())
	}

	return confirmResp.Data.SessionToken
}

func TestRoomsMultiUserCollabAndIsolation(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	defer srv.Close()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const devA = "mac-dev-a"
	const secretA = "secret-dev-a-0123456789abcdef01234567"
	const devB = "mac-qa-b"
	const secretB = "secret-qa-b-0123456789abcdef012345678"

	tokenA := pairTestDeviceAndSession(t, mux, devA, "Mac-A", secretA, "研发A")
	tokenB := pairTestDeviceAndSession(t, mux, devB, "Mac-B", secretB, "测试B")

	// 1. User A creates a room
	createBody, _ := json.Marshal(proto.CreateRoomRequest{Name: "订单联调群", DisplayName: "研发A"})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", bytes.NewReader(createBody))
	req.Header.Set("Authorization", "Bearer "+tokenA)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("create room failed: %d %s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &createResp)
	roomID := createResp.Data.Room.ID
	inviteCode := createResp.Data.Room.InviteCode
	if roomID == "" || inviteCode == "" {
		t.Fatalf("expected room id and invite code, got %+v", createResp.Data.Room)
	}

	// 2. Non-member B cannot read room detail
	forbReq := httptest.NewRequest(http.MethodGet, "/api/agent/rooms/detail?id="+roomID, nil)
	forbReq.Header.Set("Authorization", "Bearer "+tokenB)
	forbRec := httptest.NewRecorder()
	mux.ServeHTTP(forbRec, forbReq)
	if forbRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-member, got %d", forbRec.Code)
	}

	// 3. User B joins via invite code
	joinBody, _ := json.Marshal(proto.JoinRoomRequest{InviteCode: inviteCode, DisplayName: "测试B"})
	joinReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/join", bytes.NewReader(joinBody))
	joinReq.Header.Set("Authorization", "Bearer "+tokenB)
	joinRec := httptest.NewRecorder()
	mux.ServeHTTP(joinRec, joinReq)
	if joinRec.Code != http.StatusOK {
		t.Fatalf("join room failed: %d %s", joinRec.Code, joinRec.Body.String())
	}

	// 4. User A binds @devA (with ask mode & repo), User B binds @qaB (default read-only)
	bindA, _ := json.Marshal(proto.BindRoomAgentRequest{
		DeviceID:     devA,
		MentionName:  "devA",
		Engine:       "claude",
		RepoName:     "repo-mac-dev-a",
		ApprovalMode: "ask",
	})
	bindAReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(bindA))
	bindAReq.Header.Set("Authorization", "Bearer "+tokenA)
	bindARec := httptest.NewRecorder()
	mux.ServeHTTP(bindARec, bindAReq)
	if bindARec.Code != http.StatusOK {
		t.Fatalf("bind devA failed: %d %s", bindARec.Code, bindARec.Body.String())
	}
	var bindAResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(bindARec.Body.Bytes(), &bindAResp)
	if len(bindAResp.Data.Agents) != 1 {
		t.Fatalf("expected 1 agent, got %d", len(bindAResp.Data.Agents))
	}
	agentAID := bindAResp.Data.Agents[0].ID

	// 5. User B must NOT be able to alter User A's agent permissions
	tamperBody, _ := json.Marshal(proto.UpdateRoomAgentRequest{AgentID: agentAID, ApprovalMode: "auto"})
	tamperReq := httptest.NewRequest(http.MethodPatch, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(tamperBody))
	tamperReq.Header.Set("Authorization", "Bearer "+tokenB)
	tamperRec := httptest.NewRecorder()
	mux.ServeHTTP(tamperRec, tamperReq)
	if tamperRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when non-owner tries to update agent permission, got %d", tamperRec.Code)
	}

	// 6. User B mentions @devA -> dispatches room_prompt action to devA with A's ask mode
	msgBody, _ := json.Marshal(proto.SendRoomMessageRequest{Content: "@devA 帮我看下下单接口为什么偶发 500"})
	msgReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/messages?roomId="+roomID, bytes.NewReader(msgBody))
	msgReq.Header.Set("Authorization", "Bearer "+tokenB)
	msgRec := httptest.NewRecorder()
	mux.ServeHTTP(msgRec, msgReq)
	if msgRec.Code != http.StatusOK {
		t.Fatalf("send room message failed: %d %s", msgRec.Code, msgRec.Body.String())
	}
	var msgResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(msgRec.Body.Bytes(), &msgResp)
	var replyMsgID string
	for _, m := range msgResp.Data.Messages {
		if m.Kind == "agent_reply" && m.TargetAgentID == agentAID {
			replyMsgID = m.ID
			if m.Status != "pending" {
				t.Fatalf("expected pending placeholder reply, got %s", m.Status)
			}
		}
	}
	if replyMsgID == "" {
		t.Fatalf("expected placeholder agent_reply message for @devA")
	}

	// Pull heartbeat on devA -> receives room_prompt
	hbBodyA, _ := json.Marshal(proto.HeartbeatRequest{DeviceID: devA, Hostname: "Mac-A"})
	hbReqA := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbBodyA))
	hbReqA.Header.Set("X-Agent-Device-ID", devA)
	hbReqA.Header.Set("Authorization", "Bearer "+secretA)
	hbRecA := httptest.NewRecorder()
	mux.ServeHTTP(hbRecA, hbReqA)
	var hbRespA struct {
		Actions []*proto.ActionCommand `json:"actions"`
	}
	_ = json.Unmarshal(hbRecA.Body.Bytes(), &hbRespA)
	if len(hbRespA.Actions) != 1 || hbRespA.Actions[0].Action != "room_prompt" {
		t.Fatalf("expected 1 room_prompt action for devA, got %+v", hbRespA.Actions)
	}
	if mode, _ := hbRespA.Actions[0].Payload["approvalMode"].(string); mode != "ask" {
		t.Fatalf("expected room approvalMode 'ask', got %q", mode)
	}
	if repo, _ := hbRespA.Actions[0].Payload["repo"].(string); repo != "repo-mac-dev-a" {
		t.Fatalf("expected repo 'repo-mac-dev-a', got %q", repo)
	}

	// 7. Device B spoofing callback for @devA must be rejected
	spoofCb, _ := json.Marshal(proto.RoomAgentCallbackRequest{
		RoomID:    roomID,
		MessageID: replyMsgID,
		AgentID:   agentAID,
		Status:    "completed",
		Content:   "spoofed",
	})
	spoofCbReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/callback", bytes.NewReader(spoofCb))
	spoofCbReq.Header.Set("X-Agent-Device-ID", devB)
	spoofCbReq.Header.Set("Authorization", "Bearer "+secretB)
	spoofCbRec := httptest.NewRecorder()
	mux.ServeHTTP(spoofCbRec, spoofCbReq)
	if spoofCbRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-device callback spoof, got %d", spoofCbRec.Code)
	}

	// 8. Device A posts final completed callback -> visible in room snapshot
	cbBody, _ := json.Marshal(proto.RoomAgentCallbackRequest{
		RoomID:      roomID,
		MessageID:   replyMsgID,
		AgentID:     agentAID,
		LocalTaskID: "TASK-ROOM-001",
		Status:      "completed",
		Content:     "定位完成：订单幂等锁超时后未释放导致偶发 500。",
	})
	cbReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/callback", bytes.NewReader(cbBody))
	cbReq.Header.Set("X-Agent-Device-ID", devA)
	cbReq.Header.Set("Authorization", "Bearer "+secretA)
	cbRec := httptest.NewRecorder()
	mux.ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusOK {
		t.Fatalf("room callback failed: %d %s", cbRec.Code, cbRec.Body.String())
	}

	detailReq := httptest.NewRequest(http.MethodGet, "/api/agent/rooms/detail?id="+roomID, nil)
	detailReq.Header.Set("Authorization", "Bearer "+tokenB)
	detailRec := httptest.NewRecorder()
	mux.ServeHTTP(detailRec, detailReq)
	var detailResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(detailRec.Body.Bytes(), &detailResp)

	foundFinal := false
	for _, m := range detailResp.Data.Messages {
		if m.ID == replyMsgID {
			if m.Status != "completed" || m.Content != "定位完成：订单幂等锁超时后未释放导致偶发 500。" {
				t.Fatalf("unexpected callback message state: %+v", m)
			}
			foundFinal = true
		}
	}
	if !foundFinal {
		t.Fatalf("expected updated callback message in room detail")
	}
	if detailResp.Data.Agents[0].LocalTaskID != "TASK-ROOM-001" {
		t.Fatalf("expected LocalTaskID persisted on RoomAgent, got %q", detailResp.Data.Agents[0].LocalTaskID)
	}

	// 9. Single-user isolation remains intact: User B cannot see devA's single-user tasks
	tasksReqB := httptest.NewRequest(http.MethodGet, "/api/agent/tasks?deviceId="+devA, nil)
	tasksReqB.Header.Set("Authorization", "Bearer "+tokenB)
	tasksRecB := httptest.NewRecorder()
	mux.ServeHTTP(tasksRecB, tasksReqB)
	if tasksRecB.Code != http.StatusNotFound && tasksRecB.Code != http.StatusForbidden {
		t.Fatalf("expected 403/404 when user B queries devA single-user tasks, got %d", tasksRecB.Code)
	}
}
