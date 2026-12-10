package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/pandanrain/airhelm/local/binutil"
	"github.com/pandanrain/airhelm/local/brokerclient"
	"github.com/pandanrain/airhelm/local/config"
	agentctx "github.com/pandanrain/airhelm/local/context"
	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/local/daemon"
	"github.com/pandanrain/airhelm/local/executor"
	"github.com/pandanrain/airhelm/local/ingress"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/local/store"
	"github.com/pandanrain/airhelm/proto"
)

const AppVersion = proto.Version
const daemonRestartWorker = "_restart-worker"

func printAgentUsage() {
	fmt.Printf(`🤖 Airhelm 本地研发 Agent 控制面与守护节点 (airhelm v%s)

用法:
  airhelm up                  前台一键启动（内置 Web/PWA 控制台 + 本地守护节点 + 扫码配对）
  airhelm up -d               后台常驻一键启动（自动注册开机自启，支持 --tunnel=tailscale）
  airhelm down                停止后台服务并移除常驻托管
  airhelm [status]            查看运行状态、Web/Mobile 地址与 PID (默认)
  airhelm pair                生成二维码与 8 位短配对码，供手机扫码绑定本机
  airhelm logs                实时追踪后台运行日志
  airhelm init                交互式初始化向导（工作区、默认引擎与安全门控）
  airhelm restart             平滑重启后台服务
  airhelm stop                安全停止后台守护节点
  airhelm start               后台启动纯守护节点（配合独立远程 airhelm-server 使用）
  airhelm update              更新 airhelm 二进制并在运行中时平滑重启
  airhelm service install     高级：手动注册纯守护节点系统服务
  airhelm service uninstall   高级：卸载系统用户级服务托管
  airhelm run                 高级：前台阻塞运行纯守护节点
  airhelm orch                本地多 Agent 互相调用编排 (spawn/send/list/read/stop)
  airhelm version             显示版本信息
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
	case "start":
		if err := handleDaemonStart(); err != nil {
			log.Fatal(err)
		}
	case "stop":
		service := localAgentService()
		stop := handleDaemonStop
		if service.installed() {
			stop = service.stop
		}
		if err := stop(); err != nil {
			log.Fatal(err)
		}
	case "restart":
		if err := handleDaemonRestart(); err != nil {
			log.Fatal(err)
		}
	case "update", "upgrade":
		handleAgentUpdate()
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
	case "service":
		if err := handleAgentService(args[1:]); err != nil {
			log.Fatal(err)
		}
	case "logs", "log":
		handleDaemonLogs()
	case "run", "-f", "--foreground":
		handleDaemonWorker()
	case "orch":
		if err := handleOrchCommand(args[1:]); err != nil {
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

func handleAgentUpdate() {
	fmt.Println("🤖 正在独立更新本地 airhelm 执行节点...")
	cfg, _ := config.LoadConfig()
	relayURL := creds.LoadAgentURL("")
	if cfg != nil && cfg.RemoteControl.ServerURL != "" {
		relayURL = cfg.RemoteControl.ServerURL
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
		fmt.Println("ℹ️ airhelm 当前未运行，如需启动请执行 `airhelm start`")
	}
}

func handleDaemonStart() error {
	if service := localAgentService(); service.installed() {
		return service.start()
	}
	pid := daemon.GetDaemonPID()
	ipc := daemon.NewIPCClient()
	if pid > 0 && ipc.IsDaemonRunning() {
		fmt.Printf("✓ 研发 Agent 守护节点已在后台运行中 (PID: %d)\n", pid)
		fmt.Printf("📄 实时运行日志: %s (执行 `airhelm logs` 查看)\n", daemon.GetLogPath())
		fmt.Println("💡 提示: 执行 `airhelm stop` 可停止服务，执行 `airhelm restart` 可重启服务。")
		return nil
	}

	logPath := daemon.GetLogPath()
	cmd, err := startDetachedAgent("run")
	if err != nil {
		return err
	}
	defer cmd.Process.Release()

	fmt.Printf("🚀 正在后台拉起研发 Agent 守护节点...")
	ready := false
	for i := 0; i < 15; i++ {
		time.Sleep(200 * time.Millisecond)
		if ipc.IsDaemonRunning() {
			ready = true
			break
		}
	}

	newPID := daemon.GetDaemonPID()
	if !ready || newPID == 0 {
		fmt.Println(" ⚠️")
		return fmt.Errorf("守护节点启动超时，请执行 `airhelm logs` 查看详细日志 (%s)", logPath)
	}

	cfg, _ := config.LoadConfig()
	relayURL := creds.LoadAgentURL("")
	if cfg != nil && cfg.RemoteControl.ServerURL != "" {
		relayURL = cfg.RemoteControl.ServerURL
	}

	fmt.Printf(" ✓\n\n")
	fmt.Printf("🎉 Airhelm 守护节点已成功进入后台常驻运行 (PID: %d)\n", newPID)
	fmt.Printf("🔗 中继服务地址: %s\n", relayURL)
	fmt.Printf("🔌 本地通信中枢: unix://%s\n", daemon.GetSocketPath())
	fmt.Printf("📄 实时运行日志: %s\n\n", logPath)
	fmt.Printf("常用管理命令:\n")
	fmt.Printf("  airhelm pair     扫码或短码绑定手机端控制台 (支持 list / revoke)\n")
	fmt.Printf("  airhelm status   查看守护节点状态\n")
	fmt.Printf("  airhelm logs     实时追踪后台运行日志\n")
	fmt.Printf("  airhelm stop     安全停止后台守护节点\n")
	fmt.Printf("  airhelm restart  平滑重启后台守护节点\n")
	fmt.Printf("  airhelm update   独立更新 airhelm 并平滑重启\n")
	return nil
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
	if err := handleDaemonStop(); err != nil {
		return err
	}
	return handleDaemonStart()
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

func handleDaemonStatus() {
	pid := daemon.GetDaemonPID()
	ipc := daemon.NewIPCClient()
	isRunning := pid > 0 && ipc.IsDaemonRunning()

	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("🤖 Airhelm 本地守护节点状态 (airhelm)")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	if svc := localAgentService(); svc.installed() {
		fmt.Printf("进程托管: %s (用户级开机自启)\n", svc.managerLabel())
	}

	if isRunning {
		home, _ := os.UserHomeDir()
		upState := loadUpRuntimeState(home)
		modeLabel := "已连接中继"
		if upState != nil && upState.PID == pid {
			modeLabel = "内置控制台 + 守护节点一体化"
		}
		fmt.Printf("运行状态: ● 正在运行 (Running · %s)\n", modeLabel)
		fmt.Printf("进程 PID: %d\n", pid)
		if upState != nil && upState.PID == pid {
			if upState.WebURL != "" {
				fmt.Printf("Web UI  : %s\n", upState.WebURL)
			}
			if upState.MobileURL != "" && upState.MobileURL != upState.WebURL {
				fmt.Printf("Mobile  : %s\n", upState.MobileURL)
			}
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

func handleDaemonWorker() {
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("❌ 加载配置失败: %v", err)
	}
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	if err := runDaemonWithConfig(cfg, sigCh, false); err != nil {
		log.Fatal(err)
	}
}

func runDaemonWithConfig(cfg *config.AgentConfig, sigCh <-chan os.Signal, quiet bool) error {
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
	client.EnableRemoteUpdates(func(order proto.AgentUpdateOrder) error {
		return installRemoteAgentUpdate(cfg.RemoteControl.ServerURL, order)
	})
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
