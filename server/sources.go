package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/proto"
	"github.com/pandanrain/airhelm/scripts"
)

func (s *Server) authorizeSourceAccess(w http.ResponseWriter, sess *SessionRecord, requestedDeviceID string) (string, bool, bool) {
	reqDev := strings.TrimSpace(requestedDeviceID)
	if reqDev != "" {
		if !sess.OwnsDevice(reqDev) {
			writeError(w, http.StatusForbidden, "无权访问该设备的数据源插件")
			return "", false, false
		}
		if !sess.IsDeviceOwner(reqDev) {
			writeError(w, http.StatusForbidden, "受限分享会话禁止访问外部数据源插件")
			return "", false, false
		}
	} else if !sess.HasAnyOwnedDevice() {
		writeError(w, http.StatusForbidden, "受限分享会话禁止访问外部数据源插件")
		return "", false, false
	}
	targetDevice, online := s.resolveSourceTargetDevice(sess, reqDev)
	return targetDevice, online, true
}

func (s *Server) resolveSourceTargetDevice(sess *SessionRecord, requestedDeviceID string) (string, bool) {
	reqDev := strings.TrimSpace(requestedDeviceID)
	b := s.broker
	b.mu.RLock()
	defer b.mu.RUnlock()

	if reqDev != "" && sess.IsDeviceOwner(reqDev) {
		online, _, _ := b.deviceStatusLocked(reqDev)
		return reqDev, online
	}
	for _, devID := range sess.DeviceIDs {
		if !sess.IsDeviceOwner(devID) {
			continue
		}
		if online, _, _ := b.deviceStatusLocked(devID); online {
			return devID, true
		}
	}
	for _, devID := range sess.DeviceIDs {
		if sess.IsDeviceOwner(devID) {
			return devID, false
		}
	}
	return "", false
}

func (s *Server) HandleGetSourcePlugins(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}

	targetDevice, online, allowed := s.authorizeSourceAccess(w, sess, r.URL.Query().Get("deviceId"))
	if !allowed {
		return
	}
	b := s.broker
	b.mu.RLock()
	var plugins []proto.SourcePluginDescriptor
	if targetDevice != "" {
		plugins = append([]proto.SourcePluginDescriptor(nil), b.clientSourcePlugins[targetDevice]...)
	}
	b.mu.RUnlock()

	if plugins == nil {
		plugins = []proto.SourcePluginDescriptor{}
	}
	writeSuccess(w, map[string]any{
		"deviceId": targetDevice,
		"online":   online,
		"plugins":  plugins,
	})
}

func (s *Server) dispatchSourceRequest(r *http.Request, targetDevice, action string, payload map[string]any, timeout time.Duration) (proto.SourceQueryResult, bool) {
	reqID := fmt.Sprintf("src-%d", time.Now().UnixNano())
	payload["requestId"] = reqID

	waiter := make(chan proto.SourceQueryResult, 1)
	cmd := &proto.ActionCommand{
		ID:        reqID,
		Action:    action,
		Payload:   payload,
		Status:    "pending",
		CreatedAt: time.Now(),
	}

	b := s.broker
	b.mu.Lock()
	b.sourceWaiters[reqID] = waiter
	b.pendingActions[targetDevice] = append(b.pendingActions[targetDevice], cmd)
	b.actionHistory[cmd.ID] = cmd
	b.mu.Unlock()
	b.NotifyDeviceAction(targetDevice)

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case res := <-waiter:
		return res, true
	case <-timer.C:
		b.mu.Lock()
		delete(b.sourceWaiters, reqID)
		b.mu.Unlock()
		return proto.SourceQueryResult{}, false
	case <-r.Context().Done():
		b.mu.Lock()
		delete(b.sourceWaiters, reqID)
		b.mu.Unlock()
		return proto.SourceQueryResult{}, false
	}
}

