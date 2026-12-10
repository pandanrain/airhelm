package daemon

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/store"
)

func TestDaemonIPC_Endpoints(t *testing.T) {
	tempDir := t.TempDir()
	storeFile := filepath.Join(tempDir, "tasks.json")
	testStore := store.NewLocalStore(storeFile)
	store.SetDefaultStoreForTest(testStore)

	cfg := &config.AgentConfig{
		WorkspaceRoot: tempDir,
	}

	srv := NewIPCServer(cfg)

	// 1. 测试 Ping
	reqPing := httptest.NewRequest(http.MethodGet, "/api/ipc/ping", nil)
	recPing := httptest.NewRecorder()
	srv.handlePing(recPing, reqPing)
	if recPing.Code != http.StatusOK {
		t.Fatalf("Ping status code = %d, want 200", recPing.Code)
	}

	// 2. 测试 List Tasks
	task := &model.Task{
		ID:             "T1001",
		Title:          "测试缺陷",
		Status:         model.StatusRunning,
		CurrentVersion: 1,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}
	_ = testStore.SaveTask(task)

	reqList := httptest.NewRequest(http.MethodGet, "/api/ipc/tasks", nil)
	recList := httptest.NewRecorder()
	srv.handleListTasks(recList, reqList)

	var listRes struct {
		Code  int           `json:"code"`
		Tasks []*model.Task `json:"tasks"`
	}
	if err := json.Unmarshal(recList.Body.Bytes(), &listRes); err != nil || listRes.Code != 0 || len(listRes.Tasks) != 1 {
		t.Fatalf("ListTasks failed: %+v", listRes)
	}

	// 3. 测试 Correct Task - 任务不存在
	correctBody, _ := json.Marshal(map[string]any{
		"taskId": "T9999",
		"prompt": "排查内存泄漏",
	})
	reqCorrect := httptest.NewRequest(http.MethodPost, "/api/ipc/tasks/correct", bytes.NewReader(correctBody))
	recCorrect := httptest.NewRecorder()
	srv.handleCorrectTask(recCorrect, reqCorrect)

	var correctRes struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(recCorrect.Body.Bytes(), &correctRes)
	if correctRes.Code == 0 {
		t.Fatalf("预期找不到任务错误，但返回了 code 0: %s", correctRes.Message)
	}
}

func TestDaemonLock_SingleInstance(t *testing.T) {
	tempDir := t.TempDir()
	lockPath := filepath.Join(tempDir, "test_daemon.lock")

	// 1. 首次获取锁应成功
	lock1, err := AcquireDaemonLockAtPath(lockPath)
	if err != nil {
		t.Fatalf("首次获取锁失败: %v", err)
	}
	defer ReleaseDaemonLock(lock1)

	// 2. 第二次获取锁应被互斥拒绝 (防双开)
	lock2, err := AcquireDaemonLockAtPath(lockPath)
	if err == nil {
		ReleaseDaemonLock(lock2)
		t.Fatalf("预期第二次获取锁失败，但成功获取了锁")
	}

	// 3. 释放锁后应能重新获取，且锁文件未被 unlink (常驻锁设计)
	ReleaseDaemonLock(lock1)
	if _, err := os.Stat(lockPath); os.IsNotExist(err) {
		t.Fatalf("释放锁后文件不应被删除，应常驻保持不变")
	}

	lock3, err := AcquireDaemonLockAtPath(lockPath)
	if err != nil {
		t.Fatalf("释放锁后重新获取失败: %v", err)
	}
	ReleaseDaemonLock(lock3)
}
