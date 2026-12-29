package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

var ErrPresignUnsupported = errors.New("presigned upload unsupported by local asset store")

// AssetStore 抽象附件存储能力：兼容模式可注入主站 COS，独立模式默认使用本地磁盘存储
type AssetStore interface {
	IsAvailable() bool
	GetPresignedUploadURL(ctx context.Context, taskID, filename, contentType string) (uploadURL string, key string, err error)
	UploadDirect(ctx context.Context, taskID, filename string, data []byte, contentType string) (key string, viewURL string, err error)
	GetPresignedViewURL(ctx context.Context, key string) (string, error)
	GetObjectStream(ctx context.Context, key string) (reader io.ReadCloser, contentType string, contentLength int64, err error)
	DeleteTaskAssets(ctx context.Context, taskID string) error
}

// Config 定义 agentserver 的外部依赖与目录配置
type Config struct {
	DataDir           string
	BinDir            string
	AssetStore        AssetStore
	AllowGitHubUpdate bool
	VAPIDSubject      string
	BootstrapSecret   string
	EnrollMode        string
	AdminDeviceIDs    []string
	AdminSessionIDs   []string
	Hooks             *Hooks
}

// FileConfig 定义独立运行 airhelm-server 的 YAML 配置文件结构
type FileConfig struct {
	Addr              string   `yaml:"addr" json:"addr"`
	DataDir           string   `yaml:"data_dir" json:"data_dir"`
	BinDir            string   `yaml:"bin_dir" json:"bin_dir"`
	WebDir            string   `yaml:"web_dir,omitempty" json:"web_dir,omitempty"`
	AllowGitHubUpdate *bool    `yaml:"allow_github_update,omitempty" json:"allow_github_update,omitempty"`
	VAPIDSubject      string   `yaml:"vapid_subject,omitempty" json:"vapid_subject,omitempty"`
	BootstrapSecret   string   `yaml:"bootstrap_secret,omitempty" json:"bootstrap_secret,omitempty"`
	EnrollMode        string   `yaml:"enroll_mode,omitempty" json:"enroll_mode,omitempty"`
	AdminDevices      []string `yaml:"admin_devices,omitempty" json:"admin_devices,omitempty"`
	AdminSessions     []string `yaml:"admin_sessions,omitempty" json:"admin_sessions,omitempty"`
}

// DefaultFileConfig 返回独立运行 airhelm-server 的默认配置
func DefaultFileConfig() FileConfig {
	return FileConfig{
		Addr:    "127.0.0.1:6790",
		DataDir: "data/agent-server",
		BinDir:  "bin",
	}
}

// LoadFileConfig 从指定 YAML 文件读取并规范化服务端配置
func LoadFileConfig(path string) (FileConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return FileConfig{}, err
	}
	cfg := DefaultFileConfig()
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return FileConfig{}, err
	}
	defaults := DefaultFileConfig()
	cfg.Addr = strings.TrimSpace(cfg.Addr)
	if cfg.Addr == "" {
		cfg.Addr = defaults.Addr
	}
	cfg.DataDir = strings.TrimSpace(cfg.DataDir)
	if cfg.DataDir == "" {
		cfg.DataDir = defaults.DataDir
	}
	cfg.BinDir = strings.TrimSpace(cfg.BinDir)
	if cfg.BinDir == "" {
		cfg.BinDir = defaults.BinDir
	}
	cfg.WebDir = strings.TrimSpace(cfg.WebDir)
	cfg.VAPIDSubject = strings.TrimSpace(cfg.VAPIDSubject)
	cfg.BootstrapSecret = strings.TrimSpace(cfg.BootstrapSecret)
	if cfg.BootstrapSecret == "" {
		cfg.BootstrapSecret = strings.TrimSpace(os.Getenv("AGENT_BOOTSTRAP_SECRET"))
	}
	cfg.EnrollMode = strings.TrimSpace(cfg.EnrollMode)
	return cfg, nil
}

