package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/pandanrain/airhelm/local/codebuddyclient"
	"github.com/pandanrain/airhelm/local/config"
	agentctx "github.com/pandanrain/airhelm/local/context"
	"github.com/pandanrain/airhelm/local/daemonipc"
	"github.com/pandanrain/airhelm/local/executor"
	"github.com/pandanrain/airhelm/local/ingress"
	"github.com/pandanrain/airhelm/local/orch"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/local/store"
	"github.com/pandanrain/airhelm/local/worktree"
)

// GetSocketPath 获取本地 IPC Unix Domain Socket 路径
func GetSocketPath() string {
	return daemonipc.GetSocketPath()
}

// GetLockPath 获取单实例排他文件锁路径
func GetLockPath() string {
	return daemonipc.GetLockPath()
}

// GetLogPath 获取守护进程运行日志路径
func GetLogPath() string {
	return daemonipc.GetLogPath()
}

// GetDaemonPID 读取锁文件中记录的活跃守护进程 PID (若未运行、未持锁或进程不存在返回 0)
func GetDaemonPID() int {
	return daemonipc.GetDaemonPID()
}

// AcquireDaemonLock 尝试获取进程级排他单实例锁 (杜绝双实例竞争)
func AcquireDaemonLock() (*os.File, error) {
	return AcquireDaemonLockAtPath(GetLockPath())
}

// AcquireDaemonLockAtPath 在指定路径尝试获取排他锁
func AcquireDaemonLockAtPath(lockPath string) (*os.File, error) {
	_ = os.MkdirAll(filepath.Dir(lockPath), 0755)

	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("打开锁文件失败: %v", err)
	}

	// 使用非阻塞排他锁 LOCK_EX | LOCK_NB
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		pidBytes, _ := os.ReadFile(lockPath)
		pidStr := strings.TrimSpace(string(pidBytes))
		if pidStr != "" {
			return nil, fmt.Errorf("已有活跃守护进程运行中 (PID: %s)，请勿重复启动", pidStr)
		}
		return nil, fmt.Errorf("已有活跃守护进程运行中 (持有锁 %s)，请勿重复启动", lockPath)
	}

	_ = f.Truncate(0)
	_, _ = f.Seek(0, 0)
	_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
	_ = f.Sync()

	return f, nil
}

// ReleaseDaemonLock 释放单实例排他锁 (锁文件永久保留，严禁 unlink，杜绝 Inode 竞争)
func ReleaseDaemonLock(f *os.File) {
	if f != nil {
		// 1. 清空/重置文件内 PID 内容，表明不再持锁
		_ = f.Truncate(0)
		_, _ = f.Seek(0, 0)
		_ = f.Sync()

		// 2. 释放文件排他锁并关闭文件句柄
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()

		// ⚠️ 绝不执行 os.Remove(lockPath)！锁文件长期保留，杜绝 Inode 竞争导致双实例
	}
}

// IPCServer 本地 Daemon IPC 服务端
type IPCServer struct {
	cfg         *config.AgentConfig
	ingressMgr  *ingress.IngressManager
	orchRuntime *daemonOrchRuntime
	orchMgr     *orch.Manager
	server      *http.Server
	listener    net.Listener
	sockPath    string
}

func NewIPCServer(cfg *config.AgentConfig) *IPCServer {
	ingressMgr := ingress.NewIngressManager(cfg)
	orchRt := newDaemonOrchRuntime(ingressMgr)
	return &IPCServer{
		cfg:         cfg,
		ingressMgr:  ingressMgr,
		orchRuntime: orchRt,
		orchMgr:     orch.NewManager(store.GetStore(), orchRt),
		sockPath:    GetSocketPath(),
	}
}

