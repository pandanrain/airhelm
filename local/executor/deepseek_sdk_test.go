package executor

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/store"
)

func initDeepSeekTestStore(t *testing.T) {
	t.Helper()
	storeDir := t.TempDir()
	t.Setenv("AIRHELM_DIR", storeDir)
	s := store.NewLocalStore(filepath.Join(storeDir, "tasks.db"))
	store.SetDefaultStoreForTest(s)
}

func TestStreamTranscriptConsumeDeepSeekSDKEvent(t *testing.T) {
	tr := newStreamTranscriptWithEngine("exec-sdk-1", "deepseek", time.Now())
	now := time.Now()

	events := []map[string]any{
		{"seq": 1, "type": "turn/start", "data": map[string]any{"turn": 1}},
		{
			"seq":  2,
			"type": "tool/call",
			"data": map[string]any{"callId": "call-bash-1", "name": "bash", "arguments": `{"command":"git status"}`},
		},
		{
			"seq":       3,
			"type":      "tool/result",
			"surfaceOp": "append",
			"data": map[string]any{
				"message": map[string]any{
					"toolCallId": "call-bash-1",
					"name":       "bash",
					"isError":    false,
					"content":    []any{map[string]any{"type": "text", "text": "clean"}},
				},
			},
		},
		{
			"seq":  4,
			"type": "assistant/message",
			"data": map[string]any{
				"usage": map[string]any{"inputTokens": 120, "outputTokens": 35, "totalTokens": 155},
				"message": map[string]any{
					"content": []any{
						map[string]any{"type": "reasoning", "text": "先确认工作区状态"},
						map[string]any{"type": "text", "text": "一切正常。"},
					},
				},
			},
		},
		{"seq": 5, "type": "turn/end", "data": map[string]any{"turn": 1, "reason": map[string]any{"kind": "completed"}}},
	}

	var callID, toolName, rawArgs string
	for _, ev := range events {
		cid, tn, ra := tr.consumeDeepSeekSDKEvent(ev, now)
		if cid != "" {
			callID, toolName, rawArgs = cid, tn, ra
		}
	}
	if callID != "call-bash-1" || toolName != "bash" || !strings.Contains(rawArgs, "git status") {
		t.Fatalf("unexpected tool call capture: cid=%q name=%q args=%q", callID, toolName, rawArgs)
	}

	msg := tr.snapshot()
	if msg.Content != "一切正常。" {
		t.Fatalf("msg.Content = %q, want %q", msg.Content, "一切正常。")
	}
	if msg.Usage == nil || msg.Usage.InputTokens != 120 || msg.Usage.OutputTokens != 35 || msg.Usage.TotalTokens != 155 {
		t.Fatalf("unexpected usage: %#v", msg.Usage)
	}
	if len(msg.Parts) != 3 || msg.Parts[0].Kind != "tool" || msg.Parts[0].Status != "completed" || msg.Parts[1].Kind != "log" || msg.Parts[2].Kind != "text" {
		t.Fatalf("unexpected parts: %#v", msg.Parts)
	}
}

func TestStreamTranscriptFiltersElectronCodesignNoise(t *testing.T) {
	tr := newStreamTranscriptWithEngine("exec-noise-1", "deepseek", time.Now())
	now := time.Now()
	tr.consume(`[1222/154630.452022:ERROR:electron/shell/common/mac/codesign_util.cc:149] SecCodeCheckValidity: Error Domain=NSOSStatusErrorDomain Code=-67034 "(null)" (-67034)`, now)
	tr.consume(`dsh: real error happened`, now)

	msg := tr.snapshot()
	if len(msg.Parts) != 1 || strings.Contains(msg.Parts[0].Text, "SecCodeCheckValidity") || msg.Parts[0].Text != "dsh: real error happened" {
		t.Fatalf("unexpected parts after noise filter: %#v", msg.Parts)
	}
}

