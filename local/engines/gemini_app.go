package engines

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pandanrain/airhelm/local/worktree"
)

const defaultGeminiAppStateDir = "/tmp/gemini-app-run-state"

// RunBuiltinAdapter executes a built-in Go adapter for an external engine preset
// (`airhelm _engine <id> <action>`), eliminating external script dependencies.
func RunBuiltinAdapter(id, action string, stdin io.Reader, stdout io.Writer) int {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "gemini-app":
		return runGeminiAppAdapter(strings.ToLower(strings.TrimSpace(action)), stdin, stdout)
	default:
		fmt.Fprintf(os.Stderr, "unknown builtin engine adapter: %q\n", id)
		return 2
	}
}

func runGeminiAppAdapter(action string, stdin io.Reader, stdout io.Writer) int {
	if action == "" {
		action = "probe"
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, 2<<20))
	if err != nil {
		writeNDJSON(stdout, map[string]any{"type": "error", "message": err.Error()})
		return 1
	}
	var req RunRequest
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 {
		_ = json.Unmarshal(trimmed, &req)
	}

	switch action {
	case "probe":
		writeNDJSON(stdout, probeGeminiApp())
		return 0
	case "run":
		return executeGeminiAppRun(req, stdout)
	default:
		fmt.Fprintf(os.Stderr, "unknown action: %s\n", action)
		return 2
	}
}

func probeGeminiApp() ProbeResult {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return ProbeResult{
			Available:   false,
			Balance:     "仅支持 Apple Silicon macOS",
			BalanceType: "insufficient",
			Reason:      fmt.Sprintf("unsupported platform %s/%s", runtime.GOOS, runtime.GOARCH),
		}
	}

	appPath := strings.TrimSpace(os.Getenv("AIRHELM_GEMINI_APP_PATH"))
	if appPath == "" {
		appPath = "/Applications/Gemini.app"
	}
	if _, err := os.Stat(appPath); err != nil {
		return ProbeResult{
			Available:   false,
			Balance:     "未安装 /Applications/Gemini.app",
			BalanceType: "insufficient",
			Reason:      fmt.Sprintf("%s not found", appPath),
		}
	}

	cli := findGeminiAppRunCLI()
	if cli == "" {
		return ProbeResult{
			Available:   false,
			Balance:     "未安装 gemini-app-run (GeminiDock)",
			BalanceType: "warning",
			Reason:      "请先安装 GeminiDock (https://github.com/hejingzhouai/geminidock) 或设置 GEMINI_APP_RUN_BIN",
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cli, "check")
	cmd.Env = augmentedGeminiAppEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		reason := strings.TrimSpace(string(out))
		if reason == "" {
			reason = err.Error()
		}
		enriched := enrichGeminiAppError(reason)
		return ProbeResult{
			Available:    false,
			Balance:      "Gemini.app 权限或状态未就绪",
			BalanceType:  "warning",
			QuotaDetails: enriched,
			Reason:       enriched,
		}
	}

	return ProbeResult{
		Available:    true,
		Balance:      "Gemini.app 任务模式就绪",
		BalanceType:  "ok",
		Model:        "gemini-app-task",
		QuotaDetails: "通过本机 /Applications/Gemini.app 任务模式执行（受单实例串行锁保护）。",
	}
}

