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

// Dir 返回隔离凭据目录 <AIRHELM_DIR>/creds
func Dir() string {
	return paths.CredsDir()
}

// DirForDir 返回指定根目录下的 creds 目录
func DirForDir(rootDir string) string {
	return paths.CredsDirForDir(rootDir)
}

// ProviderPath 返回指定 provider 的凭据文件路径 <AIRHELM_DIR>/creds/<provider>.json
func ProviderPath(provider string) string {
	return ProviderPathForDir("", provider)
}

// ProviderPathForDir 返回指定根目录下 provider 的凭据文件路径
func ProviderPathForDir(rootDir, provider string) string {
	safe := strings.TrimSpace(strings.ToLower(provider))
	return filepath.Join(DirForDir(rootDir), safe+".json")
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

// WriteProvider 将单个 provider 的凭据以 0600 权限写入 <AIRHELM_DIR>/creds/<provider>.json
func WriteProvider(provider string, data map[string]any) error {
	return WriteProviderForDir("", provider, data)
}

// WriteProviderForDir 将单个 provider 的凭据写入指定根目录
func WriteProviderForDir(rootDir, provider string, data map[string]any) error {
	credsDir := DirForDir(rootDir)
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
	return os.WriteFile(ProviderPathForDir(rootDir, provider), raw, 0600)
}

// ReadProvider 读取指定 provider 的独立凭据文件
func ReadProvider(provider string) (map[string]any, error) {
	return ReadProviderForDir("", provider)
}

// ReadProviderForDir 从指定根目录读取 provider 凭据文件
func ReadProviderForDir(rootDir, provider string) (map[string]any, error) {
	path := ProviderPathForDir(rootDir, provider)
	if obj, ok := readJSONObject(path); ok {
		return obj, nil
	}
	return nil, os.ErrNotExist
}

// DeleteProvider 删除指定 provider 的凭据文件
func DeleteProvider(provider string) error {
	return DeleteProviderForDir("", provider)
}

// DeleteProviderForDir 从指定根目录删除 provider 凭据文件
func DeleteProviderForDir(rootDir, provider string) error {
	err := os.Remove(ProviderPathForDir(rootDir, provider))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// LoadAll 加载全部 provider 的凭据视图（relay + 任意插件凭据 <AIRHELM_DIR>/creds/<provider>.json）
func LoadAll() AllCreds {
	return LoadAllForDir("")
}

// LoadAllForDir 从指定根目录加载全部 provider 的凭据视图
func LoadAllForDir(rootDir string) AllCreds {
	relay, _ := readJSONObject(ProviderPathForDir(rootDir, ProviderRelay))
	providers := make(map[string]map[string]any)
	credsDir := DirForDir(rootDir)
	if entries, err := os.ReadDir(credsDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			name := strings.TrimSuffix(entry.Name(), ".json")
			if name == "" || name == ProviderRelay || name == ProviderAgentDevice {
				continue
			}
			if obj, ok := readJSONObject(filepath.Join(credsDir, entry.Name())); ok {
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
func LoadRelayToken() string {
	return LoadRelayTokenForDir("")
}

// LoadRelayTokenForDir 从指定根目录读取有效的中继会话 Token
func LoadRelayTokenForDir(rootDir string) string {
	relay, err := ReadProviderForDir(rootDir, ProviderRelay)
	if err != nil {
		return ""
	}
	t, _ := relay["token"].(string)
	return t
}

// LoadServerURL returns an explicitly configured relay provider or env server URL if present.
func LoadServerURL() string {
	return LoadServerURLForDir("")
}

// LoadServerURLForDir returns the relay provider or env server URL for rootDir.
func LoadServerURLForDir(rootDir string) string {
	if envURL := strings.TrimSpace(os.Getenv("AIRHELM_SERVER_URL")); envURL != "" {
		return strings.TrimRight(envURL, "/")
	}
	relay, err := ReadProviderForDir(rootDir, ProviderRelay)
	if err == nil {
		if u, ok := relay["serverUrl"].(string); ok && strings.TrimSpace(u) != "" {
			return strings.TrimRight(strings.TrimSpace(u), "/")
		}
	}
	return ""
}

// DeviceCreds 存储本地 airhelm 独立设备身份凭据 (<AIRHELM_DIR>/creds/agent-device.json)
// ServerURL 仅记录已绑定服务端源用于跨源防误传校验，权威服务端地址以 config.yaml 为准。
type DeviceCreds struct {
	ServerURL    string `json:"serverUrl,omitempty"`
	DeviceID     string `json:"deviceId"`
	DeviceSecret string `json:"deviceSecret"`
	Hostname     string `json:"hostname,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
}

func LoadDeviceCreds() (*DeviceCreds, error) {
	return LoadDeviceCredsForDir("")
}

func LoadDeviceCredsForDir(rootDir string) (*DeviceCreds, error) {
	raw, err := os.ReadFile(ProviderPathForDir(rootDir, ProviderAgentDevice))
	if err != nil {
		return nil, err
	}
	var dc DeviceCreds
	if err := json.Unmarshal(raw, &dc); err != nil {
		return nil, err
	}
	return &dc, nil
}

func SaveDeviceCreds(dc *DeviceCreds) error {
	return SaveDeviceCredsForDir("", dc)
}

func SaveDeviceCredsForDir(rootDir string, dc *DeviceCreds) error {
	if dc == nil {
		return fmt.Errorf("nil device creds")
	}
	credsDir := DirForDir(rootDir)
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
	return os.WriteFile(ProviderPathForDir(rootDir, ProviderAgentDevice), raw, 0600)
}

func generateRandomHex(nBytes int) string {
	buf := make([]byte, nBytes)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

// EnsureDeviceCreds 读取或自动签发本机独立设备 ID 与 256-bit 设备密钥
func EnsureDeviceCreds(boundServerURL, hostname string) (*DeviceCreds, error) {
	return EnsureDeviceCredsForDir("", boundServerURL, hostname)
}

// EnsureDeviceCredsForDir 在指定根目录下读取或自动签发设备凭据
func EnsureDeviceCredsForDir(rootDir, boundServerURL, hostname string) (*DeviceCreds, error) {
	if strings.TrimSpace(hostname) == "" {
		hostname, _ = os.Hostname()
	}
	cleanBound := strings.TrimRight(strings.TrimSpace(boundServerURL), "/")

	dc, err := LoadDeviceCredsForDir(rootDir)
	changed := false
	if err != nil || dc == nil {
		dc = &DeviceCreds{
			ServerURL: cleanBound,
			Hostname:  hostname,
		}
		changed = true
	}
	if strings.TrimSpace(dc.ServerURL) == "" && cleanBound != "" {
		dc.ServerURL = cleanBound
		changed = true
	}
	if strings.TrimSpace(dc.DeviceID) == "" {
		if rawID, idErr := os.ReadFile(paths.DeviceIDPathForDir(rootDir)); idErr == nil && strings.TrimSpace(string(rawID)) != "" {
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
	devIDFile := paths.DeviceIDPathForDir(rootDir)
	if existing, err := os.ReadFile(devIDFile); err != nil || strings.TrimSpace(string(existing)) != dc.DeviceID {
		_ = os.MkdirAll(filepath.Dir(devIDFile), 0755)
		_ = os.WriteFile(devIDFile, []byte(dc.DeviceID), 0644)
	}

	if changed {
		dc.UpdatedAt = time.Now().Format(time.RFC3339)
		if err := SaveDeviceCredsForDir(rootDir, dc); err != nil {
			return nil, err
		}
	}
	return dc, nil
}
