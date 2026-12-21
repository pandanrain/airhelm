package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

// TestOptimizationsEndToEndHTTPAPI exercises the real HTTP server over loopback
// for all newly added & existing task detail, approval memory, token usage,
// diff revert/rollback, and read-only share permission boundaries.
func TestOptimizationsEndToEndHTTPAPI(t *testing.T) {
	srv := New(Config{
		DataDir:        t.TempDir(),
		BinDir:         t.TempDir(),
		AdminDeviceIDs: []string{"dev-opt"},
	})
	defer func() { _ = srv.Close() }()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	client := ts.Client()
	doReq := func(method, path, token string, body any, wantCode int, out any) []byte {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("marshal body: %v", err)
			}
			r = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, ts.URL+path, r)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != wantCode {
			t.Fatalf("%s %s status=%d want=%d body=%s", method, path, resp.StatusCode, wantCode, string(raw))
		}
		if out != nil {
			var env struct {
				Code int             `json:"code"`
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(raw, &env); err != nil {
				t.Fatalf("decode envelope: %v (%s)", err, string(raw))
			}
			if err := json.Unmarshal(env.Data, out); err != nil {
				t.Fatalf("decode data: %v (%s)", err, string(env.Data))
			}
		}
		return raw
	}

	const devID = "dev-opt"
	const devSecret = "dev-secret-opt-1234567890"
	now := time.Now()

	// 1. Device heartbeat reports a task with TokenUsage, SuggestedDir, and ApprovalRules.
	hbReq := proto.HeartbeatRequest{
		DeviceID:       devID,
		Hostname:       "mac-opt.local",
		AvailableRepos: []string{"airhelm"},
		Engines:        []proto.EngineInfo{{Value: "claude", Label: "Claude", Available: true}},
		Tasks: []*proto.Task{
			{
				ID:           "task-opt-1",
				Title:        "Optimize mobile UX",
				RepoName:     "airhelm",
				Engine:       "claude",
				Status:       proto.StatusWaitingApproval,
				ApprovalMode: "ask",
				PendingApproval: &proto.ApprovalRequest{
					ID:           "apr-1",
					Kind:         "tool_approval",
					Title:        "Confirm Tool: Edit",
					Summary:      "Edit web/src/views/DetailView.vue",
					ToolName:     "Edit",
					SuggestedDir: "web/src/views",
					Runtime:      true,
					RequestedAt:  now,
				},
				ApprovalRules: []proto.ApprovalRule{
					{ID: "rule-1", Kind: "readonly_test", Label: "允许测试/只读命令", CreatedAt: now},
					{ID: "rule-2", Kind: "write_dir", Pattern: "web/src", Label: "允许写入 web/src/", CreatedAt: now},
				},
				ChatHistory: []proto.ChatMessage{
					{Role: "user", Content: "请修复详情页", CreatedAt: now},
					{
						Role:      "assistant",
						Content:   "已定位问题",
						CreatedAt: now,
						Usage: &proto.TokenUsage{
							InputTokens:     1200,
							OutputTokens:    450,
							CacheReadTokens: 300,
							TotalTokens:     1950,
							CostUSD:         0.0123,
						},
					},
				},
				UpdatedAt: now,
			},
		},
	}
	doReq(http.MethodPost, "/api/agent/heartbeat", devSecret, hbReq, http.StatusOK, nil)

	// 2. Pair an owner session and a read-only share session.
	var ownerStart proto.PairStartResponse
	doReq(http.MethodPost, "/api/agent/pair/start", devSecret, map[string]any{"deviceId": devID, "hostname": "mac-opt.local"}, http.StatusOK, &ownerStart)
	var ownerConfirm proto.PairConfirmResponse
	doReq(http.MethodPost, "/api/agent/pair/confirm", "", map[string]any{"code": ownerStart.Code, "label": "Owner"}, http.StatusOK, &ownerConfirm)
	ownerToken := ownerConfirm.SessionToken

	var shareStart proto.PairStartResponse
	doReq(http.MethodPost, "/api/agent/pair/start", devSecret, map[string]any{
		"deviceId": devID,
		"hostname": "mac-opt.local",
		"shareGrant": map[string]any{
			"role":            "share",
			"allowedRepos":    []string{"airhelm"},
			"allowedEngines":  []string{"claude"},
			"approvalCeiling": "read-only",
		},
	}, http.StatusOK, &shareStart)
	var shareConfirm proto.PairConfirmResponse
	doReq(http.MethodPost, "/api/agent/pair/confirm", "", map[string]any{"code": shareStart.Code, "label": "Guest"}, http.StatusOK, &shareConfirm)
	shareToken := shareConfirm.SessionToken

	// 3. GET /api/agent/tasks/detail returns TokenUsage, SuggestedDir, and ApprovalRules intact.
	var detail proto.Task
	doReq(http.MethodGet, "/api/agent/tasks/detail?id=task-opt-1", ownerToken, nil, http.StatusOK, &detail)
	if detail.PendingApproval == nil || detail.PendingApproval.SuggestedDir != "web/src/views" {
		t.Fatalf("expected suggestedDir=web/src/views, got %+v", detail.PendingApproval)
	}
	if len(detail.ApprovalRules) != 2 || detail.ApprovalRules[1].Pattern != "web/src" {
		t.Fatalf("expected 2 approval rules, got %+v", detail.ApprovalRules)
	}
	if len(detail.ChatHistory) != 2 || detail.ChatHistory[1].Usage == nil || detail.ChatHistory[1].Usage.TotalTokens != 1950 {
		t.Fatalf("expected token usage preserved in chat history, got %+v", detail.ChatHistory)
	}

	// 4. Read-only share session is blocked (403) from all mutating / approval-rule / diff-rollback actions.
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", shareToken, map[string]any{"action": "approve_gate"}, http.StatusForbidden, nil)
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", shareToken, map[string]any{"action": "clear_approval_rules", "payload": map[string]any{"ruleId": "rule-1"}}, http.StatusForbidden, nil)
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", shareToken, map[string]any{"action": "revert_file", "payload": map[string]any{"filePath": "a.go"}}, http.StatusForbidden, nil)
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", shareToken, map[string]any{"action": "rollback_round"}, http.StatusForbidden, nil)

	// 5. Owner executes approve_gate with rememberRule, clear_approval_rules, revert_file (including fallback & validation), rollback_round.
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", ownerToken, map[string]any{
		"action": "approve_gate",
		"payload": map[string]any{
			"rememberRule": map[string]any{"kind": "write_dir", "pattern": "web/src/views"},
		},
	}, http.StatusOK, nil)

	// Clear single rule optimistically updates server task snapshot.
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", ownerToken, map[string]any{
		"action":  "clear_approval_rules",
		"payload": map[string]any{"ruleId": "rule-1"},
	}, http.StatusOK, nil)
	var afterClearOne proto.Task
	doReq(http.MethodGet, "/api/agent/tasks/detail?id=task-opt-1", ownerToken, nil, http.StatusOK, &afterClearOne)
	if len(afterClearOne.ApprovalRules) != 1 || afterClearOne.ApprovalRules[0].ID != "rule-2" {
		t.Fatalf("expected rule-1 removed optimistically, got %+v", afterClearOne.ApprovalRules)
	}

	// Empty revert_file payload must be rejected with 400 Bad Request.
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", ownerToken, map[string]any{
		"action":  "revert_file",
		"payload": map[string]any{},
	}, http.StatusBadRequest, nil)

	// revert_file with filePath and legacy path fallback both succeed and normalize to filePath.
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", ownerToken, map[string]any{
		"action":  "revert_file",
		"payload": map[string]any{"filePath": "web/src/views/DetailView.vue"},
	}, http.StatusOK, nil)
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", ownerToken, map[string]any{
		"action":  "revert_file",
		"payload": map[string]any{"path": "README.md"},
	}, http.StatusOK, nil)

	// rollback_round succeeds.
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", ownerToken, map[string]any{
		"action": "rollback_round",
	}, http.StatusOK, nil)

	// Existing actions (pause, approve_readonly, set_approval_mode, reject_gate) still work without regression.
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", ownerToken, map[string]any{"action": "pause"}, http.StatusOK, nil)
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", ownerToken, map[string]any{"action": "approve_readonly"}, http.StatusOK, nil)
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", ownerToken, map[string]any{"action": "set_approval_mode", "payload": map[string]any{"approvalMode": "ask"}}, http.StatusOK, nil)
	doReq(http.MethodPost, "/api/agent/tasks/action?id=task-opt-1", ownerToken, map[string]any{"action": "reject_gate"}, http.StatusOK, nil)

	// 6. Verify device heartbeat receives all queued actions with intact normalized payloads.
	rawHB := doReq(http.MethodPost, "/api/agent/heartbeat", devSecret, hbReq, http.StatusOK, nil)
	var hbResp proto.HeartbeatResponse
	if err := json.Unmarshal(rawHB, &hbResp); err != nil {
		t.Fatalf("decode heartbeat resp: %v", err)
	}
	foundRemember := false
	foundClearRule := false
	revertPaths := map[string]bool{}
	foundRollback := false
	for _, act := range hbResp.Actions {
		switch act.Action {
		case "approve_gate":
			if rr, ok := act.Payload["rememberRule"].(map[string]any); ok && rr["pattern"] == "web/src/views" {
				foundRemember = true
			}
		case "clear_approval_rules":
			if act.Payload["ruleId"] == "rule-1" {
				foundClearRule = true
			}
		case "revert_file":
			if fp, ok := act.Payload["filePath"].(string); ok {
				revertPaths[fp] = true
			}
		case "rollback_round":
			foundRollback = true
		}
	}
	if !foundRemember || !foundClearRule || !revertPaths["web/src/views/DetailView.vue"] || !revertPaths["README.md"] || !foundRollback {
		t.Fatalf("missing expected dispatched actions: remember=%v clear=%v revert=%+v rollback=%v",
			foundRemember, foundClearRule, revertPaths, foundRollback)
	}
}
