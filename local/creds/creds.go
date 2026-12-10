package creds

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/paths"
)

const (
	ProviderRelay       = "relay"
	ProviderAgentDevice = "agent-device"
)

// AllCreds 按 provider 作用域隔离后的全局凭据视图
type AllCreds struct {
	Relay     map[string]any
	Providers map[string]map[string]any
}

func resolveHome(home string) string {
	return paths.ResolveHome(home)
}

// Dir 返回隔离凭据目录 ~/.airhelm/creds
func Dir(home string) string {
	return paths.CredsDir(home)
}

// ProviderPath 返回指定 provider 的凭据文件路径 ~/.airhelm/creds/<provider>.json
func ProviderPath(home, provider string) string {
	safe := strings.TrimSpace(strings.ToLower(provider))
	return filepath.Join(Dir(home), safe+".json")
}

func readJSONObject(path string) (map[string]any, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil || obj == nil {
		return nil, false
	}
	return obj, true
}

// WriteProvider 将单个 provider 的凭据以 0600 权限写入 ~/.airhelm/creds/<provider>.json
func WriteProvider(home, provider string, data map[string]any) error {
	credsDir := Dir(home)
	if err := os.MkdirAll(credsDir, 0700); err != nil {
		return err
	}
	_ = os.Chmod(credsDir, 0700)

	payload := maps.Clone(data)
	if payload == nil {
		payload = make(map[string]any)
	}
	if _, ok := payload["updatedAt"]; !ok {
		payload["updatedAt"] = time.Now().Format(time.RFC3339)
	}

	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ProviderPath(home, provider), raw, 0600)
}

// ReadProvider 读取指定 provider 的独立凭据文件
func ReadProvider(home, provider string) (map[string]any, error) {
	home = resolveHome(home)
	path := ProviderPath(home, provider)
	if obj, ok := readJSONObject(path); ok {
		return obj, nil
	}
	return nil, os.ErrNotExist
}

// DeleteProvider 删除指定 provider 的凭据文件
func DeleteProvider(home, provider string) error {
	err := os.Remove(ProviderPath(home, provider))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// LoadAll 加载全部 provider 的凭据视图（relay + 任意插件凭据 ~/.airhelm/creds/<provider>.json）
func LoadAll(home string) AllCreds {
	home = resolveHome(home)
	relay, _ := readJSONObject(ProviderPath(home, ProviderRelay))
	providers := make(map[string]map[string]any)
	if entries, err := os.ReadDir(Dir(home)); err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			name := strings.TrimSuffix(entry.Name(), ".json")
			if name == "" || name == ProviderRelay || name == ProviderAgentDevice {
				continue
			}
			if obj, ok := readJSONObject(filepath.Join(Dir(home), entry.Name())); ok {
				providers[name] = obj
			}
		}
	}
	return AllCreds{
		Relay:     relay,
		Providers: providers,
	}
}

// LoadRelayToken 读取当前有效的中继会话 Token
func LoadRelayToken(home string) string {
	relay, err := ReadProvider(home, ProviderRelay)
	if err != nil {
		return ""
	}
	t, _ := relay["token"].(string)
	return t
}

// LoadServerURL returns an explicitly configured server URL if present, or empty string otherwise.
func LoadServerURL(home string) string {
	if envURL := strings.TrimSpace(os.Getenv("AIRHELM_SERVER_URL")); envURL != "" {
		return strings.TrimRight(envURL, "/")
	}
	relay, err := ReadProvider(home, ProviderRelay)
	if err == nil {
		if u, ok := relay["serverUrl"].(string); ok && strings.TrimSpace(u) != "" {
			return u
		}
	}
	return ""
}

// DeviceCreds 存储本地 airhelm 独立设备身份凭据 (~/.airhelm/creds/agent-device.json)
type DeviceCreds struct {
	ServerURL    string `json:"serverUrl"`
	DeviceID     string `json:"deviceId"`
	DeviceSecret string `json:"deviceSecret"`
	Hostname     string `json:"hostname,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
}

func LoadDeviceCreds(home string) (*DeviceCreds, error) {
	raw, err := os.ReadFile(ProviderPath(home, ProviderAgentDevice))
	if err != nil {
		return nil, err
	}
	var dc DeviceCreds
	if err := json.Unmarshal(raw, &dc); err != nil {
		return nil, err
	}
	return &dc, nil
}

func SaveDeviceCreds(home string, dc *DeviceCreds) error {
	if dc == nil {
		return fmt.Errorf("nil device creds")
	}
	credsDir := Dir(home)
	if err := os.MkdirAll(credsDir, 0700); err != nil {
		return err
	}
	_ = os.Chmod(credsDir, 0700)
	if dc.UpdatedAt == "" {
		dc.UpdatedAt = time.Now().Format(time.RFC3339)
	}
	raw, err := json.MarshalIndent(dc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ProviderPath(home, ProviderAgentDevice), raw, 0600)
}

func generateRandomHex(nBytes int) string {
	buf := make([]byte, nBytes)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

// EnsureDeviceCreds 读取或自动签发本机独立设备 ID 与 256-bit 设备密钥
func EnsureDeviceCreds(home, serverURL, hostname string) (*DeviceCreds, error) {
	home = resolveHome(home)
	if strings.TrimSpace(hostname) == "" {
		hostname, _ = os.Hostname()
	}
	if strings.TrimSpace(serverURL) == "" {
		serverURL = LoadAgentURL(home)
	}

	dc, err := LoadDeviceCreds(home)
	changed := false
	if err != nil || dc == nil {
		dc = &DeviceCreds{
			ServerURL: strings.TrimRight(strings.TrimSpace(serverURL), "/"),
			Hostname:  hostname,
		}
		changed = true
	}
	if strings.TrimSpace(dc.ServerURL) == "" {
		dc.ServerURL = strings.TrimRight(strings.TrimSpace(serverURL), "/")
		changed = true
	}
	if strings.TrimSpace(dc.DeviceID) == "" {
		if rawID, idErr := os.ReadFile(paths.DeviceIDPath(home)); idErr == nil && strings.TrimSpace(string(rawID)) != "" {
			dc.DeviceID = strings.TrimSpace(string(rawID))
		} else {
			dc.DeviceID = fmt.Sprintf("%s-%s", hostname, generateRandomHex(4))
		}
		changed = true
	}
	if strings.TrimSpace(dc.DeviceSecret) == "" {
		dc.DeviceSecret = generateRandomHex(32)
		changed = true
	}
	if dc.Hostname == "" && hostname != "" {
		dc.Hostname = hostname
		changed = true
	}

	// 同步写入 device_id 兼容文件，保持 doctor 与其他组件读取一致
	devIDFile := paths.DeviceIDPath(home)
	if existing, err := os.ReadFile(devIDFile); err != nil || strings.TrimSpace(string(existing)) != dc.DeviceID {
		_ = os.MkdirAll(filepath.Dir(devIDFile), 0755)
		_ = os.WriteFile(devIDFile, []byte(dc.DeviceID), 0644)
	}

	if changed {
		dc.UpdatedAt = time.Now().Format(time.RFC3339)
		if err := SaveDeviceCreds(home, dc); err != nil {
			return nil, err
		}
	}
	return dc, nil
}

// LoadAgentURL 优先从独立设备凭据读取 Agent 服务端地址
func LoadAgentURL(home string) string {
	if dc, err := LoadDeviceCreds(home); err == nil && strings.TrimSpace(dc.ServerURL) != "" {
		return strings.TrimRight(strings.TrimSpace(dc.ServerURL), "/")
	}
	return strings.TrimRight(LoadServerURL(home), "/")
}