func TestHelperProcessDSH(t *testing.T) {
	if os.Getenv("AIRHELM_TEST_DSH_HELPER") != "1" {
		return
	}

	// Simulate Electron macOS stderr chatter plus real stderr info.
	_, _ = fmt.Fprintln(os.Stderr, `[1222/154630.452022:ERROR:electron/shell/common/mac/codesign_util.cc:149] SecCodeCheckValidity: Error Domain=NSOSStatusErrorDomain Code=-67034 "(null)" (-67034)`)

	mode := os.Getenv("AIRHELM_TEST_DSH_MODE")
	scanner := bufio.NewScanner(os.Stdin)
	var sessionID string
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
		}
		if json.Unmarshal([]byte(line), &req) != nil {
			continue
		}

		writeFrame := func(v any) {
			b, _ := json.Marshal(v)
			fmt.Println(string(b))
		}

		switch req.Method {
		case "initialize":
			provider, _ := req.Params["provider"].(string)
			modelID, _ := req.Params["model"].(string)
			if mode == "startup-stderr-fail" {
				_, _ = fmt.Fprintln(os.Stderr, "dsh: fatal boot failure")
				os.Exit(1)
			}
			if provider != "deepseek-account" || modelID != "deepseek-flash" {
				writeFrame(map[string]any{
					"jsonrpc": "2.0",
					"id":      json.RawMessage(req.ID),
					"error":   map[string]any{"code": -32603, "message": fmt.Sprintf("unexpected init route %s/%s", provider, modelID)},
				})
				continue
			}
			writeFrame(map[string]any{
				"jsonrpc": "2.0",
				"id":      json.RawMessage(req.ID),
				"result":  map[string]any{"serverInfo": map[string]any{"name": "fake-dsh", "version": "0.1"}},
			})

		case "session/resume":
			sessionID, _ = req.Params["sessionId"].(string)
			writeFrame(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "result": map[string]any{}})

		case "session/query":
			sessionID, _ = req.Params["sessionId"].(string)
			if mode == "fast-command-completed" {
				writeFrame(map[string]any{
					"jsonrpc": "2.0",
					"id":      json.RawMessage(req.ID),
					"result": map[string]any{
						"kind":      "command",
						"execution": map[string]any{"commandId": "cmd-fast-1"},
					},
				})
				writeFrame(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session.query.completed",
					"params": map[string]any{
						"sessionId":     sessionID,
						"commandId":     "cmd-fast-1",
						"finishReason":  "completed",
						"finalResponse": "fast command done",
					},
				})
				continue
			}
			writeFrame(map[string]any{
				"jsonrpc": "2.0",
				"id":      json.RawMessage(req.ID),
				"result":  map[string]any{"kind": "prompt", "messageId": "msg-1"},
			})

		case "session/wait":
			if mode == "approval-allow" {
				writeFrame(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session.event",
					"params": map[string]any{
						"sessionId": sessionID,
						"event": map[string]any{
							"seq":  10,
							"type": "tool/call",
							"data": map[string]any{"callId": "call-w-1", "name": "edit_file", "arguments": `{"file_path":"a.go"}`},
						},
					},
				})
				writeFrame(map[string]any{
					"jsonrpc": "2.0",
					"id":      "srv-apr-1",
					"method":  "approval/request",
					"params": map[string]any{
						"sessionId": sessionID,
						"toolName":  "edit_file",
						"callId":    "call-w-1",
						"reason":    "Write to a.go",
					},
				})
				// Wait for client's approval/request response.
				if scanner.Scan() {
					var aprResp struct {
						ID     string `json:"id"`
						Result struct {
							Outcome string `json:"outcome"`
						} `json:"result"`
					}
					_ = json.Unmarshal(scanner.Bytes(), &aprResp)
					writeFrame(map[string]any{
						"jsonrpc": "2.0",
						"method":  "session.event",
						"params": map[string]any{
							"sessionId": sessionID,
							"event": map[string]any{
								"seq":  11,
								"type": "assistant/message",
								"data": map[string]any{
									"message": map[string]any{
										"content": []any{map[string]any{"type": "text", "text": "approval=" + aprResp.Result.Outcome}},
									},
								},
							},
						},
					})
				}
			} else {
				writeFrame(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session.event",
					"params": map[string]any{
						"sessionId": sessionID,
						"event": map[string]any{
							"seq":  25,
							"type": "assistant/message",
							"data": map[string]any{
								"message": map[string]any{
									"content": []any{map[string]any{"type": "text", "text": "pong via sdk-preset"}},
								},
							},
						},
					},
				})
			}
			writeFrame(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "result": map[string]any{}})

		case "shutdown":
			writeFrame(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "result": map[string]any{}})
			os.Exit(0)
		}
	}
}

