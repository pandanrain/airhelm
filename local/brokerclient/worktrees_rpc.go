package brokerclient

import (
	"strings"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/executor"
	"github.com/pandanrain/airhelm/local/store"
	"github.com/pandanrain/airhelm/local/worktree"
	"github.com/pandanrain/airhelm/proto"
)

func (c *BrokerClient) listLocalWorktrees() *proto.WorktreesResponse {
	cfg := c.cfg
	if cfg == nil {
		cfg = config.DefaultConfig()
	}
	tasks, _ := store.GetStore().ListTasks()
	resp := worktree.ListWorktrees(
		cfg.WorkspaceRoot,
		cfg.GetMaxWorktrees(),
		cfg.GetWorktreeIdleTTL(),
		tasks,
		func(taskID string) bool {
			return executor.GetManager().IsRunning(taskID)
		},
	)
	resp.DeviceID = c.deviceID
	return resp
}

func (c *BrokerClient) pruneLocalWorktrees(payload map[string]any) *proto.PruneWorktreesResult {
	cfg := c.cfg
	if cfg == nil {
		cfg = config.DefaultConfig()
	}
	mode, _ := payload["mode"].(string)
	targetPath, _ := payload["path"].(string)
	forceDirty, _ := payload["forceDirty"].(bool)
	tasks, _ := store.GetStore().ListTasks()
	res := worktree.PruneWorktrees(
		cfg.WorkspaceRoot,
		cfg.GetMaxWorktrees(),
		cfg.GetWorktreeIdleTTL(),
		tasks,
		func(taskID string) bool {
			return executor.GetManager().IsRunning(taskID)
		},
		strings.TrimSpace(mode),
		strings.TrimSpace(targetPath),
		forceDirty,
	)
	if res.Snapshot != nil {
		res.Snapshot.DeviceID = c.deviceID
	}
	return res
}
