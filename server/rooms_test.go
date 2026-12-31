package server

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

	// 4. User A binds @devA without ApprovalMode -> defaults to read-only
	bindA, _ := json.Marshal(proto.BindRoomAgentRequest{
		DeviceID:    devA,
		MentionName: "devA",
		Engine:      "claude",
		RepoName:    "repo-mac-dev-a",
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
	if bindAResp.Data.Agents[0].ApprovalMode != "read-only" {
		t.Fatalf("expected room agent default read-only, got %q", bindAResp.Data.Agents[0].ApprovalMode)
	}
	agentAID := bindAResp.Data.Agents[0].ID

	// 4b. Owner A can configure ApprovalMode to "ask", and updating other fields preserves "ask"
	patchAsk, _ := json.Marshal(proto.UpdateRoomAgentRequest{AgentID: agentAID, ApprovalMode: "ask"})
	patchAskReq := httptest.NewRequest(http.MethodPatch, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(patchAsk))
	patchAskReq.Header.Set("Authorization", "Bearer "+tokenA)
	patchAskRec := httptest.NewRecorder()
	mux.ServeHTTP(patchAskRec, patchAskReq)
	if patchAskRec.Code != http.StatusOK {
		t.Fatalf("owner switch approvalMode to ask failed: %d %s", patchAskRec.Code, patchAskRec.Body.String())
	}
	var patchAskResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(patchAskRec.Body.Bytes(), &patchAskResp)
	if patchAskResp.Data.Agents[0].ApprovalMode != "ask" {
		t.Fatalf("expected room agent approvalMode 'ask', got %q", patchAskResp.Data.Agents[0].ApprovalMode)
	}

	// Updating model without approvalMode must preserve "ask"
	emptyModel := ""
	patchModel, _ := json.Marshal(proto.UpdateRoomAgentRequest{AgentID: agentAID, Model: &emptyModel})
	patchModelReq := httptest.NewRequest(http.MethodPatch, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(patchModel))
	patchModelReq.Header.Set("Authorization", "Bearer "+tokenA)
	patchModelRec := httptest.NewRecorder()
	mux.ServeHTTP(patchModelRec, patchModelReq)
	if patchModelRec.Code != http.StatusOK {
		t.Fatalf("owner patch model failed: %d %s", patchModelRec.Code, patchModelRec.Body.String())
	}
	var patchModelResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(patchModelRec.Body.Bytes(), &patchModelResp)
	if patchModelResp.Data.Agents[0].ApprovalMode != "ask" {
		t.Fatalf("expected approvalMode 'ask' preserved after model patch, got %q", patchModelResp.Data.Agents[0].ApprovalMode)
	}

	// 5. User B must NOT be able to alter User A's agent config or approvalMode
	tamperBody, _ := json.Marshal(proto.UpdateRoomAgentRequest{AgentID: agentAID, MentionName: "hacked", ApprovalMode: "auto"})
	tamperReq := httptest.NewRequest(http.MethodPatch, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(tamperBody))
	tamperReq.Header.Set("Authorization", "Bearer "+tokenB)
	tamperRec := httptest.NewRecorder()
	mux.ServeHTTP(tamperRec, tamperReq)
	if tamperRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when non-owner tries to update agent config, got %d", tamperRec.Code)
	}

	// 6. User B mentions @devA -> dispatches room_prompt action to devA with owner-configured "ask" mode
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

func TestRoomImageAttachmentSharingAndIsolation(t *testing.T) {
	srv := New(Config{
		DataDir: t.TempDir(),
		BinDir:  t.TempDir(),
	})
	defer srv.Close()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const devA = "room-img-dev-a"
	const secretA = "secret-img-a-0123456789abcdef01"
	const devB = "room-img-dev-b"
	const secretB = "secret-img-b-0123456789abcdef01"
	const devOut = "room-img-dev-out"
	const secretOut = "secret-img-out-0123456789abcdef"

	tokenA := pairTestDeviceAndSession(t, mux, devA, "Mac-A", secretA, "研发A")
	tokenB := pairTestDeviceAndSession(t, mux, devB, "Mac-B", secretB, "测试B")
	tokenOutsider := pairTestDeviceAndSession(t, mux, devOut, "Mac-Out", secretOut, "外人C")

	// A creates room, B joins and binds devB
	createBody, _ := json.Marshal(proto.CreateRoomRequest{Name: "img-room", DisplayName: "研发A"})
	createReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", bytes.NewReader(createBody))
	createReq.Header.Set("Authorization", "Bearer "+tokenA)
	createRec := httptest.NewRecorder()
	mux.ServeHTTP(createRec, createReq)
	var createResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createResp)
	roomID := createResp.Data.Room.ID
	inviteCode := createResp.Data.Room.InviteCode

	joinBody, _ := json.Marshal(proto.JoinRoomRequest{InviteCode: inviteCode, DisplayName: "测试B"})
	joinReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/join", bytes.NewReader(joinBody))
	joinReq.Header.Set("Authorization", "Bearer "+tokenB)
	joinRec := httptest.NewRecorder()
	mux.ServeHTTP(joinRec, joinReq)
	if joinRec.Code != http.StatusOK {
		t.Fatalf("join failed: %d", joinRec.Code)
	}

	bindBBody, _ := json.Marshal(proto.BindRoomAgentRequest{
		DeviceID:    devB,
		MentionName: "qaB",
		Engine:      "codex",
	})
	bindBReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(bindBBody))
	bindBReq.Header.Set("Authorization", "Bearer "+tokenB)
	bindBRec := httptest.NewRecorder()
	mux.ServeHTTP(bindBRec, bindBReq)
	if bindBRec.Code != http.StatusOK {
		t.Fatalf("bind devB failed: %d %s", bindBRec.Code, bindBRec.Body.String())
	}

	// A uploads an image
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	_ = mw.WriteField("taskId", "room_"+roomID)
	fw, _ := mw.CreateFormFile("file", "bug.png")
	_, _ = fw.Write([]byte("fake-png-bytes"))
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/agent/assets/upload", &mp)
	upReq.Header.Set("Authorization", "Bearer "+tokenA)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	mux.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("upload failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var upResp struct {
		Data proto.TaskAttachment `json:"data"`
	}
	_ = json.Unmarshal(upRec.Body.Bytes(), &upResp)
	if upResp.Data.Key == "" {
		t.Fatalf("expected non-empty uploaded asset key")
	}

	// A sends room message with image mentioning @qaB (no text needed)
	msgBody, _ := json.Marshal(proto.SendRoomMessageRequest{
		Content:     "@qaB",
		Attachments: []proto.TaskAttachment{upResp.Data},
	})
	msgReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/messages?roomId="+roomID, bytes.NewReader(msgBody))
	msgReq.Header.Set("Authorization", "Bearer "+tokenA)
	msgRec := httptest.NewRecorder()
	mux.ServeHTTP(msgRec, msgReq)
	if msgRec.Code != http.StatusOK {
		t.Fatalf("send room message with image failed: %d %s", msgRec.Code, msgRec.Body.String())
	}
	var msgResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(msgRec.Body.Bytes(), &msgResp)
	foundUserAtt := false
	for _, m := range msgResp.Data.Messages {
		if m.Kind == "user" && len(m.Attachments) == 1 && m.Attachments[0].Key == upResp.Data.Key {
			foundUserAtt = true
		}
	}
	if !foundUserAtt {
		t.Fatalf("expected room message to preserve uploaded image attachment")
	}

	// Member B session and room device devB can fetch the image; outsider C is 403
	viewURL := "/api/agent/assets/view?key=" + url.QueryEscape(upResp.Data.Key)

	viewBReq := httptest.NewRequest(http.MethodGet, viewURL, nil)
	viewBReq.Header.Set("Authorization", "Bearer "+tokenB)
	viewBRec := httptest.NewRecorder()
	mux.ServeHTTP(viewBRec, viewBReq)
	if viewBRec.Code != http.StatusOK {
		t.Fatalf("expected member B session to view room image (200), got %d", viewBRec.Code)
	}

	viewDevBReq := httptest.NewRequest(http.MethodGet, viewURL, nil)
	viewDevBReq.Header.Set("X-Agent-Device-ID", devB)
	viewDevBReq.Header.Set("Authorization", "Bearer "+secretB)
	viewDevBRec := httptest.NewRecorder()
	mux.ServeHTTP(viewDevBRec, viewDevBReq)
	if viewDevBRec.Code != http.StatusOK {
		t.Fatalf("expected room device devB to download room image (200), got %d", viewDevBRec.Code)
	}

	viewOutReq := httptest.NewRequest(http.MethodGet, viewURL, nil)
	viewOutReq.Header.Set("Authorization", "Bearer "+tokenOutsider)
	viewOutRec := httptest.NewRecorder()
	mux.ServeHTTP(viewOutRec, viewOutReq)
	if viewOutRec.Code != http.StatusForbidden {
		t.Fatalf("expected outsider C to get 403 on room image, got %d", viewOutRec.Code)
	}

	// Dispatched room_prompt command to devB carries the attachment
	hbBReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader([]byte(`{"deviceId":"`+devB+`"}`)))
	hbBReq.Header.Set("X-Agent-Device-ID", devB)
	hbBReq.Header.Set("Authorization", "Bearer "+secretB)
	hbBRec := httptest.NewRecorder()
	mux.ServeHTTP(hbBRec, hbBReq)
	var hbResp struct {
		Actions []*proto.ActionCommand `json:"actions"`
	}
	_ = json.Unmarshal(hbBRec.Body.Bytes(), &hbResp)
	if len(hbResp.Actions) != 1 || len(proto.ParseTaskAttachments(hbResp.Actions[0].Payload["attachments"])) != 1 {
		t.Fatalf("expected dispatched room_prompt to include 1 attachment, got %+v", hbResp.Actions)
	}
}

