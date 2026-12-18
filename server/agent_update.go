package server

import (
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/proto"
)

const (
	agentUpdateTimeout    = 5 * time.Minute
	githubLatestCacheTTL  = 5 * time.Minute
	githubLatestFailRetry = 30 * time.Second
)

type agentUpdateRecord struct {
	Order  proto.AgentUpdateOrder `json:"order"`
	BootID string                 `json:"bootId"`
	Status string                 `json:"status"`
	Error  string                 `json:"error,omitempty"`
}

func (u agentUpdateRecord) active() bool {
	return u.Status == "queued" || u.Status == "updating" || u.Status == "restarting"
}

func (u agentUpdateRecord) checked(now time.Time) agentUpdateRecord {
	if u.active() && !now.Before(u.Order.ExpiresAt) {
		u.Status = "failed"
		u.Error = "等待更新后的 Agent 上线超时"
	}
	return u
}

type agentUpdateStatus struct {
	Supported     bool   `json:"supported"`
	Online        bool   `json:"online"`
	Version       string `json:"version,omitempty"`
	LatestVersion string `json:"latestVersion,omitempty"`
	Revision      string `json:"revision,omitempty"`
	Target        string `json:"targetRevision,omitempty"`
	Status        string `json:"status,omitempty"`
	Error         string `json:"error,omitempty"`
}

func (s *Server) latestGitHubReleaseTag(allowFetch bool) string {
	if s == nil || !s.cfg.AllowGitHubUpdate {
		return ""
	}
	now := time.Now()
	s.githubLatestMu.Lock()
	cached := s.githubLatestTag
	fresh := !s.githubLatestAt.IsZero() && ((cached != "" && now.Sub(s.githubLatestAt) < githubLatestCacheTTL) ||
		(cached == "" && now.Sub(s.githubLatestAt) < githubLatestFailRetry))
	if fresh || !allowFetch {
		shouldWarm := !fresh && !s.githubLatestFetching
		if shouldWarm {
			s.githubLatestFetching = true
			client := s.githubLatestClient
			if client == nil {
				client = &http.Client{Timeout: 4 * time.Second}
			}
			s.githubLatestMu.Unlock()
			safego.Go(func() {
				tag, err := proto.FetchLatestGitHubReleaseTag(client)
				s.githubLatestMu.Lock()
				if err == nil && tag != "" {
					s.githubLatestTag = tag
				}
				s.githubLatestAt = time.Now()
				s.githubLatestFetching = false
				s.githubLatestMu.Unlock()
			})
			return cached
		}
		s.githubLatestMu.Unlock()
		return cached
	}
	client := s.githubLatestClient
	if client == nil {
		client = &http.Client{Timeout: 4 * time.Second}
	}
	s.githubLatestMu.Unlock()

	tag, err := proto.FetchLatestGitHubReleaseTag(client)
	s.githubLatestMu.Lock()
	if err == nil && tag != "" {
		s.githubLatestTag = tag
		cached = tag
	}
	s.githubLatestAt = time.Now()
	s.githubLatestMu.Unlock()
	return cached
}

func (s *Server) resolveAgentUpdateState(agent proto.AgentRuntimeInfo, allowFetch bool) (upToDate bool, targetRev string, latestVer string) {
	if published := s.publishedAgentRevision(agent); published != "" {
		return strings.EqualFold(agent.Revision, published), published, ""
	}
	if s.cfg.AllowGitHubUpdate && isSupportedUpdatePlatform(agent) {
		latestTag := s.latestGitHubReleaseTag(allowFetch)
		if latestTag != "" && strings.TrimSpace(agent.Version) != "" {
			return proto.IsReleaseVersionAtLeast(agent.Version, latestTag), "github:latest", latestTag
		}
		return false, "github:latest", latestTag
	}
	return false, "", ""
}

func (b *Broker) loadAgentUpdates() error {
	data, err := os.ReadFile(b.agentUpdatesPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var updates map[string]agentUpdateRecord
	if err := json.Unmarshal(data, &updates); err != nil {
		return err
	}
	if updates != nil {
		b.agentUpdates = updates
	}
	return nil
}

func (b *Broker) saveAgentUpdateLocked(deviceID string, update agentUpdateRecord) error {
	dir := filepath.Dir(b.agentUpdatesPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".agent-updates-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	previous, existed := b.agentUpdates[deviceID]
	b.agentUpdates[deviceID] = update
	err = json.NewEncoder(tmp).Encode(b.agentUpdates)
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), b.agentUpdatesPath)
	}
	if err != nil {
		if existed {
			b.agentUpdates[deviceID] = previous
		} else {
			delete(b.agentUpdates, deviceID)
		}
	}
	return err
}

