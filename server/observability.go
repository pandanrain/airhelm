package server

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func (s *Server) resolveOwnerOnlineDevice(w http.ResponseWriter, sess *SessionRecord, reqDev string, forbiddenMsg, offlineMsg string) (string, bool) {
	reqDev = strings.TrimSpace(reqDev)
	if reqDev != "" {
		if !sess.OwnsDevice(reqDev) {
			writeError(w, http.StatusNotFound, "设备未绑定")
			return "", false
		}
		if !sess.IsDeviceOwner(reqDev) {
			writeError(w, http.StatusForbidden, forbiddenMsg)
			return "", false
		}
	} else if !sess.HasAnyOwnedDevice() {
		writeError(w, http.StatusForbidden, forbiddenMsg)
		return "", false
	}

	b := s.broker
	b.mu.RLock()
	defer b.mu.RUnlock()
	if reqDev != "" {
		if online, _, _ := b.deviceStatusLocked(reqDev); online {
			return reqDev, true
		}
		writeError(w, http.StatusServiceUnavailable, offlineMsg)
		return "", false
	}
	for _, devID := range sess.ActiveDeviceIDs() {
		if !sess.IsDeviceOwner(devID) {
			continue
		}
		if online, _, _ := b.deviceStatusLocked(devID); online {
			return devID, true
		}
	}
	writeError(w, http.StatusServiceUnavailable, offlineMsg)
	return "", false
}

