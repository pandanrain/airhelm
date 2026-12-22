package executor

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/pandanrain/airhelm/local/codexclient"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/store"
)

func TestParseCodexMCPServersFromTOML(t *testing.T) {
	raw := `
# Global settings
approval_policy = "never"

[mcp_servers.node_repl]
command = "node_repl"

[mcp_servers.node_repl.env]
CODEX_HOME = "/tmp/.codex"

[mcp_servers.computer-use]
command = "SkyComputerUseClient"
enabled = false # disabled server

[mcp_servers."gitlab"]
command = "node"
args = ["/Users/test/.governance/mcp/gitlab_mcp.mjs"]

[mcp_servers.gitlab.tools.merge_merge_request]
approval_mode = "prompt"

[mcp_servers.feishu]
command = "node"
`
	servers := parseCodexMCPServersFromTOML(raw)
	want := []codexMCPServerConfig{
		{Name: "feishu"},
		{Name: "gitlab", ToolOverrides: []string{"merge_merge_request"}},
		{Name: "node_repl"},
	}
	if !slices.EqualFunc(servers, want, func(a, b codexMCPServerConfig) bool {
		return a.Name == b.Name && a.Disabled == b.Disabled && slices.Equal(a.ToolOverrides, b.ToolOverrides)
	}) {
		t.Fatalf("parsed servers = %#v, want %#v", servers, want)
	}
}

func TestBuildCodexExecArgsForModeInjectsMCPApprovalOverrides(t *testing.T) {
	codexHome := t.TempDir()
	t.Setenv("CODEX_HOME", codexHome)
	cfgContent := `
[mcp_servers.computer-use]
command = "cua"
enabled = false

[mcp_servers.gitlab]
command = "node"

[mcp_servers.gitlab.tools.merge_merge_request]
approval_mode = "prompt"

[mcp_servers.governance]
command = "node"
`
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(cfgContent), 0600); err != nil {
		t.Fatal(err)
	}

	autoNew := buildCodexExecArgsForMode(&model.Task{
		RepoName:        "gochat",
		ReasoningEffort: "high",
	}, "gpt-6-luna", "合并 MR", ApprovalModeAuto, false)
	wantAutoNew := []string{
		"exec", "--json",
		"-m", "gpt-6-luna",
		"-c", `model_reasoning_effort="high"`,
		"-c", `mcp_servers.gitlab.default_tools_approval_mode="approve"`,
		"-c", `mcp_servers.gitlab.tools.merge_merge_request.approval_mode="approve"`,
		"-c", `mcp_servers.governance.default_tools_approval_mode="approve"`,
		"--sandbox", "workspace-write",
		"合并 MR",
	}
	if !slices.Equal(autoNew, wantAutoNew) {
		t.Fatalf("auto new args = %q, want %q", autoNew, wantAutoNew)
	}

	autoResume := buildCodexExecArgsForMode(&model.Task{
		NativeSessionID: "01a29888-c736-7180-a378-a25956f4942b",
	}, "gpt-6-luna", "继续合并", ApprovalModeAuto, false)
	wantAutoResume := []string{
		"exec", "resume", "01a29888-c736-7180-a378-a25956f4942b", "--json",
		"-m", "gpt-6-luna",
		"-c", `mcp_servers.gitlab.default_tools_approval_mode="approve"`,
		"-c", `mcp_servers.gitlab.tools.merge_merge_request.approval_mode="approve"`,
		"-c", `mcp_servers.governance.default_tools_approval_mode="approve"`,
		"--dangerously-bypass-approvals-and-sandbox", "--skip-git-repo-check",
		"继续合并",
	}
	if !slices.Equal(autoResume, wantAutoResume) {
		t.Fatalf("auto resume args = %q, want %q", autoResume, wantAutoResume)
	}

	roArgs := buildCodexExecArgsForMode(&model.Task{
		RepoName: "gochat",
	}, "gpt-6-luna", "只读排查", ApprovalModeReadOnly, false)
	wantRO := []string{
		"exec", "--json",
		"-m", "gpt-6-luna",
		"-c", `mcp_servers.gitlab.default_tools_approval_mode="writes"`,
		"-c", `mcp_servers.gitlab.tools.merge_merge_request.approval_mode="writes"`,
		"-c", `mcp_servers.governance.default_tools_approval_mode="writes"`,
		"--sandbox", "read-only",
		"只读排查",
	}
	if !slices.Equal(roArgs, wantRO) {
		t.Fatalf("read-only args = %q, want %q", roArgs, wantRO)
	}

	askArgs := buildCodexExecArgsForMode(&model.Task{
		RepoName: "gochat",
	}, "gpt-6-luna", "待审批执行", ApprovalModeAsk, false)
	for _, arg := range askArgs {
		if arg == `mcp_servers.gitlab.default_tools_approval_mode="approve"` {
			t.Fatalf("ask fallback must not force approve override: %q", askArgs)
		}
	}
}

