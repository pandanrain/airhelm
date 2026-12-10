package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/model"
)

func TestActionJournal_PersistenceAndDeduplication(t *testing.T) {
	tmpDir := t.TempDir()
	journalPath := filepath.Join(tmpDir, "agent_actions.json")

	j := newActionJournal(journalPath)

	ack1 := model.ActionACK{
		ID:        "ACT-001",
		TaskID:    "T1001",
		Action:    "pause",
		Status:    "ACKED",
		Timestamp: time.Now().Unix(),
	}
	ack2 := model.ActionACK{
		ID:        "ACT-002",
		TaskID:    "T1001",
		Action:    "resume",
		Status:    "ACKED",
		Timestamp: time.Now().Unix(),
	}

	// 1. 记录两条 Action ACK
	if err := j.RecordActionACK(ack1); err != nil {
		t.Fatalf("RecordActionACK 1 失败: %v", err)
	}
	if err := j.RecordActionACK(ack2); err != nil {
		t.Fatalf("RecordActionACK 2 失败: %v", err)
	}

	// 2. 检查待确认队列与去重字典
	pending := j.GetPendingACKs()
	if len(pending) != 2 {
		t.Fatalf("预期 2 条 pending ACK，实际: %d", len(pending))
	}

	completed := j.ListCompletedACKs()
	if len(completed) != 2 || completed["ACT-001"].ID != "ACT-001" || completed["ACT-002"].ID != "ACT-002" {
		t.Fatalf("去重字典记录不符: %+v", completed)
	}

	// 3. 标记 ACT-001 已确认
	if err := j.MarkACKConfirmed("ACT-001"); err != nil {
		t.Fatalf("MarkACKConfirmed 失败: %v", err)
	}
	pending = j.GetPendingACKs()
	if len(pending) != 1 || pending[0].ID != "ACT-002" {
		t.Fatalf("确认后 pending 队列不符: %+v", pending)
	}

	// 4. 重启加载验证持久化
	j2 := newActionJournal(journalPath)
	reloadedCompleted := j2.ListCompletedACKs()
	if len(reloadedCompleted) != 2 {
		t.Fatalf("重启后去重字典丢失: %d", len(reloadedCompleted))
	}
	reloadedPending := j2.GetPendingACKs()
	if len(reloadedPending) != 1 || reloadedPending[0].ID != "ACT-002" {
		t.Fatalf("重启后 pending 队列恢复不符: %+v", reloadedPending)
	}
}

func TestActionJournalReplacesUncertainReceipt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "actions.json")
	j := newActionJournal(path)
	ack := model.ActionACK{ID: "native-fixture", TaskID: "codex:fixture", Status: "UNKNOWN"}
	if err := j.RecordActionACK(ack); err != nil {
		t.Fatal(err)
	}
	reopened := newActionJournal(path)
	if saved, ok := reopened.FindACK(ack.ID); !ok || saved.Status != "UNKNOWN" {
		t.Fatalf("missing restart marker: %#v, %t", saved, ok)
	}
	ack.Status = "ACKED"
	if err := reopened.RecordActionACK(ack); err != nil {
		t.Fatal(err)
	}
	pending := newActionJournal(path).GetPendingACKs()
	if len(pending) != 1 || pending[0].Status != "ACKED" {
		t.Fatalf("final receipt did not replace marker: %#v", pending)
	}
}
