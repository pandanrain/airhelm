package worktree

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/proto"
	"gopkg.in/yaml.v3"
)

// DefaultGitTimeout 标准 Git 子进程超时时间，杜绝子进程死锁阻塞守护进程主协程
const DefaultGitTimeout = 10 * time.Second

// maxRawGitDiffBytes 限制单次 git diff 读取上限，防止大型变更/生成文件占满内存
const maxRawGitDiffBytes = 256 * 1024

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

		// 1. 仅允许读取严格位于当前工作区目录内的本地文件，防止远端传入任意绝对路径读取敏感文件
		if att.Path != "" && filepath.IsAbs(att.Path) {
			if isPathWithinDir(att.Path, worktreeDir) {
				if data, err := os.ReadFile(att.Path); err == nil && len(data) > 0 {
					if err := os.WriteFile(targetFile, data, 0600); err == nil {
						savedPaths = append(savedPaths, filepath.Join(".agent_task_assets", safeName))
						continue
					}
				}
			} else {
				log.Printf("⚠️ [WorktreeSecurity] 拒绝读取工作区外的本地附件路径: %s", att.Path)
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
					if dc, err := creds.EnsureDeviceCreds(serverURL, ""); err == nil && dc != nil && dc.DeviceSecret != "" {
						req.Header.Set("X-Agent-Device-ID", dc.DeviceID)
						req.Header.Set("Authorization", "Bearer "+dc.DeviceSecret)
					}
				}

				if !isInternalGovHost {
					if err := validateAttachmentTargetHost(parsedTarget); err != nil {
						log.Printf("⚠️ [WorktreeSecurity] 拒绝下载不安全附件地址 %s: %v", downloadURL, err)
						continue
					}
				}

				// 安全客户端：非受控中继主机严禁访问私网/环回/云元数据地址；重定向若脱离受控服务 Host，严禁转发凭据
				client := newSafeAttachmentHTTPClient(parsedServer, isInternalGovHost)
				resp, err := client.Do(req)
				if err == nil && resp.StatusCode == http.StatusOK {
					data, readErr := io.ReadAll(io.LimitReader(resp.Body, 20*1024*1024))
					resp.Body.Close()
					if readErr == nil && len(data) > 0 {
						if err := os.WriteFile(targetFile, data, 0600); err == nil {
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
	if raw, err := os.ReadFile(paths.ConfigPath()); err == nil {
		var partial struct {
			RemoteControl struct {
				ServerURL string `yaml:"server_url"`
			} `yaml:"remote_control"`
		}
		if yaml.Unmarshal(raw, &partial) == nil && strings.TrimSpace(partial.RemoteControl.ServerURL) != "" {
			return strings.TrimRight(strings.TrimSpace(partial.RemoteControl.ServerURL), "/")
		}
	}
	if envURL := strings.TrimSpace(os.Getenv("AIRHELM_SERVER_URL")); envURL != "" {
		return strings.TrimRight(envURL, "/")
	}
	return ""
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

// EnsureWorktree creates and initializes an isolated Git worktree for optional isolated-mode tasks
// and returns its baseline commit SHA.
//
// Note on default execution mode: Airhelm runs normal coding tasks directly in the repository's
// main working directory (with per-repository write serialization via executor slots) so agents
// work on the user's current branch without unnecessary branch/worktree overhead. This helper is
// retained for explicitly isolated worktree workflows and test coverage.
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

func runGitDiffLimited(ctx context.Context, dir string, maxBytes int, args ...string) (string, error) {
	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()

	cmd := gitCmd(runCtx, dir, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}

	limit := int64(maxBytes)
	if limit <= 0 {
		limit = maxRawGitDiffBytes
	}
	out, readErr := io.ReadAll(io.LimitReader(stdout, limit+1))
	truncated := int64(len(out)) > limit
	if truncated {
		// 提前中止 git 子进程，避免其因 stdout 管道阻塞直至超时
		runCancel()
		_ = stdout.Close()
	}
	waitErr := cmd.Wait()
	if readErr != nil && !truncated {
		return "", readErr
	}
	if waitErr != nil && !truncated {
		return "", waitErr
	}
	if truncated {
		cut := int(limit)
		for cut > 0 && (out[cut]&0xc0) == 0x80 {
			cut--
		}
		return string(out[:cut]) + "\n... (Diff 已截断)", nil
	}
	return string(out), nil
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
			if out, err := runGitDiffLimited(ctx, worktreeDir, maxRawGitDiffBytes, "diff", base); err == nil {
				trackedDiff = out
			}
		}
	}

	// 2. 仅在未指定基线或基线无效时，才以当前工作区 HEAD (已暂存 + 未暂存) 为基准
	if !baseVerified {
		outStaged, errStaged := runGitDiffLimited(ctx, worktreeDir, maxRawGitDiffBytes, "diff", "HEAD")
		if errStaged == nil && strings.TrimSpace(outStaged) != "" {
			trackedDiff = outStaged
		} else {
			outRaw, _ := runGitDiffLimited(ctx, worktreeDir, maxRawGitDiffBytes, "diff")
			trackedDiff = outRaw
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

func resolveBaselineRef(ctx context.Context, worktreeDir, baseSHA string) string {
	base := strings.TrimSpace(baseSHA)
	if base != "" {
		if err := gitCmd(ctx, worktreeDir, "rev-parse", "--verify", base).Run(); err == nil {
			return base
		}
	}
	return "HEAD"
}

// RevertFile 将工作区内的单个文件恢复至基线版本（若为新增未跟踪文件则安全删除）
func RevertFile(worktreeDir, relPath, baseSHA string) error {
	worktreeDir = strings.TrimSpace(worktreeDir)
	if worktreeDir == "" {
		return fmt.Errorf("工作区路径为空")
	}
	if model.IsProtectedUserPath(worktreeDir) {
		return fmt.Errorf("拒绝在受保护用户目录执行文件回滚: %s", worktreeDir)
	}
	cleanRel := filepath.ToSlash(filepath.Clean(strings.TrimSpace(relPath)))
	cleanRel = strings.TrimPrefix(cleanRel, "./")
	if cleanRel == "" || cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, "../") || filepath.IsAbs(cleanRel) {
		return fmt.Errorf("非法文件路径: %s", relPath)
	}
	if strings.Contains(cleanRel, ".agent_task") || cleanRel == ".git" || strings.HasPrefix(cleanRel, ".git/") {
		return fmt.Errorf("不允许回滚受保护路径: %s", relPath)
	}

	absBase, err := filepath.Abs(worktreeDir)
	if err != nil {
		return err
	}
	if resolvedBase, rErr := filepath.EvalSymlinks(absBase); rErr == nil {
		absBase = resolvedBase
	}
	absTargetClean := filepath.Clean(filepath.Join(absBase, filepath.FromSlash(cleanRel)))
	if relCheck, err := filepath.Rel(absBase, absTargetClean); err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) || filepath.IsAbs(relCheck) {
		return fmt.Errorf("目标路径越界，拒绝回滚: %s", relPath)
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultGitTimeout)
	defer cancel()

	ref := resolveBaselineRef(ctx, worktreeDir, baseSHA)
	// 检查该文件是否存在于基线提交中
	inBaseline := gitCmd(ctx, worktreeDir, "cat-file", "-e", ref+":"+cleanRel).Run() == nil
	if inBaseline {
		// 先重置暂存区条目，再从基线检出
		_ = gitCmd(ctx, worktreeDir, "reset", "HEAD", "--", cleanRel).Run()
		cmd := gitCmd(ctx, worktreeDir, "checkout", ref, "--", cleanRel)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("恢复文件 %s 失败: %v (%s)", cleanRel, err, strings.TrimSpace(string(out)))
		}
		return nil
	}

	// 基线中不存在：若被暂存则移出暂存区，再安全删除工作区新增文件
	_ = gitCmd(ctx, worktreeDir, "rm", "--cached", "-f", "--ignore-unmatch", "--", cleanRel).Run()
	if _, statErr := os.Lstat(absTargetClean); statErr == nil {
		if err := os.Remove(absTargetClean); err != nil {
			return fmt.Errorf("删除新增文件 %s 失败: %v", cleanRel, err)
		}
	}
	return nil
}

// RollbackToBaseline 将工作区所有未提交改动与新增文件一键回滚至基线（保留 .agent_task* 临时材料）
func RollbackToBaseline(worktreeDir, baseSHA string) error {
	worktreeDir = strings.TrimSpace(worktreeDir)
	if worktreeDir == "" {
		return fmt.Errorf("工作区路径为空")
	}
	if model.IsProtectedUserPath(worktreeDir) {
		return fmt.Errorf("拒绝在受保护用户目录执行工作区回滚: %s", worktreeDir)
	}
	if _, err := os.Stat(worktreeDir); err != nil {
		return fmt.Errorf("工作区不存在: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultGitTimeout)
	defer cancel()

	ref := resolveBaselineRef(ctx, worktreeDir, baseSHA)
	// 1. 取消暂存区改动
	_ = gitCmd(ctx, worktreeDir, "reset", "HEAD").Run()
	// 2. 将所有已跟踪文件恢复到基线版本
	checkoutCmd := gitCmd(ctx, worktreeDir, "checkout", ref, "--", ".")
	if out, err := checkoutCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("恢复工作区基线文件失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	// 3. 清理新增未跟踪文件（严格保留 Airhelm 临时材料与附件目录）
	cleanCmd := gitCmd(ctx, worktreeDir, "clean", "-fd", "-e", ".agent_task*", "-e", ".agent_task_assets/", "-e", ".gemini-task/")
	if out, err := cleanCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("清理新增文件失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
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

	// 路径安全约束：解析符号链接后必须严格作为受管 .worktrees 目录的直接子目录
	cleanWT := filepath.Clean(worktreeDir)
	if resolvedWT, rErr := filepath.EvalSymlinks(cleanWT); rErr == nil {
		cleanWT = resolvedWT
	}
	if filepath.Base(filepath.Dir(cleanWT)) != ".worktrees" {
		log.Printf("⚠️ [WorktreeSecurity] 路径 %s 不在受管 .worktrees 目录下，禁止执行物理删除！", worktreeDir)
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

func isPathWithinDir(targetPath, baseDir string) bool {
	if strings.TrimSpace(targetPath) == "" || strings.TrimSpace(baseDir) == "" {
		return false
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return false
	}
	if resolved, rErr := filepath.EvalSymlinks(absBase); rErr == nil {
		absBase = resolved
	}
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return false
	}
	resolvedTarget, err := filepath.EvalSymlinks(absTarget)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absBase, resolvedTarget)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func isDisallowedAttachmentIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		if ip4[0] == 0 || ip4[0] >= 240 {
			return true
		}
	}
	return false
}

func validateAttachmentTargetHost(target *url.URL) error {
	if target == nil || target.Hostname() == "" {
		return fmt.Errorf("invalid attachment target URL")
	}
	host := target.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		if isDisallowedAttachmentIP(ip) {
			return fmt.Errorf("blocked attachment download to private/loopback address")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return err
	}
	if len(ips) == 0 {
		return fmt.Errorf("attachment host resolved to no addresses")
	}
	for _, ipAddr := range ips {
		if isDisallowedAttachmentIP(ipAddr.IP) {
			return fmt.Errorf("blocked attachment download to private/loopback address")
		}
	}
	return nil
}

func isConfiguredAttachmentEnvProxy(reqURL *url.URL, addr string) bool {
	if reqURL == nil {
		return false
	}
	proxyURL, err := http.ProxyFromEnvironment(&http.Request{URL: reqURL})
	if err != nil || proxyURL == nil || proxyURL.Host == "" {
		return false
	}
	proxyHost := proxyURL.Host
	if _, _, err := net.SplitHostPort(proxyHost); err != nil {
		port := "80"
		if strings.EqualFold(proxyURL.Scheme, "https") {
			port = "443"
		}
		proxyHost = net.JoinHostPort(proxyHost, port)
	}
	return strings.EqualFold(addr, proxyHost)
}

func newSafeAttachmentHTTPClient(parsedServer *url.URL, allowRelayPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 15 * time.Second}
	transport := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		TLSHandshakeTimeout: 5 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if allowRelayPrivate && parsedServer != nil && strings.EqualFold(host, parsedServer.Hostname()) {
				return dialer.DialContext(ctx, network, addr)
			}
			if isConfiguredAttachmentEnvProxy(&url.URL{Scheme: "https", Host: "example.com"}, addr) ||
				isConfiguredAttachmentEnvProxy(&url.URL{Scheme: "http", Host: "example.com"}, addr) {
				return dialer.DialContext(ctx, network, addr)
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("attachment host resolved to no addresses")
			}
			for _, ipAddr := range ips {
				if isDisallowedAttachmentIP(ipAddr.IP) {
					return nil, fmt.Errorf("blocked attachment download to private/loopback address")
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("stopped after 5 redirects")
			}
			if parsedServer == nil || !strings.EqualFold(req.URL.Host, parsedServer.Host) {
				req.Header.Del("Authorization")
				req.Header.Del("X-Agent-Device-ID")
				if host := req.URL.Hostname(); host != "" {
					if ip := net.ParseIP(host); ip != nil && isDisallowedAttachmentIP(ip) {
						return fmt.Errorf("blocked redirect to private/loopback address")
					}
				}
			}
			return nil
		},
	}
}
