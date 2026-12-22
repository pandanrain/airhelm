package server

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

// TestHeartbeatAndSessionQueriesDoNotDeadlock verifies that concurrent
// HandleHeartbeat calls emitting WebPush notifications cannot deadlock against
// PairingStore queries/mutations that enrich device online status via Broker.
func TestHeartbeatAndSessionQueriesDoNotDeadlock(t *testing.T) {
	srv := New(Config{
		DataDir:        t.TempDir(),
		BinDir:         t.TempDir(),
		AdminDeviceIDs: []string{"dev-dl"},
	})
	defer func() { _ = srv.Close() }()

	pushTS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))
	defer pushTS.Close()
	srv.webpush.httpClient = pushTS.Client()

	const (
		devID     = "dev-dl"
		devSecret = "dev-secret-dl-1234567890"
	)

	// Bootstrap device record via initial heartbeat.
	initBody, _ := json.Marshal(proto.HeartbeatRequest{
		DeviceID: devID,
		Hostname: "mac-dl.local",
		Tasks: []*proto.Task{
			{
				ID:        "task-dl-1",
				Title:     "Deadlock stress task",
				RepoName:  "airhelm",
				Engine:    "deepseek",
				Status:    proto.StatusRunning,
				UpdatedAt: time.Now(),
			},
		},
	})
	initReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(initBody))
	initReq.Header.Set("Authorization", "Bearer "+devSecret)
	initReq.Header.Set("X-Agent-Device-ID", devID)
	initRec := httptest.NewRecorder()
	srv.HandleHeartbeat(initRec, initReq)
	if initRec.Code != http.StatusOK {
		t.Fatalf("initial heartbeat failed: %d %s", initRec.Code, initRec.Body.String())
	}

	pair, err := srv.pairing.StartPair(devID, "mac-dl.local")
	if err != nil {
		t.Fatalf("StartPair: %v", err)
	}
	sessToken, confirmResp, err := srv.pairing.ConfirmPair(pair.Code, "safari", nil, srv.broker.DeviceStatus)
	if err != nil {
		t.Fatalf("ConfirmPair: %v", err)
	}

	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)
	if err := srv.webpush.UpsertSubscription(webPushSubscription{
		Endpoint:  pushTS.URL + "/push/dl",
		SessionID: confirmResp.SessionID,
		P256dh:    base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
		Auth:      base64.RawURLEncoding.EncodeToString(authSecret),
	}); err != nil {
		t.Fatalf("UpsertSubscription: %v", err)
	}

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	client := ts.Client()

	done := make(chan struct{})
	errCh := make(chan error, 8)
	var wg sync.WaitGroup

	const iterations = 40

	// Worker 1: heartbeats alternating RUNNING <-> WAITING_APPROVAL (triggers dispatchWebPushEvents).
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			status := proto.StatusWaitingApproval
			var apr *proto.ApprovalRequest
			if i%2 == 1 {
				status = proto.StatusRunning
			} else {
				apr = &proto.ApprovalRequest{
					ID:          fmt.Sprintf("apr-%d", i),
					Kind:        "write_execution",
					Title:       "Confirm Workspace Write Execution",
					Summary:     "Allow deepseek?",
					RequestedAt: time.Now(),
				}
			}
			hb, _ := json.Marshal(proto.HeartbeatRequest{
				DeviceID: devID,
				Hostname: "mac-dl.local",
				Tasks: []*proto.Task{
					{
						ID:              "task-dl-1",
						Title:           "Deadlock stress task",
						RepoName:        "airhelm",
						Engine:          "deepseek",
						Status:          status,
						PendingApproval: apr,
						UpdatedAt:       time.Now(),
					},
				},
			})
			req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/agent/heartbeat", bytes.NewReader(hb))
			req.Header.Set("Authorization", "Bearer "+devSecret)
			req.Header.Set("X-Agent-Device-ID", devID)
			resp, err := client.Do(req)
			if err != nil {
				errCh <- fmt.Errorf("heartbeat %d: %w", i, err)
				return
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errCh <- fmt.Errorf("heartbeat %d status=%d", i, resp.StatusCode)
				return
			}
		}
	}()

	// Worker 2: session + status + admin/devices queries (ps.mu -> DeviceStatus).
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			for _, path := range []string{"/api/agent/session", "/api/agent/status", "/api/agent/admin/devices"} {
				req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
				req.Header.Set("Authorization", "Bearer "+sessToken)
				resp, err := client.Do(req)
				if err != nil {
					errCh <- fmt.Errorf("GET %s: %w", path, err)
					return
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					errCh <- fmt.Errorf("GET %s status=%d", path, resp.StatusCode)
					return
				}
			}
		}
	}()

	// Worker 3: pairing confirmation + approve_gate task actions.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			p, err := srv.pairing.StartPair(devID, "mac-dl.local")
			if err != nil {
				errCh <- fmt.Errorf("StartPair %d: %w", i, err)
				return
			}
			if _, _, err := srv.pairing.ConfirmPair(p.Code, "browser", nil, srv.broker.DeviceStatus); err != nil {
				errCh <- fmt.Errorf("ConfirmPair %d: %w", i, err)
				return
			}
			actBody, _ := json.Marshal(map[string]any{"action": "approve_gate"})
			req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/agent/tasks/action?id=task-dl-1", bytes.NewReader(actBody))
			req.Header.Set("Authorization", "Bearer "+sessToken)
			req.Header.Set("Content-Type", "application/json")
			resp, err := client.Do(req)
			if err != nil {
				errCh <- fmt.Errorf("approve_gate %d: %w", i, err)
				return
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errCh <- fmt.Errorf("approve_gate %d status=%d", i, resp.StatusCode)
				return
			}
		}
	}()

	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case err := <-errCh:
		t.Fatal(err)
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for concurrent heartbeat/session/pairing stress test (possible deadlock)")
	}
}

