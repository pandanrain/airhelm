package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/paths"
)

const defaultStreamingFlushInterval = 1500 * time.Millisecond

type LocalStore struct {
	mu                     sync.RWMutex
	filePath               string
	dbPath                 string
	deletedPath            string
	db                     *sql.DB
	tasks                  map[string]*model.Task
	deletedTaskIDs         map[string]int64 // task ID / bareID -> deletedAt unix timestamp
	streamingDirty         map[string]bool
	streamingLastFlushAt   map[string]time.Time
	streamingFlushInterval time.Duration
}

var (
	defaultStore *LocalStore
	storeMu      sync.RWMutex
	storeOnce    sync.Once
)

func GetStore() *LocalStore {
	storeMu.RLock()
	if defaultStore != nil {
		s := defaultStore
		storeMu.RUnlock()
		return s
	}
	storeMu.RUnlock()

	storeOnce.Do(func() {
		storeMu.Lock()
		defer storeMu.Unlock()
		if defaultStore != nil {
			return
		}
		storePath := paths.TasksStatePath()
		defaultStore = NewLocalStore(storePath)
		_ = defaultStore.Load()
	})
	return defaultStore
}

// SetDefaultStoreForTest 用于单元测试中隔离存储
func SetDefaultStoreForTest(s *LocalStore) {
	storeMu.Lock()
	defer storeMu.Unlock()
	defaultStore = s
}

func NewLocalStore(path string) *LocalStore {
	dir := filepath.Dir(path)
	return &LocalStore{
		filePath:               path,
		dbPath:                 deriveSQLitePath(path),
		deletedPath:            filepath.Join(dir, "deleted_tasks.json"),
		tasks:                  make(map[string]*model.Task),
		deletedTaskIDs:         make(map[string]int64),
		streamingDirty:         make(map[string]bool),
		streamingLastFlushAt:   make(map[string]time.Time),
		streamingFlushInterval: defaultStreamingFlushInterval,
	}
}

func (s *LocalStore) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.tasks = make(map[string]*model.Task)
	s.deletedTaskIDs = make(map[string]int64)

	// 0. 优先从 SQLite WAL 持久化库加载
	if loaded, err := s.loadFromSQLiteLocked(); err == nil && loaded {
		return nil
	}

	// 1. 首次迁移或无 DB 记录时读取兼容 JSON 文件
	if delData, err := os.ReadFile(s.deletedPath); err == nil {
		var delMap map[string]int64
		if err := json.Unmarshal(delData, &delMap); err == nil {
			s.deletedTaskIDs = delMap
		}
	}
	if s.deletedTaskIDs == nil {
		s.deletedTaskIDs = make(map[string]int64)
	}

	// 2. 读取任务主存文件
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			s.tasks = make(map[string]*model.Task)
			if len(s.deletedTaskIDs) > 0 {
				if db, dbErr := s.ensureSQLiteLocked(); dbErr == nil {
					_ = s.flushSQLiteDeletedLocked(db)
				}
			}
			return nil
		}
		return err
	}

	var list []*model.Task
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}

	hasCorrupted := false
	now := time.Now()
	for _, t := range list {
		if t == nil {
			continue
		}
		// 墓碑过滤：已删除的任务绝不恢复
		if s.isTaskDeletedLocked(t.ID) {
			hasCorrupted = true
			continue
		}
		// 自动自愈过滤：此前因外部镜像会话接入缺陷意外写入 store 的空会话与占位污染记录直接剔除
		if t.IsExternalMirror && strings.Contains(t.Title, "镜像会话") && len(t.ChatHistory) == 0 {
			hasCorrupted = true
			continue
		}
		if isTaskExpiredForStorage(t, now) {
			hasCorrupted = true
			continue
		}
		if compactTaskForStorage(t, now) {
			hasCorrupted = true
		}
		s.tasks[t.ID] = t
	}
	// 将历史 JSON 迁移写入 SQLite，确保后续全量持久化走事务型 SQLite
	if db, dbErr := s.ensureSQLiteLocked(); dbErr == nil {
		_ = s.flushSQLiteDeletedLocked(db)
		_ = s.flushSQLiteTasksLocked(db)
	} else if hasCorrupted {
		_ = s.flushLocked()
	}
	return nil
}

