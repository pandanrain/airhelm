package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/pandanrain/airhelm/local/binutil"
	"github.com/pandanrain/airhelm/local/brokerclient"
	"github.com/pandanrain/airhelm/local/config"
	agentctx "github.com/pandanrain/airhelm/local/context"
	"github.com/pandanrain/airhelm/local/daemon"
	"github.com/pandanrain/airhelm/local/doctor"
	"github.com/pandanrain/airhelm/local/executor"
	"github.com/pandanrain/airhelm/local/ingress"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/local/store"
	"github.com/pandanrain/airhelm/proto"
)

var (
	buildVersion = ""
	buildCommit  = ""
	AppVersion   = proto.Version
)

func init() {
	if v := strings.TrimPrefix(strings.TrimSpace(buildVersion), "v"); v != "" {
		AppVersion = v
		proto.Version = v
	}
}

const daemonRestartWorker = "_restart-worker"

func printAgentUsage() {
	fmt.Printf(`🤖 Airhelm — Local Coding Agent Control Plane (v%s)

用法:
  airhelm up [-d]    启动控制面与本地节点（-d 后台开机自启，支持 --tunnel=tailscale / --server）
  airhelm down       停止服务并移除后台自启托管
  airhelm status     查看运行状态、Local/Remote 地址与任务概况（默认）
  airhelm pair       生成二维码与 8 位配对码绑定手机端（支持 list / revoke）
  airhelm logs       实时追踪后台运行日志
  airhelm restart    平滑重启后台服务
  airhelm update     更新 airhelm 并平滑重启
  airhelm init       交互式修改工作区、默认引擎与安全门控
  airhelm plugin     管理本地数据源插件（list / init <id>）
  airhelm engine     管理本地外部引擎插件（list / install / remove / init / probe）
  airhelm doctor     运行环境、引擎与安全自检（支持 --json）
  airhelm notify     测试任务状态变更通知 Webhook（test）
  airhelm version    显示版本信息
`, AppVersion)
}

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "agent" {
		args = args[1:]
	}

	action := "status"
	if len(args) > 0 {
		action = args[0]
	}

	switch action {
	case "up":
		if err := handleAgentUp(args[1:]); err != nil {
			log.Fatal(err)
		}
	case "down":
		if err := handleAgentDown(); err != nil {
			log.Fatal(err)
		}
	case "status":
		handleDaemonStatus()
	case "init":
		if err := handleAgentInit(args[1:]); err != nil {
			log.Fatal(err)
		}
	case "pair":
		if err := handleAgentPair(args[1:]); err != nil {
			log.Fatal(err)
		}
	case "restart":
		if err := handleDaemonRestart(); err != nil {
			log.Fatal(err)
		}
	case "update", "upgrade":
		handleAgentUpdate(args[1:])
	case daemonRestartWorker:
		if err := restartAgent(); err != nil {
			log.Fatal(err)
		}
	case daemonUpdateRestartWorker:
		if len(args) != 2 {
			log.Fatal("缺少 Agent 更新恢复文件")
		}
		if err := restartUpdatedAgent(args[1]); err != nil {
			log.Fatal(err)
		}
	case "logs", "log":
		handleDaemonLogs()
	case "orch":
		if err := handleOrchCommand(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "❌ %v\n", err)
			os.Exit(1)
		}
	case "plugin", "plugins":
		if err := handlePluginCommand(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "❌ %v\n", err)
			os.Exit(1)
		}
	case "engine", "engines":
		if err := handleEngineCommand(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "❌ %v\n", err)
			os.Exit(1)
		}
	case "_engine":
		os.Exit(handleInternalEngineCommand(args[1:]))
	case "_tool-approve":
		os.Exit(handleInternalToolApproveCommand(args[1:]))
	case "_codesign":
		if err := handleInternalCodesignCommand(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "❌ %v\n", err)
			os.Exit(1)
		}
	case "doctor":
		hasErr, err := handleDoctorCommand(args[1:], os.Stdout)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ %v\n", err)
			os.Exit(1)
		}
		if hasErr {
			os.Exit(1)
		}
	case "notify":
		if err := handleNotifyCommand(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "❌ %v\n", err)
			os.Exit(1)
		}
	case "version", "-v", "--version":
		fmt.Printf("airhelm version %s (%s/%s)\n", AppVersion, runtime.GOOS, runtime.GOARCH)
	case "help", "-h", "--help":
		printAgentUsage()
	default:
		fmt.Printf("❌ 未知的 airhelm 子命令: %s\n\n", action)
		printAgentUsage()
		os.Exit(1)
	}
}

