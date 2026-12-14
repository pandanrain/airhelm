package worktree

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/proto"
)

// DefaultGitTimeout 标准 Git 子进程超时时间，杜绝子进程死锁阻塞守护进程主协程
const DefaultGitTimeout = 10 * time.Second

func gitCmd(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	return cmd
}

// ExcludeAgentMaterials 确保工作区本地 Git exclude 规则排除所有智能体临时材料与附件
func ExcludeAgentMaterials(worktreeDir string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	excludeCmd := gitCmd(ctx, worktreeDir, "rev-parse", "--git-path", "info/exclude")
	if out, err := excludeCmd.Output(); err == nil {
		excludePath := strings.TrimSpace(string(out))
		if !filepath.IsAbs(excludePath) {
			excludePath = filepath.Join(worktreeDir, excludePath)
		}
		existingBytes, _ := os.ReadFile(excludePath)
		existing := string(existingBytes)
		var additions []string
		if !strings.Contains(existing, ".agent_task") {
			additions = append(additions, ".agent_task*", ".agent_task_assets/")
		}
		if !strings.Contains(existing, ".gemini-task") {
			additions = append(additions, ".gemini-task/")
		}
		if len(additions) > 0 {
			_ = os.MkdirAll(filepath.Dir(excludePath), 0755)
			if f, err := os.OpenFile(excludePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644); err == nil {
				prefix := "\n# Local AI Agent materials\n"
				if strings.Contains(existing, "# Local AI Agent materials") {
					prefix = "\n"
				}
				_, _ = f.WriteString(prefix + strings.Join(additions, "\n") + "\n")
				_ = f.Close()
			}
		}
	}
}

// SaveAttachmentsToWorktree 将用户上传的截图/附件提前安全落盘至工作区 .agent_task_assets 目录
func SaveAttachmentsToWorktree(worktreeDir string, rawAttachments any) []string {
	if rawAttachments == nil || worktreeDir == "" {
		return nil
	}
	items := ParseTaskAttachments(rawAttachments)
	if len(items) == 0 {
		return nil
	}

	assetsDir := filepath.Join(worktreeDir, ".agent_task_assets")
	_ = os.MkdirAll(assetsDir, 0755)
	ExcludeAgentMaterials(worktreeDir)

	var savedPaths []string
	seenNames := make(map[string]int)
	for idx, att := range items {
		safeName := filepath.Base(att.Name)
		if safeName == "" || safeName == "." || safeName == "/" {
			safeName = fmt.Sprintf("attachment_%d.png", idx+1)
		}
		ext := filepath.Ext(safeName)
		base := strings.TrimSuffix(safeName, ext)
		seenNames[safeName]++
		if count := seenNames[safeName]; count > 1 {
			safeName = fmt.Sprintf("%s_%d%s", base, count, ext)
		}
		targetFile := filepath.Join(assetsDir, safeName)

		// 1. 若本身含有本地绝对路径，优先读取复制
		if att.Path != "" && filepath.IsAbs(att.Path) {
			if data, err := os.ReadFile(att.Path); err == nil && len(data) > 0 {
				if err := os.WriteFile(targetFile, data, 0644); err == nil {
					savedPaths = append(savedPaths, filepath.Join(".agent_task_assets", safeName))
					continue
				}
			}
		}

		// 2. 通过受控接口与设备凭据安全下载附件 (无需本地常驻私密 COS 凭据)
		downloadURL := att.URL
		if downloadURL == "" && att.PreviewURL != "" && (strings.HasPrefix(att.PreviewURL, "http://") || strings.HasPrefix(att.PreviewURL, "https://")) {
			downloadURL = att.PreviewURL
		}
		if downloadURL == "" && att.Key != "" {
			serverURL := loadRelayServerURL()
			if serverURL != "" {
				downloadURL = fmt.Sprintf("%s/api/agent/assets/view?key=%s", strings.TrimRight(serverURL, "/"), url.QueryEscape(att.Key))
			}
		} else if strings.HasPrefix(downloadURL, "/") {
			serverURL := loadRelayServerURL()
			if serverURL != "" {
				downloadURL = fmt.Sprintf("%s%s", strings.TrimRight(serverURL, "/"), downloadURL)
			}
		}

		if strings.HasPrefix(downloadURL, "http://") || strings.HasPrefix(downloadURL, "https://") {
			req, reqErr := http.NewRequest(http.MethodGet, downloadURL, nil)
			if reqErr == nil {
				serverURL := loadRelayServerURL()
				parsedServer, _ := url.Parse(serverURL)
				parsedTarget, _ := url.Parse(downloadURL)
				isInternalGovHost := parsedServer != nil && parsedTarget != nil && strings.EqualFold(parsedTarget.Host, parsedServer.Host)

				// 仅当目标主机为受控 Agent 服务且为附件接口路径时，才附带设备凭据
				if isInternalGovHost && strings.HasPrefix(parsedTarget.Path, "/api/agent/assets/view") {
					if dc, err := creds.EnsureDeviceCreds("", serverURL, ""); err == nil && dc != nil && dc.DeviceSecret != "" {
						req.Header.Set("X-Agent-Device-ID", dc.DeviceID)
						req.Header.Set("Authorization", "Bearer "+dc.DeviceSecret)
					}
				}

				// 安全客户端：重定向若脱离受控服务 Host，严禁转发凭据
				client := &http.Client{
					Timeout: 15 * time.Second,
					CheckRedirect: func(req *http.Request, via []*http.Request) error {
						if len(via) >= 10 {
							return fmt.Errorf("stopped after 10 redirects")
						}
						if parsedServer == nil || !strings.EqualFold(req.URL.Host, parsedServer.Host) {
							req.Header.Del("Authorization")
							req.Header.Del("X-Agent-Device-ID")
						}
						return nil
					},
				}
				resp, err := client.Do(req)
				if err == nil && resp.StatusCode == http.StatusOK {
					data, readErr := io.ReadAll(io.LimitReader(resp.Body, 20*1024*1024))
					resp.Body.Close()
					if readErr == nil && len(data) > 0 {
						if err := os.WriteFile(targetFile, data, 0644); err == nil {
							savedPaths = append(savedPaths, filepath.Join(".agent_task_assets", safeName))
						}
					}
				} else if resp != nil {
					resp.Body.Close()
				}
			}
		}
	}
	return savedPaths
}