func executeGeminiAppRun(req RunRequest, stdout io.Writer) int {
	cli := findGeminiAppRunCLI()
	if cli == "" {
		writeNDJSON(stdout, map[string]any{
			"type":    "error",
			"message": "未找到 gemini-app-run，请先安装 GeminiDock 或设置 GEMINI_APP_RUN_BIN",
		})
		return 1
	}

	repoPath := strings.TrimSpace(req.RepoPath)
	if repoPath == "" {
		repoPath = strings.TrimSpace(os.Getenv("AIRHELM_ENGINE_REPO_PATH"))
	}
	if repoPath == "" {
		repoPath, _ = os.Getwd()
	}

	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		writeNDJSON(stdout, map[string]any{"type": "error", "message": "prompt 不能为空"})
		return 2
	}
	if req.ReadOnly {
		prompt = "【只读约束】请仅进行只读分析与回答，不要修改、创建或删除工作区内的任何文件。\n\n" + prompt
	}

	if repoPath != "" {
		worktree.ExcludeAgentMaterials(repoPath)
	}

	briefFile, err := os.CreateTemp("", "airhelm-gemini-app-*.md")
	if err != nil {
		writeNDJSON(stdout, map[string]any{"type": "error", "message": err.Error()})
		return 1
	}
	briefPath := briefFile.Name()
	defer os.Remove(briefPath)
	if _, err := briefFile.WriteString(prompt); err != nil {
		_ = briefFile.Close()
		writeNDJSON(stdout, map[string]any{"type": "error", "message": err.Error()})
		return 1
	}
	_ = briefFile.Close()

	timeoutMin := strings.TrimSpace(os.Getenv("GEMINI_APP_TIMEOUT_MIN"))
	if timeoutMin == "" {
		timeoutMin = "15"
	}

	args := []string{"--dir", repoPath, "--brief", briefPath, "--timeout", timeoutMin}
	convID := strings.TrimSpace(req.SessionID)
	if convID != "" {
		args = append(args, "--conv-id", convID)
	} else {
		if prepErr := ensureGeminiAppPoolForRun(cli, repoPath, stdout); prepErr != nil {
			writeNDJSON(stdout, map[string]any{"type": "error", "message": prepErr.Error()})
			return 12
		}
	}

	writeNDJSON(stdout, map[string]any{
		"type": "thinking",
		"text": fmt.Sprintf("正在通过 Gemini.app 任务模式执行（目录: %s）...", repoPath),
	})

	runCtx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	cmd := exec.CommandContext(runCtx, cli, args...)
	cmd.Env = augmentedGeminiAppEnv()
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	if err := cmd.Run(); err != nil {
		if runCtx.Err() != nil {
			writeNDJSON(stdout, map[string]any{"type": "error", "message": "任务已取消"})
			return 130
		}
		exitCode := 1
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		}
		errMsg := strings.TrimSpace(errBuf.String())
		if errMsg == "" {
			errMsg = strings.TrimSpace(outBuf.String())
		}
		if errMsg == "" {
			errMsg = err.Error()
		}
		writeNDJSON(stdout, map[string]any{"type": "error", "message": enrichGeminiAppError(errMsg)})
		return exitCode
	}

	rawOut := strings.TrimSpace(outBuf.String())
	resultPath := ""
	if rawOut != "" {
		lines := strings.Split(rawOut, "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			if s := strings.TrimSpace(lines[i]); s != "" {
				resultPath = s
				break
			}
		}
	}

	resultText := ""
	if resultPath != "" {
		if data, rErr := os.ReadFile(resultPath); rErr == nil {
			resultText = strings.TrimSpace(string(data))
		}
	}
	if resultText == "" {
		resultText = rawOut
	}

	resolvedConvID := convID
	if resolvedConvID == "" && resultPath != "" {
		resolvedConvID = findGeminiAppConvID(resultPath)
	}
	if resultPath != "" {
		cleanupGeminiTaskArtifact(resultPath)
	}
	if resolvedConvID != "" {
		writeNDJSON(stdout, map[string]any{
			"type":       "system",
			"subtype":    "init",
			"session_id": resolvedConvID,
		})
	}

	if resultText != "" {
		writeNDJSON(stdout, map[string]any{"type": "text", "text": resultText})
		writeNDJSON(stdout, map[string]any{"type": "result", "result": resultText})
	} else {
		writeNDJSON(stdout, map[string]any{"type": "result", "result": "Gemini.app 任务已完成（未生成额外文本输出）。"})
	}
	return 0
}

