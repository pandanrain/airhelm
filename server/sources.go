package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

const defaultZentaoBugDays = 7

func (s *Server) HandleGetZentaoBugs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}

	isRefresh := r.URL.Query().Get("refresh") == "1"
	days := parseZentaoDaysParam(r.URL.Query().Get("days"))

	b := s.broker
	b.mu.RLock()
	targetDevice := ""
	var cachedBugs []proto.ZentaoBugItem
	for _, devID := range sess.DeviceIDs {
		if lastTime, ok := b.lastHeartbeat[devID]; ok && time.Since(lastTime) < 35*time.Second {
			targetDevice = devID
			cachedBugs = b.clientZentaoBugs[devID]
			break
		}
	}
	b.mu.RUnlock()

	if isRefresh || len(cachedBugs) == 0 {
		if s.cfg.SourceProvider != nil {
			if freshBugs, err := s.cfg.SourceProvider.FetchAssignedZentaoBugs(); err == nil {
				cachedBugs = freshBugs
				if targetDevice != "" {
					b.mu.Lock()
					b.clientZentaoBugs[targetDevice] = freshBugs
					b.mu.Unlock()
				}
			}
		}
		if targetDevice != "" {
			b.mu.Lock()
			refreshCmd := &proto.ActionCommand{
				ID:        fmt.Sprintf("act-refresh-zt-%d", time.Now().UnixNano()),
				Action:    "refresh_zentao",
				Status:    "pending",
				CreatedAt: time.Now(),
			}
			b.pendingActions[targetDevice] = append(b.pendingActions[targetDevice], refreshCmd)
			b.NotifyDeviceAction(targetDevice)
			b.mu.Unlock()
		}
	}

	if targetDevice == "" && len(cachedBugs) == 0 {
		writeSuccess(w, map[string]any{
			"bugs":       []proto.ZentaoBugItem{},
			"count":      0,
			"totalCount": 0,
			"days":       days,
			"source":     "client_cache",
			"message":    "当前已绑定设备未上报禅道待办缺陷",
		})
		return
	}

	filteredBugs := filterZentaoBugsByDays(cachedBugs, days, time.Now())
	if filteredBugs == nil {
		filteredBugs = []proto.ZentaoBugItem{}
	}
	writeSuccess(w, map[string]any{
		"bugs":       filteredBugs,
		"count":      len(filteredBugs),
		"totalCount": len(cachedBugs),
		"days":       days,
		"source":     "client_cache",
	})
}

func parseZentaoDaysParam(raw string) int {
	val := strings.TrimSpace(strings.ToLower(raw))
	if val == "" {
		return defaultZentaoBugDays
	}
	if val == "all" || val == "0" {
		return 0
	}
	n, err := strconv.Atoi(val)
	if err != nil || n < 0 {
		return defaultZentaoBugDays
	}
	return n
}

func parseZentaoAssignedTime(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "0000-00-00") {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func filterZentaoBugsByDays(bugs []proto.ZentaoBugItem, days int, now time.Time) []proto.ZentaoBugItem {
	if days <= 0 || len(bugs) == 0 {
		return bugs
	}
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)
	filtered := make([]proto.ZentaoBugItem, 0, len(bugs))
	for _, bug := range bugs {
		t, ok := parseZentaoAssignedTime(bug.AssignedDate)
		if !ok || !t.Before(cutoff) {
			filtered = append(filtered, bug)
		}
	}
	return filtered
}

func (s *Server) HandleGetZentaoBugDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	idStr := r.URL.Query().Get("id")
	bugID, err := strconv.Atoi(idStr)
	if err != nil || bugID <= 0 {
		writeError(w, http.StatusBadRequest, "无效的 bug id")
		return
	}

	s.broker.mu.RLock()
	for _, devID := range sess.DeviceIDs {
		for _, bug := range s.broker.clientZentaoBugs[devID] {
			if bug.ID == bugID {
				s.broker.mu.RUnlock()
				writeSuccess(w, bug)
				return
			}
		}
	}
	s.broker.mu.RUnlock()

	if s.cfg.SourceProvider != nil {
		bug, err := s.cfg.SourceProvider.FetchZentaoBugDetail(bugID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeSuccess(w, bug)
		return
	}
	writeError(w, http.StatusNotFound, "未在已绑定设备缓存中找到该 Bug 详情")
}