func loadRelayServerURL() string {
	return creds.LoadAgentURL("")
}

// ParseTaskAttachments 将用户端或指令传入的附件参数标准化为 TaskAttachment 实体列表
func ParseTaskAttachments(raw any) []model.TaskAttachment {
	return proto.ParseTaskAttachments(raw)
}

// KnownProjectBaseBranches allows optional project-level base branch overrides without hardcoding internal repos.
var KnownProjectBaseBranches = map[string]string{}

// ResolveRepoBaseBranch resolves the authoritative base branch for a repository using explicit config or local git refs.
func ResolveRepoBaseBranch(repoName, repoPath, configuredBase string) string {
	cleanBase := strings.TrimSpace(configuredBase)
	cleanName := strings.ToLower(strings.TrimSpace(repoName))

	if cleanName != "" {
		if b, ok := KnownProjectBaseBranches[cleanName]; ok {
			return b
		}
	}

	if repoPath != "" {
		baseDir := strings.ToLower(filepath.Base(repoPath))
		if b, ok := KnownProjectBaseBranches[baseDir]; ok {
			return b
		}
	}

	if cleanBase != "" && cleanBase != "HEAD" {
		return cleanBase
	}

	// Probe real branches present in the repo (origin/main -> main -> origin/master -> master -> origin/develop -> develop -> origin/release -> release)
	if repoPath != "" {
		chkCtx, chkCancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer chkCancel()
		for _, candidate := range []string{"origin/main", "main", "origin/master", "master", "origin/develop", "develop", "origin/release", "release"} {
			chk := gitCmd(chkCtx, repoPath, "rev-parse", "--verify", candidate)
			if err := chk.Run(); err == nil {
				return strings.TrimPrefix(candidate, "origin/")
			}
		}
	}

	return "main"
}

// DetectRepoMainBranch 检测并确立 Git 仓库的标准主分支 (向后兼容入口)
func DetectRepoMainBranch(repoPath string) string {
	return ResolveRepoBaseBranch("", repoPath, "")
}