func findGeminiAppRunCLI() string {
	if override := strings.TrimSpace(os.Getenv("GEMINI_APP_RUN_BIN")); override != "" {
		if info, err := os.Stat(override); err == nil && !info.IsDir() {
			return override
		}
	}
	if p, err := exec.LookPath("gemini-app-run"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".local", "bin", "gemini-app-run"),
		filepath.Join(home, ".local", "share", "geminidock", "gemini-app-run"),
		"/opt/homebrew/bin/gemini-app-run",
		"/usr/local/bin/gemini-app-run",
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func augmentedGeminiAppEnv() []string {
	home, _ := os.UserHomeDir()
	extra := []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".local", "share", "geminidock"),
		"/opt/homebrew/bin",
		"/usr/local/bin",
		"/usr/bin",
		"/bin",
	}
	curPath := os.Getenv("PATH")
	parts := strings.Split(curPath, string(os.PathListSeparator))
	seen := make(map[string]bool, len(parts))
	var merged []string
	for _, p := range parts {
		if p != "" && !seen[p] {
			seen[p] = true
			merged = append(merged, p)
		}
	}
	for _, p := range extra {
		if p != "" && !seen[p] {
			seen[p] = true
			merged = append(merged, p)
		}
	}

	env := make([]string, 0, len(os.Environ())+1)
	pathWritten := false
	for _, item := range os.Environ() {
		if strings.HasPrefix(item, "PATH=") {
			env = append(env, "PATH="+strings.Join(merged, string(os.PathListSeparator)))
			pathWritten = true
			continue
		}
		env = append(env, item)
	}
	if !pathWritten {
		env = append(env, "PATH="+strings.Join(merged, string(os.PathListSeparator)))
	}
	return env
}

func findGeminiAppConvID(resultPath string) string {
	stateDir := strings.TrimSpace(os.Getenv("GEMINI_APP_RUN_STATE_DIR"))
	if stateDir == "" {
		stateDir = defaultGeminiAppStateDir
	}
	tasksDir := filepath.Join(stateDir, "tasks")
	entries, err := os.ReadDir(tasksDir)
	if err != nil {
		return ""
	}
	type fileMtime struct {
		path  string
		mtime time.Time
	}
	files := make([]fileMtime, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, fileMtime{
			path:  filepath.Join(tasksDir, e.Name()),
			mtime: info.ModTime(),
		})
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].mtime.After(files[j].mtime)
	})

	for _, f := range files {
		data, err := os.ReadFile(f.path)
		if err != nil {
			continue
		}
		var meta struct {
			ResultPath string `json:"result_path"`
			ConvID     string `json:"conv_id"`
		}
		if json.Unmarshal(data, &meta) == nil && meta.ResultPath == resultPath && meta.ConvID != "" {
			return meta.ConvID
		}
	}
	return ""
}

type geminiAppPoolFreeResult struct {
	OK         bool   `json:"ok"`
	FreeCount  int    `json:"free_count"`
	BusyCount  int    `json:"busy_count"`
	FolderMode string `json:"folder_mode"`
	MountDir   string `json:"mount_dir"`
}

func queryGeminiAppPoolFree(cli, targetDir string) (geminiAppPoolFreeResult, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cli, "pool-free", "--dir", targetDir, "--json")
	cmd.Env = augmentedGeminiAppEnv()
	out, _ := cmd.Output()
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 {
		return geminiAppPoolFreeResult{}, false
	}
	var res geminiAppPoolFreeResult
	if json.Unmarshal(trimmed, &res) != nil {
		return geminiAppPoolFreeResult{}, false
	}
	return res, true
}

func ensureGeminiAppRunning() {
	if runtime.GOOS != "darwin" {
		return
	}
	appPath := strings.TrimSpace(os.Getenv("AIRHELM_GEMINI_APP_PATH"))
	if appPath == "" {
		appPath = "/Applications/Gemini.app"
	}
	if _, err := os.Stat(filepath.Join(appPath, "Contents", "Info.plist")); err != nil {
		return
	}
	if exec.Command("pgrep", "-x", "Gemini").Run() == nil {
		return
	}
	_ = exec.Command("open", "-g", "-a", appPath).Run()
	time.Sleep(1500 * time.Millisecond)
}

