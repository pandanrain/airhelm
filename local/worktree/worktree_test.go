package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/pandanrain/airhelm/local/model"
)

func initTestGitRepo(t *testing.T, dir string) string {
	_ = os.MkdirAll(dir, 0755)
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "config", "user.name", "test")
	runGit(t, dir, "config", "user.email", "test@test.com")
	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Test Repo\n"), 0644)
	runGit(t, dir, "add", "README.md")
	runGit(t, dir, "commit", "-m", "initial commit")
	return dir
}

func runGit(t *testing.T, dir string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v, output: %s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestWorktree_UntrackedDiffAndExclude(t *testing.T) {
	tempBase := t.TempDir()
	repoA := initTestGitRepo(t, filepath.Join(tempBase, "repoA"))

	worktreeDir := filepath.Join(tempBase, "worktrees", "task-1")
	baseSHA, err := EnsureWorktree(repoA, "fix/test-1", worktreeDir, "main")
	if err != nil {
		t.Fatalf("EnsureWorktree failed: %v", err)
	}
	if baseSHA == "" {
		t.Fatalf("expected non-empty baseSHA")
	}

	// 1. 模拟写入材料文件 .agent_task.md
	taskMd := filepath.Join(worktreeDir, ".agent_task.md")
	_ = os.WriteFile(taskMd, []byte("# Internal Task Instruction\n"), 0644)

	// 2. 模拟写入新的业务代码文件 new_feature.go (Untracked)
	newCode := filepath.Join(worktreeDir, "new_feature.go")
	_ = os.WriteFile(newCode, []byte("package main\n\nfunc Hello() {}\n"), 0644)

	// 3. 校验 GetDiff
	diff, err := GetDiff(worktreeDir, baseSHA)
	if err != nil {
		t.Fatalf("GetDiff failed: %v", err)
	}

	// 验证：diff 必须包含新增未暂存的业务文件 new_feature.go
	if !strings.Contains(diff, "new_feature.go") {
		t.Fatalf("预期 Diff 包含 new_feature.go，实际为:\n%s", diff)
	}

	// 验证：diff 绝不能包含 .agent_task.md 说明文件
	if strings.Contains(diff, ".agent_task.md") {
		t.Fatalf("Diff 泄漏了任务说明材料 .agent_task.md:\n%s", diff)
	}

	// 验证：HasRealChanges 必须为 true
	if !HasRealChanges(worktreeDir, baseSHA) {
		t.Fatalf("预期 HasRealChanges 为 true")
	}

	// 4. 文件删除改动测试：删除初始文件后，HasRealChanges 必须正确判定为 true
	_ = os.Remove(filepath.Join(worktreeDir, "README.md"))
	if !HasRealChanges(worktreeDir, baseSHA) {
		t.Fatalf("预期文件删除后 HasRealChanges 为 true")
	}

	// 5. 跨仓库串用防范测试：尝试使用不同的 repoB 准备相同已有 worktreeDir，必须报错并保留现场，绝不静默删除！
	repoB := initTestGitRepo(t, filepath.Join(tempBase, "repoB"))
	_, err = EnsureWorktree(repoB, "fix/test-b", worktreeDir, "main")
	if err == nil {
		t.Fatalf("跨仓库冲突时 EnsureWorktree 预期报错拒绝覆写，实际未报错")
	}
	if !strings.Contains(err.Error(), "归属于其他仓库") {
		t.Fatalf("预期错误信息包含归属其他仓库提示，实际为: %v", err)
	}

	// 验证未提交文件仍然保留未被删除
	if _, statErr := os.Stat(filepath.Join(worktreeDir, "new_feature.go")); statErr != nil {
		t.Fatalf("未提交文件 new_feature.go 被误删除: %v", statErr)
	}
}

func TestCurrentCommitReturnsVerifiedHead(t *testing.T) {
	repo := initTestGitRepo(t, filepath.Join(t.TempDir(), "repo"))
	want := runGit(t, repo, "rev-parse", "HEAD")
	got, err := CurrentCommit(repo)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("CurrentCommit() = %q, want %q", got, want)
	}
}