// EnsureWorktree 创建并初始化隔离的 Git Worktree 工作区，返回基线 Commit SHA
func EnsureWorktree(repoPath, branchName, worktreeDir, baseBranch string) (string, error) {
	if _, err := os.Stat(repoPath); os.IsNotExist(err) {
		return "", fmt.Errorf("本地仓库路径不存在: %s", repoPath)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// 基线唯一性原则：主分支基准严格解析，拒绝 master 与未指定
	if baseBranch == "" || baseBranch == "master" || baseBranch == "HEAD" {
		baseBranch = DetectRepoMainBranch(repoPath)
	}

	// 检查目标 worktree 目录是否已就绪
	if fi, err := os.Stat(worktreeDir); err == nil && fi.IsDir() {
		// 校验是否是有效的 git worktree
		gitFile := filepath.Join(worktreeDir, ".git")
		if _, err := os.Stat(gitFile); err == nil {
			// 严格核验已有工作区是否真正归属于当前 repoPath，杜绝跨仓库串用！
			commonDirCmd := gitCmd(ctx, worktreeDir, "rev-parse", "--git-common-dir")
			commonOut, commonErr := commonDirCmd.Output()
			isMatchingRepo := false
			if commonErr == nil {
				commonPath := strings.TrimSpace(string(commonOut))
				if !filepath.IsAbs(commonPath) {
					commonPath = filepath.Clean(filepath.Join(worktreeDir, commonPath))
				}
				expectedGit := filepath.Clean(filepath.Join(repoPath, ".git"))
				realCommon, _ := filepath.EvalSymlinks(commonPath)
				realExpected, _ := filepath.EvalSymlinks(expectedGit)
				if realCommon != "" && realExpected != "" && realCommon == realExpected {
					isMatchingRepo = true
				}
			}

			if isMatchingRepo {
				// 进一步核验当前工作区分支是否匹配
				branchCmd := gitCmd(ctx, worktreeDir, "rev-parse", "--abbrev-ref", "HEAD")
				bOut, bErr := branchCmd.Output()
				if bErr == nil && strings.TrimSpace(string(bOut)) == branchName {
					ExcludeAgentMaterials(worktreeDir)
					revCmd := gitCmd(ctx, worktreeDir, "rev-parse", "HEAD")
					out, _ := revCmd.Output()
					return strings.TrimSpace(string(out)), nil
				}
				return "", fmt.Errorf("工作区目录 %s 已存在但分支不匹配 (当前分支: %s, 预期分支: %s)，已保留现场杜绝数据覆盖；请更换任务ID或手动清理", worktreeDir, strings.TrimSpace(string(bOut)), branchName)
			}

			// 如果工作区所属仓库不匹配，绝对不直接 RemoveAll，保留现场报错返回杜绝数据丢失！
			return "", fmt.Errorf("工作区目录 %s 已存在但归属于其他仓库或非有效工作区，已保留现场杜绝未提交代码丢失；请更换任务ID或手动检查", worktreeDir)
		} else {
			return "", fmt.Errorf("工作区目录 %s 已存在但非 Git 工作区，已保留现场杜绝文件丢失；请手动排查或指定独立路径", worktreeDir)
		}
	}

	_ = os.MkdirAll(filepath.Dir(worktreeDir), 0755)

	// 检查分支是否已存在
	checkBranchCmd := gitCmd(ctx, repoPath, "branch", "--list", branchName)
	branchOut, _ := checkBranchCmd.Output()
	branchExists := len(bytes.TrimSpace(branchOut)) > 0

	var cmd *exec.Cmd
	if branchExists {
		cmd = gitCmd(ctx, repoPath, "worktree", "add", worktreeDir, branchName)
	} else {
		// 基线唯一性锚定：优先从权威远端 origin/<baseBranch>，次选本地 <baseBranch>，绝不静默改用不可控的 HEAD
		startPoint := baseBranch
		chkOrigin := gitCmd(ctx, repoPath, "rev-parse", "--verify", "origin/"+baseBranch)
		if err := chkOrigin.Run(); err == nil {
			startPoint = "origin/" + baseBranch
		} else {
			chkLocal := gitCmd(ctx, repoPath, "rev-parse", "--verify", baseBranch)
			if err := chkLocal.Run(); err != nil {
				return "", fmt.Errorf("未能验证权威基线分支【%s】(检查 origin/%s 与本地 %s 均不存在)，拒绝静默基于不确定的当前 HEAD 派发任务；请检查仓库配置或在本地执行 git fetch 同步分支", baseBranch, baseBranch, baseBranch)
			}
			startPoint = baseBranch
		}
		cmd = gitCmd(ctx, repoPath, "worktree", "add", "-b", branchName, worktreeDir, startPoint)
	}

	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("创建 Git Worktree 失败: %v, 输出: %s", err, errBuf.String())
	}

	ExcludeAgentMaterials(worktreeDir)

	// 记录初始基线 SHA
	revCmd := gitCmd(ctx, worktreeDir, "rev-parse", "HEAD")
	out, _ := revCmd.Output()
	baseSHA := strings.TrimSpace(string(out))

	return baseSHA, nil
}

