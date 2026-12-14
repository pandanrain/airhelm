package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/binutil"
	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/daemon"
	"github.com/pandanrain/airhelm/local/engines"
	"github.com/pandanrain/airhelm/local/paths"
)

func handleEngineCommand(args []string) error {
	return runEngineCommand(args, "", os.Stdout)
}

func handleInternalEngineCommand(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: airhelm _engine <id> <probe|run>")
		return 2
	}
	id := args[0]
	action := "probe"
	if len(args) > 1 {
		action = args[1]
	}
	return engines.RunBuiltinAdapter(id, action, os.Stdin, os.Stdout)
}

func runEngineCommand(args []string, home string, out io.Writer) error {
	sub := "list"
	var rest []string
	if len(args) > 0 {
		sub = strings.ToLower(strings.TrimSpace(args[0]))
		rest = args[1:]
	}

	cfg, _ := config.LoadConfig()
	ws := ""
	if cfg != nil {
		ws = cfg.WorkspaceRoot
	}
	mgr := engines.NewManager(home, ws)
	interactive := home == "" && out == os.Stdout

	switch sub {
	case "list", "ls":
		manifests := mgr.DiscoverManifests()
		installed := make(map[string]bool, len(manifests))
		if len(manifests) == 0 {
			fmt.Fprintf(out, "No external engine plugins installed in %s\n", paths.EnginesDir(home))
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			infos := mgr.DiscoverEngines(ctx)
			cancel()
			infoByID := make(map[string]config.EngineInfo, len(infos))
			for _, inf := range infos {
				infoByID[inf.Value] = inf
			}
			for _, mf := range manifests {
				installed[mf.ID] = true
				inf := infoByID[mf.ID]
				status := "ready"
				if !inf.Available {
					status = "unavailable"
				}
				conc := "unlimited"
				if mf.MaxConcurrency > 0 {
					conc = fmt.Sprintf("max=%d", mf.MaxConcurrency)
				}
				fmt.Fprintf(out, "%-16s  %-11s  %-10s  %-22s  %s\n", mf.ID, status, conc, mf.Name, inf.Balance)
			}
		}
		var availablePresets []string
		for _, p := range engines.ListPresets() {
			if !installed[p] {
				availablePresets = append(availablePresets, p)
			}
		}
		if len(availablePresets) > 0 {
			fmt.Fprintf(out, "\nBuilt-in presets available to install (`airhelm engine install <id>`): %s\n", strings.Join(availablePresets, ", "))
		}
		return nil

	case "install", "add", "enable":
		fs := flag.NewFlagSet("engine install", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		var force bool
		var idOverride string
		var withGeminiDock bool
		var noDeps bool
		var noPrepare bool
		var noRestart bool
		fs.BoolVar(&force, "force", false, "overwrite existing plugin directory")
		fs.StringVar(&idOverride, "id", "", "override plugin id when installing from a local directory")
		fs.BoolVar(&withGeminiDock, "with-geminidock", false, "install GeminiDock (enabled by default for gemini-app)")
		fs.BoolVar(&noDeps, "no-deps", false, "skip auto-installing runtime dependencies (e.g. GeminiDock)")
		fs.BoolVar(&noPrepare, "no-prepare", false, "skip auto-connecting workspace and preparing Gemini.app slot pool")
		fs.BoolVar(&noRestart, "no-restart", false, "skip auto-restarting running airhelm daemon")
		if err := parseFlagsInterleaved(fs, rest); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			return fmt.Errorf("usage: airhelm engine install <preset|dir> [--no-deps] [--no-prepare] [--no-restart]\n  presets: %s", strings.Join(engines.ListPresets(), ", "))
		}
		target := strings.TrimSpace(fs.Arg(0))
		_ = withGeminiDock

		var engineID, destDir string
		var err error
		if info, statErr := os.Stat(target); statErr == nil && info.IsDir() {
			engineID, destDir, err = engines.InstallFromDir(home, target, idOverride, force)
		} else if engines.HasPreset(target) {
			engineID = strings.ToLower(target)
			// Updating built-in presets is idempotent without requiring --force.
			destDir, err = engines.InstallPreset(home, engineID, true)
		} else {
			return fmt.Errorf("unknown preset %q and directory does not exist (available presets: %s)", target, strings.Join(engines.ListPresets(), ", "))
		}
		if err != nil {
			return err
		}

		fmt.Fprintf(out, "✓ Installed external engine plugin %q to %s\n", engineID, destDir)

		if interactive && out == os.Stdout && runtime.GOOS == "darwin" && engineID == "gemini-app" {
			ensureStableAirhelmSignatureForAccessibility(out)
		}
		if interactive && !noDeps && engineID == "gemini-app" {
			if err := installGeminiDock(out); err != nil {
				return fmt.Errorf("plugin installed at %s, but installing GeminiDock failed: %w", destDir, err)
			}
		}

		mf, err := mgr.FindManifest(engineID)
		if err != nil {
			return err
		}
		res := probeManifest(mgr, mf)
		if !res.Available && interactive && needsAccessibilityPrompt(res) {
			maybePromptAccessibility(out, res)
			if isStdinTTY() {
				fmt.Fprint(out, "  授权完成后请按 Enter 继续检测（Ctrl+C 取消）: ")
				_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
				res = probeManifest(mgr, mf)
			}
		}

		if res.Available {
			fmt.Fprintf(out, "✓ Probe ready: %s\n", res.Balance)
		} else {
			fmt.Fprintf(out, "⚠️ Probe not ready yet: %s\n", res.Balance)
			if res.Reason != "" {
				fmt.Fprintf(out, "  Reason: %s\n", res.Reason)
			}
		}

		if res.Available && interactive && !noPrepare && engineID == "gemini-app" && ws != "" {
			if prepErr := engines.EnsureGeminiAppWorkspaceReady(ws, 2, func(msg string) {
				fmt.Fprintf(out, "🔧 %s\n", msg)
			}); prepErr != nil {
				fmt.Fprintf(out, "⚠️ 自动预热工作区槽位未完成: %v\n", prepErr)
				if strings.Contains(prepErr.Error(), "退出码 12") || strings.Contains(prepErr.Error(), "任务模式") {
					fmt.Fprintln(out, "  请先关闭 Gemini.app 设置窗口、确保主聊天窗口已打开且账号具备「任务」模式。")
					if isStdinTTY() {
						fmt.Fprint(out, "  调整好后按 Enter 重试预热（直接输入 s 跳过）: ")
						line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
						if strings.ToLower(strings.TrimSpace(line)) != "s" {
							if retryErr := engines.EnsureGeminiAppWorkspaceReady(ws, 2, func(msg string) {
								fmt.Fprintf(out, "🔧 %s\n", msg)
							}); retryErr != nil {
								fmt.Fprintf(out, "⚠️ 重试仍未完成: %v（首次派活时仍会自动尝试初始化）\n", retryErr)
							} else {
								fmt.Fprintf(out, "✓ 工作区 %s 已关联并预建 2 个后台复用槽位\n", ws)
							}
						}
					}
				}
			} else {
				fmt.Fprintf(out, "✓ 工作区 %s 已关联并预建后台复用槽位\n", ws)
			}
		}

		if interactive && !noRestart && daemon.NewIPCClient().IsDaemonRunning() {
			if rErr := handleDaemonRestart(); rErr != nil {
				fmt.Fprintf(out, "⚠️ 自动重启守护节点失败: %v（请手动执行 `airhelm restart`）\n", rErr)
			}
		}

		if res.Available {
			fmt.Fprintf(out, "✓ %s 已就绪，可以直接在对话中使用或运行: airhelm orch spawn --engine %s --prompt \"...\"\n", engineID, engineID)
		}
		return nil

	case "remove", "rm", "uninstall":
		fs := flag.NewFlagSet("engine remove", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		var noRestart bool
		fs.BoolVar(&noRestart, "no-restart", false, "skip auto-restarting running airhelm daemon")
		if err := parseFlagsInterleaved(fs, rest); err != nil {
			return err
		}
		if fs.NArg() == 0 || strings.TrimSpace(fs.Arg(0)) == "" {
			return fmt.Errorf("usage: airhelm engine remove <id>")
		}
		id := strings.ToLower(strings.TrimSpace(fs.Arg(0)))
		if err := engines.Remove(home, id); err != nil {
			return err
		}
		fmt.Fprintf(out, "✓ Removed external engine plugin %q\n", id)
		if interactive && !noRestart && daemon.NewIPCClient().IsDaemonRunning() {
			_ = handleDaemonRestart()
		}
		return nil

	case "init":
		fs := flag.NewFlagSet("engine init", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		var name string
		fs.StringVar(&name, "name", "", "display name")
		if err := parseFlagsInterleaved(fs, rest); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			return fmt.Errorf("usage: airhelm engine init <id> [--name \"Display Name\"]")
		}
		dir, err := engines.InitScaffold(home, fs.Arg(0), name)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "✓ Created external engine plugin scaffold at %s\n", dir)
		fmt.Fprintln(out, "  Edit engine.yaml / run.py, then run `airhelm engine probe` or `airhelm doctor` to verify.")
		return nil

	case "probe", "check":
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if len(rest) > 0 && strings.TrimSpace(rest[0]) != "" {
			mf, err := mgr.FindManifest(rest[0])
			if err != nil {
				return err
			}
			res := mgr.Probe(ctx, mf)
			enc := json.NewEncoder(out)
			enc.SetIndent("", "  ")
			enc.SetEscapeHTML(false)
			if err := enc.Encode(res); err != nil {
				return err
			}
			if interactive {
				maybePromptAccessibility(out, res)
			}
			return nil
		}
		infos := mgr.DiscoverEngines(ctx)
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(infos)

	default:
		return fmt.Errorf("unknown engine subcommand %q (supported: list, install, remove, init, probe)", sub)
	}
}

