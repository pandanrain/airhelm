package worktree

import (
	"context"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/proto"
)

func isTerminalTaskStatus(status model.TaskStatus) bool {
	switch status {
	case model.StatusFinished, model.StatusResolved, model.StatusFailed, model.StatusPaused, model.StatusMRCreated:
		return true
	default:
		return false
	}
}

func normalizeWorktreePath(p string) string {
	clean := filepath.Clean(strings.TrimSpace(p))
	if clean == "" || clean == "." {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil && resolved != "" {
		return filepath.Clean(resolved)
	}
	return clean
}

func computeDirSize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if info, iErr := d.Info(); iErr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func inspectGitWorktreeMeta(wtDir string) (repoPath, repoName, branch string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if out, err := gitCmd(ctx, wtDir, "rev-parse", "--abbrev-ref", "HEAD").Output(); err == nil {
		branch = strings.TrimSpace(string(out))
	}
	if out, err := gitCmd(ctx, wtDir, "rev-parse", "--git-common-dir").Output(); err == nil {
		commonPath := strings.TrimSpace(string(out))
		if commonPath != "" {
			if !filepath.IsAbs(commonPath) {
				commonPath = filepath.Clean(filepath.Join(wtDir, commonPath))
			}
			if resolved, rErr := filepath.EvalSymlinks(commonPath); rErr == nil && resolved != "" {
				commonPath = resolved
			}
			if filepath.Base(commonPath) == ".git" {
				repoPath = filepath.Dir(commonPath)
				repoName = filepath.Base(repoPath)
			}
		}
	}
	return repoPath, repoName, branch
}

// ListWorktrees inspects all managed git worktrees under <workspaceRoot>/.worktrees
// and correlates them with known tasks, disk usage, dirty status, and idle TTL policy.
func ListWorktrees(
	workspaceRoot string,
	maxWorktrees int,
	idleTTL time.Duration,
	tasks []*model.Task,
	isTaskRunning func(string) bool,
) *proto.WorktreesResponse {
	if maxWorktrees <= 0 {
		maxWorktrees = 9
	}
	if idleTTL <= 0 {
		idleTTL = 72 * time.Hour
	}
	wtRoot := filepath.Join(strings.TrimSpace(workspaceRoot), ".worktrees")
	resp := &proto.WorktreesResponse{
		WorkspaceRoot: workspaceRoot,
		WorktreesDir:  wtRoot,
		MaxWorktrees:  maxWorktrees,
		IdleTTLHours:  int(math.Round(idleTTL.Hours())),
		Items:         []proto.WorktreeItem{},
	}
	if strings.TrimSpace(workspaceRoot) == "" {
		return resp
	}

	taskByWT := make(map[string]*model.Task, len(tasks))
	for _, t := range tasks {
		if t == nil || strings.TrimSpace(t.WorktreePath) == "" {
			continue
		}
		if key := normalizeWorktreePath(t.WorktreePath); key != "" {
			taskByWT[key] = t
		}
	}

	entries, err := os.ReadDir(wtRoot)
	if err != nil {
		return resp
	}

	now := time.Now()
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		wtPath := filepath.Join(wtRoot, entry.Name())
		gitInfo, gErr := os.Stat(filepath.Join(wtPath, ".git"))
		if gErr != nil || gitInfo.IsDir() {
			continue
		}

		info, _ := entry.Info()
		lastMod := now
		if info != nil && !info.ModTime().IsZero() {
			lastMod = info.ModTime()
		}

		repoPath, repoName, branch := inspectGitWorktreeMeta(wtPath)
		sizeBytes := computeDirSize(wtPath)

		normPath := normalizeWorktreePath(wtPath)
		matchedTask := taskByWT[normPath]

		var (
			taskID     string
			taskTitle  string
			taskStatus string
			running    bool
			baseSHA    string
		)
		if matchedTask != nil {
			taskID = matchedTask.ID
			taskTitle = matchedTask.Title
			taskStatus = string(matchedTask.Status)
			baseSHA = matchedTask.BaseCommitSHA
			if repoName == "" {
				repoName = matchedTask.RepoName
			}
			if repoPath == "" {
				repoPath = matchedTask.RepoPath
			}
			if branch == "" {
				branch = matchedTask.BranchName
			}
			if lu := matchedTask.GetLastUsedAt(); !lu.IsZero() && lu.After(lastMod) {
				lastMod = lu
			}
			if matchedTask.Status == model.StatusRunning || (isTaskRunning != nil && isTaskRunning(matchedTask.ID)) {
				running = true
			}
		}

		dirty := HasRealChanges(wtPath, baseSHA)
		idleDur := now.Sub(lastMod)
		if idleDur < 0 {
			idleDur = 0
		}
		idleHours := math.Round(idleDur.Hours()*10) / 10

		idle := !running && (matchedTask == nil || isTerminalTaskStatus(matchedTask.Status) || idleDur >= idleTTL)
		prunable := idle && !dirty

		item := proto.WorktreeItem{
			Name:         entry.Name(),
			Path:         wtPath,
			RepoName:     repoName,
			RepoPath:     repoPath,
			Branch:       branch,
			SizeBytes:    sizeBytes,
			LastModified: lastMod.Unix(),
			TaskID:       taskID,
			TaskTitle:    taskTitle,
			TaskStatus:   taskStatus,
			Running:      running,
			Dirty:        dirty,
			Idle:         idle,
			Prunable:     prunable,
			IdleHours:    idleHours,
		}
		resp.Items = append(resp.Items, item)
		resp.TotalSizeBytes += sizeBytes
		if idle {
			resp.IdleCount++
		}
		if prunable {
			resp.PrunableCount++
		}
	}

	slices.SortFunc(resp.Items, func(a, b proto.WorktreeItem) int {
		if a.SizeBytes != b.SizeBytes {
			if a.SizeBytes > b.SizeBytes {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	resp.TotalCount = len(resp.Items)
	return resp
}

// PruneWorktrees removes either all prunable idle worktrees (mode="idle") or a specific non-running worktree (mode="path").
func PruneWorktrees(
	workspaceRoot string,
	maxWorktrees int,
	idleTTL time.Duration,
	tasks []*model.Task,
	isTaskRunning func(string) bool,
	mode string,
	targetPath string,
	forceDirty bool,
) *proto.PruneWorktreesResult {
	snap := ListWorktrees(workspaceRoot, maxWorktrees, idleTTL, tasks, isTaskRunning)
	res := &proto.PruneWorktreesResult{}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "idle"
	}

	removeOne := func(item proto.WorktreeItem) {
		if item.Running {
			res.SkippedPaths = append(res.SkippedPaths, item.Path)
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 任务正在运行，跳过清理", item.Name))
			return
		}
		if item.Dirty && !forceDirty {
			res.SkippedPaths = append(res.SkippedPaths, item.Path)
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 存在未提交改动，已保留", item.Name))
			return
		}
		if err := RemoveWorktree(item.RepoPath, item.Path); err != nil {
			res.SkippedPaths = append(res.SkippedPaths, item.Path)
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", item.Name, err))
			return
		}
		res.RemovedCount++
		res.FreedBytes += item.SizeBytes
		res.RemovedPaths = append(res.RemovedPaths, item.Path)
	}

	switch mode {
	case "path":
		wantNorm := normalizeWorktreePath(targetPath)
		found := false
		for _, item := range snap.Items {
			if normalizeWorktreePath(item.Path) == wantNorm || item.Name == strings.TrimSpace(targetPath) {
				found = true
				removeOne(item)
				break
			}
		}
		if !found {
			res.Errors = append(res.Errors, fmt.Sprintf("未找到目标工作区: %s", targetPath))
		}
	default:
		for _, item := range snap.Items {
			if !item.Prunable {
				continue
			}
			removeOne(item)
		}
	}

	res.Snapshot = ListWorktrees(workspaceRoot, maxWorktrees, idleTTL, tasks, isTaskRunning)
	return res
}
