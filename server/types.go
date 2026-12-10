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

	"github.com/pandanrain/airhelm/proto"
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

// SourceProvider 为可选的远端数据源回退适配器 (如未注入则仅使用设备心跳上报的数据源)
type SourceProvider interface {
	FetchAssignedZentaoBugs() ([]proto.ZentaoBugItem, error)
	FetchZentaoBugDetail(bugID int) (*proto.ZentaoBugItem, error)
	FetchFeishuTopics(chatID string, limit int, targetUser string) (topics []proto.FeishuIssueTopic, chatName string, allowedChats []string, err error)
}

// Config 定义 agentserver 的外部依赖与目录配置
type Config struct {
	DataDir        string
	BinDir         string
	AssetStore     AssetStore
	SourceProvider SourceProvider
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
		"message": msg,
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
