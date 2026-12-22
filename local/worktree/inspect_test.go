package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/model"
)

func initTestRepo(t *testing.T, dir string) string {
	t.Helper()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
		return string(out)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello worktree\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-m", "init")
	sha, err := CurrentCommit(dir)
	if err != nil {
		t.Fatalf("CurrentCommit failed: %v", err)
	}
	return sha
}

func TestListAndPruneWorktrees(t *testing.T) {
	wsRoot := t.TempDir()
	repoPath := filepath.Join(wsRoot, "demo-repo")
	baseSHA := initTestRepo(t, repoPath)

	wtIdle := filepath.Join(wsRoot, ".worktrees", "task-idle")
	wtDirty := filepath.Join(wsRoot, ".worktrees", "task-dirty")
	wtRunning := filepath.Join(wsRoot, ".worktrees", "task-running")

	if _, err := EnsureWorktree(repoPath, "feat/idle", wtIdle, "main"); err != nil {
		t.Fatalf("EnsureWorktree idle: %v", err)
	}
	if _, err := EnsureWorktree(repoPath, "feat/dirty", wtDirty, "main"); err != nil {
		t.Fatalf("EnsureWorktree dirty: %v", err)
	}
	if _, err := EnsureWorktree(repoPath, "feat/running", wtRunning, "main"); err != nil {
		t.Fatalf("EnsureWorktree running: %v", err)
	}

	// Make wtDirty have uncommitted code changes
	if err := os.WriteFile(filepath.Join(wtDirty, "dirty.txt"), []byte("uncommitted work"), 0644); err != nil {
		t.Fatal(err)
	}

	tasks := []*model.Task{
		{
			ID:            "task-idle",
			Title:         "Finished task",
			Status:        model.StatusFinished,
			RepoName:      "demo-repo",
			RepoPath:      repoPath,
			WorktreePath:  wtIdle,
			BaseCommitSHA: baseSHA,
			UpdatedAt:     time.Now().Add(-10 * time.Hour),
		},
		{
			ID:            "task-dirty",
			Title:         "Dirty task",
			Status:        model.StatusPaused,
			RepoName:      "demo-repo",
			RepoPath:      repoPath,
			WorktreePath:  wtDirty,
			BaseCommitSHA: baseSHA,
			UpdatedAt:     time.Now().Add(-5 * time.Hour),
		},
		{
			ID:            "task-running",
			Title:         "Running task",
			Status:        model.StatusRunning,
			RepoName:      "demo-repo",
			RepoPath:      repoPath,
			WorktreePath:  wtRunning,
			BaseCommitSHA: baseSHA,
			UpdatedAt:     time.Now(),
		},
	}

	isRunning := func(id string) bool { return id == "task-running" }

	snap := ListWorktrees(wsRoot, 9, 72*time.Hour, tasks, isRunning)
	if snap.TotalCount != 3 {
		t.Fatalf("expected 3 worktrees, got %d", snap.TotalCount)
	}
	if snap.PrunableCount != 1 {
		t.Fatalf("expected 1 prunable worktree, got %d", snap.PrunableCount)
	}
	if snap.TotalSizeBytes <= 0 {
		t.Fatalf("expected positive total size, got %d", snap.TotalSizeBytes)
	}

	// Prune idle should remove ONLY wtIdle, keeping wtDirty and wtRunning intact
	pruneRes := PruneWorktrees(wsRoot, 9, 72*time.Hour, tasks, isRunning, "idle", "", false)
	if pruneRes.RemovedCount != 1 {
		t.Fatalf("expected 1 removed, got %d (errors=%v)", pruneRes.RemovedCount, pruneRes.Errors)
	}
	if pruneRes.Snapshot == nil || pruneRes.Snapshot.TotalCount != 2 {
		t.Fatalf("expected 2 remaining worktrees after idle prune, got %+v", pruneRes.Snapshot)
	}
	if _, err := os.Stat(wtIdle); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be removed", wtIdle)
	}
	if _, err := os.Stat(wtDirty); err != nil {
		t.Fatalf("expected dirty worktree %s to be preserved", wtDirty)
	}
	if _, err := os.Stat(wtRunning); err != nil {
		t.Fatalf("expected running worktree %s to be preserved", wtRunning)
	}

	// Refusing to remove running worktree by path
	runErrRes := PruneWorktrees(wsRoot, 9, 72*time.Hour, tasks, isRunning, "path", wtRunning, true)
	if runErrRes.RemovedCount != 0 || len(runErrRes.Errors) == 0 {
		t.Fatalf("expected running worktree removal to be rejected, got %+v", runErrRes)
	}

	// Force removing dirty worktree by path succeeds
	dirtyRes := PruneWorktrees(wsRoot, 9, 72*time.Hour, tasks, isRunning, "path", wtDirty, true)
	if dirtyRes.RemovedCount != 1 {
		t.Fatalf("expected force remove dirty worktree to succeed, got %+v", dirtyRes)
	}
	if dirtyRes.Snapshot == nil || dirtyRes.Snapshot.TotalCount != 1 {
		t.Fatalf("expected 1 remaining worktree, got %+v", dirtyRes.Snapshot)
	}
}
