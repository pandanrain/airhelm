package server

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func deleteActionPrefix(deviceID string) string {
	hash := sha256.Sum256([]byte(deviceID))
	return fmt.Sprintf("act-del-%x-", hash[:16])
}

type agentDeletionState struct {
	Tombstones map[string]time.Time              `json:"tombstones"`
	Pending    map[string][]*proto.ActionCommand `json:"pending"`
}

func (b *Broker) loadDeletions() error {
	data, err := os.ReadFile(b.deletionStatePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var state agentDeletionState
	if err := json.Unmarshal(data, &state); err != nil {
		return err
	}
	for key, deletedAt := range state.Tombstones {
		b.deletedTasks[key] = deletedAt
	}
	for client, actions := range state.Pending {
		for _, act := range actions {
			if act != nil && act.Action == "delete" {
				b.pendingActions[client] = append(b.pendingActions[client], act)
				b.actionHistory[act.ID] = act
			}
		}
	}
	return nil
}

func (b *Broker) persistDeletionsLocked() error {
	state := agentDeletionState{
		Tombstones: b.deletedTasks,
		Pending:    make(map[string][]*proto.ActionCommand),
	}
	for client, actions := range b.pendingActions {
		for _, act := range actions {
			if act != nil && act.Action == "delete" {
				state.Pending[client] = append(state.Pending[client], act)
			}
		}
	}
	dir := filepath.Dir(b.deletionStatePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".agent-deletions-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	writeErr := json.NewEncoder(f).Encode(state)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), b.deletionStatePath)
}

func deletionKey(deviceID, taskID string) string {
	return deviceID + "\x00" + taskID
}

func (b *Broker) isTaskDeletedLocked(deviceID string, task *proto.Task) bool {
	if task == nil {
		return false
	}
	for _, id := range []string{task.ID, proto.StripEnginePrefix(task.ID), task.NativeSessionID} {
		if id != "" && !b.deletedTasks[deletionKey(deviceID, id)].IsZero() {
			return true
		}
	}
	return false
}