// ToServerConfig 将文件配置转换为 agentserver.Config
func (fc FileConfig) ToServerConfig() Config {
	bs := strings.TrimSpace(fc.BootstrapSecret)
	if bs == "" {
		bs = strings.TrimSpace(os.Getenv("AGENT_BOOTSTRAP_SECRET"))
	}
	allowGitHubUpdate := fc.AllowGitHubUpdate == nil || *fc.AllowGitHubUpdate
	return Config{
		DataDir:           fc.DataDir,
		BinDir:            fc.BinDir,
		AllowGitHubUpdate: allowGitHubUpdate,
		VAPIDSubject:      fc.VAPIDSubject,
		BootstrapSecret:   bs,
		EnrollMode:        fc.EnrollMode,
		AdminDeviceIDs:    fc.AdminDevices,
		AdminSessionIDs:   fc.AdminSessions,
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeSuccess(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, map[string]any{
		"code":    0,
		"message": "success",
		"data":    data,
	})
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{
		"code":    status,
		"message": localizeErrorForWriter(w, msg),
	})
}

// LocalAssetStore 是不依赖第三方对象存储的内置本地磁盘附件存储实现
type LocalAssetStore struct {
	RootDir string
}

func NewLocalAssetStore(dataDir string) *LocalAssetStore {
	return &LocalAssetStore{
		RootDir: filepath.Join(dataDir, "agent_assets"),
	}
}

func (s *LocalAssetStore) IsAvailable() bool {
	return s != nil && strings.TrimSpace(s.RootDir) != ""
}

func (s *LocalAssetStore) GetPresignedUploadURL(context.Context, string, string, string) (string, string, error) {
	return "", "", ErrPresignUnsupported
}

func (s *LocalAssetStore) GetPresignedViewURL(context.Context, string) (string, error) {
	return "", nil
}

func sanitizeTaskSegment(taskID string) string {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return "temp"
	}
	var b strings.Builder
	for _, r := range taskID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	res := strings.Trim(b.String(), ".")
	if res == "" {
		return "temp"
	}
	return res
}

func (s *LocalAssetStore) safePathForKey(key string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(strings.TrimPrefix(key, "/")))
	if clean == "." || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return "", fmt.Errorf("invalid asset key")
	}
	full := filepath.Join(s.RootDir, clean)
	absRoot, err := filepath.Abs(s.RootDir)
	if err != nil {
		return "", err
	}
	absFull, err := filepath.Abs(full)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(absFull, absRoot+string(filepath.Separator)) {
		return "", fmt.Errorf("asset path escapes root")
	}
	return absFull, nil
}

func (s *LocalAssetStore) UploadDirect(_ context.Context, taskID, filename string, data []byte, _ string) (string, string, error) {
	if !s.IsAvailable() {
		return "", "", fmt.Errorf("local asset store unavailable")
	}
	seg := sanitizeTaskSegment(taskID)
	base := filepath.Base(strings.TrimSpace(filename))
	if base == "" || base == "." || base == "/" {
		base = "attachment.bin"
	}
	buf := make([]byte, 4)
	_, _ = rand.Read(buf)
	key := fmt.Sprintf("agent_assets/%s/%d_%s_%s", seg, time.Now().UnixMilli(), hex.EncodeToString(buf), base)
	fullPath, err := s.safePathForKey(key)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(fullPath, data, 0644); err != nil {
		return "", "", err
	}
	viewURL := fmt.Sprintf("/api/agent/assets/view?key=%s", url.QueryEscape(key))
	return key, viewURL, nil
}

func (s *LocalAssetStore) GetObjectStream(_ context.Context, key string) (io.ReadCloser, string, int64, error) {
	fullPath, err := s.safePathForKey(key)
	if err != nil {
		return nil, "", 0, err
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return nil, "", 0, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, "", 0, err
	}
	return f, "", info.Size(), nil
}

func (s *LocalAssetStore) DeleteTaskAssets(_ context.Context, taskID string) error {
	if !s.IsAvailable() {
		return nil
	}
	seg := sanitizeTaskSegment(taskID)
	targetDir, err := s.safePathForKey(filepath.ToSlash(filepath.Join("agent_assets", seg)))
	if err != nil {
		return err
	}
	return os.RemoveAll(targetDir)
}

func (s *LocalAssetStore) DeleteAssetKey(_ context.Context, key string) error {
	if !s.IsAvailable() || strings.TrimSpace(key) == "" {
		return nil
	}
	fullPath, err := s.safePathForKey(key)
	if err != nil {
		return err
	}
	err = os.Remove(fullPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *LocalAssetStore) KeySizeBytes(key string) int64 {
	if !s.IsAvailable() || strings.TrimSpace(key) == "" {
		return 0
	}
	fullPath, err := s.safePathForKey(key)
	if err != nil {
		return 0
	}
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		return 0
	}
	return info.Size()
}