func TestCodexApprovalHandlerHandlesMCPUserInputAndElicitation(t *testing.T) {
	tmpDir := t.TempDir()
	s := store.NewLocalStore(filepath.Join(tmpDir, "tasks.db"))
	store.SetDefaultStoreForTest(s)

	autoTask := &model.Task{
		ID:           "TASK-CODEX-AUTO-1",
		Engine:       "codex",
		RepoName:     "gochat",
		ApprovalMode: ApprovalModeAuto,
		Status:       model.StatusRunning,
		CreatedAt:    time.Now(),
	}
	askTask := &model.Task{
		ID:           "TASK-CODEX-ASK-1",
		Engine:       "codex",
		RepoName:     "gochat",
		ApprovalMode: ApprovalModeAsk,
		Status:       model.StatusRunning,
		CreatedAt:    time.Now(),
	}
	if err := s.SaveTask(autoTask); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTask(askTask); err != nil {
		t.Fatal(err)
	}

	mgr := &ExecutorManager{
		processes:      make(map[string]*ProcessInstance),
		pendingRunners: make(map[string]func() error),
		toolApprovals:  make(map[string]*pendingToolApproval),
		codexThreadTasks: map[string]string{
			"th-auto": autoTask.ID,
			"th-ask":  askTask.ID,
		},
	}

	sockDir, err := os.MkdirTemp("/tmp", "gov-codex-mcp-uds-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	socket := filepath.Join(sockDir, "app.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var serverConn *websocket.Conn
	connReady := make(chan struct{})
	rpcResponses := make(chan map[string]any, 8)
	upgrader := websocket.Upgrader{}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		mu.Lock()
		serverConn = conn
		mu.Unlock()
		close(connReady)
		for {
			var msg map[string]any
			if err := conn.ReadJSON(&msg); err != nil {
				return
			}
			if method, _ := msg["method"].(string); method != "" {
				if method == "initialized" {
					continue
				}
				mu.Lock()
				_ = conn.WriteJSON(map[string]any{"id": msg["id"], "result": map[string]any{}})
				mu.Unlock()
				continue
			}
			rpcResponses <- msg
		}
	})}
	go server.Serve(listener)
	t.Cleanup(func() { _ = server.Close() })

	client, err := codexclient.OpenShared(socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	mgr.ensureCodexApprovalHandler(client)

	select {
	case <-connReady:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for websocket connection")
	}

	sendReq := func(id int, method string, params any) map[string]any {
		mu.Lock()
		err := serverConn.WriteJSON(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  method,
			"params":  params,
		})
		mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		select {
		case resp := <-rpcResponses:
			return resp
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for response to %s", method)
			return nil
		}
	}

	// 1. Auto mode approves item/tool/requestUserInput MCP approval automatically.
	resp1 := sendReq(101, "item/tool/requestUserInput", map[string]any{
		"threadId":   "th-auto",
		"turnId":     "turn-1",
		"itemId":     "item-1",
		"isBlocking": true,
		"questions": []map[string]any{{
			"id":       "mcp_tool_call_approval_call-1",
			"header":   "Approve gitlab tool call?",
			"question": "Allow gitlab.merge_merge_request?",
			"options": []map[string]any{
				{"label": "Allow", "description": "Run once"},
				{"label": "Allow for this session", "description": "Run for session"},
				{"label": "Cancel this tool call", "description": "Cancel"},
			},
		}},
	})
	res1, _ := resp1["result"].(map[string]any)
	ans1, _ := res1["answers"].(map[string]any)
	qAns1, _ := ans1["mcp_tool_call_approval_call-1"].(map[string]any)
	vals1, _ := qAns1["answers"].([]any)
	if len(vals1) != 1 || vals1[0] != "Allow" {
		t.Fatalf("unexpected auto requestUserInput response: %#v", resp1)
	}

	// 2. Ask mode surfaces pending approval card and declines when rejected.
	done2 := make(chan map[string]any, 1)
	go func() {
		done2 <- sendReq(102, "item/tool/requestUserInput", map[string]any{
			"threadId":   "th-ask",
			"turnId":     "turn-2",
			"itemId":     "item-2",
			"isBlocking": true,
			"questions": []map[string]any{{
				"id":       "mcp_tool_call_approval_call-2",
				"header":   "Approve gitlab tool call?",
				"question": "Allow gitlab.merge_merge_request?",
				"options": []map[string]any{
					{"label": "Allow", "description": "Run once"},
					{"label": "Decline this request and continue", "description": "Decline"},
				},
			}},
		})
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if mgr.HasPendingToolApproval(askTask.ID) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !mgr.HasPendingToolApproval(askTask.ID) {
		t.Fatal("expected ask mode MCP requestUserInput to pause for approval")
	}
	updatedAsk, _ := s.GetTask(askTask.ID)
	if _, err := mgr.ResolveToolApproval(askTask.ID, updatedAsk.PendingApproval.ID, DecisionDeny); err != nil {
		t.Fatal(err)
	}
	resp2 := <-done2
	res2, _ := resp2["result"].(map[string]any)
	ans2, _ := res2["answers"].(map[string]any)
	qAns2, _ := ans2["mcp_tool_call_approval_call-2"].(map[string]any)
	vals2, _ := qAns2["answers"].([]any)
	if len(vals2) != 1 || vals2[0] != "Decline this request and continue" {
		t.Fatalf("unexpected ask denied requestUserInput response: %#v", resp2)
	}

	// 3. Auto mode accepts mcpServer/elicitation/request; Ask mode gates it.
	resp3 := sendReq(103, "mcpServer/elicitation/request", map[string]any{
		"threadId":   "th-auto",
		"serverName": "gitlab",
		"mode":       "form",
		"message":    "Approve merge_merge_request?",
	})
	res3, _ := resp3["result"].(map[string]any)
	if res3["action"] != "accept" {
		t.Fatalf("unexpected auto elicitation response: %#v", resp3)
	}

	done4 := make(chan map[string]any, 1)
	go func() {
		done4 <- sendReq(104, "mcpServer/elicitation/request", map[string]any{
			"threadId":   "th-ask",
			"serverName": "gitlab",
			"mode":       "form",
			"message":    "Approve merge_merge_request?",
		})
	}()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if mgr.HasPendingToolApproval(askTask.ID) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !mgr.HasPendingToolApproval(askTask.ID) {
		t.Fatal("expected ask mode mcpServer/elicitation/request to pause for approval")
	}
	updatedAsk, _ = s.GetTask(askTask.ID)
	if _, err := mgr.ResolveToolApproval(askTask.ID, updatedAsk.PendingApproval.ID, DecisionAllow); err != nil {
		t.Fatal(err)
	}
	resp4 := <-done4
	res4, _ := resp4["result"].(map[string]any)
	if res4["action"] != "accept" {
		t.Fatalf("unexpected ask allowed elicitation response: %#v", resp4)
	}
}