func (s *LocalStore) flushDeletedLocked() error {
	if s.deletedPath == "" {
		return nil
	}
	db, err := s.ensureSQLiteLocked()
	if err != nil {
		return err
	}
	return s.flushSQLiteDeletedLocked(db)
}

func (s *LocalStore) isTaskDeletedLocked(id string) bool {
	if id == "" || s.deletedTaskIDs == nil {
		return false
	}
	if s.deletedTaskIDs[id] > 0 {
		return true
	}
	bare := model.StripEnginePrefix(id)
	if bare != "" && s.deletedTaskIDs[bare] > 0 {
		return true
	}
	return false
}

// IsTaskDeleted 检查指定任务 ID 是否已被标记永久删除
func (s *LocalStore) IsTaskDeleted(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isTaskDeletedLocked(id)
}

// MarkTaskDeleted 将指定任务记录为永久删除墓碑并持久化，彻底断绝复活
func (s *LocalStore) MarkTaskDeleted(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if id == "" {
		return nil
	}
	if s.deletedTaskIDs == nil {
		s.deletedTaskIDs = make(map[string]int64)
	}
	now := time.Now().Unix()
	added := map[string]int64{id: now}
	s.deletedTaskIDs[id] = now
	bare := model.StripEnginePrefix(id)
	if bare != "" {
		s.deletedTaskIDs[bare] = now
		added[bare] = now
	}

	var removed []string
	if _, ok := s.tasks[id]; ok {
		delete(s.tasks, id)
		removed = append(removed, id)
	}
	if bare != "" {
		if _, ok := s.tasks[bare]; ok {
			delete(s.tasks, bare)
			removed = append(removed, bare)
		}
	}
	if len(removed) > 0 {
		_ = s.deleteTasksLocked(removed...)
	}
	return s.upsertDeletedLocked(added)
}

func (s *LocalStore) flushLocked() error {
	db, err := s.ensureSQLiteLocked()
	if err != nil {
		return err
	}
	return s.flushSQLiteTasksLocked(db)
}

func (s *LocalStore) upsertTaskLocked(t *model.Task) error {
	db, err := s.ensureSQLiteLocked()
	if err != nil {
		return err
	}
	if err := s.upsertSQLiteTaskLocked(db, t); err != nil {
		return err
	}
	if t != nil && t.ID != "" {
		delete(s.streamingDirty, t.ID)
		if s.streamingLastFlushAt == nil {
			s.streamingLastFlushAt = make(map[string]time.Time)
		}
		s.streamingLastFlushAt[t.ID] = time.Now()
	}
	return nil
}

func (s *LocalStore) deleteTasksLocked(ids ...string) error {
	db, err := s.ensureSQLiteLocked()
	if err != nil {
		return err
	}
	if err := s.deleteSQLiteTasksLocked(db, ids...); err != nil {
		return err
	}
	for _, id := range ids {
		delete(s.streamingDirty, id)
		delete(s.streamingLastFlushAt, id)
	}
	return nil
}

func (s *LocalStore) upsertDeletedLocked(entries map[string]int64) error {
	if s.deletedPath == "" {
		return nil
	}
	db, err := s.ensureSQLiteLocked()
	if err != nil {
		return err
	}
	return s.upsertSQLiteDeletedLocked(db, entries)
}

func (s *LocalStore) flushDirtyStreamingTasksLocked() error {
	if len(s.streamingDirty) == 0 {
		return nil
	}
	db, err := s.ensureSQLiteLocked()
	if err != nil {
		return err
	}
	now := time.Now()
	for id := range s.streamingDirty {
		t, ok := s.tasks[id]
		if !ok || t == nil {
			delete(s.streamingDirty, id)
			continue
		}
		compactTaskForStorage(t, now)
		if err := s.upsertSQLiteTaskLocked(db, t); err != nil {
			return err
		}
		delete(s.streamingDirty, id)
		if s.streamingLastFlushAt == nil {
			s.streamingLastFlushAt = make(map[string]time.Time)
		}
		s.streamingLastFlushAt[id] = now
	}
	return nil
}