func TestHandleHeartbeatPreservesPendingGateActions(t *testing.T) {
	srv := New(Config{
		DataDir: t.TempDir(),
		BinDir:  t.TempDir(),
	})
	defer func() { _ = srv.Close() }()

	const (
		devID     = "dev-gate"
		devSecret = "dev-secret-gate-12345678"
		taskID    = "task-gate-race"
	)

	sendHB := func(status proto.TaskStatus, apr *proto.ApprovalRequest, acks ...proto.ActionACK) proto.HeartbeatResponse {
		t.Helper()
		body, _ := json.Marshal(proto.HeartbeatRequest{
			DeviceID:         devID,
			Hostname:         "mac-gate.local",
			CompletedActions: acks,
			Tasks: []*proto.Task{
				{
					ID:              taskID,
					Title:           "测试一下",
					RepoName:        "airhelm",
					Engine:          "deepseek",
					Status:          status,
					ApprovalMode:    "ask",
					CurrentStage:    "🛡️ 等待人工审批: Confirm Workspace Write Execution",
					PendingApproval: apr,
					UpdatedAt:       time.Now(),
				},
			},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+devSecret)
		req.Header.Set("X-Agent-Device-ID", devID)
		rec := httptest.NewRecorder()
		srv.HandleHeartbeat(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("heartbeat failed: %d %s", rec.Code, rec.Body.String())
		}
		var out proto.HeartbeatResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode heartbeat resp: %v", err)
		}
		return out
	}

	waitingAPR := &proto.ApprovalRequest{
		ID:      "apr-1",
		Kind:    "write_execution",
		Title:   "Confirm Workspace Write Execution",
		Summary: "Allow deepseek to edit files and run commands in airhelm?",
	}

	// Initial heartbeat + pair session.
	sendHB(proto.StatusWaitingApproval, waitingAPR)
	pair, err := srv.pairing.StartPair(devID, "mac-gate.local")
	if err != nil {
		t.Fatal(err)
	}
	sessToken, confirmResp, err := srv.pairing.ConfirmPair(pair.Code, "safari", nil, srv.broker.DeviceStatus)
	if err != nil {
		t.Fatal(err)
	}
	sess := srv.pairing.GetSessionSnapshot(confirmResp.SessionID)

	postAction := func(action string) string {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"action": action})
		req := httptest.NewRequest(http.MethodPost, "/api/agent/tasks/action?id="+taskID, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+sessToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.HandlePostTaskAction(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("action %s failed: %d %s", action, rec.Code, rec.Body.String())
		}
		var env struct {
			Data struct {
				ActionID string `json:"actionId"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		return env.Data.ActionID
	}

	// 1. approve_gate: stale WAITING_APPROVAL heartbeat before ACK must not restore approval card.
	actApproveID := postAction("approve_gate")
	hb1 := sendHB(proto.StatusWaitingApproval, waitingAPR)
	if len(hb1.Actions) == 0 || hb1.Actions[len(hb1.Actions)-1].ID != actApproveID {
		t.Fatalf("expected approve_gate in heartbeat actions, got %+v", hb1.Actions)
	}
	got1 := srv.broker.GetTaskByIDForSession(taskID, sess)
	if got1 == nil || got1.Status != proto.StatusRunning || got1.PendingApproval != nil {
		t.Fatalf("after un-acked approve_gate + stale heartbeat, got status=%v pendingApproval=%+v", got1.Status, got1.PendingApproval)
	}
	// ACK approve_gate, move back to WAITING_APPROVAL for next scenario.
	sendHB(proto.StatusWaitingApproval, waitingAPR, proto.ActionACK{ID: actApproveID, TaskID: taskID, Action: "approve_gate", Status: "ACKED"})

	// 2. approve_readonly: stale heartbeat preserves RUNNING, clears PendingApproval, keeps read-only mode.
	actReadOnlyID := postAction("approve_readonly")
	sendHB(proto.StatusWaitingApproval, waitingAPR)
	got2 := srv.broker.GetTaskByIDForSession(taskID, sess)
	if got2 == nil || got2.Status != proto.StatusRunning || got2.ApprovalMode != "read-only" || got2.PendingApproval != nil {
		t.Fatalf("after un-acked approve_readonly + stale heartbeat, got status=%v mode=%q pending=%+v", got2.Status, got2.ApprovalMode, got2.PendingApproval)
	}
	sendHB(proto.StatusWaitingApproval, waitingAPR, proto.ActionACK{ID: actReadOnlyID, TaskID: taskID, Action: "approve_readonly", Status: "ACKED"})

	// 3. reject_gate: stale heartbeat preserves PAUSED and clears PendingApproval.
	actRejectID := postAction("reject_gate")
	sendHB(proto.StatusWaitingApproval, waitingAPR)
	got3 := srv.broker.GetTaskByIDForSession(taskID, sess)
	if got3 == nil || got3.Status != proto.StatusPaused || got3.PendingApproval != nil {
		t.Fatalf("after un-acked reject_gate + stale heartbeat, got status=%v pending=%+v", got3.Status, got3.PendingApproval)
	}
	sendHB(proto.StatusPaused, nil, proto.ActionACK{ID: actRejectID, TaskID: taskID, Action: "reject_gate", Status: "ACKED"})
}
