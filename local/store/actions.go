package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/model"
)

// ActionJournalData 持久化的 Action 执行与 ACK 队列结构
type ActionJournalData struct {
	Completed []model.ActionACK `json:"completed"`
	Pending   []model.ActionACK `json:"pending"`
}

// ActionJournal 独立持久化的 Action 执行记录与待确认回执日志 (杜绝 daemon 重启后去重信息丢失)
type ActionJournal struct {
	mu            sync.RWMutex
	filePath      string
	completedACKs map[string]model.ActionACK
	pendingQueue  []model.ActionACK
}

var (
	actionJournalInstance *ActionJournal
	actionJournalOnce     sync.Once
)

// GetActionJournal 获取单例操作日志存储
func GetActionJournal() *ActionJournal {
	actionJournalOnce.Do(func() {
		journalPath := paths.ActionsStatePath("")
		actionJournalInstance = newActionJournal(journalPath)
	})
	return actionJournalInstance
}

func newActionJournal(filePath string) *ActionJournal {
	j := &ActionJournal{
		filePath:      filePath,
		completedACKs: make(map[string]model.ActionACK),
		pendingQueue:  make([]model.ActionACK, 0),
	}
	_ = j.load()
	return j
}

func (j *ActionJournal) load() error {
	j.mu.Lock()
	defer j.mu.Unlock()

	data, err := os.ReadFile(j.filePath)
	if err != nil {
		return err
	}

	var d ActionJournalData
	if err := json.Unmarshal(data, &d); err != nil {
		return err
	}

	for _, ack := range d.Completed {
		if ack.ID != "" {
			j.completedACKs[ack.ID] = ack
		}
	}
	j.pendingQueue = d.Pending
	return nil
}

func (j *ActionJournal) flushLocked() error {
	if err := os.MkdirAll(filepath.Dir(j.filePath), 0755); err != nil {
		return err
	}

	completedList := make([]model.ActionACK, 0, len(j.completedACKs))
	for _, ack := range j.completedACKs {
		completedList = append(completedList, ack)
	}

	// 最多保留最近 500 条历史操作回执以防无限膨胀
	if len(completedList) > 500 {
		completedList = completedList[len(completedList)-500:]
	}

	d := ActionJournalData{
		Completed: completedList,
		Pending:   j.pendingQueue,
	}

	bytes, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}

	tmpFile := j.filePath + ".tmp"
	if err := os.WriteFile(tmpFile, bytes, 0644); err != nil {
		return err
	}
	return os.Rename(tmpFile, j.filePath)
}

// RecordActionACK 记录一条已执行的 Action ACK 并持久化落盘
func (j *ActionJournal) RecordActionACK(ack model.ActionACK) error {
	j.mu.Lock()
	defer j.mu.Unlock()

	if ack.Timestamp == 0 {
		ack.Timestamp = time.Now().Unix()
	}

	j.completedACKs[ack.ID] = ack

	// 检查 pending 中是否已存在
	existsInPending := false
	for i, p := range j.pendingQueue {
		if p.ID == ack.ID {
			j.pendingQueue[i] = ack
			existsInPending = true
			break
		}
	}
	if !existsInPending {
		j.pendingQueue = append(j.pendingQueue, ack)
	}

	return j.flushLocked()
}

func (j *ActionJournal) FindACK(id string) (model.ActionACK, bool) {
	j.mu.RLock()
	defer j.mu.RUnlock()
	ack, ok := j.completedACKs[id]
	return ack, ok
}

// MarkACKConfirmed 标记服务端已确认收到指定 ACK，将其从待同步队列中移除
func (j *ActionJournal) MarkACKConfirmed(ackID string) error {
	j.mu.Lock()
	defer j.mu.Unlock()

	newPending := make([]model.ActionACK, 0, len(j.pendingQueue))
	found := false
	for _, p := range j.pendingQueue {
		if p.ID == ackID {
			found = true
			continue
		}
		newPending = append(newPending, p)
	}

	if found {
		j.pendingQueue = newPending
		return j.flushLocked()
	}
	return nil
}

// GetPendingACKs 获取当前所有待确认同步的 ACK 列表副本
func (j *ActionJournal) GetPendingACKs() []model.ActionACK {
	j.mu.RLock()
	defer j.mu.RUnlock()

	cp := make([]model.ActionACK, len(j.pendingQueue))
	copy(cp, j.pendingQueue)
	return cp
}

// ListCompletedACKs 获取全量已完成的 ACK 字典副本 (供启动去重预热)
func (j *ActionJournal) ListCompletedACKs() map[string]model.ActionACK {
	j.mu.RLock()
	defer j.mu.RUnlock()

	cp := make(map[string]model.ActionACK, len(j.completedACKs))
	for k, v := range j.completedACKs {
		cp[k] = v
	}
	return cp
}