// FlushPending 将节流缓冲中的流式任务变更立即落盘
func (s *LocalStore) FlushPending() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flushDirtyStreamingTasksLocked()
}

func cloneTask(t *model.Task) *model.Task {
	if t == nil {
		return nil
	}
	cp := *t
	cp.ChatHistory = make([]model.ChatMessage, len(t.ChatHistory))
	for i, msg := range t.ChatHistory {
		cp.ChatHistory[i] = model.CloneChatMessage(msg)
	}
	if len(t.Attachments) > 0 {
		cp.Attachments = make([]model.TaskAttachment, len(t.Attachments))
		copy(cp.Attachments, t.Attachments)
	}
	if t.LastAction != nil {
		lastAction := *t.LastAction
		cp.LastAction = &lastAction
	}
	if len(t.LogSummary) > 0 {
		cp.LogSummary = make([]string, len(t.LogSummary))
		copy(cp.LogSummary, t.LogSummary)
	}
	return &cp
}

// cloneTaskLite 轻量克隆任务元数据，跳过 ChatHistory/DiffSummary/LogSummary 深拷贝，用于心跳中非活跃历史任务
func cloneTaskLite(t *model.Task) *model.Task {
	if t == nil {
		return nil
	}
	cp := *t
	if cp.LastMessageAt.IsZero() && len(t.ChatHistory) > 0 {
		last := t.ChatHistory[len(t.ChatHistory)-1]
		if !last.CreatedAt.IsZero() {
			cp.LastMessageAt = last.CreatedAt
		} else {
			cp.LastMessageAt = t.UpdatedAt
		}
		if cp.LastMessageRole == "" {
			cp.LastMessageRole = last.Role
		}
	}
	cp.DetailOmitted = true
	cp.ChatHistory = nil
	cp.DiffSummary = ""
	cp.LogSummary = nil
	if len(t.Attachments) > 0 {
		cp.Attachments = make([]model.TaskAttachment, len(t.Attachments))
		copy(cp.Attachments, t.Attachments)
	}
	if t.LastAction != nil {
		lastAction := *t.LastAction
		cp.LastAction = &lastAction
	}
	if len(t.QueuedPrompts) > 0 {
		cp.QueuedPrompts = make([]model.QueuedPromptItem, len(t.QueuedPrompts))
		copy(cp.QueuedPrompts, t.QueuedPrompts)
	}
	return &cp
}

func (s *LocalStore) SaveTask(task *model.Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.isTaskDeletedLocked(task.ID) {
		return fmt.Errorf("任务 %s 已处于永久删除状态，拒绝存盘", task.ID)
	}

	task.UpdatedAt = time.Now()
	if task.CreatedAt.IsZero() {
		task.CreatedAt = task.UpdatedAt
	}

	oldTask, hadOld := s.tasks[task.ID]
	if hadOld && oldTask.RepoName != "" && task.RepoName != "" && oldTask.RepoName != task.RepoName {
		return fmt.Errorf("任务 ID %s 冲突: 已存在属于仓库 %s 的记录，禁止跨仓库覆盖", task.ID, oldTask.RepoName)
	}
	stored := cloneTask(task)
	compactTaskForStorage(stored, time.Now())
	s.tasks[task.ID] = stored
	if err := s.upsertTaskLocked(stored); err != nil {
		// 回滚内存状态，防止落盘失败导致脏内存与假性去重
		if hadOld {
			s.tasks[task.ID] = oldTask
		} else {
			delete(s.tasks, task.ID)
		}
		return err
	}
	if pruned := s.pruneExpiredTasksLocked(time.Now()); len(pruned) > 0 {
		_ = s.deleteTasksLocked(pruned...)
	}
	return nil
}

// UpdateTask 线程安全地在锁保护下修改任务字段并持久化 (支持落盘失败回滚)
func (s *LocalStore) UpdateTask(id string, fn func(t *model.Task)) error {
	return s.UpdateTaskEx(id, true, fn)
}