func handleDoctorCommand(args []string, out io.Writer) (bool, error) {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	var jsonOut bool
	var lang string
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON report")
	fs.StringVar(&lang, "lang", "", "output language (zh or en)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return false, nil
		}
		return false, err
	}
	rep := doctor.RunDoctorWithLang(AppVersion, lang)
	if jsonOut {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			return false, err
		}
		return rep.OverallStatus == doctor.StatusError, nil
	}
	fmt.Fprint(out, rep.RawOutput)
	return rep.OverallStatus == doctor.StatusError, nil
}

func handleInternalCodesignCommand(args []string) error {
	fs := flag.NewFlagSet("_codesign", flag.ContinueOnError)
	var target, signID string
	var forceCreate, ifAdhoc bool
	fs.StringVar(&target, "target", "", "binary path to sign on macOS")
	fs.StringVar(&signID, "id", agentServiceLabel, "designated code signing identifier")
	fs.BoolVar(&forceCreate, "create", false, "create local signing certificate if missing")
	fs.BoolVar(&ifAdhoc, "if-adhoc", false, "only re-sign when target is currently unsigned or ad-hoc")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if runtime.GOOS != "darwin" {
		return nil
	}
	allowCreate := forceCreate || binutil.IsInteractiveSession()
	target = strings.TrimSpace(target)
	if target == "" {
		id, created := binutil.EnsureCodesignIdentity(allowCreate)
		if id != "" {
			if created {
				fmt.Printf("✓ Created & trusted local code signing identity %q\n", id)
			} else {
				fmt.Printf("✓ Local code signing identity %q ready\n", id)
			}
		} else {
			fmt.Println("ℹ️ 未创建本地代码签名证书（非交互环境或已取消），将回退临时签名")
		}
		return nil
	}
	if ifAdhoc && !binutil.BinaryNeedsStableSignature(target) {
		return nil
	}
	usedID, _, err := binutil.SignBinary(target, signID, allowCreate)
	if err != nil {
		return err
	}
	if usedID != "" {
		fmt.Printf("✓ Signed %s with %q\n", target, usedID)
	} else {
		fmt.Printf("⚠️ Signed %s with ad-hoc signature (upgrade will require re-granting Accessibility)\n", target)
	}
	return nil
}

func handleAgentUpdate(args []string) {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	var checkOnly bool
	var jsonOut bool
	fs.BoolVar(&checkOnly, "check", false, "only check whether a newer release is available")
	fs.BoolVar(&jsonOut, "json", false, "output check result as JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintf(os.Stderr, "❌ %v\n", err)
		os.Exit(1)
	}

	if checkOnly {
		cleanCur := strings.TrimSuffix(proto.NormalizeReleaseVersion(AppVersion), "-dirty")
		curTag := "v" + cleanCur
		latestTag, err := proto.FetchLatestGitHubReleaseTag(nil)
		if err != nil {
			if jsonOut {
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
					"currentVersion": curTag,
					"error":          err.Error(),
				})
			} else {
				fmt.Fprintf(os.Stderr, "❌ 检查更新失败: %v\n", err)
			}
			os.Exit(1)
		}
		cleanLatest := proto.NormalizeReleaseVersion(latestTag)
		if cleanLatest != "" && !strings.HasPrefix(latestTag, "v") && !strings.HasPrefix(latestTag, "V") {
			latestTag = "v" + cleanLatest
		}
		hasUpdate := !proto.IsReleaseVersionAtLeast(cleanCur, latestTag)
		if jsonOut {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
				"currentVersion": curTag,
				"latestVersion":  latestTag,
				"hasUpdate":      hasUpdate,
			})
			return
		}
		if hasUpdate {
			fmt.Printf("发现新版本 %s（当前 %s），可执行 `airhelm update` 更新。\n", latestTag, curTag)
		} else {
			fmt.Printf("当前已是最新版本 (%s)。\n", curTag)
		}
		return
	}

	fmt.Println("🤖 正在独立更新本地 airhelm 执行节点...")
	cfg, _ := config.LoadConfig()
	relayURL := ""
	if cfg != nil && cfg.RemoteControl.ServerURL != "" {
		relayURL = strings.TrimRight(strings.TrimSpace(cfg.RemoteControl.ServerURL), "/")
	}

	targetBin, source, err := binutil.DownloadAndInstall("airhelm", relayURL, agentServiceLabel)
	if err != nil {
		fmt.Printf("  ❌ airhelm 更新失败: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  ✓ %s 已更新 (%s)\n", targetBin, source)

	pid := daemon.GetDaemonPID()
	ipc := daemon.NewIPCClient()
	if (pid > 0 && ipc.IsDaemonRunning()) || localAgentService().installed() {
		if err := handleDaemonRestart(); err != nil {
			fmt.Printf("  ⚠️ 守护节点重启失败: %v\n", err)
			return
		}
		fmt.Println("✓ airhelm 节点更新并平滑重启完成")
	} else {
		fmt.Println("ℹ️ airhelm 当前未运行，如需启动请执行 `airhelm up -d`")
	}
}