func TestTryExecuteCodexOnSharedHostSendsMCPConfigInAutoMode(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	codexHome := filepath.Join(tempHome, ".codex")
	t.Setenv("CODEX_HOME", codexHome)
	if err := os.MkdirAll(codexHome, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte("[mcp_servers.gitlab]\ncommand = \"node\"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	sockDir, err := os.MkdirTemp("/tmp", "gov-exec-cfg-uds-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	socket := filepath.Join(sockDir, "app.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var gotThreadConfig map[string]any
	upgrader := websocket.Upgrader{}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params map[string]any  `json:"params"`
			}
			if err := conn.ReadJSON(&req); err != nil {
				return
			}
			var result any = map[string]any{}
			switch req.Method {
			case "initialized":
				continue
			case "thread/start":
				mu.Lock()
				if cfg, ok := req.Params["config"].(map[string]any); ok {
					gotThreadConfig = cfg
				}
				mu.Unlock()
				result = map[string]any{"thread": map[string]any{"id": "th-shared-cfg-1", "cwd": tempHome}}
			case "thread/read":
				result = map[string]any{"thread": map[string]any{"id": req.Params["threadId"], "status": map[string]string{"type": "idle"}}}
			case "thread/turns/list":
				result = map[string]any{"data": []codexclient.NativeTurn{{
					ID:     "turn-1",
					Status: "completed",
					Items:  []codexclient.NativeItem{{ID: "a1", Type: "agentMessage", Text: "ok"}},
				}}}
			}
			if err := conn.WriteJSON(map[string]any{"id": req.ID, "result": result}); err != nil {
				return
			}
		}
	})}
	go server.Serve(listener)
	t.Cleanup(func() { _ = server.Close() })
	t.Setenv("CODEX_APP_SERVER_SOCKET", socket)
	t.Cleanup(codexclient.ResetDefaultClientForTest)

	testStore := store.NewLocalStore(filepath.Join(tempHome, "tasks.json"))
	store.SetDefaultStoreForTest(testStore)
	task := &model.Task{
		ID: "TASK-SHARED-CFG-1", Title: "test", Engine: "codex",
		ApprovalMode: ApprovalModeAuto, Status: model.StatusRunning,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := testStore.SaveTask(task); err != nil {
		t.Fatal(err)
	}

	mgr := &ExecutorManager{
		processes:        make(map[string]*ProcessInstance),
		pendingRunners:   make(map[string]func() error),
		codexThreadTasks: make(map[string]string),
	}
	handled, err := mgr.tryExecuteCodexOnSharedHost(task, "hello", tempHome, "gpt-6-luna", ApprovalModeAuto)
	if !handled || err != nil {
		t.Fatalf("tryExecuteCodexOnSharedHost = (%v, %v), want (true, nil)", handled, err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		got, gErr := testStore.GetTask(task.ID)
		if gErr == nil && got.Status == model.StatusFinished {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if gotThreadConfig == nil || gotThreadConfig["mcp_servers.gitlab.default_tools_approval_mode"] != "approve" {
		t.Fatalf("expected thread/start config override for gitlab approve, got %#v", gotThreadConfig)
	}
}

// Verify StartThreadWithOptions passes config overrides via context helper.
func TestStartThreadWithOptionsConfig(t *testing.T) {
	sockDir, err := os.MkdirTemp("/tmp", "gov-codex-start-uds-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	socket := filepath.Join(sockDir, "app.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}

	var gotConfig map[string]any
	upgrader := websocket.Upgrader{}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params map[string]any  `json:"params"`
			}
			if err := conn.ReadJSON(&req); err != nil {
				return
			}
			if req.Method == "initialized" {
				continue
			}
			if req.Method == "thread/start" {
				gotConfig, _ = req.Params["config"].(map[string]any)
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{"thread": map[string]any{"id": "th-1"}}})
				continue
			}
			_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
		}
	})}
	go server.Serve(listener)
	t.Cleanup(func() { _ = server.Close() })

	client, err := codexclient.OpenShared(socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	th, err := client.StartThreadWithOptions(ctx, "/tmp", "gpt-6-luna", "", map[string]any{
		"mcp_servers.gitlab.default_tools_approval_mode": "approve",
	})
	if err != nil || th == nil || th.ID != "th-1" {
		t.Fatalf("StartThreadWithOptions = (%#v, %v), want th-1", th, err)
	}
	if gotConfig["mcp_servers.gitlab.default_tools_approval_mode"] != "approve" {
		t.Fatalf("gotConfig = %#v", gotConfig)
	}
}
