package brokerclient

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/proto"
)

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