// getUntrackedDiff 收集工作区内尚未被 Git 跟踪的新增文件，并转换为标准 diff 格式
func getUntrackedDiff(worktreeDir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), DefaultGitTimeout)
	defer cancel()

	cmd := gitCmd(ctx, worktreeDir, "status", "--porcelain", "-u")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, line := range strings.Split(string(out), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "?? ") {
			continue
		}
		relPath := strings.TrimSpace(trimmed[3:])
		if strings.Contains(relPath, ".agent_task") {
			continue
		}
		diffCmd := gitCmd(ctx, worktreeDir, "diff", "--no-index", "/dev/null", relPath)
		dOut, _ := diffCmd.Output()
		if len(dOut) > 0 {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.Write(dOut)
			if b.Len() >= 65536 {
				break
			}
		}
	}
	return b.String()
}

// HasRealChanges 检查工作区是否存在实质性的业务代码改动 (排除 .agent_task 材料，精准识别修改、新增、删除与重命名)
func HasRealChanges(worktreeDir string, baseSHA ...string) bool {
	if _, err := os.Stat(worktreeDir); err != nil {
		return false
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultGitTimeout)
	defer cancel()

	// 1. 使用 git diff --name-status 检查相对基线 (或 HEAD) 的已跟踪变动 (精准覆盖修改 M、新增 A、删除 D、重命名 R)
	var diffCmd *exec.Cmd
	if len(baseSHA) > 0 && strings.TrimSpace(baseSHA[0]) != "" {
		base := strings.TrimSpace(baseSHA[0])
		chk := gitCmd(ctx, worktreeDir, "rev-parse", "--verify", base)
		if err := chk.Run(); err == nil {
			diffCmd = gitCmd(ctx, worktreeDir, "diff", "--name-status", base)
		}
	}
	if diffCmd == nil {
		diffCmd = gitCmd(ctx, worktreeDir, "diff", "--name-status", "HEAD")
	}
	if out, err := diffCmd.Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				file := parts[len(parts)-1]
				if !strings.Contains(file, ".agent_task") {
					return true
				}
			}
		}
	}

	// 2. 检查新增未跟踪文件 (Untracked Files)
	statusCmd := gitCmd(ctx, worktreeDir, "status", "--porcelain", "-u")
	if out, err := statusCmd.Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "?? ") {
				file := strings.TrimSpace(trimmed[3:])
				if !strings.Contains(file, ".agent_task") {
					return true
				}
			}
		}
	}

	return false
}

// GetDiff 获取 Worktree 工作区相对基线的所有代码变动 (兼顾未提交的修改、本地分支已 commit 的提交及新增未跟踪文件)
func GetDiff(worktreeDir string, baseSHA ...string) (string, error) {
	if model.IsProtectedUserPath(worktreeDir) {
		return "", fmt.Errorf("拒绝在受保护用户目录计算 Git Diff: %s", worktreeDir)
	}
	if _, err := os.Stat(worktreeDir); err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultGitTimeout)
	defer cancel()

	trackedDiff := ""
	baseVerified := false

	// 1. 若显式指定了基线 commit sha，直接以该 sha 为唯一基线对比工作区现场 (包含已 commit 和未提交)
	if len(baseSHA) > 0 && strings.TrimSpace(baseSHA[0]) != "" {
		base := strings.TrimSpace(baseSHA[0])
		checkCmd := gitCmd(ctx, worktreeDir, "rev-parse", "--verify", base)
		if err := checkCmd.Run(); err == nil {
			baseVerified = true
			cmd := gitCmd(ctx, worktreeDir, "diff", base)
			out, err := cmd.Output()
			if err == nil {
				trackedDiff = string(out)
			}
		}
	}

	// 2. 仅在未指定基线或基线无效时，才以当前工作区 HEAD (已暂存 + 未暂存) 为基准
	if !baseVerified {
		cmdStaged := gitCmd(ctx, worktreeDir, "diff", "HEAD")
		outStaged, errStaged := cmdStaged.Output()
		if errStaged == nil && len(bytes.TrimSpace(outStaged)) > 0 {
			trackedDiff = string(outStaged)
		} else {
			cmdRaw := gitCmd(ctx, worktreeDir, "diff")
			outRaw, _ := cmdRaw.Output()
			trackedDiff = string(outRaw)
		}
	}

	// 3. 补充新增未跟踪文件 (Untracked Files，受 .git/info/exclude 保护自动排除临时材料)
	untrackedDiff := getUntrackedDiff(worktreeDir)
	if untrackedDiff != "" {
		if trackedDiff != "" {
			return trackedDiff + "\n" + untrackedDiff, nil
		}
		return untrackedDiff, nil
	}

	return trackedDiff, nil
}