func TestRoomAgentMaxRepliesQuota(t *testing.T) {
	srv := New(Config{
		DataDir: t.TempDir(),
		BinDir:  t.TempDir(),
	})
	defer srv.Close()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const devA = "room-quota-dev-a"
	const secretA = "secret-quota-a-0123456789abcdef"
	const devB = "room-quota-dev-b"
	const secretB = "secret-quota-b-0123456789abcdef"

	tokenA := pairTestDeviceAndSession(t, mux, devA, "Mac-A", secretA, "研发A")
	tokenB := pairTestDeviceAndSession(t, mux, devB, "Mac-B", secretB, "测试B")

	createBody, _ := json.Marshal(proto.CreateRoomRequest{Name: "quota-room", DisplayName: "研发A"})
	createReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", bytes.NewReader(createBody))
	createReq.Header.Set("Authorization", "Bearer "+tokenA)
	createRec := httptest.NewRecorder()
	mux.ServeHTTP(createRec, createReq)
	var createResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createResp)
	roomID := createResp.Data.Room.ID

	joinBody, _ := json.Marshal(proto.JoinRoomRequest{InviteCode: createResp.Data.Room.InviteCode, DisplayName: "测试B"})
	joinReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/join", bytes.NewReader(joinBody))
	joinReq.Header.Set("Authorization", "Bearer "+tokenB)
	joinRec := httptest.NewRecorder()
	mux.ServeHTTP(joinRec, joinReq)

	// A binds @devA with MaxReplies = 2
	bindBody, _ := json.Marshal(proto.BindRoomAgentRequest{
		DeviceID:    devA,
		MentionName: "devA",
		Engine:      "claude",
		MaxReplies:  2,
	})
	bindReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(bindBody))
	bindReq.Header.Set("Authorization", "Bearer "+tokenA)
	bindRec := httptest.NewRecorder()
	mux.ServeHTTP(bindRec, bindReq)
	var bindResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(bindRec.Body.Bytes(), &bindResp)
	agentID := bindResp.Data.Agents[0].ID

	// Owner A sees their own MaxReplies; join system message must NOT leak the personal limit.
	if bindResp.Data.Agents[0].MaxReplies != 2 {
		t.Fatalf("expected owner to see maxReplies=2, got %d", bindResp.Data.Agents[0].MaxReplies)
	}
	for _, m := range bindResp.Data.Messages {
		if m.Kind == "system" && strings.Contains(m.Content, "限回复") {
			t.Fatalf("system join message must not expose personal reply limit, got %q", m.Content)
		}
	}

	getDetail := func(token string) proto.RoomSnapshot {
		req := httptest.NewRequest(http.MethodGet, "/api/agent/rooms/detail?id="+roomID, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("get room detail failed: %d %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Data proto.RoomSnapshot `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Data
	}

	// Non-owner B must NOT see A's personal MaxReplies or ReplyCount.
	if bSnap := getDetail(tokenB); bSnap.Agents[0].MaxReplies != 0 || bSnap.Agents[0].ReplyCount != 0 {
		t.Fatalf("expected non-owner to see redacted quota (0/0), got %d/%d", bSnap.Agents[0].ReplyCount, bSnap.Agents[0].MaxReplies)
	}

	sendMention := func(text string) proto.RoomSnapshot {
		body, _ := json.Marshal(proto.SendRoomMessageRequest{Content: text})
		req := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/messages?roomId="+roomID, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tokenB)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("send room message failed: %d %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Data proto.RoomSnapshot `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Data
	}

	var pendingAcks []proto.ActionACK
	pullActions := func() []*proto.ActionCommand {
		hbBody, _ := json.Marshal(proto.HeartbeatRequest{
			DeviceID:         devA,
			CompletedActions: pendingAcks,
		})
		hbReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbBody))
		hbReq.Header.Set("X-Agent-Device-ID", devA)
		hbReq.Header.Set("Authorization", "Bearer "+secretA)
		hbRec := httptest.NewRecorder()
		mux.ServeHTTP(hbRec, hbReq)
		var out struct {
			Actions []*proto.ActionCommand `json:"actions"`
		}
		_ = json.Unmarshal(hbRec.Body.Bytes(), &out)
		pendingAcks = nil
		for _, a := range out.Actions {
			pendingAcks = append(pendingAcks, proto.ActionACK{ID: a.ID, Status: "ACKED"})
		}
		return out.Actions
	}

	snap1 := sendMention("@devA 第1次")
	if snap1.Agents[0].ReplyCount != 0 || snap1.Agents[0].MaxReplies != 0 {
		t.Fatalf("expected non-owner snapshot to hide quota, got %d/%d", snap1.Agents[0].ReplyCount, snap1.Agents[0].MaxReplies)
	}
	if aSnap := getDetail(tokenA); aSnap.Agents[0].ReplyCount != 1 {
		t.Fatalf("expected owner to see replyCount=1, got %d", aSnap.Agents[0].ReplyCount)
	}
	snap2 := sendMention("@devA 第2次")
	if snap2.Agents[0].ReplyCount != 0 || snap2.Agents[0].MaxReplies != 0 {
		t.Fatalf("expected non-owner snapshot to hide quota, got %d/%d", snap2.Agents[0].ReplyCount, snap2.Agents[0].MaxReplies)
	}
	if aSnap := getDetail(tokenA); aSnap.Agents[0].ReplyCount != 2 {
		t.Fatalf("expected owner to see replyCount=2, got %d", aSnap.Agents[0].ReplyCount)
	}
	if got := pullActions(); len(got) != 2 {
		t.Fatalf("expected 2 dispatched actions, got %d", len(got))
	}

	// 3rd request exceeds MaxReplies=2 -> must NOT dispatch to devA and returns expected error
	snap3 := sendMention("@devA 第3次")
	if aSnap := getDetail(tokenA); aSnap.Agents[0].ReplyCount != 2 {
		t.Fatalf("expected owner replyCount to remain capped at 2, got %d", aSnap.Agents[0].ReplyCount)
	}
	lastMsg := snap3.Messages[len(snap3.Messages)-1]
	if lastMsg.Status != "failed" || lastMsg.Error == "" {
		t.Fatalf("expected failed quota message on 3rd mention, got %+v", lastMsg)
	}
	if got := pullActions(); len(got) != 0 {
		t.Fatalf("expected 0 dispatched actions after quota exhausted, got %d", len(got))
	}

	// Non-owner B cannot reset or raise quota (403)
	spoofPatch, _ := json.Marshal(proto.UpdateRoomAgentRequest{AgentID: agentID, ResetReplyCount: true})
	spoofReq := httptest.NewRequest(http.MethodPatch, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(spoofPatch))
	spoofReq.Header.Set("Authorization", "Bearer "+tokenB)
	spoofRec := httptest.NewRecorder()
	mux.ServeHTTP(spoofRec, spoofReq)
	if spoofRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when non-owner tries to reset reply count, got %d", spoofRec.Code)
	}

	// Owner A resets reply count -> 4th mention dispatches cleanly
	resetPatch, _ := json.Marshal(proto.UpdateRoomAgentRequest{AgentID: agentID, ResetReplyCount: true})
	resetReq := httptest.NewRequest(http.MethodPatch, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(resetPatch))
	resetReq.Header.Set("Authorization", "Bearer "+tokenA)
	resetRec := httptest.NewRecorder()
	mux.ServeHTTP(resetRec, resetReq)
	if resetRec.Code != http.StatusOK {
		t.Fatalf("owner reset failed: %d %s", resetRec.Code, resetRec.Body.String())
	}
	_ = sendMention("@devA 第4次")
	if aSnap := getDetail(tokenA); aSnap.Agents[0].ReplyCount != 1 {
		t.Fatalf("expected owner replyCount=1 after reset + 1st new reply, got %d", aSnap.Agents[0].ReplyCount)
	}
	if got := pullActions(); len(got) != 1 {
		t.Fatalf("expected 1 dispatched action after reset, got %d", len(got))
	}
}

func TestCascadingCleanupOnRoomDissolveSessionLogoutAndDeviceRevoke(t *testing.T) {
	dataDir := t.TempDir()
	const devAdmin = "cleanup-dev-admin"
	const secretAdmin = "secret-cleanup-admin-0123456789"
	const devB = "cleanup-dev-b"
	const secretB = "secret-cleanup-b-0123456789ab"

	srv := New(Config{
		DataDir:        dataDir,
		BinDir:         t.TempDir(),
		AdminDeviceIDs: []string{devAdmin},
	})
	defer srv.Close()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	tokenAdmin := pairTestDeviceAndSession(t, mux, devAdmin, "Admin-Mac", secretAdmin, "管理员")
	tokenB := pairTestDeviceAndSession(t, mux, devB, "Mac-B", secretB, "研发B")
	sessBID, _, _ := strings.Cut(tokenB, ".")

	// Helper to wait briefly for async asset deletion goroutines
	waitUntilRemoved := func(path string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(path); os.IsNotExist(err) {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be deleted, still exists (err=%v)", path, err)
		}
	}

	// 1. User B populates prefs, watched project, and webpush subscription
	if _, err := srv.broker.MergeSessionPrefs(sessBID, map[string]any{"theme": "dark"}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.broker.updateSessionProject(sessBID, "repo-b", true); err != nil {
		t.Fatal(err)
	}
	uaPriv, _ := ecdh.P256().GenerateKey(rand.Reader)
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)
	if err := srv.webpush.UpsertSubscription(webPushSubscription{
		Endpoint:  "https://push.example.com/sub-b",
		SessionID: sessBID,
		P256dh:    base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
		Auth:      base64.RawURLEncoding.EncodeToString(authSecret),
	}); err != nil {
		t.Fatal(err)
	}

	// 2. User B creates a room, uploads a room image, sends a room message, and binds @devB
	createBody, _ := json.Marshal(proto.CreateRoomRequest{Name: "solo-room", DisplayName: "研发B"})
	createReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", bytes.NewReader(createBody))
	createReq.Header.Set("Authorization", "Bearer "+tokenB)
	createRec := httptest.NewRecorder()
	mux.ServeHTTP(createRec, createReq)
	var createResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createResp)
	roomID := createResp.Data.Room.ID

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	_ = mw.WriteField("taskId", "room_"+roomID)
	fw, _ := mw.CreateFormFile("file", "room-shot.png")
	_, _ = fw.Write([]byte("png-data"))
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/agent/assets/upload", &mp)
	upReq.Header.Set("Authorization", "Bearer "+tokenB)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	mux.ServeHTTP(upRec, upReq)
	var upResp struct {
		Data proto.TaskAttachment `json:"data"`
	}
	_ = json.Unmarshal(upRec.Body.Bytes(), &upResp)
	roomAssetDiskPath := filepath.Join(dataDir, "agent_assets", filepath.FromSlash(upResp.Data.Key))
	if _, err := os.Stat(roomAssetDiskPath); err != nil {
		t.Fatalf("expected room asset file at %s: %v", roomAssetDiskPath, err)
	}

	msgBody, _ := json.Marshal(proto.SendRoomMessageRequest{
		Content:     "截图如下",
		Attachments: []proto.TaskAttachment{upResp.Data},
	})
	msgReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/messages?roomId="+roomID, bytes.NewReader(msgBody))
	msgReq.Header.Set("Authorization", "Bearer "+tokenB)
	msgRec := httptest.NewRecorder()
	mux.ServeHTTP(msgRec, msgReq)
	if msgRec.Code != http.StatusOK {
		t.Fatalf("send room message failed: %d %s", msgRec.Code, msgRec.Body.String())
	}

	// 3. User B logs out -> must dissolve solo-room, delete room asset on disk, prefs, projects, and push sub
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/agent/session/logout", nil)
	logoutReq.Header.Set("Authorization", "Bearer "+tokenB)
	logoutRec := httptest.NewRecorder()
	mux.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("logout failed: %d", logoutRec.Code)
	}

	waitUntilRemoved(roomAssetDiskPath)
	if prefs := srv.broker.GetSessionPrefs(sessBID); len(prefs) != 0 {
		t.Fatalf("expected prefs cleared after logout, got %+v", prefs)
	}
	if projs := srv.broker.GetSessionProjects(sessBID); len(projs) != 0 {
		t.Fatalf("expected session projects cleared after logout, got %+v", projs)
	}
	if subs := srv.webpush.ListSubscriptions(sessBID); len(subs) != 0 {
		t.Fatalf("expected webpush subscriptions cleared after logout, got %+v", subs)
	}
	if _, err := srv.broker.sqlite.getRoomByID(roomID); err == nil {
		t.Fatalf("expected single-member room %s to be dissolved on session logout", roomID)
	}

	// 4. Re-pair User B, upload a single-user task asset, join Admin's room, then Admin revokes devB
	tokenB2 := pairTestDeviceAndSession(t, mux, devB, "Mac-B", secretB, "研发B-2")
	sessB2ID, _, _ := strings.Cut(tokenB2, ".")

	var mp2 bytes.Buffer
	mw2 := multipart.NewWriter(&mp2)
	_ = mw2.WriteField("taskId", "TASK-DEVB-1")
	fw2, _ := mw2.CreateFormFile("file", "task-shot.png")
	_, _ = fw2.Write([]byte("task-png"))
	_ = mw2.Close()

	upTaskReq := httptest.NewRequest(http.MethodPost, "/api/agent/assets/upload", &mp2)
	upTaskReq.Header.Set("Authorization", "Bearer "+tokenB2)
	upTaskReq.Header.Set("Content-Type", mw2.FormDataContentType())
	upTaskRec := httptest.NewRecorder()
	mux.ServeHTTP(upTaskRec, upTaskReq)
	var upTaskResp struct {
		Data proto.TaskAttachment `json:"data"`
	}
	_ = json.Unmarshal(upTaskRec.Body.Bytes(), &upTaskResp)
	taskAssetDiskPath := filepath.Join(dataDir, "agent_assets", filepath.FromSlash(upTaskResp.Data.Key))

	// Register task on devB and bind devB in Admin's room
	hbBody, _ := json.Marshal(proto.HeartbeatRequest{
		DeviceID: devB,
		Hostname: "Mac-B",
		Tasks:    []*proto.Task{{ID: "TASK-DEVB-1", Title: "Test"}},
	})
	hbReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbBody))
	hbReq.Header.Set("X-Agent-Device-ID", devB)
	hbReq.Header.Set("Authorization", "Bearer "+secretB)
	hbRec := httptest.NewRecorder()
	mux.ServeHTTP(hbRec, hbReq)

	createAdminRoomBody, _ := json.Marshal(proto.CreateRoomRequest{Name: "team-room", DisplayName: "管理员"})
	carReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", bytes.NewReader(createAdminRoomBody))
	carReq.Header.Set("Authorization", "Bearer "+tokenAdmin)
	carRec := httptest.NewRecorder()
	mux.ServeHTTP(carRec, carReq)
	var carResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(carRec.Body.Bytes(), &carResp)
	teamRoomID := carResp.Data.Room.ID

	joinBody, _ := json.Marshal(proto.JoinRoomRequest{InviteCode: carResp.Data.Room.InviteCode, DisplayName: "研发B"})
	joinReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/join", bytes.NewReader(joinBody))
	joinReq.Header.Set("Authorization", "Bearer "+tokenB2)
	mux.ServeHTTP(httptest.NewRecorder(), joinReq)

	bindBBody, _ := json.Marshal(proto.BindRoomAgentRequest{DeviceID: devB, MentionName: "devB", Engine: "claude"})
	bindBReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/agents?roomId="+teamRoomID, bytes.NewReader(bindBBody))
	bindBReq.Header.Set("Authorization", "Bearer "+tokenB2)
	mux.ServeHTTP(httptest.NewRecorder(), bindBReq)

	// Admin revokes devB -> must wipe devB's task assets, orphaned sessionB2, its room membership & agent
	kickBody, _ := json.Marshal(proto.AdminRevokeDeviceRequest{DeviceID: devB})
	kickReq := httptest.NewRequest(http.MethodPost, "/api/agent/admin/devices/revoke", bytes.NewReader(kickBody))
	kickReq.Header.Set("Authorization", "Bearer "+tokenAdmin)
	kickRec := httptest.NewRecorder()
	mux.ServeHTTP(kickRec, kickReq)
	if kickRec.Code != http.StatusOK {
		t.Fatalf("admin revoke failed: %d %s", kickRec.Code, kickRec.Body.String())
	}

	waitUntilRemoved(taskAssetDiskPath)
	if m, _ := srv.broker.sqlite.getRoomMember(teamRoomID, sessB2ID); m != nil {
		t.Fatalf("expected orphaned session %s removed from team room", sessB2ID)
	}
	if ags, _ := srv.broker.sqlite.listRoomAgents(teamRoomID); len(ags) != 0 {
		t.Fatalf("expected devB room agents deleted, got %+v", ags)
	}
}

func TestDissolveRoomOwnerAndAdminPermissions(t *testing.T) {
	dataDir := t.TempDir()
	const devOwner = "dissolve-dev-owner"
	const secretOwner = "secret-dissolve-owner-0123456789"
	const devMember = "dissolve-dev-member"
	const secretMember = "secret-dissolve-member-0123456789"
	const devAdmin = "dissolve-dev-admin"
	const secretAdmin = "secret-dissolve-admin-0123456789"

	assetStore := NewLocalAssetStore(filepath.Join(dataDir, "agent_assets"))
	srv := New(Config{
		DataDir:        dataDir,
		BinDir:         t.TempDir(),
		AssetStore:     assetStore,
		EnrollMode:     "open",
		AdminDeviceIDs: []string{devAdmin},
	})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	tokenOwner := pairTestDeviceAndSession(t, mux, devOwner, "Owner-Mac", secretOwner, "群主")
	tokenMember := pairTestDeviceAndSession(t, mux, devMember, "Member-Mac", secretMember, "普通成员")
	tokenAdmin := pairTestDeviceAndSession(t, mux, devAdmin, "Admin-Mac", secretAdmin, "管理员")

	// 1. Create room by Owner and join by Member
	createBody, _ := json.Marshal(proto.CreateRoomRequest{Name: "dissolve-test-1", DisplayName: "群主"})
	createReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", bytes.NewReader(createBody))
	createReq.Header.Set("Authorization", "Bearer "+tokenOwner)
	createRec := httptest.NewRecorder()
	mux.ServeHTTP(createRec, createReq)
	var snapResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &snapResp)
	room1ID := snapResp.Data.Room.ID

	joinBody, _ := json.Marshal(proto.JoinRoomRequest{InviteCode: snapResp.Data.Room.InviteCode, DisplayName: "成员B"})
	joinReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/join", bytes.NewReader(joinBody))
	joinReq.Header.Set("Authorization", "Bearer "+tokenMember)
	mux.ServeHTTP(httptest.NewRecorder(), joinReq)

	// Upload asset in room1
	upBuf := &bytes.Buffer{}
	mw := multipart.NewWriter(upBuf)
	mw.WriteField("taskId", "room_"+room1ID)
	part, _ := mw.CreateFormFile("file", "note.png")
	_, _ = part.Write([]byte("png-1"))
	_ = mw.Close()
	upReq := httptest.NewRequest(http.MethodPost, "/api/agent/assets/upload", upBuf)
	upReq.Header.Set("Authorization", "Bearer "+tokenOwner)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	mux.ServeHTTP(upRec, upReq)
	var upResp struct {
		Data struct {
			Key string `json:"key"`
		} `json:"data"`
	}
	_ = json.Unmarshal(upRec.Body.Bytes(), &upResp)
	room1AssetPath := filepath.Join(assetStore.RootDir, filepath.FromSlash(upResp.Data.Key))

	sendBody, _ := json.Marshal(proto.SendRoomMessageRequest{
		Content:     "图片",
		Attachments: []proto.TaskAttachment{{Name: "note.png", Key: upResp.Data.Key}},
	})
	sendReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/messages?roomId="+room1ID, bytes.NewReader(sendBody))
	sendReq.Header.Set("Authorization", "Bearer "+tokenOwner)
	mux.ServeHTTP(httptest.NewRecorder(), sendReq)

	// 2. Non-owner, non-admin member must receive 403 Forbidden
	forbidReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/dissolve?roomId="+room1ID, nil)
	forbidReq.Header.Set("Authorization", "Bearer "+tokenMember)
	forbidRec := httptest.NewRecorder()
	mux.ServeHTTP(forbidRec, forbidReq)
	if forbidRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-owner non-admin member, got %d %s", forbidRec.Code, forbidRec.Body.String())
	}

	// 3. Owner dissolves room1 -> 200 OK and cascades room + asset cleanup
	_, revokedCh, unsub := srv.broker.SubscribeRoom(room1ID, "any-sess")
	defer unsub()

	okReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/dissolve?roomId="+room1ID, nil)
	okReq.Header.Set("Authorization", "Bearer "+tokenOwner)
	okRec := httptest.NewRecorder()
	mux.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for owner dissolve, got %d %s", okRec.Code, okRec.Body.String())
	}
	select {
	case <-revokedCh:
	case <-time.After(time.Second):
		t.Fatal("expected room SSE revoked on dissolve")
	}
	if _, err := srv.broker.sqlite.getRoomByID(room1ID); !errors.Is(err, errRoomNotFound) {
		t.Fatalf("expected room1 deleted, got err=%v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(room1AssetPath); os.IsNotExist(err) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(room1AssetPath); !os.IsNotExist(err) {
		t.Fatalf("expected room1 asset deleted after dissolve: %s", room1AssetPath)
	}

	// 4. Server admin can dissolve a room created by another user
	create2Body, _ := json.Marshal(proto.CreateRoomRequest{Name: "dissolve-test-2", DisplayName: "普通成员"})
	create2Req := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", bytes.NewReader(create2Body))
	create2Req.Header.Set("Authorization", "Bearer "+tokenMember)
	create2Rec := httptest.NewRecorder()
	mux.ServeHTTP(create2Rec, create2Req)
	var snap2Resp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(create2Rec.Body.Bytes(), &snap2Resp)
	room2ID := snap2Resp.Data.Room.ID

	adminDissolveReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/dissolve?roomId="+room2ID, nil)
	adminDissolveReq.Header.Set("Authorization", "Bearer "+tokenAdmin)
	adminDissolveRec := httptest.NewRecorder()
	mux.ServeHTTP(adminDissolveRec, adminDissolveReq)
	if adminDissolveRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for server admin dissolve, got %d %s", adminDissolveRec.Code, adminDissolveRec.Body.String())
	}
	if _, err := srv.broker.sqlite.getRoomByID(room2ID); !errors.Is(err, errRoomNotFound) {
		t.Fatalf("expected room2 deleted by admin, got err=%v", err)
	}
}

func TestRoomSyncAcrossOwnerPeerSessionsAndShareIsolation(t *testing.T) {
	srv := New(Config{
		DataDir: t.TempDir(),
		BinDir:  t.TempDir(),
	})
	defer srv.Close()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const devOwner = "sync-dev-owner"
	const secretOwner = "secret-sync-owner-0123456789abcdef"

	// 1. Desktop pairs as owner
	tokenDesktop := pairTestDeviceAndSession(t, mux, devOwner, "My-Mac", secretOwner, "Mac桌面端")
	desktopSessID, _, _ := strings.Cut(tokenDesktop, ".")

	// 2. Desktop creates a room, uploads an image, sends a message, and binds @myBot
	createBody, _ := json.Marshal(proto.CreateRoomRequest{Name: "多端同步测试群", DisplayName: "我"})
	createReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", bytes.NewReader(createBody))
	createReq.Header.Set("Authorization", "Bearer "+tokenDesktop)
	createRec := httptest.NewRecorder()
	mux.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusOK {
		t.Fatalf("desktop create room failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var createResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createResp)
	roomID := createResp.Data.Room.ID
	inviteCode := createResp.Data.Room.InviteCode

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	_ = mw.WriteField("taskId", "room_"+roomID)
	fw, _ := mw.CreateFormFile("file", "sync.png")
	_, _ = fw.Write([]byte("sync-png-bytes"))
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/agent/assets/upload", &mp)
	upReq.Header.Set("Authorization", "Bearer "+tokenDesktop)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	mux.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("desktop upload failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var upResp struct {
		Data proto.TaskAttachment `json:"data"`
	}
	_ = json.Unmarshal(upRec.Body.Bytes(), &upResp)

	msgBody, _ := json.Marshal(proto.SendRoomMessageRequest{
		Content:     "桌面端发图",
		Attachments: []proto.TaskAttachment{upResp.Data},
	})
	msgReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/messages?roomId="+roomID, bytes.NewReader(msgBody))
	msgReq.Header.Set("Authorization", "Bearer "+tokenDesktop)
	msgRec := httptest.NewRecorder()
	mux.ServeHTTP(msgRec, msgReq)
	if msgRec.Code != http.StatusOK {
		t.Fatalf("desktop send message failed: %d %s", msgRec.Code, msgRec.Body.String())
	}

	bindBody, _ := json.Marshal(proto.BindRoomAgentRequest{
		DeviceID:    devOwner,
		MentionName: "myBot",
		Engine:      "codex",
		MaxReplies:  5,
	})
	bindReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(bindBody))
	bindReq.Header.Set("Authorization", "Bearer "+tokenDesktop)
	bindRec := httptest.NewRecorder()
	mux.ServeHTTP(bindRec, bindReq)
	if bindRec.Code != http.StatusOK {
		t.Fatalf("desktop bind agent failed: %d %s", bindRec.Code, bindRec.Body.String())
	}
	var bindResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(bindRec.Body.Bytes(), &bindResp)
	agentID := bindResp.Data.Agents[0].ID

	// 3. Mobile pairs as owner to the same device
	tokenMobile := pairTestDeviceAndSession(t, mux, devOwner, "My-Mac", secretOwner, "iPhone手机端")

	// 4. Restricted share session pairs to the same device
	shareStartBody, _ := json.Marshal(proto.PairStartRequest{
		DeviceID: devOwner,
		Hostname: "My-Mac",
		ShareGrant: &proto.DeviceGrant{
			Role:            "share",
			ApprovalCeiling: "read-only",
		},
	})
	shareStartReq := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", bytes.NewReader(shareStartBody))
	shareStartReq.Header.Set("X-Agent-Device-ID", devOwner)
	shareStartReq.Header.Set("Authorization", "Bearer "+secretOwner)
	shareStartRec := httptest.NewRecorder()
	mux.ServeHTTP(shareStartRec, shareStartReq)
	if shareStartRec.Code != http.StatusOK {
		t.Fatalf("share pair start failed: %d %s", shareStartRec.Code, shareStartRec.Body.String())
	}
	var shareStartResp struct {
		Data proto.PairStartResponse `json:"data"`
	}
	_ = json.Unmarshal(shareStartRec.Body.Bytes(), &shareStartResp)

	shareConfirmBody, _ := json.Marshal(proto.PairConfirmRequest{Code: shareStartResp.Data.Code, Label: "受限分享端"})
	shareConfirmReq := httptest.NewRequest(http.MethodPost, "/api/agent/pair/confirm", bytes.NewReader(shareConfirmBody))
	shareConfirmRec := httptest.NewRecorder()
	mux.ServeHTTP(shareConfirmRec, shareConfirmReq)
	if shareConfirmRec.Code != http.StatusOK {
		t.Fatalf("share pair confirm failed: %d %s", shareConfirmRec.Code, shareConfirmRec.Body.String())
	}
	var shareConfirmResp struct {
		Data proto.PairConfirmResponse `json:"data"`
	}
	_ = json.Unmarshal(shareConfirmRec.Body.Bytes(), &shareConfirmResp)
	tokenShare := shareConfirmResp.Data.SessionToken

	// 5. Mobile sees the room in GET /api/agent/rooms automatically
	listReq := httptest.NewRequest(http.MethodGet, "/api/agent/rooms", nil)
	listReq.Header.Set("Authorization", "Bearer "+tokenMobile)
	listRec := httptest.NewRecorder()
	mux.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("mobile list rooms failed: %d %s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Data struct {
			Rooms []proto.RoomSummary `json:"rooms"`
		} `json:"data"`
	}
	_ = json.Unmarshal(listRec.Body.Bytes(), &listResp)
	if len(listResp.Data.Rooms) != 1 || listResp.Data.Rooms[0].Room.ID != roomID || listResp.Data.Rooms[0].MyRole != "owner" {
		t.Fatalf("expected mobile to see synced owner room %s, got %+v", roomID, listResp.Data.Rooms)
	}

	// 6. Mobile gets canonical MySessionID & normalized OwnerSessionID + unredacted MaxReplies
	detailReq := httptest.NewRequest(http.MethodGet, "/api/agent/rooms/detail?id="+roomID, nil)
	detailReq.Header.Set("Authorization", "Bearer "+tokenMobile)
	detailRec := httptest.NewRecorder()
	mux.ServeHTTP(detailRec, detailReq)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("mobile room detail failed: %d %s", detailRec.Code, detailRec.Body.String())
	}
	var detailResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(detailRec.Body.Bytes(), &detailResp)
	if detailResp.Data.MySessionID != desktopSessID || detailResp.Data.MyRole != "owner" {
		t.Fatalf("expected canonical MySessionID=%s MyRole=owner, got %q / %q", desktopSessID, detailResp.Data.MySessionID, detailResp.Data.MyRole)
	}
	if len(detailResp.Data.Agents) != 1 || detailResp.Data.Agents[0].OwnerSessionID != desktopSessID || detailResp.Data.Agents[0].MaxReplies != 5 {
		t.Fatalf("expected mobile to see normalized owner agent with maxReplies=5, got %+v", detailResp.Data.Agents)
	}

	// 7. Mobile can view room image asset
	viewURL := "/api/agent/assets/view?key=" + url.QueryEscape(upResp.Data.Key)
	viewMobileReq := httptest.NewRequest(http.MethodGet, viewURL, nil)
	viewMobileReq.Header.Set("Authorization", "Bearer "+tokenMobile)
	viewMobileRec := httptest.NewRecorder()
	mux.ServeHTTP(viewMobileRec, viewMobileReq)
	if viewMobileRec.Code != http.StatusOK {
		t.Fatalf("expected mobile to view room image (200), got %d", viewMobileRec.Code)
	}

	// 8. Mobile joining via invite code reuses existing member row instead of duplicating
	joinBody, _ := json.Marshal(proto.JoinRoomRequest{InviteCode: inviteCode})
	joinReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/join", bytes.NewReader(joinBody))
	joinReq.Header.Set("Authorization", "Bearer "+tokenMobile)
	joinRec := httptest.NewRecorder()
	mux.ServeHTTP(joinRec, joinReq)
	if joinRec.Code != http.StatusOK {
		t.Fatalf("mobile join failed: %d %s", joinRec.Code, joinRec.Body.String())
	}
	var joinResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(joinRec.Body.Bytes(), &joinResp)
	if len(joinResp.Data.Members) != 1 {
		t.Fatalf("expected no duplicate member row when mobile joins existing room, got %d members", len(joinResp.Data.Members))
	}

	// 9. Mobile can PATCH agent bound on desktop and send messages
	patchBody, _ := json.Marshal(proto.UpdateRoomAgentRequest{AgentID: agentID, ApprovalMode: "ask"})
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(patchBody))
	patchReq.Header.Set("Authorization", "Bearer "+tokenMobile)
	patchRec := httptest.NewRecorder()
	mux.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("mobile patch agent failed: %d %s", patchRec.Code, patchRec.Body.String())
	}

	mMsgBody, _ := json.Marshal(proto.SendRoomMessageRequest{Content: "手机端发消息"})
	mMsgReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/messages?roomId="+roomID, bytes.NewReader(mMsgBody))
	mMsgReq.Header.Set("Authorization", "Bearer "+tokenMobile)
	mMsgRec := httptest.NewRecorder()
	mux.ServeHTTP(mMsgRec, mMsgReq)
	if mMsgRec.Code != http.StatusOK {
		t.Fatalf("mobile send message failed: %d %s", mMsgRec.Code, mMsgRec.Body.String())
	}

	// 10. Restricted share session must NOT inherit owner rooms, detail, asset, or dissolve permission
	shareListReq := httptest.NewRequest(http.MethodGet, "/api/agent/rooms", nil)
	shareListReq.Header.Set("Authorization", "Bearer "+tokenShare)
	shareListRec := httptest.NewRecorder()
	mux.ServeHTTP(shareListRec, shareListReq)
	var shareListResp struct {
		Data struct {
			Rooms []proto.RoomSummary `json:"rooms"`
		} `json:"data"`
	}
	_ = json.Unmarshal(shareListRec.Body.Bytes(), &shareListResp)
	if len(shareListResp.Data.Rooms) != 0 {
		t.Fatalf("expected share session to see 0 rooms, got %d", len(shareListResp.Data.Rooms))
	}

	shareDetailReq := httptest.NewRequest(http.MethodGet, "/api/agent/rooms/detail?id="+roomID, nil)
	shareDetailReq.Header.Set("Authorization", "Bearer "+tokenShare)
	shareDetailRec := httptest.NewRecorder()
	mux.ServeHTTP(shareDetailRec, shareDetailReq)
	if shareDetailRec.Code != http.StatusForbidden {
		t.Fatalf("expected share session 403 on room detail, got %d", shareDetailRec.Code)
	}

	shareViewReq := httptest.NewRequest(http.MethodGet, viewURL, nil)
	shareViewReq.Header.Set("Authorization", "Bearer "+tokenShare)
	shareViewRec := httptest.NewRecorder()
	mux.ServeHTTP(shareViewRec, shareViewReq)
	if shareViewRec.Code != http.StatusForbidden {
		t.Fatalf("expected share session 403 on room asset view, got %d", shareViewRec.Code)
	}

	shareDissolveReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/dissolve?roomId="+roomID, nil)
	shareDissolveReq.Header.Set("Authorization", "Bearer "+tokenShare)
	shareDissolveRec := httptest.NewRecorder()
	mux.ServeHTTP(shareDissolveRec, shareDissolveReq)
	if shareDissolveRec.Code != http.StatusForbidden {
		t.Fatalf("expected share session 403 on room dissolve, got %d", shareDissolveRec.Code)
	}

	// 11. Mobile owner peer can dissolve the room created on desktop
	dissolveReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/dissolve?roomId="+roomID, nil)
	dissolveReq.Header.Set("Authorization", "Bearer "+tokenMobile)
	dissolveRec := httptest.NewRecorder()
	mux.ServeHTTP(dissolveRec, dissolveReq)
	if dissolveRec.Code != http.StatusOK {
		t.Fatalf("expected mobile owner peer to dissolve room (200), got %d %s", dissolveRec.Code, dissolveRec.Body.String())
	}
	if _, err := srv.broker.sqlite.getRoomByID(roomID); !errors.Is(err, errRoomNotFound) {
		t.Fatalf("expected room deleted after mobile dissolve, got err=%v", err)
	}
}

func TestRoomCallbackLiveProgressUpdateAndOverwrite(t *testing.T) {
	srv := New(Config{
		DataDir: t.TempDir(),
		BinDir:  t.TempDir(),
	})
	defer srv.Close()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const devA = "live-log-dev-a"
	const secretA = "secret-live-log-0123456789abcdef"

	tokenA := pairTestDeviceAndSession(t, mux, devA, "Mac-A", secretA, "研发A")

	createBody, _ := json.Marshal(proto.CreateRoomRequest{Name: "live-log-room", DisplayName: "研发A"})
	createReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", bytes.NewReader(createBody))
	createReq.Header.Set("Authorization", "Bearer "+tokenA)
	createRec := httptest.NewRecorder()
	mux.ServeHTTP(createRec, createReq)
	var createResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createResp)
	roomID := createResp.Data.Room.ID

	bindBody, _ := json.Marshal(proto.BindRoomAgentRequest{
		DeviceID:    devA,
		MentionName: "codexA",
		Engine:      "codex",
	})
	bindReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(bindBody))
	bindReq.Header.Set("Authorization", "Bearer "+tokenA)
	bindRec := httptest.NewRecorder()
	mux.ServeHTTP(bindRec, bindReq)
	var bindResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(bindRec.Body.Bytes(), &bindResp)
	agentID := bindResp.Data.Agents[0].ID

	msgBody, _ := json.Marshal(proto.SendRoomMessageRequest{Content: "@codexA 查一下状态"})
	msgReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/messages?roomId="+roomID, bytes.NewReader(msgBody))
	msgReq.Header.Set("Authorization", "Bearer "+tokenA)
	msgRec := httptest.NewRecorder()
	mux.ServeHTTP(msgRec, msgReq)
	var msgResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(msgRec.Body.Bytes(), &msgResp)
	var replyMsgID string
	for _, m := range msgResp.Data.Messages {
		if m.Kind == "agent_reply" {
			replyMsgID = m.ID
		}
	}
	if replyMsgID == "" {
		t.Fatal("expected agent_reply placeholder message")
	}

	postCallback := func(status, content, errMsg string) {
		t.Helper()
		cbBody, _ := json.Marshal(proto.RoomAgentCallbackRequest{
			RoomID:    roomID,
			MessageID: replyMsgID,
			AgentID:   agentID,
			Status:    status,
			Content:   content,
			Error:     errMsg,
		})
		cbReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/callback", bytes.NewReader(cbBody))
		cbReq.Header.Set("X-Agent-Device-ID", devA)
		cbReq.Header.Set("Authorization", "Bearer "+secretA)
		cbRec := httptest.NewRecorder()
		mux.ServeHTTP(cbRec, cbReq)
		if cbRec.Code != http.StatusOK {
			t.Fatalf("callback(%s) failed: %d %s", status, cbRec.Code, cbRec.Body.String())
		}
	}

	// 1. Running callback persists live progress snippet
	postCallback("running", "正在调用工具: grep_search", "")
	m1, _ := srv.broker.sqlite.getRoomMessage(roomID, replyMsgID)
	if m1.Status != "running" || m1.Content != "正在调用工具: grep_search" {
		t.Fatalf("expected live progress stored while running, got status=%q content=%q", m1.Status, m1.Content)
	}

	// 2. Subsequent running callback with empty content preserves previous progress
	postCallback("running", "", "")
	m2, _ := srv.broker.sqlite.getRoomMessage(roomID, replyMsgID)
	if m2.Content != "正在调用工具: grep_search" {
		t.Fatalf("expected empty running callback to preserve previous progress, got %q", m2.Content)
	}

	// 3. Completed callback overwrites progress with final reply
	postCallback("completed", "一切正常。", "")
	m3, _ := srv.broker.sqlite.getRoomMessage(roomID, replyMsgID)
	if m3.Status != "completed" || m3.Content != "一切正常。" {
		t.Fatalf("expected final reply to overwrite progress, got status=%q content=%q", m3.Status, m3.Content)
	}
}

func TestRoomAgentHandoffMentionsAndGuardrails(t *testing.T) {
	srv := New(Config{
		DataDir: t.TempDir(),
		BinDir:  t.TempDir(),
	})
	defer srv.Close()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const dev = "handoff-dev-1"
	const secret = "secret-handoff-0123456789abcdef01"
	token := pairTestDeviceAndSession(t, mux, dev, "Mac-Handoff", secret, "成员K")

	createBody, _ := json.Marshal(proto.CreateRoomRequest{Name: "接力群", DisplayName: "成员K"})
	createReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", bytes.NewReader(createBody))
	createReq.Header.Set("Authorization", "Bearer "+token)
	createRec := httptest.NewRecorder()
	mux.ServeHTTP(createRec, createReq)
	var createResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createResp)
	roomID := createResp.Data.Room.ID

	bindAgent := func(name string) string {
		t.Helper()
		b, _ := json.Marshal(proto.BindRoomAgentRequest{
			DeviceID:    dev,
			MentionName: name,
			Engine:      "codex",
		})
		req := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("bind %s failed: %d %s", name, rec.Code, rec.Body.String())
		}
		var out struct {
			Data proto.RoomSnapshot `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		for _, ag := range out.Data.Agents {
			if ag.MentionName == name {
				return ag.ID
			}
		}
		t.Fatalf("agent %s not found after bind", name)
		return ""
	}

	idA := bindAgent("agentA")
	idB := bindAgent("agentB")
	idC := bindAgent("agentC")
	idD := bindAgent("agentD")
	_ = bindAgent("agentE")

	var pendingAcks []proto.ActionACK
	pullActions := func() []*proto.ActionCommand {
		t.Helper()
		hbBody, _ := json.Marshal(proto.HeartbeatRequest{
			DeviceID:         dev,
			CompletedActions: pendingAcks,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbBody))
		req.Header.Set("X-Agent-Device-ID", dev)
		req.Header.Set("Authorization", "Bearer "+secret)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out struct {
			Actions []*proto.ActionCommand `json:"actions"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		pendingAcks = nil
		for _, a := range out.Actions {
			pendingAcks = append(pendingAcks, proto.ActionACK{ID: a.ID, Status: "ACKED"})
		}
		return out.Actions
	}

	postCompleted := func(msgID, agentID, content string) {
		t.Helper()
		cbBody, _ := json.Marshal(proto.RoomAgentCallbackRequest{
			RoomID:    roomID,
			MessageID: msgID,
			AgentID:   agentID,
			Status:    "completed",
			Content:   content,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/callback", bytes.NewReader(cbBody))
		req.Header.Set("X-Agent-Device-ID", dev)
		req.Header.Set("Authorization", "Bearer "+secret)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("callback failed: %d %s", rec.Code, rec.Body.String())
		}
	}

	// User triggers @agentA
	sendBody, _ := json.Marshal(proto.SendRoomMessageRequest{Content: "@agentA 大家依次报数"})
	sendReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/messages?roomId="+roomID, bytes.NewReader(sendBody))
	sendReq.Header.Set("Authorization", "Bearer "+token)
	sendRec := httptest.NewRecorder()
	mux.ServeHTTP(sendRec, sendReq)
	if sendRec.Code != http.StatusOK {
		t.Fatalf("send failed: %d %s", sendRec.Code, sendRec.Body.String())
	}

	acts1 := pullActions()
	if len(acts1) != 1 || acts1[0].Payload["mentionName"] != "agentA" {
		t.Fatalf("expected 1 action for agentA, got %+v", acts1)
	}
	msgAID, _ := acts1[0].Payload["replyMessageId"].(string)

	// Hop 1 -> 2: agentA mentions self (@agentA), inline code (`@agentC`), fenced code (```@agentD```), @all, and @agentB.
	// Only @agentB should be dispatched.
	replyA := "@agentA 报数：1\n引用 `@agentC` 和\n```\n@agentD\n```\n以及 @all 都不能误触发，@agentB 请接 2。"
	postCompleted(msgAID, idA, replyA)

	// Duplicate completed callback must be idempotent (no duplicate dispatch).
	postCompleted(msgAID, idA, replyA)

	acts2 := pullActions()
	if len(acts2) != 1 || acts2[0].Payload["mentionName"] != "agentB" {
		t.Fatalf("expected exactly 1 handoff action for agentB, got %d: %+v", len(acts2), acts2)
	}
	if promptB, _ := acts2[0].Payload["prompt"].(string); !strings.Contains(promptB, "@agentA") || !strings.Contains(promptB, "群内其他协作 Agent") {
		t.Fatalf("expected handoff prompt to reference @agentA and peers, got %q", promptB)
	}
	msgBID, _ := acts2[0].Payload["replyMessageId"].(string)

	// Hop 2 -> 3: agentB politely mentions @agentA (ping-pong must be blocked) and @agentC (dispatched).
	postCompleted(msgBID, idB, "收到 @agentA，报数：2，@agentC 请接 3。")
	acts3 := pullActions()
	if len(acts3) != 1 || acts3[0].Payload["mentionName"] != "agentC" {
		t.Fatalf("expected 1 handoff action for agentC (agentA blocked), got %d: %+v", len(acts3), acts3)
	}
	msgCID, _ := acts3[0].Payload["replyMessageId"].(string)

	// Hop 3 -> 4: agentC hands off to @agentD.
	postCompleted(msgCID, idC, "报数：3，@agentD 请接 4。")
	acts4 := pullActions()
	if len(acts4) != 1 || acts4[0].Payload["mentionName"] != "agentD" {
		t.Fatalf("expected 1 handoff action for agentD, got %d: %+v", len(acts4), acts4)
	}
	msgDID, _ := acts4[0].Payload["replyMessageId"].(string)

	// Hop 4 -> 5 exceeds maxAgentHandoffDepth (4): @agentE must NOT be auto-dispatched and system notice is added.
	postCompleted(msgDID, idD, "报数：4，@agentE 请接 5。")
	if acts5 := pullActions(); len(acts5) != 0 {
		t.Fatalf("expected 0 actions after hitting handoff depth cap, got %d", len(acts5))
	}

	msgs, _ := srv.broker.sqlite.listRoomMessages(roomID, 50)
	foundCapNotice := false
	for _, m := range msgs {
		if m.Kind == "system" && strings.Contains(m.Content, "自动接力上限") {
			foundCapNotice = true
		}
	}
	if !foundCapNotice {
		t.Fatalf("expected system notice when handoff depth cap is reached")
	}
}

func TestRoomAgentEffortBindUpdateAndDispatch(t *testing.T) {
	srv := New(Config{
		DataDir: t.TempDir(),
		BinDir:  t.TempDir(),
	})
	defer srv.Close()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const dev = "effort-dev-1"
	const secret = "secret-effort-0123456789abcdef01"
	token := pairTestDeviceAndSession(t, mux, dev, "Mac-Effort", secret, "成员E")

	createBody, _ := json.Marshal(proto.CreateRoomRequest{Name: "档位测试群", DisplayName: "成员E"})
	createReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", bytes.NewReader(createBody))
	createReq.Header.Set("Authorization", "Bearer "+token)
	createRec := httptest.NewRecorder()
	mux.ServeHTTP(createRec, createReq)
	var createResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createResp)
	roomID := createResp.Data.Room.ID

	bindBody, _ := json.Marshal(proto.BindRoomAgentRequest{
		DeviceID:    dev,
		MentionName: "fastAgy",
		Engine:      "antigravity",
		Model:       "gemini-4-hydrogen",
		Effort:      "low",
	})
	bindReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(bindBody))
	bindReq.Header.Set("Authorization", "Bearer "+token)
	bindRec := httptest.NewRecorder()
	mux.ServeHTTP(bindRec, bindReq)
	if bindRec.Code != http.StatusOK {
		t.Fatalf("bind agent failed: %d %s", bindRec.Code, bindRec.Body.String())
	}
	var bindResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(bindRec.Body.Bytes(), &bindResp)
	if len(bindResp.Data.Agents) != 1 || bindResp.Data.Agents[0].Effort != "low" {
		t.Fatalf("expected agent effort 'low', got %+v", bindResp.Data.Agents)
	}
	agentID := bindResp.Data.Agents[0].ID

	nextEffort := "medium"
	patchBody, _ := json.Marshal(proto.UpdateRoomAgentRequest{AgentID: agentID, Effort: &nextEffort})
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(patchBody))
	patchReq.Header.Set("Authorization", "Bearer "+token)
	patchRec := httptest.NewRecorder()
	mux.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch effort failed: %d %s", patchRec.Code, patchRec.Body.String())
	}
	var patchResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(patchRec.Body.Bytes(), &patchResp)
	if patchResp.Data.Agents[0].Effort != "medium" {
		t.Fatalf("expected patched effort 'medium', got %q", patchResp.Data.Agents[0].Effort)
	}

	msgBody, _ := json.Marshal(proto.SendRoomMessageRequest{Content: "@fastAgy 报数"})
	msgReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/messages?roomId="+roomID, bytes.NewReader(msgBody))
	msgReq.Header.Set("Authorization", "Bearer "+token)
	msgRec := httptest.NewRecorder()
	mux.ServeHTTP(msgRec, msgReq)
	if msgRec.Code != http.StatusOK {
		t.Fatalf("send room message failed: %d %s", msgRec.Code, msgRec.Body.String())
	}

	hbBody, _ := json.Marshal(proto.HeartbeatRequest{DeviceID: dev})
	hbReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbBody))
	hbReq.Header.Set("X-Agent-Device-ID", dev)
	hbReq.Header.Set("Authorization", "Bearer "+secret)
	hbRec := httptest.NewRecorder()
	mux.ServeHTTP(hbRec, hbReq)
	var hbResp struct {
		Actions []*proto.ActionCommand `json:"actions"`
	}
	_ = json.Unmarshal(hbRec.Body.Bytes(), &hbResp)
	if len(hbResp.Actions) != 1 {
		t.Fatalf("expected 1 room_prompt action, got %d", len(hbResp.Actions))
	}
	if got, _ := hbResp.Actions[0].Payload["effort"].(string); got != "medium" {
		t.Fatalf("expected dispatched room_prompt effort 'medium', got %q", got)
	}
}

func TestRoomAgentMultiRepoBindUpdateAndDispatch(t *testing.T) {
	srv := New(Config{
		DataDir: t.TempDir(),
		BinDir:  t.TempDir(),
	})
	defer srv.Close()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const dev = "multi-repo-dev-1"
	const secret = "secret-multi-repo-0123456789abcdef"
	token := pairTestDeviceAndSession(t, mux, dev, "Mac-Multi", secret, "成员M")

	createBody, _ := json.Marshal(proto.CreateRoomRequest{Name: "多项目测试群", DisplayName: "成员M"})
	createReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", bytes.NewReader(createBody))
	createReq.Header.Set("Authorization", "Bearer "+token)
	createRec := httptest.NewRecorder()
	mux.ServeHTTP(createRec, createReq)
	var createResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createResp)
	roomID := createResp.Data.Room.ID

	// 1. Bind with duplicate repos -> deduplicates preserving order and sets primary RepoName
	bindBody, _ := json.Marshal(proto.BindRoomAgentRequest{
		DeviceID:    dev,
		MentionName: "multiA",
		Engine:      "codex",
		RepoNames:   []string{"repo-a", "repo-b", "repo-a"},
	})
	bindReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(bindBody))
	bindReq.Header.Set("Authorization", "Bearer "+token)
	bindRec := httptest.NewRecorder()
	mux.ServeHTTP(bindRec, bindReq)
	if bindRec.Code != http.StatusOK {
		t.Fatalf("bind agent failed: %d %s", bindRec.Code, bindRec.Body.String())
	}
	var bindResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(bindRec.Body.Bytes(), &bindResp)
	if len(bindResp.Data.Agents) != 1 {
		t.Fatalf("expected 1 agent, got %d", len(bindResp.Data.Agents))
	}
	ag := bindResp.Data.Agents[0]
	if ag.RepoName != "repo-a" || len(ag.RepoNames) != 2 || ag.RepoNames[0] != "repo-a" || ag.RepoNames[1] != "repo-b" {
		t.Fatalf("expected primary repo-a and repoNames [repo-a repo-b], got repoName=%q repoNames=%v", ag.RepoName, ag.RepoNames)
	}
	agentID := ag.ID

	// 2. Patch with new multi-repo list
	nextRepos := []string{"repo-c", "repo-d"}
	patchBody, _ := json.Marshal(proto.UpdateRoomAgentRequest{AgentID: agentID, RepoNames: &nextRepos})
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(patchBody))
	patchReq.Header.Set("Authorization", "Bearer "+token)
	patchRec := httptest.NewRecorder()
	mux.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch repoNames failed: %d %s", patchRec.Code, patchRec.Body.String())
	}
	var patchResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(patchRec.Body.Bytes(), &patchResp)
	ag = patchResp.Data.Agents[0]
	if ag.RepoName != "repo-c" || len(ag.RepoNames) != 2 || ag.RepoNames[0] != "repo-c" || ag.RepoNames[1] != "repo-d" {
		t.Fatalf("expected patched primary repo-c and repoNames [repo-c repo-d], got repoName=%q repoNames=%v", ag.RepoName, ag.RepoNames)
	}

	// 3. Mention @multiA -> dispatched payload contains repo, repos, and prompt mentions both
	msgBody, _ := json.Marshal(proto.SendRoomMessageRequest{Content: "@multiA 联调下前后端接口"})
	msgReq := httptest.NewRequest(http.MethodPost, "/api/agent/rooms/messages?roomId="+roomID, bytes.NewReader(msgBody))
	msgReq.Header.Set("Authorization", "Bearer "+token)
	msgRec := httptest.NewRecorder()
	mux.ServeHTTP(msgRec, msgReq)
	if msgRec.Code != http.StatusOK {
		t.Fatalf("send room message failed: %d %s", msgRec.Code, msgRec.Body.String())
	}

	hbBody, _ := json.Marshal(proto.HeartbeatRequest{DeviceID: dev})
	hbReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbBody))
	hbReq.Header.Set("X-Agent-Device-ID", dev)
	hbReq.Header.Set("Authorization", "Bearer "+secret)
	hbRec := httptest.NewRecorder()
	mux.ServeHTTP(hbRec, hbReq)
	var hbResp struct {
		Actions []*proto.ActionCommand `json:"actions"`
	}
	_ = json.Unmarshal(hbRec.Body.Bytes(), &hbResp)
	if len(hbResp.Actions) != 1 {
		t.Fatalf("expected 1 room_prompt action, got %d", len(hbResp.Actions))
	}
	payload := hbResp.Actions[0].Payload
	if got, _ := payload["repo"].(string); got != "repo-c" {
		t.Fatalf("expected dispatched primary repo 'repo-c', got %q", got)
	}
	rawRepos, _ := payload["repos"].([]any)
	if len(rawRepos) != 2 || rawRepos[0] != "repo-c" || rawRepos[1] != "repo-d" {
		t.Fatalf("expected dispatched repos [repo-c repo-d], got %#v", payload["repos"])
	}
	promptStr, _ := payload["prompt"].(string)
	if !strings.Contains(promptStr, "repo-c") || !strings.Contains(promptStr, "repo-d") {
		t.Fatalf("expected prompt to mention both repo-c and repo-d, got %q", promptStr)
	}

	// 4. Clear repos via PATCH with empty slice
	emptyRepos := []string{}
	clearBody, _ := json.Marshal(proto.UpdateRoomAgentRequest{AgentID: agentID, RepoNames: &emptyRepos})
	clearReq := httptest.NewRequest(http.MethodPatch, "/api/agent/rooms/agents?roomId="+roomID, bytes.NewReader(clearBody))
	clearReq.Header.Set("Authorization", "Bearer "+token)
	clearRec := httptest.NewRecorder()
	mux.ServeHTTP(clearRec, clearReq)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear repoNames failed: %d %s", clearRec.Code, clearRec.Body.String())
	}
	var clearResp struct {
		Data proto.RoomSnapshot `json:"data"`
	}
	_ = json.Unmarshal(clearRec.Body.Bytes(), &clearResp)
	ag = clearResp.Data.Agents[0]
	if ag.RepoName != "" || len(ag.RepoNames) != 0 {
		t.Fatalf("expected cleared repoName and repoNames, got repoName=%q repoNames=%v", ag.RepoName, ag.RepoNames)
	}
}
