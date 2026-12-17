package paths

import (
	"os"
	"path/filepath"
	"strings"
)

// DefaultRootDir 返回默认 Airhelm 根目录 ~/.airhelm。
func DefaultRootDir() string {
	h, _ := os.UserHomeDir()
	if strings.TrimSpace(h) == "" {
		return ".airhelm"
	}
	return filepath.Join(h, ".airhelm")
}

// RootDir 返回 Airhelm 唯一根目录：$AIRHELM_DIR（未设置时默认 ~/.airhelm）。
func RootDir() string {
	if envRoot := strings.TrimSpace(os.Getenv("AIRHELM_DIR")); envRoot != "" {
		return filepath.Clean(envRoot)
	}
	return DefaultRootDir()
}

// IsDefaultRoot 判断当前生效的根目录是否为默认 ~/.airhelm。
func IsDefaultRoot() bool {
	return filepath.Clean(RootDir()) == filepath.Clean(DefaultRootDir())
}

// ResolveDir 返回显式指定的根目录；若为空则回退到 RootDir()。
func ResolveDir(rootDir string) string {
	if strings.TrimSpace(rootDir) != "" {
		return filepath.Clean(rootDir)
	}
	return RootDir()
}

// ConfigPath 返回本地 Agent 配置文件路径 <AIRHELM_DIR>/config.yaml。
func ConfigPath() string {
	return ConfigPathForDir("")
}

// ConfigPathForDir 返回指定根目录下的 config.yaml 路径。
func ConfigPathForDir(rootDir string) string {
	return filepath.Join(ResolveDir(rootDir), "config.yaml")
}

// DeviceIDPath 返回设备唯一标识文件路径 <AIRHELM_DIR>/device_id。
func DeviceIDPath() string {
	return DeviceIDPathForDir("")
}

// DeviceIDPathForDir 返回指定根目录下的 device_id 路径。
func DeviceIDPathForDir(rootDir string) string {
	return filepath.Join(ResolveDir(rootDir), "device_id")
}

// CredsDir 返回按 provider 隔离的凭据目录 <AIRHELM_DIR>/creds。
func CredsDir() string {
	return CredsDirForDir("")
}

// CredsDirForDir 返回指定根目录下的 creds 目录路径。
func CredsDirForDir(rootDir string) string {
	return filepath.Join(ResolveDir(rootDir), "creds")
}

// MCPDir 返回 MCP 协议与授权脚本存放目录 <AIRHELM_DIR>/mcp。
func MCPDir() string {
	return filepath.Join(RootDir(), "mcp")
}

// PluginsDir 返回本地数据源插件存放目录 <AIRHELM_DIR>/plugins。
func PluginsDir() string {
	return PluginsDirForDir("")
}

// PluginsDirForDir 返回指定根目录下的 plugins 目录路径。
func PluginsDirForDir(rootDir string) string {
	return filepath.Join(ResolveDir(rootDir), "plugins")
}

// EnginesDir 返回本地外部引擎插件存放目录 <AIRHELM_DIR>/engines。
func EnginesDir() string {
	return EnginesDirForDir("")
}

// EnginesDirForDir 返回指定根目录下的 engines 目录路径。
func EnginesDirForDir(rootDir string) string {
	return filepath.Join(ResolveDir(rootDir), "engines")
}

// StateDir 返回 Agent 持久化状态目录 <AIRHELM_DIR>/state。
func StateDir() string {
	return filepath.Join(RootDir(), "state")
}

// TasksStatePath 返回任务列表状态文件路径 <AIRHELM_DIR>/state/tasks.json。
func TasksStatePath() string {
	return filepath.Join(StateDir(), "tasks.json")
}

// ActionsStatePath 返回操作审计日志文件路径 <AIRHELM_DIR>/state/actions.json。
func ActionsStatePath() string {
	return filepath.Join(StateDir(), "actions.json")
}

// RunDir 返回守护进程运行时目录 <AIRHELM_DIR>/run。
func RunDir() string {
	return RunDirForDir("")
}

// RunDirForDir 返回指定根目录下的 run 目录路径。
func RunDirForDir(rootDir string) string {
	return filepath.Join(ResolveDir(rootDir), "run")
}

// SocketPath 返回本地 IPC Unix Domain Socket 路径 <AIRHELM_DIR>/run/daemon.sock。
func SocketPath() string {
	return filepath.Join(RunDir(), "daemon.sock")
}

// LockPath 返回守护进程单实例文件锁路径 <AIRHELM_DIR>/run/daemon.lock。
func LockPath() string {
	return filepath.Join(RunDir(), "daemon.lock")
}

// SessionsDir 返回运行时沙箱会话目录 <AIRHELM_DIR>/run/sessions。
func SessionsDir() string {
	return filepath.Join(RunDir(), "sessions")
}

// TaskSessionDir 返回单个任务的沙箱工作/凭据根目录 <AIRHELM_DIR>/run/sessions/<taskID>。
func TaskSessionDir(taskID string) string {
	return TaskSessionDirForDir("", taskID)
}

// TaskSessionDirForDir 返回指定根目录下单个任务的沙箱工作/凭据根目录。
func TaskSessionDirForDir(rootDir, taskID string) string {
	safeID := strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(strings.TrimSpace(taskID))
	if safeID == "" {
		safeID = "default"
	}
	return filepath.Join(RunDirForDir(rootDir), "sessions", strings.ToLower(safeID))
}

// LogsDir 返回守护进程日志目录 <AIRHELM_DIR>/logs。
func LogsDir() string {
	return filepath.Join(RootDir(), "logs")
}

// DaemonLogPath 返回守护进程运行日志路径 <AIRHELM_DIR>/logs/daemon.log。
func DaemonLogPath() string {
	return filepath.Join(LogsDir(), "daemon.log")
}