// Start 启动 Unix Domain Socket 监听服务
func (s *IPCServer) Start() error {
	_ = os.MkdirAll(filepath.Dir(s.sockPath), 0700)
	_ = os.Chmod(filepath.Dir(s.sockPath), 0700)
	_ = os.Remove(s.sockPath) // 清理旧的遗留 socket 文件

	listener, err := net.Listen("unix", s.sockPath)
	if err != nil {
		return fmt.Errorf("绑定 Unix Socket 失败 (%s): %v", s.sockPath, err)
	}
	_ = os.Chmod(s.sockPath, 0600) // 严格限定只有当前用户可访问

	s.listener = listener

	mux := http.NewServeMux()
	mux.HandleFunc("/api/ipc/ping", s.handlePing)
	mux.HandleFunc("/api/ipc/stop", s.handleStopDaemon)
	mux.HandleFunc("/api/ipc/tasks", s.handleListTasks)
	mux.HandleFunc("/api/ipc/tasks/new", s.handleNewTask)
	mux.HandleFunc("/api/ipc/tasks/pause", s.handlePauseTask)
	mux.HandleFunc("/api/ipc/tasks/correct", s.handleCorrectTask)
	mux.HandleFunc("/api/ipc/tasks/delete", s.handleDeleteTask)
	mux.HandleFunc("/api/ipc/approval/tool", s.handleToolApproval)
	s.registerOrchRoutes(mux)

	s.server = &http.Server{Handler: mux}

	// 启动后台定时巡检：周期性扫描清理闲置超 72h 的无改动空闲工作区 (启动时先做一次存量巡检)
	safego.Go(func() {
		executor.GetManager().CleanStaleIdleWorktrees(s.cfg)
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			if agentctx.GetCoordinator().IsShuttingDown() {
				return
			}
			executor.GetManager().CleanStaleIdleWorktrees(s.cfg)
		}
	})

	log.Printf("🔌 本地 Daemon IPC 服务已就绪: unix://%s", s.sockPath)
	return s.server.Serve(listener)
}

// Stop 停止 IPC 服务并清理 socket 文件
func (s *IPCServer) Stop() {
	if s.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.server.Shutdown(ctx)
	}
	if s.listener != nil {
		_ = s.listener.Close()
	}
	_ = os.Remove(s.sockPath)
}

func (s *IPCServer) handlePing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code":    0,
		"message": "pong",
		"version": "1.2.0",
		"pid":     os.Getpid(),
	})
}

func (s *IPCServer) handleStopDaemon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "已收到停止指令，正在安全平滑退出..."})
	// 异步向自身进程发送 SIGTERM 触发平滑收尾流程
	safego.Go(func() {
		time.Sleep(100 * time.Millisecond)
		p, err := os.FindProcess(os.Getpid())
		if err == nil {
			_ = p.Signal(syscall.SIGTERM)
		}
	})
}

func (s *IPCServer) handleListTasks(w http.ResponseWriter, r *http.Request) {
	tasks, err := store.GetStore().ListTasks()
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code":  0,
		"tasks": tasks,
	})
}

type NewTaskReq struct {
	Description string `json:"description"`
	Repo        string `json:"repo"`
	Agent       string `json:"agent"`
	Interactive bool   `json:"interactive"`
	TaskID      string `json:"taskId,omitempty"`
	Attachments []any  `json:"attachments,omitempty"`
}

func (s *IPCServer) handleNewTask(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if agentctx.GetCoordinator().IsShuttingDown() {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "守护进程正在退出收尾中，已拒绝接收新任务"})
		return
	}
	var req NewTaskReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "无效请求参数: " + err.Error()})
		return
	}

	task, err := s.ingressMgr.CreateCustomTask(req.Description, req.Repo, req.Agent, req.Interactive, req.TaskID, req.Attachments)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": err.Error(), "task": task})
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"code":    0,
		"message": "自定义排障任务已成功创建并启动",
		"task":    task,
	})
}

type TaskActionReq struct {
	TaskID     string `json:"taskId"`
	Resolution string `json:"resolution,omitempty"`
	Comment    string `json:"comment,omitempty"`
	Prompt     string `json:"prompt,omitempty"`
	Repo       string `json:"repo,omitempty"`
	Agent      string `json:"agent,omitempty"`
	Evidence   string `json:"evidence,omitempty"`
}

