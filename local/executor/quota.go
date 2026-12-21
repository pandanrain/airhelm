package executor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	agentctx "github.com/pandanrain/airhelm/local/context"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/local/store"
	"github.com/pandanrain/airhelm/local/worktree"
)

var (
	// ErrDiskQuotaFull 活跃工作区配额已满且无法安全回收时返回的错误
	ErrDiskQuotaFull = errors.New("活跃工作区配额已满 (9/9) 且现有工作区均有未完成的代码改动，等待人工处理或腾挪")
)

// TryAcquireSlot 尝试获取设备执行槽；若槽位已满，则将任务入队并返回等待队列位置
func (m *ExecutorManager) TryAcquireSlot(taskID string, runner func() error) (granted bool, queuePos int) {
	return m.TryAcquireSlotForEngine(taskID, "", 0, runner)
}

func (m *ExecutorManager) runningCountForEngineLocked(engine string) int {
	if engine == "" {
		return 0
	}
	count := 0
	for _, inst := range m.processes {
		if inst != nil && inst.Engine == engine {
			count++
		}
	}
	return count
}

func (m *ExecutorManager) canAcquireEngineLocked(engine string, maxEngineConc int) bool {
	if maxEngineConc <= 0 || engine == "" {
		return true
	}
	return m.runningCountForEngineLocked(engine) < maxEngineConc
}

func (m *ExecutorManager) hasQueuedTaskForEngineLocked(engine string, maxEngineConc int) bool {
	if engine == "" || maxEngineConc <= 0 {
		return false
	}
	for _, id := range m.slotQueue {
		if meta, ok := m.pendingMeta[id]; ok && meta.Engine == engine {
			return true
		}
	}
	return false
}

func normalizeWorkspaceKey(workspacePath string) string {
	trimmed := strings.TrimSpace(workspacePath)
	if trimmed == "" {
		return ""
	}
	return filepath.Clean(trimmed)
}

func (m *ExecutorManager) hasWorkspaceConflictLocked(workspacePath string, readOnly bool) bool {
	if readOnly {
		return false
	}
	key := normalizeWorkspaceKey(workspacePath)
	if key == "" {
		return false
	}
	for _, inst := range m.processes {
		if inst == nil || inst.ReadOnly {
			continue
		}
		if normalizeWorkspaceKey(inst.WorkspacePath) == key {
			return true
		}
	}
	return false
}

func (m *ExecutorManager) hasQueuedTaskForWorkspaceLocked(workspacePath string, readOnly bool) bool {
	if readOnly {
		return false
	}
	key := normalizeWorkspaceKey(workspacePath)
	if key == "" {
		return false
	}
	for _, id := range m.slotQueue {
		meta, ok := m.pendingMeta[id]
		if ok && !meta.ReadOnly && normalizeWorkspaceKey(meta.WorkspacePath) == key {
			return true
		}
	}
	return false
}

// TryAcquireSlotForEngine 尝试获取设备执行槽，同时尊重外部引擎声明的单引擎并发上限（maxEngineConc > 0）。
func (m *ExecutorManager) TryAcquireSlotForEngine(taskID, engine string, maxEngineConc int, runner func() error) (granted bool, queuePos int) {
	return m.TryAcquireSlotForExecution(taskID, engine, maxEngineConc, "", false, runner)
}

// TryAcquireSlotForExecution 尝试获取设备执行槽，同时尊重单引擎并发上限与同仓库写入互斥。
func (m *ExecutorManager) TryAcquireSlotForExecution(taskID, engine string, maxEngineConc int, workspacePath string, readOnly bool, runner func() error) (granted bool, queuePos int) {
	cfg, err := config.LoadConfig()
	if err != nil {
		cfg = config.DefaultConfig()
	}
	maxSlots := cfg.GetMaxConcurrentSlots()
	wsKey := normalizeWorkspaceKey(workspacePath)

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.pendingRunners == nil {
		m.pendingRunners = make(map[string]func() error)
	}
	if m.pendingMeta == nil {
		m.pendingMeta = make(map[string]slotMeta)
	}

	// 1. 若全局槽位未满、引擎未达单实例并发上限且同仓库无写入冲突：
	//    - 若队列全空，直接授予；
	//    - 若队列非空但只堵着别的受限引擎或别的仓库任务，也允许无冲突任务直接运行避免队头阻塞。
	canRunNow := len(m.processes) < maxSlots &&
		m.canAcquireEngineLocked(engine, maxEngineConc) &&
		!m.hasWorkspaceConflictLocked(wsKey, readOnly)
	if canRunNow {
		if len(m.slotQueue) == 0 {
			return true, 0
		}
		if !m.hasQueuedTaskForEngineLocked(engine, maxEngineConc) && !m.hasQueuedTaskForWorkspaceLocked(wsKey, readOnly) {
			noRunnableQueued := true
			for _, id := range m.slotQueue {
				meta := m.pendingMeta[id]
				if m.canAcquireEngineLocked(meta.Engine, meta.MaxEngineConcurrency) &&
					!m.hasWorkspaceConflictLocked(meta.WorkspacePath, meta.ReadOnly) {
					noRunnableQueued = false
					break
				}
			}
			if noRunnableQueued {
				return true, 0
			}
		}
	}

	// 2. 槽位已满、引擎并发受限或同仓库写入互斥：进入排队队列
	inQueue := false
	for _, id := range m.slotQueue {
		if id == taskID {
			inQueue = true
			break
		}
	}
	if !inQueue {
		m.slotQueue = append(m.slotQueue, taskID)
	}
	if runner != nil {
		m.pendingRunners[taskID] = runner
	}
	m.pendingMeta[taskID] = slotMeta{
		Engine:               engine,
		MaxEngineConcurrency: maxEngineConc,
		WorkspacePath:        wsKey,
		ReadOnly:             readOnly,
	}

	// 计算当前任务在队列中的位置 (1-based)
	pos := 1
	for idx, id := range m.slotQueue {
		if id == taskID {
			pos = idx + 1
			break
		}
	}

	return false, pos
}