func startDetachedAgent(action string, args ...string) (*exec.Cmd, error) {
	execPath, err := os.Executable()
	if err != nil {
		execPath = "airhelm"
	}
	logPath := daemon.GetLogPath()
	if err := os.MkdirAll(filepath.Dir(logPath), 0755); err != nil {
		return nil, fmt.Errorf("创建守护进程日志目录失败: %w", err)
	}
	logFile, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("打开守护进程日志失败: %w", err)
	}
	defer logFile.Close()

	cmd := exec.Command(execPath, append([]string{action}, args...)...)
	cmd.Dir = model.SafeDaemonWorkDir()
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动后台 Agent 进程失败: %w", err)
	}
	return cmd, nil
}

func handleDaemonStop() error {
	pid := daemon.GetDaemonPID()
	ipc := daemon.NewIPCClient()
	if pid <= 0 && !ipc.IsDaemonRunning() {
		fmt.Println("ℹ️ 研发 Agent 守护节点当前未在运行。")
		return nil
	}

	fmt.Printf("🛑 正在平滑停止后台守护节点 (PID: %d)...\n", pid)

	ipcStopped := false
	if ipc.IsDaemonRunning() {
		if err := ipc.RequestStop(); err == nil {
			ipcStopped = true
		}
	}

	if !ipcStopped && pid > 0 {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}

	stopped := false
	for i := 0; i < 75; i++ {
		time.Sleep(200 * time.Millisecond)
		if daemon.GetDaemonPID() == 0 && !ipc.IsDaemonRunning() {
			stopped = true
			break
		}
	}

	if !stopped && pid > 0 && daemon.GetDaemonPID() == pid {
		fmt.Printf("⚠️ 平滑退出等待超时，正在强制终结 (SIGKILL)...\n")
		_ = syscall.Kill(pid, syscall.SIGKILL)
		time.Sleep(300 * time.Millisecond)
	}
	if daemon.GetDaemonPID() != 0 || ipc.IsDaemonRunning() {
		return fmt.Errorf("守护节点停止超时 (日志: %s)", daemon.GetLogPath())
	}

	fmt.Printf("👋 研发 Agent 守护节点已安全停止。\n")
	return nil
}

func restartAgent() error {
	if service := localAgentService(); service.installed() {
		return service.restart()
	}
	prevState := loadUpRuntimeState()
	if err := handleDaemonStop(); err != nil {
		return err
	}
	tunnelMode := ""
	if prevState != nil {
		tunnelMode = prevState.TunnelMode
	}
	workerArgs := buildDetachedUpArgs("", "", tunnelMode, false)
	cmd, err := startDetachedAgent(workerArgs[0], workerArgs[1:]...)
	if err != nil {
		return err
	}
	defer cmd.Process.Release()
	return waitForManagedAgent(0)
}

func handleDaemonRestart() error {
	cmd, err := startDetachedAgent(daemonRestartWorker)
	if err != nil {
		return err
	}
	fmt.Println("🔄 正在平滑重启研发 Agent 守护节点...")
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("守护节点重启失败: %w (日志: %s)", err, daemon.GetLogPath())
	}
	fmt.Printf("✓ 研发 Agent 守护节点已重启 (PID: %d)\n", daemon.GetDaemonPID())
	return nil
}

