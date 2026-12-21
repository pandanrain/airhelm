package brokerclient

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/store"
)

func TestTaskActionQueue_ConcurrentEnqueueAndCloseNoPanic(t *testing.T) {
	tmp := t.TempDir()
	st := store.NewLocalStore(filepath.Join(tmp, "tasks.json"))
	defer st.Close()
	store.SetDefaultStoreForTest(st)

	c := &BrokerClient{
		inFlightActs:   make(map[string]bool),
		completedACKs:  make(map[string]model.ActionACK),
		taskQueues:     make(map[string]*taskActionQueue),
		deletedTaskIDs: make(map[string]bool),
	}

	const taskID = "TASK-RACE-1"
	// Pre-populate a small queue with a blocked buffer to exercise the unlocked send path
	q := &taskActionQueue{
		ch:   make(chan *model.ActionCommand, 1),
		done: make(chan struct{}),
	}
	q.ch <- &model.ActionCommand{ID: "act-fill", TaskID: taskID, Action: "prompt"}
	c.taskQueues[taskID] = q

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			act := &model.ActionCommand{
				ID:     fmt.Sprintf("act-%d", idx),
				TaskID: taskID,
				Action: "prompt",
			}
			_ = c.enqueueTaskAction(taskID, act)
		}(i)
	}

	c.closeTaskQueue(taskID)
	wg.Wait()

	if ok := c.enqueueTaskAction(taskID, &model.ActionCommand{ID: "act-after", TaskID: taskID, Action: "prompt"}); ok {
		t.Fatal("expected enqueueTaskAction to return false after closeTaskQueue")
	}
}
