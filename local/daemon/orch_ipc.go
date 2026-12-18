package daemon

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	agentctx "github.com/pandanrain/airhelm/local/context"
	"github.com/pandanrain/airhelm/local/executor"
	"github.com/pandanrain/airhelm/local/ingress"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/orch"
	"github.com/pandanrain/airhelm/local/store"
)

// OrchBrokerBridge connects the local daemon orchestration runtime to BrokerClient
// for native mirror session resolution, native wake-ups, and fast cloud sync.
type OrchBrokerBridge interface {
	ResolveNativeTask(taskID string) (*model.Task, error)
	WakeNativeSession(parentTaskID, prompt string, meta orch.MessageMeta) error
	TriggerFastSync()
}

type daemonOrchRuntime struct {
	ingressMgr *ingress.IngressManager
	mu         sync.RWMutex
	bridge     OrchBrokerBridge
}

func newDaemonOrchRuntime(ingressMgr *ingress.IngressManager) *daemonOrchRuntime {
	return &daemonOrchRuntime{ingressMgr: ingressMgr}
}

func (r *daemonOrchRuntime) SetBridge(bridge OrchBrokerBridge) {
	r.mu.Lock()
	r.bridge = bridge
	r.mu.Unlock()
}

func (r *daemonOrchRuntime) getBridge() OrchBrokerBridge {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.bridge
}

func (r *daemonOrchRuntime) SpawnTask(opts orch.SpawnTaskOptions) (*model.Task, error) {
	extra := map[string]any{
		"model":            opts.Model,
		"env":              opts.Env,
		"effort":           opts.Effort,
		"repo_path":        opts.RepoPath,
		"approval_mode":    opts.ApprovalMode,
		"title":            opts.Title,
		"parent_task_id":   opts.ParentTaskID,
		"orch_depth":       opts.Depth,
		"orch_label":       opts.Label,
		"orch_auto_return": opts.AutoReturn,
		"orch_max_rounds":  opts.MaxRounds,
		"sender_engine":    opts.SenderEngine,
	}
	return r.ingressMgr.CreateCustomTask(opts.Prompt, opts.RepoName, opts.Engine, false, "", nil, extra)
}

func (r *daemonOrchRuntime) ResumeTask(taskID, prompt string, meta orch.MessageMeta) (*model.Task, error) {
	unlock := agentctx.GetCoordinator().LockTask(taskID)
	defer unlock()

	extra := map[string]any{
		"message_kind":   meta.MessageKind,
		"sender_task_id": meta.SenderTaskID,
		"sender_engine":  meta.SenderEngine,
		"sender_label":   meta.SenderLabel,
	}
	return r.ingressMgr.CorrectAndResumeTask(taskID, prompt, "", extra)
}

func (r *daemonOrchRuntime) EnqueuePrompt(taskID string, item model.QueuedPromptItem) (*model.Task, error) {
	unlock := agentctx.GetCoordinator().LockTask(taskID)
	defer unlock()
	return r.ingressMgr.EnqueuePrompt(taskID, item)
}

func (r *daemonOrchRuntime) IsTaskBusy(taskID string) bool {
	if executor.GetManager().IsRunning(taskID) {
		return true
	}
	if t, err := store.GetStore().GetTask(taskID); err == nil && t != nil {
		return t.Status == model.StatusRunning || t.Status == model.StatusQueued
	}
	return false
}

func (r *daemonOrchRuntime) PauseTask(taskID string) error {
	agentctx.GetCoordinator().CancelTaskOps(taskID)
	return executor.GetManager().PauseExecution(taskID)
}

func (r *daemonOrchRuntime) ResolveNativeParent(taskID string) (*model.Task, error) {
	if b := r.getBridge(); b != nil {
		return b.ResolveNativeTask(taskID)
	}
	return nil, fmt.Errorf("未连接原生会话桥接")
}

func (r *daemonOrchRuntime) WakeNativeParent(parentTaskID, prompt string, meta orch.MessageMeta) error {
	if b := r.getBridge(); b != nil {
		return b.WakeNativeSession(parentTaskID, prompt, meta)
	}
	return fmt.Errorf("未连接原生会话唤醒通道")
}

func (r *daemonOrchRuntime) TriggerSync() {
	if b := r.getBridge(); b != nil {
		b.TriggerFastSync()
	}
}

// OrchManager returns the daemon's orchestration manager.
func (s *IPCServer) OrchManager() *orch.Manager {
	return s.orchMgr
}

// SetBrokerBridge attaches BrokerClient for native session resolution, wake-up, and fast sync.
func (s *IPCServer) SetBrokerBridge(bridge OrchBrokerBridge) {
	if s.orchRuntime != nil {
		s.orchRuntime.SetBridge(bridge)
	}
}

func (s *IPCServer) registerOrchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/ipc/orch/spawn", s.handleOrchSpawn)
	mux.HandleFunc("/api/ipc/orch/send", s.handleOrchSend)
	mux.HandleFunc("/api/ipc/orch/list", s.handleOrchList)
	mux.HandleFunc("/api/ipc/orch/read", s.handleOrchRead)
	mux.HandleFunc("/api/ipc/orch/stop", s.handleOrchStop)
}

