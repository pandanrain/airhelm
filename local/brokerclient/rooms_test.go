package brokerclient

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/proto"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestExtractFinalRoomReplyOmitsParts(t *testing.T) {
	task := &model.Task{
		ID: "TASK-1",
		ChatHistory: []model.ChatMessage{
			{Role: "user", Content: "question"},
			{
				Role:    "assistant",
				Content: "第一轮草稿",
				Parts:   []model.ChatPart{{Kind: "tool", Name: "bash", Output: "secret"}},
			},
			{
				Role:    "assistant",
				Content: "最终结论：服务配置缺失。",
				Parts:   []model.ChatPart{{Kind: "tool", Name: "read_file", Output: "/Users/alice/.env"}},
			},
		},
	}

	got := extractFinalRoomReply(task)
	if got != "最终结论：服务配置缺失。" {
		t.Fatalf("unexpected final reply: %q", got)
	}
}

func TestExtractFinalRoomErrorSurfacesModelLog(t *testing.T) {
	task := &model.Task{
		ID:           "TASK-ERR",
		Status:       model.StatusFailed,
		ErrorMessage: "exit status 1",
		ChatHistory: []model.ChatMessage{
			{Role: "user", Content: "review"},
			{
				Role: "assistant",
				Parts: []model.ChatPart{
					{Kind: "log", Text: "Reading additional input from stdin...\nThe 'gpt-6.2-astra' model is not supported."},
				},
			},
		},
	}

	got := extractFinalRoomError(task)
	if got != "exit status 1: The 'gpt-6.2-astra' model is not supported." {
		t.Fatalf("unexpected room error: %q", got)
	}
}

func TestSyncRoomTaskStatusesDeduplicates(t *testing.T) {
	var calls atomic.Int32
	gotCh := make(chan proto.RoomAgentCallbackRequest, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/agent/rooms/callback" {
			calls.Add(1)
			var p proto.RoomAgentCallbackRequest
			_ = json.NewDecoder(r.Body).Decode(&p)
			gotCh <- p
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code":0,"data":{"ok":true}}`))
		}
	}))
	defer srv.Close()

	client := &BrokerClient{
		cfg: &config.AgentConfig{
			RemoteControl: config.RemoteControlConfig{ServerURL: srv.URL},
		},
		deviceID:   "dev-test",
		token:      "secret-test",
		httpClient: srv.Client(),
	}

	task := &model.Task{
		ID:                 "TASK-R1",
		Status:             model.StatusWaitingApproval,
		RoomID:             "room-1",
		RoomAgentID:        "rag-1",
		RoomReplyMessageID: "rmsg-1",
	}

	client.syncRoomTaskStatuses([]*model.Task{task})
	client.syncRoomTaskStatuses([]*model.Task{task})
	first := <-gotCh
	if first.Status != "waiting_approval" {
		t.Fatalf("expected waiting_approval callback, got %q", first.Status)
	}

	// Send completed transition
	task.Status = model.StatusFinished
	task.ChatHistory = []model.ChatMessage{{Role: "assistant", Content: "已完成排查"}}
	client.syncRoomTaskStatuses([]*model.Task{task})
	second := <-gotCh
	if second.Status != "completed" || second.Content != "已完成排查" {
		t.Fatalf("unexpected completed callback: %+v", second)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected exactly 2 deduplicated callbacks, got %d", calls.Load())
	}
}

