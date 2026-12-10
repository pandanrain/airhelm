package codexclient

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/pandanrain/airhelm/local/model"
)

func TestSharedHostControlsAndNotifications(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "gov-uds-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "app.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var writes []string
	var startParams map[string]any
	var steerHadMetadata bool
	workspace := t.TempDir()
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
			case "thread/read":
				status := "active"
				if req.Params["threadId"] == "idle" {
					status = "idle"
				}
				thread := map[string]any{"id": req.Params["threadId"], "status": map[string]string{"type": status}, "cwd": workspace}
				if req.Params["threadId"] == "legacy" && req.Params["includeTurns"] == true {
					thread["turns"] = []NativeTurn{
						{ID: "legacy-older", Status: "completed"},
						{ID: "legacy-active", Status: "inProgress", Items: []NativeItem{{ID: "user-item", Type: "userMessage"}}},
					}
				}
				result = map[string]any{"thread": thread}
			case "thread/turns/list":
				if req.Params["threadId"] == "legacy" {
					err := conn.WriteJSON(map[string]any{"id": req.ID, "error": map[string]any{
						"code": -32601, "message": "list_turns is not supported yet",
					}})
					if err != nil {
						return
					}
					continue
				}
				result = map[string]any{"data": []NativeTurn{{ID: "current", Status: "inProgress"}}}
			case "thread/queue/list":
				if req.Params["threadId"] == "idle" {
					result = map[string]any{"data": []NativeQueueItem{}}
				} else if req.Params["cursor"] == "second" {
					result = map[string]any{"data": []NativeQueueItem{{ID: "q2"}}}
				} else {
					result = map[string]any{"nextCursor": "second", "data": []NativeQueueItem{{ID: "q1"}}}
				}
			case "thread/queue/add":
				mu.Lock()
				writes = append(writes, req.Method+":"+req.Params["clientUserMessageId"].(string))
				mu.Unlock()
				_ = conn.WriteJSON(map[string]any{"method": "thread/queue/updated", "params": map[string]string{"threadId": "thread"}})
			case "turn/steer", "turn/interrupt", "thread/queue/delete", "thread/queue/start":
				key := map[string]string{"turn/steer": "expectedTurnId", "turn/interrupt": "turnId", "thread/queue/delete": "queuedSubmissionId", "thread/queue/start": "queuedSubmissionId"}[req.Method]
				mu.Lock()
				if req.Method == "turn/steer" {
					_, steerHadMetadata = req.Params["responsesapiClientMetadata"]
				}
				writes = append(writes, req.Method+":"+req.Params[key].(string))
				mu.Unlock()
			case "turn/start":
				mu.Lock()
				startParams = req.Params
				writes = append(writes, req.Method+":"+req.Params["clientUserMessageId"].(string))
				mu.Unlock()
			}
			if err := conn.WriteJSON(map[string]any{"id": req.ID, "result": result}); err != nil {
				return
			}
		}
	})}
	go server.Serve(listener)
	t.Cleanup(func() { _ = server.Close() })
	host, err := OpenShared(socket)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := host.Submit(ctx, "thread", "same-text-1", "重复", ""); err != nil {
		t.Fatal(err)
	}
	if err := host.Submit(ctx, "thread", "same-text-2", "重复", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case <-host.Changes():
	case <-ctx.Done():
		t.Fatal("host notification not received")
	}
	if q, err := host.Queue(ctx, "thread"); err != nil || len(q) != 2 || q[1].ID != "q2" {
		t.Fatalf("wrong native queue %#v, %v", q, err)
	}
	if err := host.Interrupt(ctx, "thread", "previous"); err == nil {
		t.Fatal("stale turn was interrupted")
	}
	if err := host.Submit(ctx, "thread", "steer", "插话", "current"); err != nil {
		t.Fatal(err)
	}
	if err := host.Interrupt(ctx, "thread", "current"); err != nil {
		t.Fatal(err)
	}
	if err := host.QueueAction(ctx, "thread/queue/delete", "thread", "q2"); err != nil {
		t.Fatal(err)
	}
	if err := host.QueueAction(ctx, "thread/queue/start", "thread", "q1"); err != nil {
		t.Fatal(err)
	}
	relativeImage := filepath.Join(".agent_task_assets", "screenshot.png")
	absoluteImage := filepath.Join(dir, "other screenshot.png")
	remoteImage := "https://example.com/screenshot.png"
	if err := host.SubmitWithOptions(ctx, "idle", "configured", "继续", "", SubmitOptions{
		Model: "gpt-6.2-astra", Effort: "high", Env: "prod",
		Attachments: []model.TaskAttachment{{Path: relativeImage}, {Path: absoluteImage, URL: remoteImage}, {URL: remoteImage}},
	}); err != nil {
		t.Fatal(err)
	}
	legacy, cursor, err := host.Turns(ctx, "legacy", "", 1, "notLoaded")
	if err != nil || len(legacy) != 1 || legacy[0].ID != "legacy-active" || len(legacy[0].Items) != 0 || cursor == "" {
		t.Fatalf("wrong latest legacy turn: %#v, cursor %q, %v", legacy, cursor, err)
	}
	older, next, err := host.Turns(ctx, "legacy", cursor, 1, "full")
	if err != nil || len(older) != 1 || older[0].ID != "legacy-older" || next != "" {
		t.Fatalf("wrong legacy page: %#v, cursor %q, %v", older, next, err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"thread/queue/add:same-text-1", "thread/queue/add:same-text-2", "turn/steer:current", "turn/interrupt:current", "thread/queue/delete:q2", "thread/queue/start:q1", "turn/start:configured"}
	if len(writes) != len(want) {
		t.Fatalf("writes = %v, want %v", writes, want)
	}
	for i := range want {
		if writes[i] != want[i] {
			t.Fatalf("writes = %v, want %v", writes, want)
		}
	}
	if steerHadMetadata {
		t.Fatal("turn/steer received queue/start-only metadata")
	}
	metadata, _ := startParams["responsesapiClientMetadata"].(map[string]any)
	if startParams["model"] != "gpt-6.2-astra" || startParams["effort"] != "high" || metadata["gov.environment"] != "prod" {
		t.Fatalf("turn/start runtime options were not forwarded: %#v", startParams)
	}
	wantInput := []any{
		map[string]any{"type": "text", "text": "继续"},
		map[string]any{"type": "localImage", "path": filepath.Join(workspace, relativeImage)},
		map[string]any{"type": "localImage", "path": absoluteImage},
		map[string]any{"type": "image", "url": remoteImage},
	}
	if !reflect.DeepEqual(startParams["input"], wantInput) {
		t.Fatalf("turn/start input = %#v, want %#v", startParams["input"], wantInput)
	}
}