func (s *Server) HandleGetFeishuMessages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}

	chatID := strings.TrimSpace(r.URL.Query().Get("chat_id"))
	targetUser := strings.TrimSpace(r.URL.Query().Get("user"))
	limit := 5
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 {
		limit = l
	}

	var providerErr error
	if s.cfg.SourceProvider != nil {
		topics, chatName, allowedChats, err := s.cfg.SourceProvider.FetchFeishuTopics(chatID, limit, targetUser)
		if err == nil {
			if topics == nil {
				topics = []proto.FeishuIssueTopic{}
			}
			msgs := make([]proto.FeishuMentionItem, 0, len(topics))
			for _, t := range topics {
				msgs = append(msgs, proto.FeishuMentionItem{
					MessageID:   t.AnchorMsgID,
					ChatID:      t.ChatID,
					SenderName:  t.SenderName,
					SenderID:    t.SenderID,
					CreateTime:  t.CreateTime,
					Content:     t.Summary,
					MsgType:     "topic",
					Mentions:    t.Mentions,
					Attachments: t.Attachments,
				})
			}
			writeSuccess(w, map[string]any{
				"topics":       topics,
				"messages":     msgs,
				"chatId":       chatID,
				"chatName":     chatName,
				"allowedChats": allowedChats,
				"targetUser":   targetUser,
			})
			return
		}
		providerErr = err
	}

	s.broker.mu.RLock()
	msgs := make([]proto.FeishuMentionItem, 0)
	for _, devID := range sess.DeviceIDs {
		for _, item := range s.broker.clientFeishuMentions[devID] {
			if chatID == "" || item.ChatID == chatID {
				msgs = append(msgs, item)
			}
		}
	}
	s.broker.mu.RUnlock()
	if len(msgs) == 0 && providerErr != nil {
		writeError(w, http.StatusInternalServerError, providerErr.Error())
		return
	}
	if limit > 0 && len(msgs) > limit {
		msgs = msgs[:limit]
	}
	writeSuccess(w, map[string]any{
		"topics":       []proto.FeishuIssueTopic{},
		"messages":     msgs,
		"chatId":       chatID,
		"allowedChats": []string{},
		"targetUser":   targetUser,
	})
}

func (s *Server) HandleGovAgentBinary(w http.ResponseWriter, r *http.Request) {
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

	targetFile := fmt.Sprintf("airhelm-%s-%s", osName, archName)
	candidates := []string{
		filepath.Join(s.cfg.BinDir, "dist", targetFile),
		filepath.Join(s.cfg.BinDir, targetFile),
		filepath.Join("bin", "dist", targetFile),
		filepath.Join("bin", targetFile),
		filepath.Join("/governance/bin/dist", targetFile),
		filepath.Join(s.cfg.BinDir, "airhelm"),
		filepath.Join("bin", "airhelm"),
	}
	for _, cand := range candidates {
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

// RegisterRoutes 在指定的 ServeMux 上挂载全部 Agent 控制台与配对路由
func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/downloads/airhelm", s.HandleGovAgentBinary)
	for _, platform := range []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"} {
		mux.HandleFunc("/downloads/airhelm-"+platform, s.HandleGovAgentBinary)
	}

	mux.HandleFunc("/api/agent/session", s.HandleGetSession)
	mux.HandleFunc("/api/agent/session/logout", s.HandleLogoutSession)
	mux.HandleFunc("/api/agent/prefs", s.HandleSessionPrefs)
	mux.HandleFunc("/api/agent/pair/start", s.HandlePairStart)
	mux.HandleFunc("/api/agent/pair/sync/start", s.HandlePairSyncStart)
	mux.HandleFunc("/api/agent/pair/info", s.HandlePairInfo)
	mux.HandleFunc("/api/agent/pair/confirm", s.HandlePairConfirm)
	mux.HandleFunc("/api/agent/pair/status", s.HandlePairStatus)
	mux.HandleFunc("/api/agent/pair/list", s.HandlePairList)
	mux.HandleFunc("/api/agent/pair/revoke", s.HandlePairRevoke)
	mux.HandleFunc("/api/agent/pair/rename", s.HandlePairRename)
	mux.HandleFunc("/api/agent/devices/update", s.HandleAgentUpdate)

	mux.HandleFunc("/api/agent/status", s.HandleGetStatus)
	mux.HandleFunc("/api/agent/events", s.HandleHomeSSE)
	mux.HandleFunc("/api/agent/actions/stream", s.HandleDeviceActionsSSE)
	mux.HandleFunc("/api/agent/claim", s.HandlePostClaim)
	mux.HandleFunc("/api/agent/heartbeat", s.HandleHeartbeat)
	mux.HandleFunc("/api/agent/tasks", s.HandleGetTasks)
	mux.HandleFunc("/api/agent/tasks/detail", s.HandleGetTaskDetail)
	mux.HandleFunc("/api/agent/tasks/stream", s.HandleTaskSSE)
	mux.HandleFunc("/api/agent/tasks/detail/stream", s.HandleTaskSSE)
	mux.HandleFunc("/api/agent/tasks/action", s.HandlePostTaskAction)
	mux.HandleFunc("/api/agent/tasks/delete", s.HandleDeleteTask)
	mux.HandleFunc("/api/agent/projects", s.HandleProjects)
	mux.HandleFunc("/api/agent/engines", s.HandleGetEngines)
	mux.HandleFunc("/api/agent/sources/zentao/bugs", s.HandleGetZentaoBugs)
	mux.HandleFunc("/api/agent/sources/zentao/bug", s.HandleGetZentaoBugDetail)
	mux.HandleFunc("/api/agent/sources/feishu/messages", s.HandleGetFeishuMessages)
	mux.HandleFunc("/api/agent/doctor", s.HandleGetDoctor)
	mux.HandleFunc("/api/agent/doctor/refresh", s.HandlePostDoctorRefresh)
	mux.HandleFunc("/api/agent/assets/presign", s.HandlePostAssetPresign)
	mux.HandleFunc("/api/agent/assets/upload", s.HandlePostAssetUpload)
	mux.HandleFunc("/api/agent/assets/view", s.HandleGetAssetView)
	mux.HandleFunc("/api/agent/assets/delete", s.HandleDeleteTaskAssets)
}
