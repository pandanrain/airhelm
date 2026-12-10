package daemon

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/orch"
	"github.com/pandanrain/airhelm/local/store"
)

func TestDaemonIPC_OrchListReadStopAndValidation(t *testing.T) {
	tempDir := t.TempDir()
	testStore := store.NewLocalStore(filepath.Join(tempDir, "tasks.json"))
	store.SetDefaultStoreForTest(testStore)

	parent := &model.Task{
		ID:        "TASK-PARENT",
		Engine:    "antigravity",
		Status:    model.StatusRunning,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	child := &model.Task{
		ID:             "TASK-CHILD-1",
		ParentTaskID:   parent.ID,
		Engine:         "codex",
		OrchDepth:      1,
		OrchLabel:      "codex-review",
		OrchAutoReturn: true,
		OrchRound:      1,
		OrchMaxRounds:  6,
		Status:         model.StatusFinished,
		ChatHistory: []model.ChatMessage{
			{Role: "user", Content: "review diff", CreatedAt: time.Now()},
			{Role: "assistant", Content: "LGTM", CreatedAt: time.Now()},
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	_ = testStore.SaveTask(parent)
	_ = testStore.SaveTask(child)

	srv := NewIPCServer(&config.AgentConfig{WorkspaceRoot: tempDir})

	// 1. List children
	reqList := httptest.NewRequest(http.MethodGet, "/api/ipc/orch/list?parentTaskId=TASK-PARENT", nil)
	recList := httptest.NewRecorder()
	srv.handleOrchList(recList, reqList)
	var listRes struct {
		Code int              `json:"code"`
		Data []orch.TaskBrief `json:"data"`
	}
	if err := json.Unmarshal(recList.Body.Bytes(), &listRes); err != nil || listRes.Code != 0 || len(listRes.Data) != 1 {
		t.Fatalf("handleOrchList failed: %+v raw=%s", listRes, recList.Body.String())
	}
	if listRes.Data[0].TaskID != child.ID || listRes.Data[0].LastReply != "LGTM" {
		t.Fatalf("unexpected child brief: %+v", listRes.Data[0])
	}

	// 2. Read child
	reqRead := httptest.NewRequest(http.MethodGet, "/api/ipc/orch/read?parentTaskId=TASK-PARENT&taskId=TASK-CHILD-1", nil)
	recRead := httptest.NewRecorder()
	srv.handleOrchRead(recRead, reqRead)
	var readRes struct {
		Code int              `json:"code"`
		Data *orch.ReadResult `json:"data"`
	}
	if err := json.Unmarshal(recRead.Body.Bytes(), &readRes); err != nil || readRes.Code != 0 || readRes.Data == nil || len(readRes.Data.Messages) != 2 {
		t.Fatalf("handleOrchRead failed: %+v raw=%s", readRes, recRead.Body.String())
	}

	// 3. Reject spawn with invalid engine
	badBody, _ := json.Marshal(orch.SpawnRequest{
		ParentTaskID: parent.ID,
		Engine:       "unknown-engine",
		Prompt:       "test",
	})
	reqBad := httptest.NewRequest(http.MethodPost, "/api/ipc/orch/spawn", bytes.NewReader(badBody))
	recBad := httptest.NewRecorder()
	srv.handleOrchSpawn(recBad, reqBad)
	var badRes struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(recBad.Body.Bytes(), &badRes)
	if badRes.Code == 0 {
		t.Fatalf("expected non-zero code for unsupported engine")
	}

	// 4. Stop child disables auto-return
	stopBody, _ := json.Marshal(map[string]any{
		"callerTaskId": parent.ID,
		"targetTaskId": child.ID,
	})
	reqStop := httptest.NewRequest(http.MethodPost, "/api/ipc/orch/stop", bytes.NewReader(stopBody))
	recStop := httptest.NewRecorder()
	srv.handleOrchStop(recStop, reqStop)
	var stopRes struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(recStop.Body.Bytes(), &stopRes)
	if stopRes.Code != 0 {
		t.Fatalf("handleOrchStop failed: %s", recStop.Body.String())
	}
	updatedChild, _ := testStore.GetTask(child.ID)
	if updatedChild.OrchAutoReturn {
		t.Fatalf("expected OrchAutoReturn=false after stop")
	}
}