// UpdateTaskEx 线程安全地修改任务字段，可显式指定是否推进 UpdatedAt 时间戳 (避免只读/探查操作产生假更新)
func (s *LocalStore) UpdateTaskEx(id string, touchUpdatedAt bool, fn func(t *model.Task)) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	t, ok := s.tasks[id]
	if !ok {
		return fmt.Errorf("task not found: %s", id)
	}

	snapshot := cloneTask(t)
	fn(t)
	if touchUpdatedAt {
		t.UpdatedAt = time.Now()
	}
	compactTaskForStorage(t, time.Now())
	if err := s.upsertTaskLocked(t); err != nil {
		// 回滚内存状态
		s.tasks[id] = snapshot
		return err
	}
	return nil
}

// UpdateTaskStreaming 用于高频流式进度更新：立即更新内存态，并按时间窗口节流单行刷盘，降低磁盘写放大
func (s *LocalStore) UpdateTaskStreaming(id string, fn func(t *model.Task)) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	t, ok := s.tasks[id]
	if !ok {
		return fmt.Errorf("task not found: %s", id)
	}

	now := time.Now()
	fn(t)
	t.UpdatedAt = now

	interval := s.streamingFlushInterval
	if interval <= 0 {
		interval = defaultStreamingFlushInterval
	}
	if s.streamingDirty == nil {
		s.streamingDirty = make(map[string]bool)
	}
	if s.streamingLastFlushAt == nil {
		s.streamingLastFlushAt = make(map[string]time.Time)
	}
	if last, ok := s.streamingLastFlushAt[id]; !ok || now.Sub(last) >= interval {
		compactTaskForStorage(t, now)
		if err := s.upsertTaskLocked(t); err != nil {
			s.streamingDirty[id] = true
			return err
		}
		return nil
	}
	s.streamingDirty[id] = true
	return nil
}

// DeleteTask 从本地存储中移除任务并持久化 (记录墓碑防御复活)
func (s *LocalStore) DeleteTask(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if id == "" {
		return nil
	}
	if s.deletedTaskIDs == nil {
		s.deletedTaskIDs = make(map[string]int64)
	}
	now := time.Now().Unix()
	added := map[string]int64{id: now}
	s.deletedTaskIDs[id] = now
	bare := model.StripEnginePrefix(id)
	if bare != "" {
		s.deletedTaskIDs[bare] = now
		added[bare] = now
	}
	_ = s.upsertDeletedLocked(added)

	oldTask, ok := s.tasks[id]
	if !ok {
		return nil
	}

	delete(s.tasks, id)
	removed := []string{id}
	var oldBare *model.Task
	hadBare := false
	if bare != "" && bare != id {
		oldBare, hadBare = s.tasks[bare]
		if hadBare {
			delete(s.tasks, bare)
			removed = append(removed, bare)
		}
	}
	if err := s.deleteTasksLocked(removed...); err != nil {
		// 回滚
		s.tasks[id] = oldTask
		if hadBare {
			s.tasks[bare] = oldBare
		}
		return err
	}
	return nil
}

func (s *LocalStore) GetTask(id string) (*model.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	task, ok := s.tasks[id]
	if !ok {
		return nil, fmt.Errorf("task not found: %s", id)
	}
	return cloneTask(task), nil
}

func (s *LocalStore) ListTasks() ([]*model.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// 严格限制最近 7 天内活跃的会话，更早的会话直接排除且不计入总数
	cutoff7d := time.Now().Add(-7 * 24 * time.Hour)
	list := make([]*model.Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		if t == nil {
			continue
		}
		if s.isTaskDeletedLocked(t.ID) {
			continue
		}
		if !t.UpdatedAt.IsZero() && t.UpdatedAt.Before(cutoff7d) {
			continue
		}
		list = append(list, cloneTask(t))
	}

	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	return list, nil
}

// ListTasksForHeartbeat 按需克隆任务列表：仅对满足 includeDetail 的任务执行完整深拷贝，
// 其余历史/空闲任务仅返回轻量元数据，避免高频心跳反复深拷贝大段 ChatHistory。
func (s *LocalStore) ListTasksForHeartbeat(includeDetail func(*model.Task) bool) ([]*model.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cutoff7d := time.Now().Add(-7 * 24 * time.Hour)
	list := make([]*model.Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		if t == nil {
			continue
		}
		if s.isTaskDeletedLocked(t.ID) {
			continue
		}
		if !t.UpdatedAt.IsZero() && t.UpdatedAt.Before(cutoff7d) {
			continue
		}
		if includeDetail == nil || includeDetail(t) {
			list = append(list, cloneTask(t))
		} else {
			list = append(list, cloneTaskLite(t))
		}
	}

	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	return list, nil
}