// ReleaseSlot 释放指定任务占用的执行槽，并自动调度唤醒排队中的下一个可运行任务
func (m *ExecutorManager) ReleaseSlot(taskID string) {
	m.mu.Lock()
	if cur, ok := m.processes[taskID]; ok && cur != nil {
		delete(m.processes, taskID)
	}

	// 若系统正在平滑退出关机中，严禁唤醒并调度排队任务！
	if agentctx.GetCoordinator().IsShuttingDown() {
		m.mu.Unlock()
		return
	}

	// 检查是否有排队等待执行槽且当前引擎并发及同仓库写入均允许的任务
	var nextTaskID string
	var nextRunner func() error
	for idx, queuedID := range m.slotQueue {
		meta := m.pendingMeta[queuedID]
		if !m.canAcquireEngineLocked(meta.Engine, meta.MaxEngineConcurrency) ||
			m.hasWorkspaceConflictLocked(meta.WorkspacePath, meta.ReadOnly) {
			continue
		}
		nextTaskID = queuedID
		m.slotQueue = append(m.slotQueue[:idx], m.slotQueue[idx+1:]...)
		nextRunner = m.pendingRunners[nextTaskID]
		delete(m.pendingRunners, nextTaskID)
		delete(m.pendingMeta, nextTaskID)
		break
	}
	m.mu.Unlock()

	if nextRunner != nil {
		log.Printf("🤖 [ExecutionSlot] 任务 %s 执行结束释放槽位，自动调度排队任务: %s", taskID, nextTaskID)
		safego.Go(func() {
			if err := nextRunner(); err != nil {
				log.Printf("⚠️ [ExecutionSlot] 调度排队任务 %s 失败: %v，自动标记并继续唤醒后续排队任务", nextTaskID, err)
				_ = store.GetStore().UpdateTask(nextTaskID, func(t *model.Task) {
					t.Status = model.StatusFailed
					t.ErrorMessage = fmt.Sprintf("出队调度失败: %v", err)
					t.CurrentStage = "❌ 调度执行异常中断"
					t.UpdatedAt = time.Now()
				})
				// 关键修复：队首启动失败绝不卡死槽位，立即递归释放并继续调度后续任务填充空槽
				m.ReleaseSlot(nextTaskID)
			}
		})
	}
}

// CancelAllQueuedTasks 清空并返回所有排队中的任务 ID
func (m *ExecutorManager) CancelAllQueuedTasks() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	queued := make([]string, len(m.slotQueue))
	copy(queued, m.slotQueue)
	m.slotQueue = nil
	m.pendingRunners = make(map[string]func() error)
	m.pendingMeta = make(map[string]slotMeta)
	return queued
}