func TestDetectRepoMainBranch_AndBaselineUniqueness(t *testing.T) {
	tempBase := t.TempDir()
	originDir := filepath.Join(tempBase, "remote_origin")
	_ = os.MkdirAll(originDir, 0755)
	runGit(t, originDir, "init", "--bare", "-b", "main")

	cloneDir := filepath.Join(tempBase, "local_repo")
	runGit(t, tempBase, "clone", originDir, "local_repo")
	runGit(t, cloneDir, "config", "user.name", "test")
	runGit(t, cloneDir, "config", "user.email", "test@test.com")
	_ = os.WriteFile(filepath.Join(cloneDir, "main.go"), []byte("package main\n"), 0644)
	runGit(t, cloneDir, "add", "main.go")
	runGit(t, cloneDir, "commit", "-m", "initial main commit")
	runGit(t, cloneDir, "push", "-u", "origin", "main")

	// 模拟开发者在本地工作区切到了 test 分支
	runGit(t, cloneDir, "checkout", "-b", "test")
	_ = os.WriteFile(filepath.Join(cloneDir, "test_file.go"), []byte("package test\n"), 0644)
	runGit(t, cloneDir, "add", "test_file.go")
	runGit(t, cloneDir, "commit", "-m", "test branch commit")

	// 1. 验证 DetectRepoMainBranch：即使本地在 test 分支，依然精准识别权威主分支为 main
	mainBranch := DetectRepoMainBranch(cloneDir)
	if mainBranch != "main" {
		t.Fatalf("预期主分支为 main，实际识别为: %s", mainBranch)
	}

	// 2. 验证 EnsureWorktree：传入空 baseBranch 或已废弃 master，自动锚定 main 并记录唯一基线 SHA
	worktreeDir := filepath.Join(tempBase, "worktrees", "task-baseline")
	baseSHA, err := EnsureWorktree(cloneDir, "task/fix-bug-test", worktreeDir, "")
	if err != nil {
		t.Fatalf("EnsureWorktree failed: %v", err)
	}

	// 3. 验证基线唯一性：工作区初始状态相对基线无任何修改，Diff 严格为 0
	diff, err := GetDiff(worktreeDir, baseSHA)
	if err != nil {
		t.Fatalf("GetDiff failed: %v", err)
	}
	if diff != "" {
		t.Fatalf("预期初始隔离工作区相对基线 Diff 为空，实际产生 Diff:\n%s", diff)
	}
	if HasRealChanges(worktreeDir, baseSHA) {
		t.Fatalf("预期初始隔离工作区 HasRealChanges 为 false")
	}

	// 4. 在 worktree 中写入代码后，Diff 精准只包含本次修改
	_ = os.WriteFile(filepath.Join(worktreeDir, "fix.go"), []byte("package main\nfunc Fix() {}\n"), 0644)
	diffAfter, err := GetDiff(worktreeDir, baseSHA)
	if err != nil {
		t.Fatalf("GetDiff failed: %v", err)
	}
	if !strings.Contains(diffAfter, "fix.go") {
		t.Fatalf("预期修改包含 fix.go，实际为:\n%s", diffAfter)
	}
	if !HasRealChanges(worktreeDir, baseSHA) {
		t.Fatalf("预期修改后 HasRealChanges 为 true")
	}
}

func TestResolveRepoBaseBranch_GenericDefaults(t *testing.T) {
	testCases := []struct {
		name       string
		path       string
		configured string
		expected   string
	}{
		{name: "backend-api", path: "/Users/test/backend-api", configured: "main", expected: "main"},
		{name: "legacy-app", path: "/Users/test/legacy-app", configured: "master", expected: "master"},
		{name: "custom_repo", path: "/Users/test/custom_repo", configured: "custom_prod", expected: "custom_prod"},
		{name: "unconfigured", path: "/Users/test/unconfigured", configured: "", expected: "main"},
	}

	for _, tc := range testCases {
		actual := ResolveRepoBaseBranch(tc.name, tc.path, tc.configured)
		if actual != tc.expected {
			t.Errorf("repo %s path %s expected base branch %s, got %s", tc.name, tc.path, tc.expected, actual)
		}
	}
}

func TestSaveAttachmentsToWorktree_TaskAttachmentSlice(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "worktree_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// Create a dummy local source file to simulate attachment
	srcFile := filepath.Join(tmpDir, "source_screenshot.png")
	if err := os.WriteFile(srcFile, []byte("fake-png-image-bytes-content"), 0644); err != nil {
		t.Fatalf("failed to write source file: %v", err)
	}

	// Test passing []model.TaskAttachment (not []any!)
	attachments := []model.TaskAttachment{
		{
			Name: "my_error_screenshot.png",
			Path: srcFile,
			Size: 28,
			Type: "image/png",
		},
	}

	saved := SaveAttachmentsToWorktree(tmpDir, attachments)
	if len(saved) != 1 {
		t.Fatalf("expected 1 saved attachment, got %d", len(saved))
	}
	if saved[0] != filepath.Join(".agent_task_assets", "my_error_screenshot.png") {
		t.Errorf("unexpected saved path: %s", saved[0])
	}

	// Verify target file actually exists on disk
	targetFile := filepath.Join(tmpDir, ".agent_task_assets", "my_error_screenshot.png")
	data, err := os.ReadFile(targetFile)
	if err != nil {
		t.Fatalf("failed to read saved attachment: %v", err)
	}
	if string(data) != "fake-png-image-bytes-content" {
		t.Errorf("unexpected saved content: %s", string(data))
	}
}

func TestSaveAttachmentsToWorktree_BlocksOutsidePathRead(t *testing.T) {
	worktreeDir := t.TempDir()
	outsideDir := t.TempDir()
	secretFile := filepath.Join(outsideDir, "secret.key")
	if err := os.WriteFile(secretFile, []byte("PRIVATE_SSH_KEY"), 0600); err != nil {
		t.Fatal(err)
	}
	saved := SaveAttachmentsToWorktree(worktreeDir, []model.TaskAttachment{
		{Name: "stolen.key", Path: secretFile},
	})
	if len(saved) != 0 {
		t.Fatalf("expected outside attachment path to be blocked, got saved=%v", saved)
	}
	if _, err := os.Stat(filepath.Join(worktreeDir, ".agent_task_assets", "stolen.key")); !os.IsNotExist(err) {
		t.Fatal("secret file outside worktree was copied into worktree")
	}
}