func probeManifest(mgr *engines.Manager, mf engines.Manifest) engines.ProbeResult {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	return mgr.Probe(ctx, mf)
}

func isStdinTTY() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func detectHostAppLabel() string {
	switch strings.TrimSpace(os.Getenv("TERM_PROGRAM")) {
	case "iTerm.app":
		return "iTerm"
	case "Apple_Terminal":
		return "Terminal"
	case "WarpTerminal":
		return "Warp"
	case "vscode":
		return "Visual Studio Code"
	}
	if os.Getenv("ANTIGRAVITY_AGENT") != "" || strings.Contains(strings.ToLower(os.Getenv("__CFBundleIdentifier")), "antigravity") {
		return "Antigravity"
	}
	if bid := strings.TrimSpace(os.Getenv("__CFBundleIdentifier")); bid != "" {
		return bid
	}
	return "当前终端 / 宿主应用"
}

func needsAccessibilityPrompt(res engines.ProbeResult) bool {
	if res.Available {
		return false
	}
	return strings.Contains(res.Reason, "辅助功能权限") ||
		strings.Contains(res.Balance, "辅助功能权限") ||
		strings.Contains(res.Reason, "退出码 10")
}

func maybePromptAccessibility(out io.Writer, res engines.ProbeResult) {
	if runtime.GOOS != "darwin" || out != os.Stdout || !needsAccessibilityPrompt(res) {
		return
	}
	hostApp := detectHostAppLabel()
	fmt.Fprintf(out, "🔐 正在弹出 macOS 辅助功能授权并打开「系统设置 → 隐私与安全性 → 辅助功能」...\n")
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	_ = exec.CommandContext(ctx, "swift", "-e", `import ApplicationServices; _ = AXIsProcessTrustedWithOptions([kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true] as CFDictionary)`).Run()
	cancel()
	_ = exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility").Run()
	fmt.Fprintf(out, "  请在辅助功能列表中勾选「%s」以及「airhelm」（如已启用后台守护进程）\n", hostApp)
}