func (s *Server) HandleGetSourceItems(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}

	pluginID := strings.TrimSpace(r.URL.Query().Get("pluginId"))
	if pluginID == "" {
		pluginID = strings.TrimSpace(r.URL.Query().Get("plugin"))
	}
	if pluginID == "" {
		writeError(w, http.StatusBadRequest, "missing pluginId")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	rawParams := strings.TrimSpace(r.URL.Query().Get("params"))
	if rawParams != "" && !json.Valid([]byte(rawParams)) {
		writeError(w, http.StatusBadRequest, "invalid params JSON")
		return
	}
	isRefresh := r.URL.Query().Get("refresh") == "1"
	limit := 20
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}

	targetDevice, online, allowed := s.authorizeSourceAccess(w, sess, r.URL.Query().Get("deviceId"))
	if !allowed {
		return
	}
	if targetDevice == "" {
		writeSuccess(w, map[string]any{"pluginId": pluginID, "items": []proto.SourceItem{}, "online": false})
		return
	}

	b := s.broker
	b.mu.RLock()
	var cached []proto.SourceItem
	if byPlugin := b.clientSourceItems[targetDevice]; byPlugin != nil {
		cached = append([]proto.SourceItem(nil), byPlugin[pluginID]...)
	}
	b.mu.RUnlock()

	if online && (isRefresh || query != "" || rawParams != "" || len(cached) == 0) {
		payload := map[string]any{
			"pluginId": pluginID,
			"query":    query,
			"limit":    limit,
		}
		if rawParams != "" {
			payload["params"] = json.RawMessage(rawParams)
		}
		res, got := s.dispatchSourceRequest(r, targetDevice, "refresh_source", payload, 12*time.Second)
		if got {
			if res.Error != "" {
				writeError(w, http.StatusBadGateway, res.Error)
				return
			}
			items := res.Items
			if items == nil {
				items = []proto.SourceItem{}
			}
			resp := map[string]any{
				"deviceId": targetDevice,
				"pluginId": pluginID,
				"query":    query,
				"items":    items,
				"online":   true,
			}
			if len(res.Meta) > 0 {
				resp["meta"] = res.Meta
			}
			writeSuccess(w, resp)
			return
		}
	}

	if cached == nil {
		cached = []proto.SourceItem{}
	}
	writeSuccess(w, map[string]any{
		"deviceId": targetDevice,
		"pluginId": pluginID,
		"query":    query,
		"items":    cached,
		"online":   online,
		"cached":   true,
	})
}

func (s *Server) HandleGetSourceDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}

	pluginID := strings.TrimSpace(r.URL.Query().Get("pluginId"))
	if pluginID == "" {
		pluginID = strings.TrimSpace(r.URL.Query().Get("plugin"))
	}
	itemID := strings.TrimSpace(r.URL.Query().Get("id"))
	if pluginID == "" || itemID == "" {
		writeError(w, http.StatusBadRequest, "missing pluginId or id")
		return
	}

	targetDevice, online, allowed := s.authorizeSourceAccess(w, sess, r.URL.Query().Get("deviceId"))
	if !allowed {
		return
	}
	if targetDevice == "" || !online {
		writeError(w, http.StatusServiceUnavailable, "target device is offline")
		return
	}

	res, got := s.dispatchSourceRequest(r, targetDevice, "fetch_source_detail", map[string]any{
		"pluginId": pluginID,
		"id":       itemID,
	}, 12*time.Second)
	if !got {
		writeError(w, http.StatusGatewayTimeout, "timed out waiting for source plugin detail")
		return
	}
	if res.Error != "" {
		writeError(w, http.StatusBadGateway, res.Error)
		return
	}
	if res.Item == nil {
		writeError(w, http.StatusNotFound, "source item not found")
		return
	}
	writeSuccess(w, map[string]any{
		"deviceId": targetDevice,
		"pluginId": pluginID,
		"item":     res.Item,
	})
}