func (s *IPCServer) handlePauseTask(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var req TaskActionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": err.Error()})
		return
	}

	// 抢先急停通道：立即取消该任务正在进行的自测或 Git 阻塞操作，并级联暂停其协作子任务！
	agentctx.GetCoordinator().CancelTaskOps(req.TaskID)
	if s.orchMgr != nil {
		s.orchMgr.CancelChildren(req.TaskID)
	}
	_ = executor.GetManager().PauseExecution(req.TaskID)

	unlock := agentctx.GetCoordinator().LockTask(req.TaskID)
	defer unlock()

	if err := executor.GetManager().PauseExecution(req.TaskID); err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": err.Error()})
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "任务已成功暂停"})
}

func (s *IPCServer) handleCorrectTask(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var req TaskActionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "无效请求参数: " + err.Error()})
		return
	}

	unlock := agentctx.GetCoordinator().LockTask(req.TaskID)
	defer unlock()

	task, err := s.ingressMgr.CorrectAndResumeTask(req.TaskID, req.Prompt, req.Repo, req.Agent)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": err.Error(), "task": task})
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"code":    0,
		"message": "纠正指令已注入，模型引擎已重启推进",
		"task":    task,
	})
}

func (s *IPCServer) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "method not allowed"})
		return
	}

	taskID := r.URL.Query().Get("id")
	if taskID == "" {
		var body struct {
			TaskID string `json:"task_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		taskID = body.TaskID
	}
	if taskID == "" {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "缺少 task_id 参数"})
		return
	}

	task, err := store.GetStore().GetTask(taskID)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "任务未找到: " + err.Error()})
		return
	}

	// 1. 取消活跃进程、协作子任务与自测/MR
	agentctx.GetCoordinator().CancelTaskOps(task.ID)
	if s.orchMgr != nil {
		s.orchMgr.CancelChildren(task.ID)
	}
	_ = executor.GetManager().PauseExecution(task.ID)

	// 2. 清理工作区 (若存在)
	if task.WorktreePath != "" {
		repoPath := ""
		if repoCfg, ok := s.cfg.Repos[task.RepoName]; ok {
			repoPath = repoCfg.Path
		}
		if repoPath == "" {
			repoPath = filepath.Dir(filepath.Dir(task.WorktreePath))
		}
		_ = worktree.RemoveWorktree(repoPath, task.WorktreePath)
	}

	// 2.1 若为 CodeBuddy 会话，同步清理 CLI 记录与磁盘持久化缓存
	if task.Engine == "codebuddy" || strings.HasPrefix(task.ID, "codebuddy:") {
		sessID := task.NativeSessionID
		if sessID == "" {
			sessID = strings.TrimPrefix(task.ID, "codebuddy:")
		}
		_ = codebuddyclient.DeleteSession(sessID)
	}

	// 3. 从本地存储删除
	if err := store.GetStore().DeleteTask(task.ID); err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "message": "删除任务失败: " + err.Error()})
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"code":    0,
		"message": fmt.Sprintf("已成功删除任务 %s 并清理本地工作区现场", task.ID),
	})
}

func (s *IPCServer) handleToolApproval(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		TaskID   string `json:"taskId"`
		Engine   string `json:"engine"`
		ToolName string `json:"toolName"`
		Command  string `json:"command,omitempty"`
		Summary  string `json:"summary,omitempty"`
		RawInput string `json:"rawInput,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json payload", http.StatusBadRequest)
		return
	}
	decision, reason, err := executor.GetManager().RequestToolApproval(r.Context(), executor.ToolApprovalInput{
		TaskID:   req.TaskID,
		Engine:   req.Engine,
		ToolName: req.ToolName,
		Command:  req.Command,
		Summary:  req.Summary,
		RawInput: req.RawInput,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"decision": string(decision),
		"reason":   reason,
	})
}