func (s *Server) HandleGetWorktrees(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	targetDevice, ok := s.resolveOwnerOnlineDevice(
		w, sess, r.URL.Query().Get("deviceId"),
		"受限分享会话无权查看本机 Worktree 列表",
		"目标设备当前离线，无法读取本地 Worktree 列表",
	)
	if !ok {
		return
	}

	b := s.broker
	waiter := make(chan proto.ActionACK, 1)
	cmd := &proto.ActionCommand{
		ID:        fmt.Sprintf("act-wt-list-%d", time.Now().UnixNano()),
		Action:    "list_worktrees",
		Status:    "pending",
		CreatedAt: time.Now(),
	}
	b.mu.Lock()
	b.actionWaiters[cmd.ID] = waiter
	b.pendingActions[targetDevice] = append(b.pendingActions[targetDevice], cmd)
	b.actionHistory[cmd.ID] = cmd
	b.mu.Unlock()
	b.NotifyDeviceAction(targetDevice)

	cleanupWaiter := func() {
		b.mu.Lock()
		delete(b.actionWaiters, cmd.ID)
		b.mu.Unlock()
	}

	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()

	select {
	case ack := <-waiter:
		if strings.EqualFold(ack.Status, "failed") {
			msg := strings.TrimSpace(ack.Error)
			if msg == "" {
				msg = "读取本地 Worktree 列表失败"
			}
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		if len(ack.Result) == 0 {
			writeError(w, http.StatusNotImplemented, "目标设备的 airhelm 版本暂不支持 Worktree 可视化管理，请升级并重启本机 airhelm 后重试")
			return
		}
		var resp proto.WorktreesResponse
		if err := json.Unmarshal(ack.Result, &resp); err != nil {
			writeError(w, http.StatusInternalServerError, "解析 Worktree 列表失败")
			return
		}
		if resp.DeviceID == "" {
			resp.DeviceID = targetDevice
		}
		if resp.Items == nil {
			resp.Items = []proto.WorktreeItem{}
		}
		writeSuccess(w, resp)
	case <-timer.C:
		cleanupWaiter()
		writeError(w, http.StatusGatewayTimeout, "等待本地设备响应超时，请稍后重试")
	case <-r.Context().Done():
		cleanupWaiter()
	}
}

func (s *Server) HandlePruneWorktrees(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}

	var req struct {
		DeviceID   string `json:"deviceId,omitempty"`
		Mode       string `json:"mode,omitempty"`
		Path       string `json:"path,omitempty"`
		ForceDirty bool   `json:"forceDirty,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req)
	}
	reqDev := strings.TrimSpace(r.URL.Query().Get("deviceId"))
	if reqDev == "" {
		reqDev = strings.TrimSpace(req.DeviceID)
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "idle"
	}
	if mode != "idle" && mode != "path" {
		writeError(w, http.StatusBadRequest, "不支持的清理模式")
		return
	}
	if mode == "path" && strings.TrimSpace(req.Path) == "" {
		writeError(w, http.StatusBadRequest, "缺少目标 worktree 路径")
		return
	}

	targetDevice, ok := s.resolveOwnerOnlineDevice(
		w, sess, reqDev,
		"受限分享会话无权清理本机 Worktree",
		"目标设备当前离线，无法清理本地 Worktree",
	)
	if !ok {
		return
	}

	b := s.broker
	waiter := make(chan proto.ActionACK, 1)
	cmd := &proto.ActionCommand{
		ID:     fmt.Sprintf("act-wt-prune-%d", time.Now().UnixNano()),
		Action: "prune_worktrees",
		Payload: map[string]any{
			"mode":       mode,
			"path":       strings.TrimSpace(req.Path),
			"forceDirty": req.ForceDirty,
		},
		Status:    "pending",
		CreatedAt: time.Now(),
	}
	b.mu.Lock()
	b.actionWaiters[cmd.ID] = waiter
	b.pendingActions[targetDevice] = append(b.pendingActions[targetDevice], cmd)
	b.actionHistory[cmd.ID] = cmd
	b.mu.Unlock()
	b.NotifyDeviceAction(targetDevice)

	cleanupWaiter := func() {
		b.mu.Lock()
		delete(b.actionWaiters, cmd.ID)
		b.mu.Unlock()
	}

	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()

	select {
	case ack := <-waiter:
		if strings.EqualFold(ack.Status, "failed") {
			msg := strings.TrimSpace(ack.Error)
			if msg == "" {
				msg = "清理本地 Worktree 失败"
			}
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		if len(ack.Result) == 0 {
			writeError(w, http.StatusNotImplemented, "目标设备的 airhelm 版本暂不支持远程清理 Worktree，请升级并重启本机 airhelm 后重试")
			return
		}
		var res proto.PruneWorktreesResult
		if err := json.Unmarshal(ack.Result, &res); err != nil {
			writeError(w, http.StatusInternalServerError, "解析 Worktree 清理结果失败")
			return
		}
		if res.Snapshot != nil {
			if res.Snapshot.DeviceID == "" {
				res.Snapshot.DeviceID = targetDevice
			}
			if res.Snapshot.Items == nil {
				res.Snapshot.Items = []proto.WorktreeItem{}
			}
		}
		writeSuccess(w, res)
	case <-timer.C:
		cleanupWaiter()
		writeError(w, http.StatusGatewayTimeout, "等待本地设备清理 Worktree 超时，请稍后刷新查看")
	case <-r.Context().Done():
		cleanupWaiter()
	}
}

func (s *Server) HandleGetWeeklyStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	deviceID := strings.TrimSpace(r.URL.Query().Get("deviceId"))
	deviceIDs, ok := boundDeviceIDs(w, sess, deviceID)
	if !ok {
		return
	}

	days := 7
	if rawDays := strings.TrimSpace(r.URL.Query().Get("days")); rawDays != "" {
		if parsed, err := strconv.Atoi(rawDays); err == nil && parsed > 0 {
			days = parsed
		}
	}
	if days > 90 {
		days = 90
	}

	now := time.Now()
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)

	byEngineMap := make(map[string]*proto.WeeklyStatsBucket)
	byProjectMap := make(map[string]*proto.WeeklyStatsBucket)
	getBucket := func(m map[string]*proto.WeeklyStatsBucket, key, label string) *proto.WeeklyStatsBucket {
		b, exists := m[key]
		if !exists {
			b = &proto.WeeklyStatsBucket{Key: key, Label: label}
			m[key] = b
		}
		return b
	}

	resp := proto.WeeklyStatsResponse{
		DeviceID:      deviceID,
		Days:          days,
		FromTimestamp: cutoff.Unix(),
		ToTimestamp:   now.Unix(),
		ByEngine:      []proto.WeeklyStatsBucket{},
		ByProject:     []proto.WeeklyStatsBucket{},
	}

	b := s.broker
	b.mu.RLock()
	seenTaskIDs := make(map[string]bool)
	for _, devID := range deviceIDs {
		for _, t := range b.clientTasks[devID] {
			if t == nil || t.ID == "" {
				continue
			}
			if !sess.RepoAllowed(devID, t.RepoName) {
				continue
			}
			if seenTaskIDs[t.ID] {
				continue
			}

			taskTime := t.UpdatedAt
			if taskTime.IsZero() {
				taskTime = t.CreatedAt
			}
			hasRecentMsg := false
			for _, msg := range t.ChatHistory {
				if !msg.CreatedAt.IsZero() && !msg.CreatedAt.Before(cutoff) {
					hasRecentMsg = true
					break
				}
			}
			if !hasRecentMsg && (taskTime.IsZero() || taskTime.Before(cutoff)) {
				continue
			}
			seenTaskIDs[t.ID] = true

			var (
				taskTurns      int
				taskDurSec     float64
				taskInput      int
				taskOutput     int
				taskCacheRead  int
				taskTotalToken int
				taskCostUSD    float64
			)

			for _, msg := range t.ChatHistory {
				if !msg.CreatedAt.IsZero() && msg.CreatedAt.Before(cutoff) {
					continue
				}
				if msg.Role == "assistant" {
					taskTurns++
					if msg.EndedAt != nil && !msg.CreatedAt.IsZero() && msg.EndedAt.After(msg.CreatedAt) {
						d := msg.EndedAt.Sub(msg.CreatedAt).Seconds()
						if d > 0 && d <= 3600 {
							taskDurSec += d
						}
					}
				}
				if msg.Usage != nil {
					in := max(0, msg.Usage.InputTokens)
					out := max(0, msg.Usage.OutputTokens)
					cache := max(0, msg.Usage.CacheReadTokens)
					tot := max(0, msg.Usage.TotalTokens)
					if tot == 0 {
						tot = in + out + cache
					}
					taskInput += in
					taskOutput += out
					taskCacheRead += cache
					taskTotalToken += tot
					if msg.Usage.CostUSD > 0 {
						taskCostUSD += msg.Usage.CostUSD
					}
				}
			}

			// Fallback when ChatHistory was omitted or lacked per-turn end timestamps
			if taskTurns == 0 {
				taskTurns = 1
			}
			if taskDurSec == 0 && !t.CreatedAt.IsZero() && !t.UpdatedAt.IsZero() && t.UpdatedAt.After(t.CreatedAt) {
				d := t.UpdatedAt.Sub(t.CreatedAt).Seconds()
				if d > 0 && d <= 3600 {
					taskDurSec = d
				}
			}

			engineKey := proto.ResolveEngine(t.ID, t.Engine)
			if engineKey == "" {
				engineKey = "unknown"
			}
			projKey := strings.TrimSpace(t.RepoName)
			projLabel := projKey
			if projKey == "" {
				projKey = "_unassigned"
				projLabel = ""
			}

			addTo := func(bucket *proto.WeeklyStatsBucket) {
				bucket.Tasks++
				bucket.Turns += taskTurns
				bucket.DurationSec += taskDurSec
				bucket.InputTokens += taskInput
				bucket.OutputTokens += taskOutput
				bucket.CacheReadTokens += taskCacheRead
				bucket.TotalTokens += taskTotalToken
				bucket.CostUSD += taskCostUSD
			}

			addTo(getBucket(byEngineMap, engineKey, engineKey))
			addTo(getBucket(byProjectMap, projKey, projLabel))

			resp.TotalTasks++
			resp.TotalTurns += taskTurns
			resp.TotalDurationSec += taskDurSec
			resp.TotalInputTokens += taskInput
			resp.TotalOutputTokens += taskOutput
			resp.TotalCacheReadTokens += taskCacheRead
			resp.TotalTokens += taskTotalToken
			resp.TotalCostUSD += taskCostUSD
		}
	}
	b.mu.RUnlock()

	roundBucket := func(b *proto.WeeklyStatsBucket) proto.WeeklyStatsBucket {
		cp := *b
		cp.DurationSec = math.Round(cp.DurationSec*10) / 10
		cp.CostUSD = math.Round(cp.CostUSD*10000) / 10000
		return cp
	}
	sortBuckets := func(list []proto.WeeklyStatsBucket) {
		slices.SortFunc(list, func(a, b proto.WeeklyStatsBucket) int {
			if a.TotalTokens != b.TotalTokens {
				if a.TotalTokens > b.TotalTokens {
					return -1
				}
				return 1
			}
			if a.DurationSec != b.DurationSec {
				if a.DurationSec > b.DurationSec {
					return -1
				}
				return 1
			}
			if a.Tasks != b.Tasks {
				if a.Tasks > b.Tasks {
					return -1
				}
				return 1
			}
			return strings.Compare(a.Key, b.Key)
		})
	}

	for _, bkt := range byEngineMap {
		resp.ByEngine = append(resp.ByEngine, roundBucket(bkt))
	}
	for _, bkt := range byProjectMap {
		resp.ByProject = append(resp.ByProject, roundBucket(bkt))
	}
	sortBuckets(resp.ByEngine)
	sortBuckets(resp.ByProject)

	resp.TotalDurationSec = math.Round(resp.TotalDurationSec*10) / 10
	resp.TotalCostUSD = math.Round(resp.TotalCostUSD*10000) / 10000

	writeSuccess(w, resp)
}