func (s *Server) HandleGetSourceUI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}

	pluginID := strings.TrimSpace(r.URL.Query().Get("pluginId"))
	if pluginID == "" {
		pluginID = strings.TrimSpace(r.URL.Query().Get("plugin"))
	}
	if pluginID == "" {
		writeError(w, http.StatusBadRequest, "missing pluginId")
		return
	}

	targetDevice, online, allowed := s.authorizeSourceAccess(w, sess, r.URL.Query().Get("deviceId"))
	if !allowed {
		return
	}
	if targetDevice == "" || !online {
		writeError(w, http.StatusServiceUnavailable, "target device is offline")
		return
	}

	res, got := s.dispatchSourceRequest(r, targetDevice, "fetch_source_ui", map[string]any{
		"pluginId": pluginID,
	}, 10*time.Second)
	if !got {
		writeError(w, http.StatusGatewayTimeout, "timed out waiting for source plugin ui")
		return
	}
	if res.Error != "" {
		writeError(w, http.StatusBadGateway, res.Error)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeSuccess(w, map[string]any{
		"deviceId": targetDevice,
		"pluginId": pluginID,
		"html":     res.HTML,
		"hash":     res.Hash,
	})
}

func (s *Server) HandleAirhelmBinary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	osName := r.URL.Query().Get("os")
	archName := r.URL.Query().Get("arch")

	p := strings.TrimPrefix(r.URL.Path, "/downloads/")
	p = strings.TrimPrefix(p, "bin/")
	if strings.HasPrefix(p, "airhelm-") {
		parts := strings.Split(strings.TrimPrefix(p, "airhelm-"), "-")
		if len(parts) >= 2 {
			osName = parts[0]
			archName = parts[1]
		}
	}
	if osName == "" {
		osName = "darwin"
	}
	if archName == "" {
		archName = "arm64"
	}
	osName = strings.ToLower(strings.TrimSpace(osName))
	archName = strings.ToLower(strings.TrimSpace(archName))
	switch osName {
	case "darwin", "linux":
	default:
		writeError(w, http.StatusBadRequest, "unsupported os parameter")
		return
	}
	switch archName {
	case "amd64", "arm64":
	default:
		writeError(w, http.StatusBadRequest, "unsupported arch parameter")
		return
	}

	targetFile := fmt.Sprintf("airhelm-%s-%s", osName, archName)
	type candidateSpec struct {
		baseDir string
		relPath string
	}
	candidates := []candidateSpec{
		{s.cfg.BinDir, filepath.Join("dist", targetFile)},
		{s.cfg.BinDir, targetFile},
		{"bin", filepath.Join("dist", targetFile)},
		{"bin", targetFile},
		{"/app/bin/dist", targetFile},
		{s.cfg.BinDir, "airhelm"},
		{"bin", "airhelm"},
	}
	for _, spec := range candidates {
		if strings.TrimSpace(spec.baseDir) == "" {
			continue
		}
		absBase, err := filepath.Abs(spec.baseDir)
		if err != nil {
			continue
		}
		cand, err := filepath.Abs(filepath.Join(absBase, spec.relPath))
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(absBase, cand)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			continue
		}
		if data, err := os.ReadFile(cand); err == nil && len(data) > 0 {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", targetFile))
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_, _ = w.Write(data)
			}
			return
		}
	}
	writeError(w, http.StatusNotFound, fmt.Sprintf("预编译产物 %s 尚未发布，请先构建对应二进制", targetFile))
}

func sanitizeInstallOrigin(r *http.Request) string {
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(r.Host)
	}
	if idx := strings.IndexByte(host, ','); idx >= 0 {
		host = strings.TrimSpace(host[:idx])
	}
	if host == "" || len(host) > 253 {
		return ""
	}
	for _, c := range host {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '-' || c == ':' || c == '[' || c == ']') {
			return ""
		}
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	switch strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))) {
	case "https":
		scheme = "https"
	case "http":
		scheme = "http"
	}
	return scheme + "://" + host
}