// CurrentCommit returns the verified HEAD commit for a repository or worktree.
// Native session continuations use it as the immutable diff baseline before
// handing control to an external CLI or desktop host.
func CurrentCommit(worktreeDir string) (string, error) {
	if strings.TrimSpace(worktreeDir) == "" {
		return "", fmt.Errorf("工作区路径为空")
	}
	if model.IsProtectedUserPath(worktreeDir) {
		return "", fmt.Errorf("拒绝在受保护用户目录读取 Git HEAD: %s", worktreeDir)
	}
	ctx, cancel := context.WithTimeout(context.Background(), DefaultGitTimeout)
	defer cancel()
	cmd := gitCmd(ctx, worktreeDir, "rev-parse", "--verify", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("读取 Git HEAD 失败: %w", err)
	}
	sha := strings.TrimSpace(string(out))
	if sha == "" {
		return "", fmt.Errorf("Git HEAD 为空")
	}
	return sha, nil
}

// GetStatus 获取工作区状态简述
func GetStatus(worktreeDir string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), DefaultGitTimeout)
	defer cancel()

	cmd := gitCmd(ctx, worktreeDir, "status", "-s")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// RemoveWorktree 清理并移除受管的临时隔离 Worktree
func RemoveWorktree(repoPath, worktreeDir string) error {
	repoPath = filepath.Clean(strings.TrimSpace(repoPath))
	worktreeDir = filepath.Clean(strings.TrimSpace(worktreeDir))
	if worktreeDir == "" || worktreeDir == "/" || worktreeDir == "." {
		return fmt.Errorf("非法工作区路径: %s", worktreeDir)
	}

	// 绝对防御：严禁删除主仓库自身或用户根目录
	if repoPath != "" && worktreeDir == repoPath {
		log.Printf("⚠️ [WorktreeSecurity] 拒绝删除主仓库路径: %s", worktreeDir)
		return fmt.Errorf("拒绝删除主仓库路径: %s", worktreeDir)
	}

	// 绝对防御：必须是真正由 git worktree 管理的临时隔离目录 (如路径包含 .worktrees，且 .git 为文件)
	gitFilePath := filepath.Join(worktreeDir, ".git")
	fi, err := os.Stat(gitFilePath)
	if err != nil || fi.IsDir() {
		// .git 不存在或者 .git 是个目录 (说明是独立真实仓库，绝不是 worktree)，坚决不予删除！
		log.Printf("⚠️ [WorktreeSecurity] 路径 %s 不是有效的 Git Worktree (.git 非文件)，坚决终止删除以保护真实仓库！", worktreeDir)
		return fmt.Errorf("目标路径不是受管 Git Worktree: %s", worktreeDir)
	}

	// 路径安全约束：必须位于受管隔离工作区目录内 (包含 .worktrees 标记)
	if !strings.Contains(worktreeDir, ".worktrees") {
		log.Printf("⚠️ [WorktreeSecurity] 路径 %s 未包含 .worktrees 标记，禁止执行物理删除！", worktreeDir)
		return fmt.Errorf("目标路径不在受管 Worktree 目录下: %s", worktreeDir)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	cmd := gitCmd(ctx, repoPath, "worktree", "remove", "--force", worktreeDir)
	_ = cmd.Run()

	pruneCmd := gitCmd(ctx, repoPath, "worktree", "prune")
	_ = pruneCmd.Run()

	_ = os.RemoveAll(worktreeDir)
	return nil
}

// IsCleanAndBaseline 检查工作区是否处于空闲、干净且 HEAD 严格等于基线 SHA 的状态 (未产生任何本地提交与代码改动)
func IsCleanAndBaseline(worktreeDir, baseSHA string) bool {
	if _, err := os.Stat(worktreeDir); err != nil {
		return false
	}
	cleanBase := strings.TrimSpace(baseSHA)
	if cleanBase == "" {
		return false
	}
	// 1. 检查是否存在实质性代码改动 (排除 .agent_task 后的已跟踪修改与未跟踪新增)
	if HasRealChanges(worktreeDir, cleanBase) {
		return false
	}
	// 2. 检查 HEAD commit 是否严格等于基线 SHA (杜绝有未推送或本地独立 commit)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := gitCmd(ctx, worktreeDir, "rev-parse", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	headSHA := strings.TrimSpace(string(out))
	return headSHA == cleanBase || strings.HasPrefix(headSHA, cleanBase) || strings.HasPrefix(cleanBase, headSHA)
}

// CountActiveWorktrees 统计当前 workspaceRoot 下实际存在的有效 git worktree 目录数量
func CountActiveWorktrees(workspaceRoot string) int {
	wtDir := filepath.Join(workspaceRoot, ".worktrees")
	entries, err := os.ReadDir(wtDir)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			gitFile := filepath.Join(wtDir, entry.Name(), ".git")
			if _, err := os.Stat(gitFile); err == nil {
				count++
			}
		}
	}
	return count
}