func (s *IPCServer) handleOrchSpawn(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "method not allowed"})
		return
	}
	if agentctx.GetCoordinator().IsShuttingDown() {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "守护进程正在退出收尾中，已拒绝派生子任务"})
		return
	}
	var req orch.SpawnRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "无效请求参数: " + err.Error()})
		return
	}
	res, err := s.orchMgr.Spawn(req)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": res})
}

func (s *IPCServer) handleOrchSend(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "method not allowed"})
		return
	}
	if agentctx.GetCoordinator().IsShuttingDown() {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "守护进程正在退出收尾中，已拒绝投递消息"})
		return
	}
	var req orch.SendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "无效请求参数: " + err.Error()})
		return
	}
	res, err := s.orchMgr.Send(req)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": res})
}

func (s *IPCServer) handleOrchList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	callerID := strings.TrimSpace(r.URL.Query().Get("parentTaskId"))
	codexThreadID := strings.TrimSpace(r.URL.Query().Get("codexThreadId"))
	items, err := s.orchMgr.List(callerID, codexThreadID)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": items})
}

func (s *IPCServer) handleOrchRead(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	callerID := strings.TrimSpace(r.URL.Query().Get("parentTaskId"))
	codexThreadID := strings.TrimSpace(r.URL.Query().Get("codexThreadId"))
	targetID := strings.TrimSpace(r.URL.Query().Get("taskId"))
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	res, err := s.orchMgr.Read(callerID, codexThreadID, targetID, limit)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": res})
}

func (s *IPCServer) handleOrchStop(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "method not allowed"})
		return
	}
	var req struct {
		CallerTaskID  string `json:"callerTaskId,omitempty"`
		CodexThreadID string `json:"codexThreadId,omitempty"`
		TargetTaskID  string `json:"targetTaskId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "无效请求参数: " + err.Error()})
		return
	}
	if err := s.orchMgr.Stop(req.CallerTaskID, req.CodexThreadID, req.TargetTaskID); err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "子任务已停止"})
}

// --- IPCClient orchestration methods ---

func (c *IPCClient) OrchSpawn(req orch.SpawnRequest) (*orch.SpawnResult, error) {
	body, _ := json.Marshal(req)
	resp, err := c.client.Post("http://unix/api/ipc/orch/spawn", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var res struct {
		Code    int               `json:"code"`
		Message string            `json:"message"`
		Data    *orch.SpawnResult `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	if res.Code != 0 {
		return nil, fmt.Errorf("%s", res.Message)
	}
	return res.Data, nil
}

func (c *IPCClient) OrchSend(req orch.SendRequest) (*orch.SendResult, error) {
	body, _ := json.Marshal(req)
	resp, err := c.client.Post("http://unix/api/ipc/orch/send", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var res struct {
		Code    int              `json:"code"`
		Message string           `json:"message"`
		Data    *orch.SendResult `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	if res.Code != 0 {
		return nil, fmt.Errorf("%s", res.Message)
	}
	return res.Data, nil
}

func (c *IPCClient) OrchList(callerID, codexThreadID string) ([]orch.TaskBrief, error) {
	q := url.Values{}
	if callerID != "" {
		q.Set("parentTaskId", callerID)
	}
	if codexThreadID != "" {
		q.Set("codexThreadId", codexThreadID)
	}
	resp, err := c.client.Get("http://unix/api/ipc/orch/list?" + q.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var res struct {
		Code    int              `json:"code"`
		Message string           `json:"message"`
		Data    []orch.TaskBrief `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	if res.Code != 0 {
		return nil, fmt.Errorf("%s", res.Message)
	}
	return res.Data, nil
}

func (c *IPCClient) OrchRead(callerID, codexThreadID, targetID string, limit int) (*orch.ReadResult, error) {
	q := url.Values{}
	if callerID != "" {
		q.Set("parentTaskId", callerID)
	}
	if codexThreadID != "" {
		q.Set("codexThreadId", codexThreadID)
	}
	if targetID != "" {
		q.Set("taskId", targetID)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	resp, err := c.client.Get("http://unix/api/ipc/orch/read?" + q.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var res struct {
		Code    int              `json:"code"`
		Message string           `json:"message"`
		Data    *orch.ReadResult `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	if res.Code != 0 {
		return nil, fmt.Errorf("%s", res.Message)
	}
	return res.Data, nil
}

func (c *IPCClient) OrchStop(callerID, codexThreadID, targetID string) error {
	body, _ := json.Marshal(map[string]any{
		"callerTaskId":  callerID,
		"codexThreadId": codexThreadID,
		"targetTaskId":  targetID,
	})
	resp, err := c.client.Post("http://unix/api/ipc/orch/stop", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var res struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return err
	}
	if res.Code != 0 {
		return fmt.Errorf("%s", res.Message)
	}
	return nil
}