func TestNormalizeRoomApprovalMode(t *testing.T) {
	cases := map[string]string{
		"":          "read-only",
		"read-only": "read-only",
		"READ-ONLY": "read-only",
		"ask":       "ask",
		" ASK ":     "ask",
		"auto":      "auto",
		"Auto":      "auto",
		"unknown":   "read-only",
	}
	for in, want := range cases {
		if got := normalizeRoomApprovalMode(in); got != want {
			t.Fatalf("normalizeRoomApprovalMode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolveRoomReasoningEffortDefaultsToLow(t *testing.T) {
	if got := resolveRoomReasoningEffort("antigravity", "gemini-4-hydrogen", ""); got != "low" {
		t.Fatalf("default room effort = %q, want %q", got, "low")
	}
	if got := resolveRoomReasoningEffort("antigravity", "gemini-4-hydrogen", "high"); got != "high" {
		t.Fatalf("explicit room effort = %q, want %q", got, "high")
	}
	if got := resolveRoomReasoningEffort("antigravity", "gemini-4-hydrogen-medium", ""); got != "medium" {
		t.Fatalf("model suffix room effort = %q, want %q", got, "medium")
	}
	if got := resolveRoomReasoningEffort("codex", "", ""); got != "low" {
		t.Fatalf("default codex room effort = %q, want %q", got, "low")
	}
}

func TestExtractLiveRoomProgressAndThrottledSync(t *testing.T) {
	// 1. Tool call part takes priority without leaking arguments/output
	taskTool := &model.Task{
		Status:       model.StatusRunning,
		CurrentStage: "🚀 模型已启动",
		ChatHistory: []model.ChatMessage{
			{
				Role: "assistant",
				Parts: []model.ChatPart{
					{Kind: "tool", Name: "read_file", Output: "secret content"},
				},
			},
		},
	}
	if got := extractLiveRoomProgress(taskTool); got != "正在调用工具: read_file" {
		t.Fatalf("expected tool progress, got %q", got)
	}

	// 2. Log part strips ANSI and keeps latest 2 meaningful lines
	taskLog := &model.Task{
		Status: model.StatusRunning,
		ChatHistory: []model.ChatMessage{
			{
				Role: "assistant",
				Parts: []model.ChatPart{
					{Kind: "log", Text: "Reading additional input from stdin...\n\x1b[32mline1\x1b[0m\nline2\nline3"},
				},
			},
		},
	}
	if got := extractLiveRoomProgress(taskLog); got != "line2\nline3" {
		t.Fatalf("expected latest 2 cleaned log lines, got %q", got)
	}

	// 3. Fallback to CurrentStage when no assistant parts yet
	taskStage := &model.Task{
		Status:       model.StatusRunning,
		CurrentStage: "🚀 已连接 Codex app-server，正在处理...",
	}
	if got := extractLiveRoomProgress(taskStage); got != "🚀 已连接 Codex app-server，正在处理..." {
		t.Fatalf("expected CurrentStage fallback, got %q", got)
	}

	// 4. Live progress updates deduplicate identical content, send changed content, and allow completion overwrite
	var calls atomic.Int32
	gotCh := make(chan proto.RoomAgentCallbackRequest, 8)
	httpClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/api/agent/rooms/callback" {
				calls.Add(1)
				var p proto.RoomAgentCallbackRequest
				_ = json.NewDecoder(r.Body).Decode(&p)
				gotCh <- p
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"code":0,"data":{"ok":true}}`)),
			}, nil
		}),
	}

	client := &BrokerClient{
		cfg: &config.AgentConfig{
			RemoteControl: config.RemoteControlConfig{ServerURL: "http://mock-relay.local"},
		},
		deviceID:             "dev-live",
		token:                "secret-live",
		httpClient:           httpClient,
		roomProgressThrottle: -1, // disable throttle for deterministic unit test
	}

	liveTask := &model.Task{
		ID:                 "TASK-LIVE",
		Status:             model.StatusRunning,
		CurrentStage:       "正在连接引擎...",
		RoomID:             "room-live",
		RoomAgentID:        "rag-live",
		RoomReplyMessageID: "rmsg-live",
	}

	client.syncRoomTaskStatuses([]*model.Task{liveTask})
	client.syncRoomTaskStatuses([]*model.Task{liveTask}) // duplicate progress -> skipped
	p1 := <-gotCh
	if p1.Status != "running" || p1.Content != "正在连接引擎..." {
		t.Fatalf("unexpected first live progress: %+v", p1)
	}

	liveTask.ChatHistory = []model.ChatMessage{
		{Role: "assistant", Parts: []model.ChatPart{{Kind: "tool", Name: "grep_search"}}},
	}
	client.syncRoomTaskStatuses([]*model.Task{liveTask})
	p2 := <-gotCh
	if p2.Status != "running" || p2.Content != "正在调用工具: grep_search" {
		t.Fatalf("unexpected second live progress: %+v", p2)
	}

	liveTask.Status = model.StatusFinished
	liveTask.ChatHistory = []model.ChatMessage{
		{Role: "assistant", Content: "最终结论：已定位问题。"},
	}
	client.syncRoomTaskStatuses([]*model.Task{liveTask})
	p3 := <-gotCh
	if p3.Status != "completed" || p3.Content != "最终结论：已定位问题。" {
		t.Fatalf("unexpected completed callback: %+v", p3)
	}
	if calls.Load() != 3 {
		t.Fatalf("expected 3 callbacks (progress1, progress2, completed), got %d", calls.Load())
	}
}