// publishedAgentRevision returns the vcs.revision of the published airhelm binary
// for the given runtime platform without hashing the entire file.
func (s *Server) publishedAgentRevision(agent proto.AgentRuntimeInfo) string {
	switch agent.OS + "-" + agent.Arch {
	case "darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64":
	default:
		return ""
	}
	filename := filepath.Join(s.cfg.BinDir, "dist", "airhelm-"+agent.OS+"-"+agent.Arch)
	binary, err := os.Open(filename)
	if err != nil {
		return ""
	}
	defer binary.Close()
	info, err := buildinfo.Read(binary)
	if err != nil || info.Path != "github.com/pandanrain/airhelm/cmd/airhelm" {
		return ""
	}
	platform := map[string]string{}
	for _, setting := range info.Settings {
		platform[setting.Key] = setting.Value
	}
	rev := platform["vcs.revision"]
	if rev == "" || platform["vcs.modified"] == "true" ||
		platform["GOOS"] != agent.OS || platform["GOARCH"] != agent.Arch {
		return ""
	}
	if serverInfo, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range serverInfo.Settings {
			if setting.Key == "vcs.revision" && setting.Value != "" && setting.Value != rev {
				return ""
			}
		}
	}
	return rev
}

func isSupportedUpdatePlatform(agent proto.AgentRuntimeInfo) bool {
	switch agent.OS + "-" + agent.Arch {
	case "darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64":
		return true
	default:
		return false
	}
}

func (s *Server) publishedAgentUpdate(agent proto.AgentRuntimeInfo) (proto.AgentUpdateOrder, error) {
	var order proto.AgentUpdateOrder
	if !isSupportedUpdatePlatform(agent) {
		return order, fmt.Errorf("当前设备平台不支持远程更新")
	}
	filename := filepath.Join(s.cfg.BinDir, "dist", "airhelm-"+agent.OS+"-"+agent.Arch)
	binary, err := os.Open(filename)
	if err != nil {
		return order, fmt.Errorf("当前设备平台的更新包尚未发布")
	}
	defer binary.Close()
	info, err := buildinfo.Read(binary)
	if err != nil || info.Path != "github.com/pandanrain/airhelm/cmd/airhelm" {
		return order, fmt.Errorf("发布的 Agent 更新包无效")
	}
	platform := map[string]string{}
	for _, setting := range info.Settings {
		platform[setting.Key] = setting.Value
	}
	order.Revision = platform["vcs.revision"]
	if order.Revision == "" || platform["vcs.modified"] == "true" ||
		platform["GOOS"] != agent.OS || platform["GOARCH"] != agent.Arch {
		return order, fmt.Errorf("发布的 Agent 更新包平台或版本不匹配")
	}
	if serverInfo, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range serverInfo.Settings {
			if setting.Key == "vcs.revision" && setting.Value != "" && setting.Value != order.Revision {
				return order, fmt.Errorf("当前发布版本尚无对应平台的 Agent 更新包")
			}
		}
	}
	hash := sha256.New()
	if _, err := binary.Seek(0, io.SeekStart); err != nil {
		return order, fmt.Errorf("读取 Agent 更新包失败")
	}
	if _, err := io.Copy(hash, binary); err != nil {
		return order, fmt.Errorf("读取 Agent 更新包失败")
	}
	order.SHA256 = hex.EncodeToString(hash.Sum(nil))
	return order, nil
}