func TestExecuteDeepSeekSDK_ResumeAndApprovalFlow(t *testing.T) {
	initDeepSeekTestStore(t)

	dshHome := t.TempDir()
	t.Setenv("DSH_HOME", dshHome)
	t.Setenv("DEEPSEEK_API_KEY", "")
	if err := os.WriteFile(filepath.Join(dshHome, ".credentials.yaml"), []byte("version: 1\nrecords:\n  deepseek-account-platform/default:\n    kind: grant\n"), 0600); err != nil {
		t.Fatal(err)
	}

	fakeBin := filepath.Join(t.TempDir(), "dsh")
	selfExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\nAIRHELM_TEST_DSH_HELPER=1 exec %q -test.run=^TestHelperProcessDSH$\n", selfExe)
	if err := os.WriteFile(fakeBin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	binDir := filepath.Dir(fakeBin)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	repoDir := t.TempDir()

	// 1. Test resuming a native session in auto mode.
	t.Run("resume-auto", func(t *testing.T) {
		t.Setenv("AIRHELM_TEST_DSH_MODE", "resume-auto")
		task := &model.Task{
			ID:               "deepseek:session-standard-1",
			Engine:           "deepseek",
			Title:            "Ping",
			NativeSessionID:  "session-standard-1",
			IsExternalMirror: true,
			RepoPath:         repoDir,
			Model:            "deepseek-v4.1-flash",
			ApprovalMode:     ApprovalModeAuto,
			CurrentPrompt:    "ping again",
		}
		if err := store.GetStore().SaveTask(task); err != nil {
			t.Fatal(err)
		}

		mgr := &ExecutorManager{
			processes: make(map[string]*ProcessInstance),
		}
		cfg := config.DefaultConfig()
		if err := mgr.executeDeepSeekSDK(task, cfg, repoDir, "ping again", ApprovalModeAuto, true); err != nil {
			t.Fatalf("executeDeepSeekSDK failed: %v", err)
		}

		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			got, _ := store.GetStore().GetTask(task.ID)
			if got != nil && (got.Status == model.StatusFinished || got.Status == model.StatusFailed) {
				if got.Status != model.StatusFinished {
					t.Fatalf("task failed: err=%q", got.ErrorMessage)
				}
				if len(got.ChatHistory) == 0 || got.ChatHistory[len(got.ChatHistory)-1].Content != "pong via sdk-preset" {
					t.Fatalf("unexpected chat reply: %#v", got.ChatHistory)
				}
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("timed out waiting for resume-auto completion")
	})

	// 2. Test interactive runtime approval in ask mode.
	t.Run("approval-ask", func(t *testing.T) {
		t.Setenv("AIRHELM_TEST_DSH_MODE", "approval-allow")
		task := &model.Task{
			ID:            "TASK-DSH-APR-1",
			Engine:        "deepseek",
			Title:         "Edit file",
			RepoPath:      repoDir,
			Model:         "deepseek-v4.1-flash",
			ApprovalMode:  ApprovalModeAsk,
			CurrentPrompt: "edit a.go",
		}
		if err := store.GetStore().SaveTask(task); err != nil {
			t.Fatal(err)
		}

		mgr := &ExecutorManager{
			processes: make(map[string]*ProcessInstance),
		}
		cfg := config.DefaultConfig()
		if err := mgr.executeDeepSeekSDK(task, cfg, repoDir, "edit a.go", ApprovalModeAsk, false); err != nil {
			t.Fatalf("executeDeepSeekSDK failed: %v", err)
		}

		// Wait until runtime approval request surfaces, then approve it.
		approved := false
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			got, _ := store.GetStore().GetTask(task.ID)
			if got != nil && !approved && got.Status == model.StatusWaitingApproval && got.PendingApproval != nil {
				if got.PendingApproval.ToolName != "edit_file" {
					t.Fatalf("unexpected approval toolName: %q", got.PendingApproval.ToolName)
				}
				if _, err := mgr.ResolveToolApproval(task.ID, got.PendingApproval.ID, DecisionAllow); err != nil {
					t.Fatalf("ResolveToolApproval failed: %v", err)
				}
				approved = true
			}
			if got != nil && (got.Status == model.StatusFinished || got.Status == model.StatusFailed) {
				if !approved {
					t.Fatalf("task completed without triggering approval")
				}
				if got.Status != model.StatusFinished {
					t.Fatalf("task failed: %q", got.ErrorMessage)
				}
				if len(got.ChatHistory) == 0 || got.ChatHistory[len(got.ChatHistory)-1].Content != "approval=allowed-once" {
					t.Fatalf("unexpected approval reply: %#v", got.ChatHistory)
				}
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("timed out waiting for approval-ask completion")
	})

	// 3. Test startup failure surfaces clean stderr error (excluding SecCodeCheckValidity noise).
	t.Run("startup-stderr-fail", func(t *testing.T) {
		t.Setenv("AIRHELM_TEST_DSH_MODE", "startup-stderr-fail")
		task := &model.Task{
			ID:            "TASK-DSH-FAIL-1",
			Engine:        "deepseek",
			Title:         "Fail test",
			RepoPath:      repoDir,
			Model:         "deepseek-v4.1-flash",
			ApprovalMode:  ApprovalModeAuto,
			CurrentPrompt: "hi",
		}
		if err := store.GetStore().SaveTask(task); err != nil {
			t.Fatal(err)
		}
		mgr := &ExecutorManager{
			processes: make(map[string]*ProcessInstance),
		}
		cfg := config.DefaultConfig()
		if err := mgr.executeDeepSeekSDK(task, cfg, repoDir, "hi", ApprovalModeAuto, false); err != nil {
			t.Fatalf("executeDeepSeekSDK failed: %v", err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			got, _ := store.GetStore().GetTask(task.ID)
			if got != nil && got.Status == model.StatusFailed {
				if !strings.Contains(got.ErrorMessage, "fatal boot failure") || strings.Contains(got.ErrorMessage, "SecCodeCheckValidity") {
					t.Fatalf("unexpected errorMessage: %q", got.ErrorMessage)
				}
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("timed out waiting for startup-stderr-fail")
	})

	// 4. Test fast session.query.completed arriving right after session/query response (no dropped waiter race).
	t.Run("fast-command-completed", func(t *testing.T) {
		t.Setenv("AIRHELM_TEST_DSH_MODE", "fast-command-completed")
		task := &model.Task{
			ID:            "TASK-DSH-FAST-CMD-1",
			Engine:        "deepseek",
			Title:         "Fast cmd",
			RepoPath:      repoDir,
			Model:         "deepseek-v4.1-flash",
			ApprovalMode:  ApprovalModeAuto,
			CurrentPrompt: "/status",
		}
		if err := store.GetStore().SaveTask(task); err != nil {
			t.Fatal(err)
		}
		mgr := &ExecutorManager{
			processes: make(map[string]*ProcessInstance),
		}
		cfg := config.DefaultConfig()
		if err := mgr.executeDeepSeekSDK(task, cfg, repoDir, "/status", ApprovalModeAuto, false); err != nil {
			t.Fatalf("executeDeepSeekSDK failed: %v", err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			got, _ := store.GetStore().GetTask(task.ID)
			if got != nil && (got.Status == model.StatusFinished || got.Status == model.StatusFailed) {
				if got.Status != model.StatusFinished {
					t.Fatalf("task failed: err=%q", got.ErrorMessage)
				}
				if len(got.ChatHistory) == 0 || !strings.Contains(got.ChatHistory[len(got.ChatHistory)-1].Content, "fast command done") {
					t.Fatalf("unexpected fast command reply: %#v", got.ChatHistory)
				}
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("timed out waiting for fast-command-completed")
	})
}

func TestDSHRPCConnConcurrentCloseAndWrite(t *testing.T) {
	r, w := io.Pipe()
	go func() { _, _ = io.Copy(io.Discard, r) }()
	conn := newDSHRPCConn(w)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = conn.writeJSON(map[string]any{"n": n, "j": j})
			}
		}(i)
	}
	conn.Close()
	wg.Wait()
	_ = r.Close()
}
