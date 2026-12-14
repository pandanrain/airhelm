package paths

import (
	"os"
	"path/filepath"
	"strings"
)

func ResolveHome(home string) string {
	if strings.TrimSpace(home) != "" {
		return filepath.Clean(home)
	}
	if envHome := strings.TrimSpace(os.Getenv("AIRHELM_HOME")); envHome != "" {
		return filepath.Clean(envHome)
	}
	h, _ := os.UserHomeDir()
	return h
}

// RootDir returns the unified local Airhelm root directory ~/.airhelm (or $AIRHELM_HOME).
func RootDir(home string) string {
	if strings.TrimSpace(home) == "" {
		if envRoot := strings.TrimSpace(os.Getenv("AIRHELM_DIR")); envRoot != "" {
			return filepath.Clean(envRoot)
		}
	}
	return filepath.Join(ResolveHome(home), ".airhelm")
}

// ConfigPath 返回本地 Agent 配置文件路径 ~/.airhelm/config.yaml
func ConfigPath(home string) string {
	return filepath.Join(RootDir(home), "config.yaml")
}

// DeviceIDPath 返回设备唯一标识文件路径 ~/.airhelm/device_id
func DeviceIDPath(home string) string {
	return filepath.Join(RootDir(home), "device_id")
}

// CredsDir 返回按 provider 隔离的凭据目录 ~/.airhelm/creds
func CredsDir(home string) string {
	return filepath.Join(RootDir(home), "creds")
}

// MCPDir 返回 MCP 协议与授权脚本存放目录 ~/.airhelm/mcp
func MCPDir(home string) string {
	return filepath.Join(RootDir(home), "mcp")
}

// PluginsDir 返回本地数据源插件存放目录 ~/.airhelm/plugins
func PluginsDir(home string) string {
	return filepath.Join(RootDir(home), "plugins")
}

// EnginesDir 返回本地外部引擎插件存放目录 ~/.airhelm/engines
func EnginesDir(home string) string {
	return filepath.Join(RootDir(home), "engines")
}

// StateDir 返回 Agent 持久化状态目录 ~/.airhelm/state
func StateDir(home string) string {
	return filepath.Join(RootDir(home), "state")
}

// TasksStatePath 返回任务列表状态文件路径 ~/.airhelm/state/tasks.json
func TasksStatePath(home string) string {
	return filepath.Join(StateDir(home), "tasks.json")
}

// ActionsStatePath 返回操作审计日志文件路径 ~/.airhelm/state/actions.json
func ActionsStatePath(home string) string {
	return filepath.Join(StateDir(home), "actions.json")
}

// RunDir 返回守护进程运行时目录 ~/.airhelm/run
func RunDir(home string) string {
	return filepath.Join(RootDir(home), "run")
}

// SocketPath 返回本地 IPC Unix Domain Socket 路径 ~/.airhelm/run/daemon.sock
func SocketPath(home string) string {
	return filepath.Join(RunDir(home), "daemon.sock")
}

// LockPath 返回守护进程单实例文件锁路径 ~/.airhelm/run/daemon.lock
func LockPath(home string) string {
	return filepath.Join(RunDir(home), "daemon.lock")
}

// SessionsDir 返回运行时沙箱会话目录 ~/.airhelm/run/sessions
func SessionsDir(home string) string {
	return filepath.Join(RunDir(home), "sessions")
}

// TaskSessionDir 返回单个任务的沙箱工作/凭据根目录 ~/.airhelm/run/sessions/<taskID>
func TaskSessionDir(home, taskID string) string {
	safeID := strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(strings.TrimSpace(taskID))
	if safeID == "" {
		safeID = "default"
	}
	return filepath.Join(SessionsDir(home), strings.ToLower(safeID))
}

// LogsDir 返回守护进程日志目录 ~/.airhelm/logs
func LogsDir(home string) string {
	return filepath.Join(RootDir(home), "logs")
}

// DaemonLogPath 返回守护进程运行日志路径 ~/.airhelm/logs/daemon.log
func DaemonLogPath(home string) string {
	return filepath.Join(LogsDir(home), "daemon.log")
}