func TestProjectTurnsKeepsEqualUserMessages(t *testing.T) {
	history := ProjectTurns([]NativeTurn{
		{ID: "2", Items: []NativeItem{{ID: "second", Type: "userMessage", Content: []NativeInput{{Type: "text", Text: "same"}}}}},
		{ID: "1", Items: []NativeItem{{ID: "first", Type: "userMessage", Content: []NativeInput{{Type: "text", Text: "same"}}}}},
	}, time.Now())
	if len(history) != 2 || history[0].ID != "first" || history[1].ID != "second" {
		t.Fatalf("wrong projected history: %#v", history)
	}
}

func TestProjectTurnsSkipsEmptyReasoningSummary(t *testing.T) {
	history := ProjectTurns([]NativeTurn{
		{
			ID:     "turn-1",
			Status: "inProgress",
			Items: []NativeItem{
				{ID: "r-empty", Type: "reasoning", Summary: nil},
				{ID: "r-blank", Type: "reasoning", Summary: []string{"  ", ""}},
				{ID: "c1", Type: "commandExecution", Command: "/bin/zsh -lc \"git status\"", Status: "completed"},
				{ID: "r-nonempty", Type: "reasoning", Summary: []string{"Checking status"}},
			},
		},
	}, time.Now())
	if len(history) != 1 {
		t.Fatalf("expected 1 assistant message, got %d: %#v", len(history), history)
	}
	parts := history[0].Parts
	if len(parts) != 2 || parts[0].Kind != "tool" || parts[1].Kind != "log" || parts[1].Text != "Checking status" {
		t.Fatalf("unexpected parts (empty reasoning should be omitted): %#v", parts)
	}
}

func TestGetActiveClientPrefersSharedSocketAndInterruptLatest(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "gov-uds-active-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "app.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var interruptedTurn string
	var gotSourceKinds []any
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
			case "thread/list":
				mu.Lock()
				gotSourceKinds, _ = req.Params["sourceKinds"].([]any)
				mu.Unlock()
				result = map[string]any{"data": []any{}}
			case "thread/turns/list":
				result = map[string]any{"data": []NativeTurn{{ID: "turn-live-1", Status: "inProgress"}}}
			case "turn/interrupt":
				mu.Lock()
				interruptedTurn, _ = req.Params["turnId"].(string)
				mu.Unlock()
			}
			if err := conn.WriteJSON(map[string]any{"id": req.ID, "result": result}); err != nil {
				return
			}
		}
	})}
	go server.Serve(listener)
	t.Cleanup(func() { _ = server.Close() })

	t.Setenv("CODEX_APP_SERVER_SOCKET", socket)
	clientMu.Lock()
	if defaultClient != nil {
		_ = defaultClient.Close()
		defaultClient = nil
	}
	clientMu.Unlock()
	t.Cleanup(func() {
		clientMu.Lock()
		if defaultClient != nil {
			_ = defaultClient.Close()
			defaultClient = nil
		}
		clientMu.Unlock()
	})

	c, err := GetActiveClient()
	if err != nil {
		t.Fatalf("GetActiveClient failed: %v", err)
	}
	if !c.IsShared() {
		t.Fatal("expected GetActiveClient to prefer shared socket")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := c.ListThreads(ctx, &ThreadListParams{Limit: 10, SourceKinds: []string{"cli", "exec"}}); err != nil {
		t.Fatalf("ListThreads failed: %v", err)
	}
	if err := c.InterruptLatest(ctx, "th-1"); err != nil {
		t.Fatalf("InterruptLatest failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(gotSourceKinds) != 2 || gotSourceKinds[0] != "cli" || gotSourceKinds[1] != "exec" {
		t.Fatalf("unexpected sourceKinds: %#v", gotSourceKinds)
	}
	if interruptedTurn != "turn-live-1" {
		t.Fatalf("interruptedTurn = %q, want turn-live-1", interruptedTurn)
	}
}