// DetectGitProxy resolves an explicitly configured git or environment HTTP(S)/ALL proxy.
func DetectGitProxy(repoDir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if repoDir != "" {
		if out, err := gitCmd(ctx, "", "-C", repoDir, "config", "--get", "http.proxy").Output(); err == nil && len(bytes.TrimSpace(out)) > 0 {
			return string(bytes.TrimSpace(out))
		}
	}
	if out, err := gitCmd(ctx, "", "config", "--global", "--get", "http.proxy").Output(); err == nil && len(bytes.TrimSpace(out)) > 0 {
		return string(bytes.TrimSpace(out))
	}
	if p := os.Getenv("HTTPS_PROXY"); p != "" {
		return p
	}
	if p := os.Getenv("https_proxy"); p != "" {
		return p
	}
	if p := os.Getenv("ALL_PROXY"); p != "" {
		return p
	}
	return ""
}

// ProbeGitLabMRStatus 探查 GitLab MR 真实状态 (opened / merged / closed)
func ProbeGitLabMRStatus(repoPath string, mrIid int) (string, error) {
	if mrIid <= 0 {
		return "", fmt.Errorf("invalid mrIid: %d", mrIid)
	}

	targetDir := repoPath
	if targetDir == "" {
		targetDir = "."
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "glab", "mr", "view", strconv.Itoa(mrIid), "-F", "json")
	cmd.Dir = targetDir

	proxy := DetectGitProxy(targetDir)
	if proxy != "" {
		cmd.Env = append(os.Environ(),
			"HTTPS_PROXY="+proxy,
			"https_proxy="+proxy,
			"ALL_PROXY="+proxy,
			"all_proxy="+proxy,
			"HTTP_PROXY="+proxy,
			"http_proxy="+proxy,
		)
	}

	out, err := cmd.Output()
	if err == nil && len(out) > 0 {
		var mrData struct {
			State string `json:"state"`
		}
		if json.Unmarshal(out, &mrData) == nil && mrData.State != "" {
			return strings.ToLower(mrData.State), nil
		}
	}

	// 回退保障：若 glab 异常，检查本地 git log 是否已合入该 MR (查看 release/main/HEAD 是否包含 "See merge request ...!<mrIid>")
	logCheckCmd := exec.CommandContext(ctx, "git", "-C", targetDir, "log", "-n", "30", "--grep=merge request.*!"+strconv.Itoa(mrIid))
	if logOut, logErr := logCheckCmd.Output(); logErr == nil && len(bytes.TrimSpace(logOut)) > 0 {
		return "merged", nil
	}

	if err != nil {
		return "", err
	}
	return "opened", nil
}