// HandleInstallScript 输出一键安装脚本，下载源仍直连 GitHub Releases，并预填当前中继服务地址
func (s *Server) HandleInstallScript(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	body := scripts.InstallScript
	if origin := sanitizeInstallOrigin(r); origin != "" {
		body = strings.Replace(body, `DEFAULT_SERVER="${AIRHELM_SERVER:-}"`, fmt.Sprintf(`DEFAULT_SERVER="${AIRHELM_SERVER:-%s}"`, origin), 1)
	}
	body = strings.Replace(body, `DEFAULT_ENROLL_MODE="${AIRHELM_ENROLL_MODE:-}"`, fmt.Sprintf(`DEFAULT_ENROLL_MODE="${AIRHELM_ENROLL_MODE:-%s}"`, s.currentEnrollMode()), 1)
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(body))
	}
}

// RegisterRoutes 在指定的 ServeMux 上挂载全部 Agent 控制台、配对与内置管理路由
func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	s.RegisterCoreRoutes(mux)
	s.RegisterAdminRoutes(mux)
}

// RegisterCoreRoutes 仅挂载非管理类的核心 Agent/Session/Room/Asset 路由
func (s *Server) RegisterCoreRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/install.sh", withLocale(s.HandleInstallScript))
	mux.HandleFunc("/downloads/airhelm", withLocale(s.HandleAirhelmBinary))
	for _, platform := range []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"} {
		mux.HandleFunc("/downloads/airhelm-"+platform, withLocale(s.HandleAirhelmBinary))
	}

	mux.HandleFunc("/api/agent/session", withLocale(s.HandleGetSession))
	mux.HandleFunc("/api/agent/session/logout", withLocale(s.HandleLogoutSession))
	mux.HandleFunc("/api/agent/prefs", withLocale(s.HandleSessionPrefs))
	mux.HandleFunc("/api/agent/push/vapid-public-key", withLocale(s.HandleGetPushVapidPublicKey))
	mux.HandleFunc("/api/agent/push/subscribe", withLocale(s.HandlePostPushSubscribe))
	mux.HandleFunc("/api/agent/push/unsubscribe", withLocale(s.HandlePostPushUnsubscribe))
	mux.HandleFunc("/api/agent/push/test", withLocale(s.HandlePostPushTest))
	mux.HandleFunc("/api/agent/pair/start", withLocale(s.HandlePairStart))
	mux.HandleFunc("/api/agent/pair/sync/start", withLocale(s.HandlePairSyncStart))
	mux.HandleFunc("/api/agent/pair/info", withLocale(s.HandlePairInfo))
	mux.HandleFunc("/api/agent/pair/confirm", withLocale(s.HandlePairConfirm))
	mux.HandleFunc("/api/agent/pair/status", withLocale(s.HandlePairStatus))
	mux.HandleFunc("/api/agent/pair/list", withLocale(s.HandlePairList))
	mux.HandleFunc("/api/agent/pair/revoke", withLocale(s.HandlePairRevoke))
	mux.HandleFunc("/api/agent/pair/grant", withLocale(s.HandlePairGrant))
	mux.HandleFunc("/api/agent/pair/rename", withLocale(s.HandlePairRename))
	mux.HandleFunc("/api/agent/devices/update", withLocale(s.HandleAgentUpdate))

	mux.HandleFunc("/api/agent/status", withLocale(s.HandleGetStatus))
	mux.HandleFunc("/api/agent/events", withLocale(s.HandleHomeSSE))
	mux.HandleFunc("/api/agent/actions/stream", withLocale(s.HandleDeviceActionsSSE))
	mux.HandleFunc("/api/agent/claim", withLocale(s.HandlePostClaim))
	mux.HandleFunc("/api/agent/heartbeat", withLocale(s.HandleHeartbeat))
	mux.HandleFunc("/api/agent/tasks", withLocale(s.HandleGetTasks))
	mux.HandleFunc("/api/agent/tasks/detail", withLocale(s.HandleGetTaskDetail))
	mux.HandleFunc("/api/agent/tasks/stream", withLocale(s.HandleTaskSSE))
	mux.HandleFunc("/api/agent/tasks/detail/stream", withLocale(s.HandleTaskSSE))
	mux.HandleFunc("/api/agent/tasks/action", withLocale(s.HandlePostTaskAction))
	mux.HandleFunc("/api/agent/tasks/delete", withLocale(s.HandleDeleteTask))
	mux.HandleFunc("/api/agent/projects", withLocale(s.HandleProjects))
	mux.HandleFunc("/api/agent/projects/init", withLocale(s.HandleInitProject))
	mux.HandleFunc("/api/agent/projects/browse", withLocale(s.HandleBrowseDirs))
	mux.HandleFunc("/api/agent/config", withLocale(s.HandleDeviceConfig))
	mux.HandleFunc("/api/agent/worktrees", withLocale(s.HandleGetWorktrees))
	mux.HandleFunc("/api/agent/worktrees/prune", withLocale(s.HandlePruneWorktrees))
	mux.HandleFunc("/api/agent/stats/weekly", withLocale(s.HandleGetWeeklyStats))
	mux.HandleFunc("/api/agent/engines", withLocale(s.HandleGetEngines))
	mux.HandleFunc("/api/agent/sources/plugins", withLocale(s.HandleGetSourcePlugins))
	mux.HandleFunc("/api/agent/sources/items", withLocale(s.HandleGetSourceItems))
	mux.HandleFunc("/api/agent/sources/detail", withLocale(s.HandleGetSourceDetail))
	mux.HandleFunc("/api/agent/sources/ui", withLocale(s.HandleGetSourceUI))
	mux.HandleFunc("/api/agent/doctor", withLocale(s.HandleGetDoctor))
	mux.HandleFunc("/api/agent/doctor/refresh", withLocale(s.HandlePostDoctorRefresh))
	mux.HandleFunc("/api/agent/assets/presign", withLocale(s.HandlePostAssetPresign))
	mux.HandleFunc("/api/agent/assets/upload", withLocale(s.HandlePostAssetUpload))
	mux.HandleFunc("/api/agent/assets/view", withLocale(s.HandleGetAssetView))
	mux.HandleFunc("/api/agent/assets/delete", withLocale(s.HandleDeleteTaskAssets))

	mux.HandleFunc("/api/agent/rooms", withLocale(s.HandleRooms))
	mux.HandleFunc("/api/agent/rooms/join", withLocale(s.HandleRoomJoin))
	mux.HandleFunc("/api/agent/rooms/detail", withLocale(s.HandleRoomDetail))
	mux.HandleFunc("/api/agent/rooms/stream", withLocale(s.HandleRoomSSE))
	mux.HandleFunc("/api/agent/rooms/agents", withLocale(s.HandleRoomAgents))
	mux.HandleFunc("/api/agent/rooms/messages", withLocale(s.HandleRoomMessages))
	mux.HandleFunc("/api/agent/rooms/leave", withLocale(s.HandleRoomLeave))
	mux.HandleFunc("/api/agent/rooms/dissolve", withLocale(s.HandleRoomDissolve))
	mux.HandleFunc("/api/agent/rooms/callback", withLocale(s.HandleRoomCallback))
}

// RegisterAdminRoutes 挂载基础的开源管理员路由
func (s *Server) RegisterAdminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/agent/admin/enroll-tokens", withLocale(s.HandleAdminEnrollTokens))
	mux.HandleFunc("/api/agent/admin/devices", withLocale(s.HandleAdminDevices))
	mux.HandleFunc("/api/agent/admin/devices/revoke", withLocale(s.HandleAdminRevokeDevice))
}