// EnsureGeminiAppWorkspaceReady ensures Gemini.app is running, targetDir (or its mount root)
// is connected, and at least `count` idle reusable task slots exist in the pool.
func EnsureGeminiAppWorkspaceReady(targetDir string, count int, logFn func(string)) error {
	cli := findGeminiAppRunCLI()
	if cli == "" {
		return fmt.Errorf("未找到 gemini-app-run")
	}
	targetDir = strings.TrimSpace(targetDir)
	if targetDir == "" {
		return nil
	}
	if count < 1 {
		count = 1
	}

	ensureGeminiAppRunning()

	poolInfo, parsed := queryGeminiAppPoolFree(cli, targetDir)
	if parsed && poolInfo.OK && poolInfo.FreeCount >= count {
		return nil
	}

	mountDir := strings.TrimSpace(poolInfo.MountDir)
	if !parsed || poolInfo.FolderMode == "unconnected" || mountDir == "" {
		connectTarget := targetDir
		if wsRoot := strings.TrimSpace(os.Getenv("AIRHELM_WORKSPACE_ROOT")); wsRoot != "" {
			if absTarget, err1 := filepath.Abs(targetDir); err1 == nil {
				if absRoot, err2 := filepath.Abs(wsRoot); err2 == nil {
					if absTarget == absRoot || strings.HasPrefix(absTarget, absRoot+string(filepath.Separator)) {
						connectTarget = absRoot
					}
				}
			}
		}
		if logFn != nil {
			logFn(fmt.Sprintf("首次接入目录，正在自动关联 %s ...", connectTarget))
		}
		connCtx, connCancel := context.WithTimeout(context.Background(), 60*time.Second)
		connCmd := exec.CommandContext(connCtx, cli, "connect-folder", "--dir", connectTarget)
		connCmd.WaitDelay = 2 * time.Second
		connCmd.Env = augmentedGeminiAppEnv()
		out, err := connCmd.CombinedOutput()
		connCancel()
		if err != nil {
			msg := strings.TrimSpace(string(out))
			if msg == "" {
				msg = err.Error()
			}
			return fmt.Errorf("自动关联目录失败: %s", msg)
		}
		mountDir = connectTarget
	}

	needed := count
	if parsed && poolInfo.FreeCount > 0 {
		needed = count - poolInfo.FreeCount
	}
	if needed < 1 {
		return nil
	}

	if logFn != nil {
		logFn(fmt.Sprintf("正在为 %s 自动预建 %d 个后台复用槽位...", mountDir, needed))
	}
	prepCtx, prepCancel := context.WithTimeout(context.Background(), 60*time.Second)
	prepCmd := exec.CommandContext(prepCtx, cli, "prepare-pool", "--dir", mountDir, "--count", strconv.Itoa(needed))
	prepCmd.WaitDelay = 2 * time.Second
	prepCmd.Env = augmentedGeminiAppEnv()
	out, err := prepCmd.CombinedOutput()
	prepCancel()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s", enrichGeminiAppError(msg))
	}
	return nil
}

func ensureGeminiAppPoolForRun(cli, repoPath string, stdout io.Writer) error {
	// Skip auto-pool prep if mocked CLI doesn't support `pool-free` (empty JSON output).
	poolInfo, parsed := queryGeminiAppPoolFree(cli, repoPath)
	if !parsed {
		return nil
	}
	if poolInfo.OK && poolInfo.FreeCount > 0 {
		return nil
	}
	return EnsureGeminiAppWorkspaceReady(repoPath, 1, func(msg string) {
		writeNDJSON(stdout, map[string]any{"type": "thinking", "text": msg})
	})
}

func cleanupGeminiTaskArtifact(resultPath string) {
	clean := filepath.Clean(resultPath)
	if filepath.Base(clean) != "result.md" {
		return
	}
	taskDir := filepath.Dir(clean)
	taskRoot := filepath.Dir(taskDir)
	if filepath.Base(taskRoot) != ".gemini-task" {
		return
	}
	_ = os.RemoveAll(taskDir)
	// Remove .gemini-task itself if now empty (os.Remove only removes empty dirs).
	_ = os.Remove(taskRoot)
}

func enrichGeminiAppError(msg string) string {
	if strings.Contains(msg, "退出码 10") || strings.Contains(msg, "辅助功能权限") {
		return msg + "（若刚重编/重装过 airhelm，macOS 会因临时签名变更令旧授权失效：请在「系统设置 → 隐私与安全性 → 辅助功能」中选中 airhelm 点「-」移除后重新「+」添加 /usr/local/bin/airhelm，然后执行 airhelm restart）"
	}
	return msg
}

func writeNDJSON(w io.Writer, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	_, _ = w.Write(append(b, '\n'))
}