// EnsureTaskWorktreeWithQuota prepares an isolated Git worktree for optional worktree-mode tasks,
// enforcing the active worktree disk quota (default max: 9), safe LRU eviction of clean/baseline
// worktrees, and idempotent reconstruction across restarts.
//
// Standard interactive tasks execute directly in the repository's main working directory by default
// (serialized per repository for write tasks); this method remains for isolated worktree tasks and
// quota/eviction management.
func (m *ExecutorManager) EnsureTaskWorktreeWithQuota(task *model.Task, cfg *config.AgentConfig) (string, string, error) {
	if cfg == nil {
		cfg = config.DefaultConfig()
	}

	// 0. 未选仓库：直接使用轻量会话空间，不占用 Git Worktree 隔离目录，毫秒级就绪
	if task.RepoName == "" || task.RepoName == "none" || task.RepoName == "未指定仓库" {
		sessionDir := filepath.Join(cfg.WorkspaceRoot, ".sessions", strings.ToLower(task.ID))
		if err := os.MkdirAll(sessionDir, 0755); err != nil {
			return "", "", fmt.Errorf("创建轻量会话目录失败: %w", err)
		}
		return sessionDir, "", nil
	}

	// 1. 若当前任务工作区路径已存在且物理目录有效，直接复用 (不消耗新磁盘配额)
	if task.WorktreePath != "" {
		if fi, err := os.Stat(task.WorktreePath); err == nil && fi.IsDir() {
			worktree.ExcludeAgentMaterials(task.WorktreePath)
			baseSHA := task.BaseCommitSHA
			if baseSHA == "" {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				revCmd := exec.CommandContext(ctx, "git", "rev-parse", "HEAD")
				revCmd.Dir = task.WorktreePath
				if out, e := revCmd.Output(); e == nil {
					baseSHA = strings.TrimSpace(string(out))
				}
				cancel()
			}
			return task.WorktreePath, baseSHA, nil
		}
	}

	// 2. 准备分配/重建物理工作区路径
	targetDir := filepath.Join(cfg.WorkspaceRoot, ".worktrees", strings.ToLower(task.ID))

	// 2.1 检查目标目录是否本来就存在
	if fi, err := os.Stat(targetDir); err == nil && fi.IsDir() {
		worktree.ExcludeAgentMaterials(targetDir)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		revCmd := exec.CommandContext(ctx, "git", "rev-parse", "HEAD")
		revCmd.Dir = targetDir
		baseSHA := ""
		if out, e := revCmd.Output(); e == nil {
			baseSHA = strings.TrimSpace(string(out))
		}
		cancel()
		return targetDir, baseSHA, nil
	}

	// 2.2 需要创建新目录：核验磁盘配额 (上限默认 9)
	maxWT := cfg.GetMaxWorktrees()
	currentActive := worktree.CountActiveWorktrees(cfg.WorkspaceRoot)

	if currentActive >= maxWT {
		// 尝试通过 LRU 淘汰空闲且干净的旧工作区
		evicted := m.tryLRUEvictIdleCleanWorktree(cfg, task.ID)
		if !evicted {
			return "", "", fmt.Errorf("活跃工作区已达上限 (%d/%d)，且现有工作区均有未完成的代码改动，等待人工处理或腾挪: %w", currentActive, maxWT, ErrDiskQuotaFull)
		}
	}

	// 2.3 获取仓库配置
	repoCfg, ok := cfg.Repos[task.RepoName]
	repoPath := task.RepoPath
	baseBranch := task.BaseBranch
	if ok {
		if repoPath == "" {
			repoPath = repoCfg.Path
		}
		if baseBranch == "" {
			baseBranch = repoCfg.BaseBranch
		}
	}
	if repoPath == "" {
		repoPath = filepath.Join(cfg.WorkspaceRoot, task.RepoName)
	}

	branchName := task.BranchName
	if branchName == "" {
		branchName = fmt.Sprintf("task/%s", strings.ToLower(task.ID))
	}

	// 优先采用记录的基线 SHA 重建，确保断点还原绝对一致
	startPoint := task.BaseCommitSHA
	if startPoint == "" {
		startPoint = baseBranch
	}

	baseSHA, err := worktree.EnsureWorktree(repoPath, branchName, targetDir, startPoint)
	if err != nil {
		return "", "", fmt.Errorf("创建/重建工作区失败: %w", err)
	}

	worktree.ExcludeAgentMaterials(targetDir)
	return targetDir, baseSHA, nil
}

