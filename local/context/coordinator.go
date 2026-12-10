package context

import (
	"context"
	"sync"
)

// TaskCoordinator 统一任务操作协调器 (保证本地 IPC 与移动端远程指令跨通道互斥串行化，统一管理进程生命周期与关机门禁)
type TaskCoordinator struct {
	mu             sync.Mutex
	taskLocks      map[string]*sync.Mutex
	activeCancels  map[string]map[int]context.CancelFunc
	cancelSeq      int
	isShuttingDown bool
}

var (
	coordinatorInstance *TaskCoordinator
	coordinatorOnce     sync.Once
)

// GetCoordinator 获取全局统一的任务协调器单例
func GetCoordinator() *TaskCoordinator {
	coordinatorOnce.Do(func() {
		coordinatorInstance = &TaskCoordinator{
			taskLocks:     make(map[string]*sync.Mutex),
			activeCancels: make(map[string]map[int]context.CancelFunc),
		}
	})
	return coordinatorInstance
}

// GetTaskMutex 获取或创建指定任务的互斥锁对象
func (c *TaskCoordinator) GetTaskMutex(taskID string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	lock, exists := c.taskLocks[taskID]
	if !exists {
		lock = &sync.Mutex{}
		c.taskLocks[taskID] = lock
	}
	return lock
}

// LockTask 锁定指定任务的排他变更锁，返回释放锁的回调函数
func (c *TaskCoordinator) LockTask(taskID string) func() {
	lock := c.GetTaskMutex(taskID)
	lock.Lock()
	return func() {
		lock.Unlock()
	}
}

// RegisterCancel 为指定任务注册可取消操作句柄 (测试、Git 推送等)，返回注销函数
func (c *TaskCoordinator) RegisterCancel(taskID string, cancel context.CancelFunc) func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.activeCancels[taskID] == nil {
		c.activeCancels[taskID] = make(map[int]context.CancelFunc)
	}
	c.cancelSeq++
	id := c.cancelSeq
	c.activeCancels[taskID][id] = cancel
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if m, ok := c.activeCancels[taskID]; ok {
			delete(m, id)
			if len(m) == 0 {
				delete(c.activeCancels, taskID)
			}
		}
	}
}

// CancelTaskOps 取消指定任务当前正在运行的旁路测试或 Git 操作
func (c *TaskCoordinator) CancelTaskOps(taskID string) {
	c.mu.Lock()
	cancels := make([]context.CancelFunc, 0)
	if m, ok := c.activeCancels[taskID]; ok {
		for _, fn := range m {
			cancels = append(cancels, fn)
		}
		delete(c.activeCancels, taskID)
	}
	c.mu.Unlock()

	for _, fn := range cancels {
		if fn != nil {
			fn()
		}
	}
}

// BeginShutdown 标记守护进程进入关机流程，拒绝新操作
func (c *TaskCoordinator) BeginShutdown() {
	c.mu.Lock()
	c.isShuttingDown = true
	c.mu.Unlock()
}

// IsShuttingDown 检查守护进程是否正在退出中
func (c *TaskCoordinator) IsShuttingDown() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.isShuttingDown
}

// CancelAllOps 广播取消所有任务正在运行的旁路操作 (测试、Git 推送)
func (c *TaskCoordinator) CancelAllOps() {
	c.mu.Lock()
	cancels := make([]context.CancelFunc, 0)
	for taskID, m := range c.activeCancels {
		for _, fn := range m {
			cancels = append(cancels, fn)
		}
		delete(c.activeCancels, taskID)
	}
	c.mu.Unlock()

	for _, fn := range cancels {
		if fn != nil {
			fn()
		}
	}
}