func ensureStableAirhelmSignatureForAccessibility(out io.Writer) {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil && resolved != "" {
		exe = resolved
	}
	if !binutil.BinaryNeedsStableSignature(exe) {
		return
	}
	fmt.Fprintln(out, "🔐 检测到 airhelm 当前为临时签名，正在配置固定本机签名证书（升级后无需重复授权；macOS 可能弹出一次 Touch ID/密码确认）...")
	usedID, _, signErr := binutil.SignBinary(exe, agentServiceLabel, true)
	if signErr == nil && usedID != "" {
		fmt.Fprintf(out, "✓ 已使用固定证书 %q 签名 %s\n", usedID, exe)
	}
}

func parseFlagsInterleaved(fs *flag.FlagSet, args []string) error {
	var flagsPart []string
	var posPart []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			posPart = append(posPart, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flagsPart = append(flagsPart, a)
			if strings.Contains(a, "=") {
				continue
			}
			flagName := strings.TrimLeft(a, "-")
			if f := fs.Lookup(flagName); f != nil {
				type boolFlagger interface{ IsBoolFlag() bool }
				if bf, ok := f.Value.(boolFlagger); ok && bf.IsBoolFlag() {
					continue
				}
				if i+1 < len(args) {
					flagsPart = append(flagsPart, args[i+1])
					i++
				}
			}
			continue
		}
		posPart = append(posPart, a)
	}
	reordered := append(flagsPart, posPart...)
	return fs.Parse(reordered)
}

func installGeminiDock(out io.Writer) error {
	if p, err := exec.LookPath("gemini-app-run"); err == nil && p != "" {
		fmt.Fprintf(out, "✓ gemini-app-run already installed at %s\n", p)
		return nil
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, cand := range []string{
			filepath.Join(home, ".local", "bin", "gemini-app-run"),
			filepath.Join(home, ".local", "share", "geminidock", "gemini-app-run"),
		} {
			if info, statErr := os.Stat(cand); statErr == nil && !info.IsDir() {
				fmt.Fprintf(out, "✓ gemini-app-run already installed at %s\n", cand)
				return nil
			}
		}
	}
	tmpDir, err := os.MkdirTemp("", "airhelm-geminidock-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	repoDir := filepath.Join(tmpDir, "geminidock")
	fmt.Fprintln(out, "📦 Cloning https://github.com/hejingzhouai/geminidock.git ...")
	cloneCmd := exec.Command("git", "clone", "--depth", "1", "https://github.com/hejingzhouai/geminidock.git", repoDir)
	cloneCmd.Stdout = out
	cloneCmd.Stderr = out
	if err := cloneCmd.Run(); err != nil {
		return err
	}

	fmt.Fprintln(out, "🔧 Running GeminiDock install.sh --add-path ...")
	installCmd := exec.Command("bash", "install.sh", "--add-path")
	installCmd.Dir = repoDir
	installCmd.Stdout = out
	installCmd.Stderr = out
	return installCmd.Run()
}