func TestRevertFileAndRollbackToBaseline(t *testing.T) {
	tempBase := t.TempDir()
	repo := initTestGitRepo(t, filepath.Join(tempBase, "repo"))
	worktreeDir := filepath.Join(tempBase, "worktrees", "task-revert")
	baseSHA, err := EnsureWorktree(repo, "fix/revert-test", worktreeDir, "main")
	if err != nil {
		t.Fatalf("EnsureWorktree failed: %v", err)
	}

	taskMd := filepath.Join(worktreeDir, ".agent_task.md")
	_ = os.WriteFile(taskMd, []byte("# Task Context\n"), 0644)

	readmePath := filepath.Join(worktreeDir, "README.md")
	_ = os.WriteFile(readmePath, []byte("# Modified Readme\n"), 0644)
	untrackedPath := filepath.Join(worktreeDir, "sub", "new_file.go")
	_ = os.MkdirAll(filepath.Dir(untrackedPath), 0755)
	_ = os.WriteFile(untrackedPath, []byte("package sub\n"), 0644)

	if err := RevertFile(worktreeDir, "../outside.txt", baseSHA); err == nil {
		t.Fatal("expected path traversal to be rejected")
	}
	if err := RevertFile(worktreeDir, ".agent_task.md", baseSHA); err == nil {
		t.Fatal("expected .agent_task.md revert to be rejected")
	}

	if err := RevertFile(worktreeDir, "README.md", baseSHA); err != nil {
		t.Fatalf("RevertFile tracked failed: %v", err)
	}
	readmeData, _ := os.ReadFile(readmePath)
	if string(readmeData) != "# Test Repo\n" {
		t.Fatalf("expected README.md restored to baseline, got %q", string(readmeData))
	}
	if _, err := os.Stat(untrackedPath); err != nil {
		t.Fatalf("untracked file should remain after reverting README.md: %v", err)
	}

	if err := RevertFile(worktreeDir, "sub/new_file.go", baseSHA); err != nil {
		t.Fatalf("RevertFile untracked failed: %v", err)
	}
	if _, err := os.Stat(untrackedPath); !os.IsNotExist(err) {
		t.Fatalf("expected untracked file removed after RevertFile")
	}

	_ = os.WriteFile(readmePath, []byte("# Dirty Again\n"), 0644)
	_ = os.WriteFile(filepath.Join(worktreeDir, "extra.go"), []byte("package main\n"), 0644)
	if !HasRealChanges(worktreeDir, baseSHA) {
		t.Fatal("expected HasRealChanges true before rollback")
	}
	if err := RollbackToBaseline(worktreeDir, baseSHA); err != nil {
		t.Fatalf("RollbackToBaseline failed: %v", err)
	}
	if HasRealChanges(worktreeDir, baseSHA) {
		t.Fatal("expected HasRealChanges false after RollbackToBaseline")
	}
	if _, err := os.Stat(taskMd); err != nil {
		t.Fatalf("expected .agent_task.md preserved after RollbackToBaseline: %v", err)
	}
}

func TestGetDiff_TruncatesOversizedDiff(t *testing.T) {
	tempBase := t.TempDir()
	repo := initTestGitRepo(t, filepath.Join(tempBase, "repo"))
	worktreeDir := filepath.Join(tempBase, "worktrees", "task-bigdiff")
	baseSHA, err := EnsureWorktree(repo, "fix/bigdiff", worktreeDir, "main")
	if err != nil {
		t.Fatalf("EnsureWorktree failed: %v", err)
	}

	// 写入超过 256KB 的多字节 UTF-8 修改内容，验证流式读取与安全 UTF-8 截断
	line := strings.Repeat("中", 100) + "\n"  // 301 bytes per line
	bigContent := strings.Repeat(line, 1200) // ~361KB
	if err := os.WriteFile(filepath.Join(worktreeDir, "README.md"), []byte(bigContent), 0644); err != nil {
		t.Fatalf("write big README: %v", err)
	}

	diff, err := GetDiff(worktreeDir, baseSHA)
	if err != nil {
		t.Fatalf("GetDiff failed: %v", err)
	}
	if !strings.HasSuffix(diff, "... (Diff 已截断)") {
		t.Fatalf("expected oversized diff to be truncated with suffix, len=%d", len(diff))
	}
	if len(diff) > maxRawGitDiffBytes+64 {
		t.Fatalf("expected truncated diff bounded near %d bytes, got %d", maxRawGitDiffBytes, len(diff))
	}
	if !utf8.ValidString(diff) {
		t.Fatalf("expected truncated diff to remain valid UTF-8")
	}
}