// tryLRUEvictIdleCleanWorktree 尝试通过 LRU 策略淘汰一个空闲且干净的工作区 (HEAD等于基线且无改动)
func (m *ExecutorManager) tryLRUEvictIdleCleanWorktree(cfg *config.AgentConfig, currentTaskID string) bool {
	st := store.GetStore()
	if st == nil {
		return false
	}
	tasks, err := st.ListTasks()
	if err != nil {
		return false
	}

	type candidate struct {
		task       *model.Task
		lastUsedAt time.Time
	}
	var candidates []candidate

	for _, t := range tasks {
		if t.ID == currentTaskID || m.IsRunning(t.ID) || t.WorktreePath == "" {
			continue
		}
		if _, err := os.Stat(t.WorktreePath); err != nil {
			continue
		}
		if worktree.IsCleanAndBaseline(t.WorktreePath, t.BaseCommitSHA) {
			candidates = append(candidates, candidate{
				task:       t,
				lastUsedAt: t.GetLastUsedAt(),
			})
		}
	}

	if len(candidates) == 0 {
		return false
	}

	// 按最近使用时间升序排列 (最久未使用的在最前)
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].lastUsedAt.Before(candidates[j].lastUsedAt)
	})

	oldest := candidates[0].task
	repoPath := oldest.RepoPath
	if repoPath == "" {
		if rCfg, ok := cfg.Repos[oldest.RepoName]; ok {
			repoPath = rCfg.Path
		}
	}
	if repoPath == "" {
		repoPath = filepath.Join(cfg.WorkspaceRoot, oldest.RepoName)
	}

	if err := worktree.RemoveWorktree(repoPath, oldest.WorktreePath); err == nil {
		_ = st.UpdateTask(oldest.ID, func(t *model.Task) {
			t.WorktreePath = ""
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("🧹 [%s] 工作区配额已满，由于现场无实质改动，物理目录已由 LRU 策略安全回收释放", time.Now().Format("15:04:05")))
		})
		log.Printf("🧹 [LRU回收] 工作区配额满，已安全释放最久未使用的无改动目录: %s (任务: %s)", oldest.WorktreePath, oldest.ID)
		return true
	}
	return false
}

// RecycleTaskWorktreeIfSafe 第一版保守安全回收：仅回收空闲、干净且 HEAD 等于基线 SHA 的工作区目录
func (m *ExecutorManager) RecycleTaskWorktreeIfSafe(task *model.Task) bool {
	if task == nil || task.WorktreePath == "" || task.BaseCommitSHA == "" {
		return false
	}
	if m.IsRunning(task.ID) {
		return false
	}
	if !worktree.IsCleanAndBaseline(task.WorktreePath, task.BaseCommitSHA) {
		return false
	}

	cfg, _ := config.LoadConfig()
	repoPath := task.RepoPath
	if repoPath == "" && cfg != nil {
		if rCfg, ok := cfg.Repos[task.RepoName]; ok {
			repoPath = rCfg.Path
		}
	}
	if repoPath == "" && cfg != nil {
		repoPath = filepath.Join(cfg.WorkspaceRoot, task.RepoName)
	}

	if err := worktree.RemoveWorktree(repoPath, task.WorktreePath); err == nil {
		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.WorktreePath = ""
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("🧹 [%s] 任务现场未产生实质代码改动 (HEAD等于基线且工作区干净)，物理工作区已安全回收", time.Now().Format("15:04:05")))
		})
		log.Printf("🧹 [安全回收] 任务 %s 现场未产生代码改动，已安全释放物理目录: %s", task.ID, task.WorktreePath)
		return true
	}
	return false
}

// CleanStaleIdleWorktrees 周期性扫描并清理闲置超 72h 且无任何改动的空闲工作区
func (m *ExecutorManager) CleanStaleIdleWorktrees(cfg *config.AgentConfig) int {
	if cfg == nil {
		cfg = config.DefaultConfig()
	}
	st := store.GetStore()
	if st == nil {
		return 0
	}
	ttl := cfg.GetWorktreeIdleTTL()
	tasks, err := st.ListTasks()
	if err != nil {
		return 0
	}
	cleaned := 0

	for _, t := range tasks {
		if m.IsRunning(t.ID) || t.WorktreePath == "" || t.BaseCommitSHA == "" {
			continue
		}
		if _, err := os.Stat(t.WorktreePath); err != nil {
			continue
		}
		// 检查闲置时间是否超过阈值 (默认 72h)
		if time.Since(t.GetLastUsedAt()) > ttl {
			if worktree.IsCleanAndBaseline(t.WorktreePath, t.BaseCommitSHA) {
				repoPath := t.RepoPath
				if repoPath == "" {
					if rCfg, ok := cfg.Repos[t.RepoName]; ok {
						repoPath = rCfg.Path
					}
				}
				if repoPath == "" {
					repoPath = filepath.Join(cfg.WorkspaceRoot, t.RepoName)
				}
				if err := worktree.RemoveWorktree(repoPath, t.WorktreePath); err == nil {
					_ = st.UpdateTask(t.ID, func(task *model.Task) {
						task.WorktreePath = ""
						task.LogSummary = append(task.LogSummary, fmt.Sprintf("🧹 [%s] 工作区已闲置超过 72h 且无代码改动，物理目录已自动回收释放", time.Now().Format("15:04:05")))
					})
					log.Printf("🧹 [TTL回收] 任务 %s 闲置超 72h 且无改动，已安全释放物理目录: %s", t.ID, t.WorktreePath)
					cleaned++
				}
			}
		}
	}
	return cleaned
}