const (
	taskRetentionTTL        = 14 * 24 * time.Hour
	taskDeepCompactAge      = 48 * time.Hour
	archivedDeepCompactAge  = 24 * time.Hour
	maxStoredDiffBytes      = 60000
	maxArchivedPartOutBytes = 4096
	maxArchivedPartInBytes  = 2048
	maxStoredLogLines       = 60
	maxInlinePreviewBytes   = 2048
)

func isActiveTaskForStorage(t *model.Task) bool {
	if t == nil {
		return false
	}
	return t.Status == model.StatusRunning || t.Status == model.StatusQueued || t.Status == model.StatusPaused || len(t.QueuedPrompts) > 0
}

func taskRefTime(t *model.Task) time.Time {
	if !t.UpdatedAt.IsZero() {
		return t.UpdatedAt
	}
	return t.CreatedAt
}

func isTaskExpiredForStorage(t *model.Task, now time.Time) bool {
	if t == nil || isActiveTaskForStorage(t) {
		return false
	}
	ref := taskRefTime(t)
	return !ref.IsZero() && now.Sub(ref) > taskRetentionTTL
}

func (s *LocalStore) pruneExpiredTasksLocked(now time.Time) []string {
	var pruned []string
	for id, t := range s.tasks {
		if isTaskExpiredForStorage(t, now) {
			delete(s.tasks, id)
			pruned = append(pruned, id)
		}
	}
	return pruned
}

func truncateStorageText(s string, maxBytes int, suffix string) (string, bool) {
	if len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && (s[cut]&0xc0) == 0x80 {
		cut--
	}
	return s[:cut] + suffix, true
}

func stripAttachmentPreviewsForStorage(atts []model.TaskAttachment) bool {
	changed := false
	for i := range atts {
		if len(atts[i].PreviewURL) > maxInlinePreviewBytes {
			atts[i].PreviewURL = ""
			changed = true
		}
	}
	return changed
}

func compactTaskForStorage(t *model.Task, now time.Time) bool {
	if t == nil {
		return false
	}
	changed := false
	if stripAttachmentPreviewsForStorage(t.Attachments) {
		changed = true
	}
	if len(t.LogSummary) > maxStoredLogLines {
		t.LogSummary = append([]string(nil), t.LogSummary[len(t.LogSummary)-maxStoredLogLines:]...)
		changed = true
	}
	if trimmed, ok := truncateStorageText(t.DiffSummary, maxStoredDiffBytes, "\n... (Diff 已截断)"); ok {
		t.DiffSummary = trimmed
		changed = true
	}

	ref := taskRefTime(t)
	deepCompact := !isActiveTaskForStorage(t) && !ref.IsZero() &&
		(now.Sub(ref) > taskDeepCompactAge || (t.IsArchived && now.Sub(ref) > archivedDeepCompactAge))

	for i := range t.ChatHistory {
		m := &t.ChatHistory[i]
		if stripAttachmentPreviewsForStorage(m.Attachments) {
			changed = true
		}
		if deepCompact {
			if m.DiffSummary != "" {
				m.DiffSummary = ""
				changed = true
			}
			for j := range m.Parts {
				p := &m.Parts[j]
				if trimmed, ok := truncateStorageText(p.Output, maxArchivedPartOutBytes, "\n... (历史输出已裁剪)"); ok {
					p.Output = trimmed
					changed = true
				}
				if trimmed, ok := truncateStorageText(p.Input, maxArchivedPartInBytes, "\n... (历史输入已裁剪)"); ok {
					p.Input = trimmed
					changed = true
				}
			}
		} else if trimmed, ok := truncateStorageText(m.DiffSummary, maxStoredDiffBytes, "\n... (Diff 已截断)"); ok {
			m.DiffSummary = trimmed
			changed = true
		}
	}
	return changed
}