func resolveStatusRelayDisplay(upState *upRuntimeState, pid int) (modeLabel, localURL, remoteURL string) {
	modeLabel = "已连接中继"
	if upState != nil && upState.PID == pid && strings.TrimSpace(upState.WebURL) != "" {
		if isLoopbackHost(upState.WebURL) {
			modeLabel = "内置控制台 + 守护节点一体化"
			localURL = upState.WebURL
			if upState.MobileURL != "" && upState.MobileURL != upState.WebURL {
				remoteURL = upState.MobileURL
			}
			return modeLabel, localURL, remoteURL
		}
		if upState.MobileURL != "" {
			remoteURL = upState.MobileURL
		} else {
			remoteURL = upState.WebURL
		}
		return modeLabel, "", remoteURL
	}

	serverURL := ""
	if cfg, err := config.LoadConfig(); err == nil && cfg != nil && strings.TrimSpace(cfg.RemoteControl.ServerURL) != "" {
		serverURL = strings.TrimRight(strings.TrimSpace(cfg.RemoteControl.ServerURL), "/")
	}
	if serverURL != "" {
		if isLoopbackHost(serverURL) {
			localURL = serverURL
		} else {
			remoteURL = serverURL
		}
	}
	return modeLabel, localURL, remoteURL
}

func handleDaemonStatus() {
	pid := daemon.GetDaemonPID()
	ipc := daemon.NewIPCClient()
	isRunning := pid > 0 && ipc.IsDaemonRunning()

	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("🤖 Airhelm 本地守护节点状态 (airhelm v%s)\n", AppVersion)
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	if svc := localAgentService(); svc.installed() {
		fmt.Printf("进程托管: %s (用户级开机自启)\n", svc.managerLabel())
	}

	if isRunning {
		upState := loadUpRuntimeState()
		modeLabel, localURL, remoteURL := resolveStatusRelayDisplay(upState, pid)
		fmt.Printf("运行状态: ● 正在运行 (Running · %s)\n", modeLabel)
		fmt.Printf("进程 PID: %d\n", pid)
		if localURL != "" {
			fmt.Printf("Local   : %s\n", localURL)
		}
		if remoteURL != "" {
			fmt.Printf("Remote  : %s\n", remoteURL)
		}
		fmt.Printf("通信中枢: unix://%s (在线)\n", daemon.GetSocketPath())
		fmt.Printf("运行日志: %s\n", daemon.GetLogPath())

		tasks, err := ipc.ListTasks()
		if err == nil {
			runningCount := 0
			for _, t := range tasks {
				if t.Status == model.StatusRunning || t.Status == model.StatusTesting {
					runningCount++
				}
			}
			fmt.Printf("活跃任务: 共 %d 个单据 (进行中: %d)\n", len(tasks), runningCount)
		}
		fmt.Println("\n管理操作:")
		fmt.Println("  airhelm pair     扫码绑定手机端控制台 (支持 list / revoke)")
		fmt.Println("  airhelm logs     查看实时运行日志")
		fmt.Println("  airhelm down     停止后台服务并移除自启托管")
		fmt.Println("  airhelm restart  平滑重启后台服务")
		fmt.Println("  airhelm update   更新 airhelm 并平滑重启")
		fmt.Println("  airhelm help     查看全部子命令")
	} else {
		fmt.Println("运行状态: ○ 未运行 (Stopped)")
		fmt.Printf("通信中枢: unix://%s (离线)\n", daemon.GetSocketPath())
		fmt.Printf("运行日志: %s\n", daemon.GetLogPath())
		fmt.Println("\n常用操作:")
		fmt.Println("  airhelm up -d    后台常驻一键启动（推荐，支持 --tunnel=tailscale）")
		fmt.Println("  airhelm up       前台一键启动")
		fmt.Println("  airhelm pair     扫码绑定手机端控制台")
		fmt.Println("  airhelm help     查看全部子命令")
	}
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
}

func handleDaemonLogs() {
	logPath := daemon.GetLogPath()
	if _, err := os.Stat(logPath); os.IsNotExist(err) {
		fmt.Printf("⚠️ 尚未产生日志文件: %s\n", logPath)
		return
	}
	fmt.Printf("📄 正在实时跟踪守护节点日志 (%s)，按 Ctrl+C 退出...\n\n", logPath)
	cmd := exec.Command("tail", "-f", "-n", "60", logPath)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	_ = cmd.Run()
}