func (s *Server) HandleAgentUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	deviceID := r.URL.Query().Get("deviceId")
	if !sess.OwnsDevice(deviceID) {
		writeError(w, http.StatusNotFound, "设备未绑定")
		return
	}
	if !sess.IsDeviceOwner(deviceID) {
		writeError(w, http.StatusForbidden, "受限分享会话禁止远程升级或重启设备")
		return
	}
	b := s.broker
	snapshot := func() (proto.AgentRuntimeInfo, agentUpdateStatus) {
		runtime := b.agentRuntimes[deviceID]
		online, _, _ := b.deviceStatusLocked(deviceID)
		record := b.agentUpdates[deviceID].checked(time.Now())
		return runtime, agentUpdateStatus{
			Supported: runtime.BootID != "", Online: online, Version: runtime.Version, Revision: runtime.Revision,
			Status: record.Status, Target: record.Order.Revision, Error: record.Error,
		}
	}
	b.mu.RLock()
	agent, status := snapshot()
	b.mu.RUnlock()
	if r.Method == http.MethodGet {
		isActive := status.Status == "queued" || status.Status == "updating" || status.Status == "restarting"
		if status.Online && status.Supported && !isActive {
			upToDate, targetRev, latestVer := s.resolveAgentUpdateState(agent, true)
			if latestVer != "" {
				status.LatestVersion = latestVer
			}
			if upToDate {
				status.Status = "up_to_date"
				status.Error = ""
				if latestVer != "" {
					status.Target = latestVer
				} else if targetRev != "" {
					status.Target = targetRev
				}
			}
		}
		writeSuccess(w, status)
		return
	}
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "更新请求须使用 JSON")
		return
	}
	if !status.Online || !status.Supported {
		writeError(w, http.StatusConflict, "设备需要在线并且支持远程更新")
		return
	}
	upToDate, targetRev, latestVer := s.resolveAgentUpdateState(agent, true)
	if upToDate {
		status.Status = "up_to_date"
		status.Error = ""
		if latestVer != "" {
			status.LatestVersion = latestVer
			status.Target = latestVer
		} else if targetRev != "" {
			status.Target = targetRev
		}
		writeSuccess(w, status)
		return
	}
	order, err := s.publishedAgentUpdate(agent)
	if err != nil {
		if !s.cfg.AllowGitHubUpdate || !isSupportedUpdatePlatform(agent) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		order = proto.AgentUpdateOrder{Revision: "github:latest"}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	current, status := snapshot()
	if !status.Online || agent != current {
		writeError(w, http.StatusConflict, "设备状态已变化，请重新获取")
		return
	}
	if b.agentUpdates[deviceID].checked(time.Now()).active() {
		writeSuccess(w, status)
		return
	}
	if strings.EqualFold(agent.Revision, order.Revision) {
		status.Status, status.Target, status.Error = "up_to_date", order.Revision, ""
		writeSuccess(w, status)
		return
	}
	order.ID = randomHex(16)
	order.ExpiresAt = time.Now().Add(agentUpdateTimeout)
	record := agentUpdateRecord{Order: order, BootID: agent.BootID, Status: "queued"}
	if b.agentUpdatesErr != nil || b.saveAgentUpdateLocked(deviceID, record) != nil {
		writeError(w, http.StatusInternalServerError, "保存设备更新请求失败")
		return
	}
	status.Status, status.Target, status.Error = record.Status, order.Revision, ""
	writeSuccess(w, status)
}

func (b *Broker) observeAgentUpdateLocked(deviceID string, runtime *proto.AgentRuntimeInfo, acks []proto.ActionACK, canDeliver bool) *proto.AgentUpdateOrder {
	if runtime == nil || runtime.BootID == "" {
		delete(b.agentRuntimes, deviceID)
		return nil
	}
	b.agentRuntimes[deviceID] = *runtime
	if b.agentUpdatesErr != nil {
		return nil
	}
	previous := b.agentUpdates[deviceID]
	record := previous.checked(time.Now())
	if record.active() && runtime.BootID != record.BootID {
		if record.Order.Revision == "github:latest" || runtime.Revision == record.Order.Revision {
			record.Status = "succeeded"
		} else {
			record.Status, record.Error = "failed", "设备重启后未运行目标版本"
		}
	}
	if record.active() {
		for _, ack := range acks {
			if ack.ID != record.Order.ID || ack.Action != proto.AgentUpdateAction {
				continue
			}
			switch strings.ToLower(ack.Status) {
			case "acked":
				record.Status = "restarting"
			case "failed":
				record.Status, record.Error = "failed", ack.Error
			}
		}
	}
	deliver := canDeliver && (record.Status == "queued" || record.Status == "updating")
	if deliver {
		record.Status = "updating"
	}
	if record != previous {
		if err := b.saveAgentUpdateLocked(deviceID, record); err != nil {
			log.Printf("保存 Agent 更新状态失败: %v", err)
			return nil
		}
	}
	if deliver {
		return &record.Order
	}
	return nil
}