func runDaemonWithConfig(cfg *config.AgentConfig, sigCh <-chan os.Signal, quiet bool, embeddedRelay ...bool) error {
	lockFile, err := daemon.AcquireDaemonLock()
	if err != nil {
		return err
	}
	defer daemon.ReleaseDaemonLock(lockFile)

	if !quiet {
		fmt.Printf("🤖 Airhelm 守护节点启动中 (airhelm v%s)...\n", AppVersion)
		fmt.Printf("🔗 中继服务地址: %s\n", cfg.RemoteControl.ServerURL)
		fmt.Printf("📁 默认工作区基座: %s\n", cfg.WorkspaceRoot)
	}

	executor.GetManager().ReconcileOrphanTasks()

	stopCh := make(chan struct{})
	ipcServer := daemon.NewIPCServer(cfg)
	safego.Go(func() {
		if err := ipcServer.Start(); err != nil && err != http.ErrServerClosed {
			log.Printf("IPC 服务端退出: %v", err)
		}
	})
	defer ipcServer.Stop()
	if !quiet {
		fmt.Printf("✓ [1/3] 本地 IPC 通信中枢就绪 (unix://%s)\n", daemon.GetSocketPath())
	}

	client := brokerclient.NewBrokerClient(cfg)
	ipcServer.SetBrokerBridge(client)
	client.SetOrchManager(ipcServer.OrchManager())
	updateHandler := func(order proto.AgentUpdateOrder) error {
		return installRemoteAgentUpdate(cfg.RemoteControl.ServerURL, order)
	}
	if len(embeddedRelay) > 0 && embeddedRelay[0] {
		client.EnableEmbeddedUpdates(updateHandler)
	} else {
		client.EnableRemoteUpdates(updateHandler)
	}
	safego.Go(func() {
		client.StartSyncLoop(stopCh)
	})
	if !quiet {
		fmt.Println("✓ [2/3] 远程控制与状态同步通道就绪")
	}

	_ = ingress.NewIngressManager(cfg)
	if !quiet {
		fmt.Println("✓ [3/3] 研发任务通信通道就绪")
		fmt.Println("\n✨ 守护节点正在后台稳定运行，按 Ctrl+C 安全退出...")
	}

	sig := <-sigCh
	fmt.Printf("\n🛑 [%s] 收到退出信号 (%s)，正在平滑退出并对运行中任务做统一收尾...\n", time.Now().Format("2006-01-02 15:04:05"), sig.String())
	agentctx.GetCoordinator().BeginShutdown()
	close(stopCh)
	ipcServer.Stop()

	agentctx.GetCoordinator().CancelAllOps()

	canceledQueued := executor.GetManager().CancelAllQueuedTasks()
	for _, qid := range canceledQueued {
		_ = store.GetStore().UpdateTask(qid, func(t *model.Task) {
			t.Status = model.StatusPaused
			t.ActionPending = ""
			t.CurrentStage = "⏸️ 守护节点重启，排队任务已转入暂停态待恢复"
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("⏸️ [%s] 守护节点重启，排队任务已安全转入暂停态", time.Now().Format("15:04:05")))
		})
	}

	tasks, _ := store.GetStore().ListTasks()
	var runningIDs []string
	for _, t := range tasks {
		if executor.GetManager().IsRunning(t.ID) {
			runningIDs = append(runningIDs, t.ID)
		}
	}

	if len(runningIDs) > 0 {
		fmt.Printf("📦 发现 %d 个活跃运行中的排障任务，正在并发收尾并保存 diff...\n", len(runningIDs))
		var wg sync.WaitGroup
		for _, id := range runningIDs {
			wg.Add(1)
			taskID := id
			safego.Go(func() {
				defer wg.Done()
				fmt.Printf("  -> 正在平滑暂停任务 %s 并落盘工作区现场...\n", taskID)
				if err := executor.GetManager().PauseExecution(taskID); err != nil {
					log.Printf("⚠️ 任务 %s 平滑收尾异常: %v", taskID, err)
				} else {
					fmt.Printf("  ✓ 任务 %s 现场已安全落盘\n", taskID)
				}
			})
		}

		doneCh := make(chan struct{})
		safego.Go(func() {
			wg.Wait()
			close(doneCh)
		})

		select {
		case <-doneCh:
			fmt.Println("✓ 所有活跃任务已平滑完成暂停收尾，工作区现场已完整落盘。")
		case <-time.After(8 * time.Second):
			fmt.Println("⚠️ 部分任务收尾超时，正在强制清理剩余进程组...")
			executor.GetManager().KillAllRemainingProcesses()
		}
	} else {
		fmt.Println("✓ 无活跃运行中的任务，无需收尾。")
	}

	time.Sleep(200 * time.Millisecond)
	fmt.Println("👋 守护节点已安全停止，资源已全部平滑释放。")
	return nil
}
