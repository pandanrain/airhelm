package server

import (
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/pandanrain/airhelm/proto"
)

type ActionReq struct {
	Action  string         `json:"action"`
	Payload map[string]any `json:"payload"`
}

type ClaimReq struct {
	DeviceID     string `json:"deviceId,omitempty"`
	TaskID       string `json:"taskId,omitempty"`
	Input        string `json:"input"`
	Agent        string `json:"agent"`
	Model        string `json:"model,omitempty"`
	Repo         string `json:"repo"`
	Env          string `json:"env,omitempty"`
	ApprovalMode string `json:"approvalMode,omitempty"`
	Attachments  []any  `json:"attachments,omitempty"`
}

type ProjectReq struct {
	Project string `json:"project"`
	Action  string `json:"action"`
}

// ============================================================================
// 1. 设备配对与会话管理接口 (完全脱离治理账号体系)
// ============================================================================

func (s *Server) enrichSessionDevices(devices []proto.PairedDeviceInfo) []proto.PairedDeviceInfo {
	if len(devices) == 0 {
		return devices
	}
	b := s.broker
	now := time.Now()
	targetRevByPlatform := make(map[string]string)

	b.mu.RLock()
	for i := range devices {
		rt := b.agentRuntimes[devices[i].DeviceID]
		rec := b.agentUpdates[devices[i].DeviceID].checked(now)
		devices[i].Revision = rt.Revision
		isShared := devices[i].Grant != nil && devices[i].Grant.Role == GrantRoleShare
		if isShared {
			devices[i].UpdateAvailable = false
			devices[i].UpdateStatus = ""
			continue
		}
		devices[i].UpdateStatus = rec.Status
		if devices[i].Online && rt.BootID != "" {
			platformKey := rt.OS + "-" + rt.Arch
			targetRev, cached := targetRevByPlatform[platformKey]
			if !cached {
				targetRev = s.publishedAgentRevision(rt)
				targetRevByPlatform[platformKey] = targetRev
			}
			upToDate, _, latestVer := s.resolveAgentUpdateState(rt, false)
			if upToDate && !rec.active() && rec.Status == "failed" {
				devices[i].UpdateStatus = "up_to_date"
			}
			if !rec.active() && ((targetRev != "" && !strings.EqualFold(rt.Revision, targetRev)) ||
				(targetRev == "" && latestVer != "" && rt.Version != "" && !upToDate)) {
				devices[i].UpdateAvailable = true
			}
		}
	}
	b.mu.RUnlock()
	return devices
}

func (s *Server) VerifyRegisteredDevice(r *http.Request) (string, bool) {
	if s == nil || s.pairing == nil {
		return "", false
	}
	return s.pairing.VerifyRegisteredDevice(r)
}

func (s *Server) currentEnrollMode() string {
	if s != nil && s.pairing != nil && s.pairing.IsInviteOnly() {
		return "invite"
	}
	return "open"
}

func (s *Server) HandleGetSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	enrollMode := s.currentEnrollMode()
	sess, ok := s.pairing.AuthenticateSession(r)
	if !ok || sess == nil {
		writeSuccess(w, proto.SessionStatusResponse{
			Authenticated: false,
			EnrollMode:    enrollMode,
			Devices:       []proto.PairedDeviceInfo{},
		})
		return
	}
	devices := s.enrichSessionDevices(s.pairing.SessionDevices(sess, s.broker.DeviceStatus))
	writeSuccess(w, proto.SessionStatusResponse{
		Authenticated: len(devices) > 0,
		SessionID:     sess.SessionID,
		IsAdmin:       s.pairing.IsAdminSession(sess.SessionID),
		EnrollMode:    enrollMode,
		Devices:       devices,
	})
}

func (s *Server) cleanupRemovedSession(sessionID string) {
	if s == nil || sessionID == "" {
		return
	}
	if s.broker != nil {
		s.broker.InvalidateSessionCache(sessionID)
		s.broker.RevokeSubscriptions(sessionID, "")
		s.broker.CleanupSessionState(sessionID)
	}
	if s.webpush != nil {
		_ = s.webpush.DeleteSubscription(sessionID, "")
	}
	s.leaveAllRoomsForSession(sessionID)
}

func (s *Server) HandleLogoutSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if sess, ok := s.pairing.AuthenticateSession(r); ok && sess != nil {
		deletedSID, _ := s.pairing.RevokeFromSession(sess.SessionID, "", true)
		if deletedSID != "" {
			s.cleanupRemovedSession(deletedSID)
		} else {
			s.broker.InvalidateSessionCache(sess.SessionID)
			s.broker.RevokeSubscriptions(sess.SessionID, "")
		}
	}
	s.pairing.ClearSessionCookie(w, r)
	writeSuccess(w, map[string]any{"loggedOut": true})
}

func buildPairQRAndURL(r *http.Request, code string) (string, string) {
	if r == nil || r.Host == "" || code == "" {
		return "", ""
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	basePath := "/"
	if strings.Contains(r.Header.Get("Referer"), "/m/agent/console/") {
		basePath = "/m/agent/console/"
	} else if strings.Contains(r.Header.Get("Referer"), "/agent-console/") {
		basePath = "/agent-console/"
	}
	pairURL := fmt.Sprintf("%s://%s%s?pair=%s", scheme, r.Host, basePath, code)
	qrDataURL := ""
	if pngBytes, qrErr := qrcode.Encode(pairURL, qrcode.Medium, 220); qrErr == nil {
		qrDataURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	}
	return pairURL, qrDataURL
}

func (s *Server) HandlePairStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req proto.PairStartRequest
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)

	shareGrant := req.ShareGrant
	deviceID, ok := s.pairing.AuthenticateDevice(r, req.DeviceID, req.Hostname)
	hostname := strings.TrimSpace(req.Hostname)
	if !ok {
		// 也允许设备拥有者的已配对浏览器直接为自有设备生成受限分享码（强制 share，不可签发 owner 码）
		sess, sessOK := s.pairing.AuthenticateSession(r)
		if !sessOK || sess == nil {
			if s.pairing.IsInviteOnly() {
				writeError(w, http.StatusUnauthorized, "未授权的设备请求: 当前服务器已开启邀请制准入（invite），首次接入请提供有效的 Enroll Token（--enroll-token）")
				return
			}
			writeError(w, http.StatusUnauthorized, "未授权的设备请求: 缺少有效的设备密钥")
			return
		}
		targetDev := strings.TrimSpace(req.DeviceID)
		if targetDev == "" && len(sess.ActiveDeviceIDs()) == 1 {
			targetDev = sess.ActiveDeviceIDs()[0]
		}
		if targetDev == "" || !sess.OwnsDevice(targetDev) {
			writeError(w, http.StatusForbidden, "无权为该设备创建分享配对码")
			return
		}
		if !sess.IsDeviceOwner(targetDev) {
			writeError(w, http.StatusForbidden, "受限分享会话无权二次分享设备")
			return
		}
		deviceID = targetDev
		if shareGrant == nil {
			shareGrant = &proto.DeviceGrant{Role: GrantRoleShare}
		} else {
			cp := *shareGrant
			cp.Role = GrantRoleShare
			shareGrant = &cp
		}
		if hostname == "" && s.broker != nil {
			_, _, hn := s.broker.DeviceStatus(deviceID)
			hostname = hn
		}
	}
	resp, err := s.pairing.StartPairWithGrant(deviceID, hostname, shareGrant)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	resp.PairURL, resp.QRDataURL = buildPairQRAndURL(r, resp.Code)
	writeSuccess(w, resp)
}

func (s *Server) HandlePairInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	info, ok := s.pairing.GetPairInfo(code)
	if ok && len(code) >= 32 {
		writeSuccess(w, info)
		return
	}
	if allowed, retryAfter := s.pairing.PairAttemptAllowed(r); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeError(w, http.StatusTooManyRequests, "配对码校验失败次数过多，请稍后再试")
		return
	}
	if !ok {
		s.pairing.RecordPairFailure(r)
		writeError(w, http.StatusNotFound, "配对码不存在或已过期，请在电脑终端重新运行 `airhelm pair`")
		return
	}
	writeSuccess(w, info)
}

func (s *Server) HandlePairConfirm(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req proto.PairConfirmRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		if allowed, retryAfter := s.pairing.PairAttemptAllowed(r); !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			writeError(w, http.StatusTooManyRequests, "配对码验证失败次数过多，请稍后再试")
			return
		}
		s.pairing.RecordPairFailure(r)
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !s.pairing.IsActiveFullPairCode(req.Code) {
		if allowed, retryAfter := s.pairing.PairAttemptAllowed(r); !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			writeError(w, http.StatusTooManyRequests, "配对码验证失败次数过多，请稍后再试")
			return
		}
	}
	sourceSessID := s.pairing.GetSyncSourceSessionID(req.Code)
	existingSess, _ := s.pairing.AuthenticateSession(r)
	rawToken, resp, err := s.pairing.ConfirmPair(req.Code, req.Label, existingSess, s.broker.DeviceStatus)
	if err != nil {
		s.pairing.RecordPairFailure(r)
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.pairing.ClearPairFailures(r)
	if sourceSessID != "" {
		s.broker.CopySessionProjects(s.pairing.GetSessionSnapshot(sourceSessID), s.pairing.GetSessionSnapshot(resp.SessionID))
		s.broker.CopySessionPrefs(sourceSessID, resp.SessionID)
	}
	resp.Devices = s.enrichSessionDevices(resp.Devices)
	if len(resp.Devices) > 0 && resp.Device.DeviceID != "" {
		for _, d := range resp.Devices {
			if d.DeviceID == resp.Device.DeviceID {
				resp.Device = d
				break
			}
		}
	}
	if rawToken != "" {
		s.pairing.SetSessionCookie(w, r, rawToken)
	}
	s.broker.InvalidateSessionCache(resp.SessionID)
	s.broker.NotifyHomeEvent(resp.Device.DeviceID, "devices")
	writeSuccess(w, resp)
}

func (s *Server) HandlePairSyncStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.pairing.AuthenticateSession(r)
	if !ok || sess == nil {
		writeError(w, http.StatusUnauthorized, "请先绑定至少一台设备后再生成同步码")
		return
	}
	if !sess.HasAnyOwnedDevice() {
		writeError(w, http.StatusForbidden, "当前为受限分享会话，不支持同步到其他设备")
		return
	}
	var req struct {
		ShareGrant *proto.DeviceGrant `json:"shareGrant,omitempty"`
		DeviceIDs  []string           `json:"deviceIds,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
	}
	rec, labels, err := s.pairing.StartSessionSyncWithOptions(sess, req.ShareGrant, req.DeviceIDs)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	syncURL, qrDataURL := buildPairQRAndURL(r, rec.Code)

	writeSuccess(w, proto.PairSyncStartResponse{
		Code:        rec.Code,
		ShortCode:   rec.ShortCode,
		SyncURL:     syncURL,
		QRDataURL:   qrDataURL,
		DeviceCount: len(rec.DeviceIDs),
		DeviceNames: labels,
		ExpiresAt:   rec.ExpiresAt.Unix(),
		ExpiresSec:  int(pairCodeTTL.Seconds()),
	})
}

func (s *Server) HandlePairStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if _, ok := s.pairing.AuthenticateDevice(r, "", ""); !ok {
		writeError(w, http.StatusUnauthorized, "未授权的设备请求")
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	st, ok := s.pairing.GetPairStatus(code)
	if !ok {
		writeError(w, http.StatusNotFound, "配对码不存在")
		return
	}
	writeSuccess(w, st)
}

func (s *Server) HandlePairList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if deviceID, ok := s.pairing.AuthenticateDevice(r, "", ""); ok {
		sessions := s.pairing.ListDeviceSessions(deviceID)
		writeSuccess(w, map[string]any{
			"deviceId": deviceID,
			"sessions": sessions,
		})
		return
	}
	if sess, ok := s.pairing.AuthenticateSession(r); ok && sess != nil {
		targetDevice := strings.TrimSpace(r.URL.Query().Get("deviceId"))
		if targetDevice != "" && !sess.OwnsDevice(targetDevice) {
			writeError(w, http.StatusForbidden, "无权查看该设备的授权会话")
			return
		}
		sessions := s.pairing.ListSessionPeers(sess, targetDevice)
		writeSuccess(w, map[string]any{
			"deviceId": targetDevice,
			"sessions": sessions,
		})
		return
	}
	writeError(w, http.StatusUnauthorized, "未授权的设备请求")
}

func (s *Server) HandlePairRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req proto.RevokePairRequest
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)

	if deviceID, ok := s.pairing.AuthenticateDevice(r, req.DeviceID, ""); ok {
		revokeAll := req.All || req.SessionID == ""
		removed, deletedSessions, err := s.pairing.RevokeFromDevice(deviceID, req.SessionID, revokeAll)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.broker.mu.Lock()
		s.broker.InvalidateDeviceCachesLocked(deviceID)
		s.broker.mu.Unlock()
		if revokeAll {
			s.broker.RevokeSubscriptions("", deviceID)
		} else {
			s.broker.RevokeSubscriptions(req.SessionID, deviceID)
		}
		for _, sid := range deletedSessions {
			s.cleanupRemovedSession(sid)
		}
		s.broker.NotifyHomeEvent(deviceID, "devices")
		writeSuccess(w, map[string]any{"revoked": removed, "deviceId": deviceID})
		return
	}

	if sess, ok := s.pairing.AuthenticateSession(r); ok && sess != nil {
		// 支持已配对设备拥有者踢掉其他已授权会话；受限 share 会话仅可注销自己
		if req.SessionID != "" && req.SessionID != sess.SessionID {
			var targetDevices []string
			if req.DeviceID != "" {
				if !sess.OwnsDevice(req.DeviceID) {
					writeError(w, http.StatusForbidden, "无权操作该设备的会话")
					return
				}
				if !sess.IsDeviceOwner(req.DeviceID) {
					writeError(w, http.StatusForbidden, "受限分享会话仅允许注销当前自己，无权踢出其他会话")
					return
				}
				targetDevices = []string{req.DeviceID}
			} else {
				for _, devID := range sess.ActiveDeviceIDs() {
					if sess.IsDeviceOwner(devID) {
						targetDevices = append(targetDevices, devID)
					}
				}
				if len(targetDevices) == 0 {
					writeError(w, http.StatusForbidden, "受限分享会话仅允许注销当前自己，无权踢出其他会话")
					return
				}
			}
			removed := 0
			var deletedSessions []string
			for _, devID := range targetDevices {
				n, delSids, err := s.pairing.RevokeFromDevice(devID, req.SessionID, false)
				if err != nil {
					writeError(w, http.StatusInternalServerError, err.Error())
					return
				}
				removed += n
				deletedSessions = append(deletedSessions, delSids...)
			}
			s.broker.InvalidateSessionCache(req.SessionID)
			for _, devID := range targetDevices {
				s.broker.RevokeSubscriptions(req.SessionID, devID)
			}
			for _, sid := range deletedSessions {
				s.cleanupRemovedSession(sid)
			}
			writeSuccess(w, map[string]any{
				"revoked":  removed > 0,
				"devices":  s.enrichSessionDevices(s.pairing.SessionDevicesByID(sess.SessionID, s.broker.DeviceStatus)),
				"sessions": s.pairing.ListSessionPeers(sess, req.DeviceID),
			})
			return
		}
		deletedSID, err := s.pairing.RevokeFromSession(sess.SessionID, req.DeviceID, req.All)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if deletedSID != "" {
			s.cleanupRemovedSession(deletedSID)
		} else {
			s.broker.InvalidateSessionCache(sess.SessionID)
			if req.DeviceID == "" {
				s.broker.RevokeSubscriptions(sess.SessionID, "")
			} else {
				s.broker.RevokeSubscriptions(sess.SessionID, req.DeviceID)
			}
		}
		devices := s.enrichSessionDevices(s.pairing.SessionDevicesByID(sess.SessionID, s.broker.DeviceStatus))
		if len(devices) == 0 || req.All {
			s.pairing.ClearSessionCookie(w, r)
		}
		s.broker.NotifyHomeEvent(req.DeviceID, "devices")
		writeSuccess(w, map[string]any{"revoked": true, "devices": devices})
		return
	}

	writeError(w, http.StatusUnauthorized, "未授权的操作")
}

func (s *Server) HandlePairGrant(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPatch {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req proto.UpdatePairGrantRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.SessionID = strings.TrimSpace(req.SessionID)
	req.DeviceID = strings.TrimSpace(req.DeviceID)

	if authDevID, ok := s.pairing.AuthenticateDevice(r, req.DeviceID, ""); ok {
		if req.DeviceID != "" && req.DeviceID != authDevID {
			writeError(w, http.StatusForbidden, "无权修改其他设备的分享权限")
			return
		}
		req.DeviceID = authDevID
		if req.SessionID == "" {
			writeError(w, http.StatusBadRequest, "缺少目标 sessionId")
			return
		}
		grant, err := s.pairing.UpdateDeviceGrant(req.SessionID, req.DeviceID, &req)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.broker.InvalidateSessionCache(req.SessionID)
		s.broker.RevokeSubscriptions(req.SessionID, req.DeviceID)
		s.broker.NotifyHomeEvent(req.DeviceID, "devices")
		writeSuccess(w, map[string]any{
			"grant":    grant,
			"sessions": s.pairing.ListDeviceSessions(req.DeviceID),
		})
		return
	}

	callerSess, ok := s.pairing.AuthenticateSession(r)
	if !ok || callerSess == nil {
		writeError(w, http.StatusUnauthorized, "未授权的操作")
		return
	}
	if req.SessionID == "" || req.DeviceID == "" {
		writeError(w, http.StatusBadRequest, "缺少 sessionId 或 deviceId")
		return
	}
	if !callerSess.OwnsDevice(req.DeviceID) {
		writeError(w, http.StatusForbidden, "无权操作该设备的分享授权")
		return
	}
	if !callerSess.IsDeviceOwner(req.DeviceID) {
		writeError(w, http.StatusForbidden, "仅设备拥有者可调整分享权限")
		return
	}
	grant, err := s.pairing.UpdateDeviceGrant(req.SessionID, req.DeviceID, &req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broker.InvalidateSessionCache(req.SessionID)
	s.broker.RevokeSubscriptions(req.SessionID, req.DeviceID)
	s.broker.NotifyHomeEvent(req.DeviceID, "devices")
	writeSuccess(w, map[string]any{
		"grant":    grant,
		"sessions": s.pairing.ListSessionPeers(callerSess, req.DeviceID),
	})
}

func (s *Server) HandlePairRename(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	var req struct {
		DeviceID string  `json:"deviceId"`
		Name     *string `json:"name"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil || req.Name == nil {
		writeError(w, http.StatusBadRequest, "请提供设备名称")
		return
	}
	if !sess.OwnsDevice(req.DeviceID) {
		writeError(w, http.StatusNotFound, "设备未绑定")
		return
	}
	if !sess.IsDeviceOwner(req.DeviceID) {
		writeError(w, http.StatusForbidden, "受限分享会话不可重命名设备")
		return
	}
	name := strings.TrimSpace(*req.Name)
	if utf8.RuneCountInString(name) > 40 || strings.ContainsAny(name, "\r\n\t") {
		writeError(w, http.StatusBadRequest, "设备名称最多 40 个字符，且须为单行")
		return
	}
	renamed, err := s.pairing.RenameSessionDevice(sess.SessionID, req.DeviceID, name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "保存设备名称失败")
		return
	}
	if !renamed {
		writeError(w, http.StatusNotFound, "设备未绑定")
		return
	}
	s.broker.NotifyHomeEvent(req.DeviceID, "devices")
	writeSuccess(w, map[string]any{"devices": s.enrichSessionDevices(s.pairing.SessionDevices(sess, s.broker.DeviceStatus))})
}

func (s *Server) HandleSessionPrefs(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeSuccess(w, map[string]any{"prefs": s.broker.GetSessionPrefs(sess.SessionID)})
	case http.MethodPost:
		var req struct {
			Prefs map[string]any `json:"prefs"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSessionPrefsBytes+2048)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		updated, err := s.broker.MergeSessionPrefs(sess.SessionID, req.Prefs)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeSuccess(w, map[string]any{"prefs": updated})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ============================================================================
// 2. 设备心跳同步
// ============================================================================

func (s *Server) HandleHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	// Fast-path credential guard before decompressing potentially large gzip payloads.
	if len(extractBearer(r)) < 16 {
		writeError(w, http.StatusUnauthorized, "未授权的设备心跳: 缺少有效设备密钥")
		return
	}
	var preAuthDeviceID string
	if hdrDevID := strings.TrimSpace(r.Header.Get("X-Agent-Device-ID")); hdrDevID != "" {
		var ok bool
		preAuthDeviceID, ok = s.pairing.AuthenticateDevice(r, hdrDevID, "")
		if !ok {
			writeError(w, http.StatusUnauthorized, "未授权的设备心跳: 设备密钥无效")
			return
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)

	var bodyReader io.Reader = r.Body
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Content-Encoding")), "gzip") {
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid gzip request body")
			return
		}
		defer gz.Close()
		bodyReader = io.LimitReader(gz, 64<<20)
	}

	var req proto.HeartbeatRequest
	if err := json.NewDecoder(bodyReader).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	deviceID := preAuthDeviceID
	if deviceID == "" || (req.Hostname != "" && preAuthDeviceID != "") {
		var ok bool
		deviceID, ok = s.pairing.AuthenticateDevice(r, req.DeviceID, req.Hostname)
		if !ok {
			writeError(w, http.StatusUnauthorized, "未授权的设备心跳: 设备密钥无效")
			return
		}
	}

	deletePrefix := deleteActionPrefix(deviceID)
	b := s.broker

	type heartbeatOutcome struct {
		errStatus  int
		errMsg     string
		respBytes  []byte
		pushEvents []webPushEvent
	}
	outcome := func() heartbeatOutcome {
		b.mu.Lock()
		defer b.mu.Unlock()

		if b.deletionStateErr != nil {
			return heartbeatOutcome{errStatus: http.StatusServiceUnavailable, errMsg: "会话删除记录不可用"}
		}
		wasOnline, _, _ := b.deviceStatusLocked(deviceID)
		prevTasksDigest := b.deviceTasksHomeDigestLocked(deviceID)
		prevRepos := b.clientRepos[deviceID]

		// 智能合并任务历史与队列元信息
		ackedInHeartbeat := make(map[string]bool, len(req.CompletedActions))
		for _, ack := range req.CompletedActions {
			if ack.ID != "" {
				ackedInHeartbeat[ack.ID] = true
			}
		}
		pendingStageByTask := make(map[string]string)
		for _, pAct := range b.pendingActions[deviceID] {
			if pAct == nil || pAct.TaskID == "" || ackedInHeartbeat[pAct.ID] {
				continue
			}
			switch pAct.Action {
			case "correct", "prompt", "chat", "resume", "retry", "approve_gate", "approve_readonly", "reject_gate":
				pendingStageByTask[pAct.TaskID] = pAct.Action
			}
		}
		var oldTaskMap map[string]*proto.Task
		if oldTasks, exists := b.clientTasks[deviceID]; exists && len(oldTasks) > 0 {
			oldTaskMap = make(map[string]*proto.Task, len(oldTasks))
			for _, ot := range oldTasks {
				if ot != nil {
					oldTaskMap[ot.ID] = ot
				}
			}
			for _, nt := range req.Tasks {
				if nt == nil {
					continue
				}
				ot, ok := oldTaskMap[nt.ID]
				if !ok || ot == nil {
					continue
				}
				isNativeTask := nt.IsExternalMirror || proto.IsNativeTaskID(nt.ID)
				if isNativeTask {
					if !nt.NativeHistoryReady {
						nt.ChatHistory = ot.ChatHistory
					}
					nt.LastAction, nt.ActionPending = ot.LastAction, ot.ActionPending
				} else {
					for idx := range nt.Attachments {
						if nt.Attachments[idx].Key == "" && idx < len(ot.Attachments) {
							if ot.Attachments[idx].Name == nt.Attachments[idx].Name || nt.Attachments[idx].Name == "" {
								nt.Attachments[idx].Key = ot.Attachments[idx].Key
								nt.Attachments[idx].URL = ot.Attachments[idx].URL
								nt.Attachments[idx].PreviewURL = ot.Attachments[idx].PreviewURL
							}
						}
					}
					if nt.DetailOmitted {
						if len(ot.ChatHistory) > 0 {
							nt.ChatHistory = ot.ChatHistory
						}
						if nt.DiffSummary == "" && ot.DiffSummary != "" {
							nt.DiffSummary = ot.DiffSummary
						}
						if len(nt.LogSummary) == 0 && len(ot.LogSummary) > 0 {
							nt.LogSummary = ot.LogSummary
						}
						nt.DetailOmitted = ot.DetailOmitted
					} else if len(nt.ChatHistory) == 0 && len(ot.ChatHistory) > 0 {
						nt.ChatHistory = ot.ChatHistory
					} else {
						for cIdx := range nt.ChatHistory {
							if cIdx < len(ot.ChatHistory) {
								for aIdx := range nt.ChatHistory[cIdx].Attachments {
									if nt.ChatHistory[cIdx].Attachments[aIdx].Key == "" && aIdx < len(ot.ChatHistory[cIdx].Attachments) {
										nt.ChatHistory[cIdx].Attachments[aIdx].Key = ot.ChatHistory[cIdx].Attachments[aIdx].Key
										nt.ChatHistory[cIdx].Attachments[aIdx].URL = ot.ChatHistory[cIdx].Attachments[aIdx].URL
										nt.ChatHistory[cIdx].Attachments[aIdx].PreviewURL = ot.ChatHistory[cIdx].Attachments[aIdx].PreviewURL
									}
								}
							}
						}
						if len(ot.ChatHistory) > len(nt.ChatHistory) {
							for idx := len(nt.ChatHistory); idx < len(ot.ChatHistory); idx++ {
								candidate := ot.ChatHistory[idx]
								candNorm := cleanContentForCompare(candidate.Content)
								if candidate.Role != "user" || candNorm == "" || (!candidate.CreatedAt.IsZero() && time.Since(candidate.CreatedAt) > 30*time.Second) {
									continue
								}
								isDup := false
								for j := len(nt.ChatHistory) - 1; j >= 0 && j >= len(nt.ChatHistory)-5; j-- {
									if nt.ChatHistory[j].Role == "user" && cleanContentForCompare(nt.ChatHistory[j].Content) == candNorm {
										isDup = true
										break
									}
								}
								if !isDup {
									nt.ChatHistory = append(nt.ChatHistory, candidate)
								}
							}
						}

						if len(nt.ChatHistory) > 1 {
							cleaned := make([]proto.ChatMessage, 0, len(nt.ChatHistory))
							for _, msg := range nt.ChatHistory {
								if msg.Role == "user" && len(cleaned) > 0 {
									msgNorm := cleanContentForCompare(msg.Content)
									last := cleaned[len(cleaned)-1]
									if last.Role == "user" && cleanContentForCompare(last.Content) == msgNorm {
										continue
									}
									if last.Role == "assistant" && strings.TrimSpace(last.Content) == "" && len(last.Parts) == 0 && len(cleaned) > 1 {
										prevUser := cleaned[len(cleaned)-2]
										if prevUser.Role == "user" && cleanContentForCompare(prevUser.Content) == msgNorm {
											cleaned = cleaned[:len(cleaned)-1]
											continue
										}
									}
								}
								cleaned = append(cleaned, msg)
							}
							nt.ChatHistory = cleaned
						}
					}
				}

				if len(ot.QueuedPrompts) > 0 {
					consumedUserPrompts := make(map[string]bool)
					for _, ch := range nt.ChatHistory {
						if ch.Role == "user" && strings.TrimSpace(ch.Content) != "" {
							consumedUserPrompts[strings.TrimSpace(ch.Content)] = true
						}
					}
					if len(nt.QueuedPrompts) == 0 {
						if nt.Status == proto.StatusRunning || nt.ActionPending == "prompt" {
							for _, oq := range ot.QueuedPrompts {
								p := strings.TrimSpace(oq.Prompt)
								if p != "" && consumedUserPrompts[p] {
									continue
								}
								nt.QueuedPrompts = append(nt.QueuedPrompts, oq)
							}
						}
					} else {
						for i := range nt.QueuedPrompts {
							nq := &nt.QueuedPrompts[i]
							for _, oq := range ot.QueuedPrompts {
								if oq.ID == nq.ID || (oq.Prompt != "" && strings.TrimSpace(oq.Prompt) == strings.TrimSpace(nq.Prompt)) {
									if len(oq.Attachments) > 0 {
										if len(nq.Attachments) == 0 {
											nq.Attachments = oq.Attachments
										} else {
											for aIdx := range nq.Attachments {
												if aIdx < len(oq.Attachments) {
													if nq.Attachments[aIdx].Key == "" && oq.Attachments[aIdx].Key != "" {
														nq.Attachments[aIdx].Key = oq.Attachments[aIdx].Key
													}
													if nq.Attachments[aIdx].URL == "" && oq.Attachments[aIdx].URL != "" {
														nq.Attachments[aIdx].URL = oq.Attachments[aIdx].URL
													}
													if nq.Attachments[aIdx].PreviewURL == "" && oq.Attachments[aIdx].PreviewURL != "" {
														nq.Attachments[aIdx].PreviewURL = oq.Attachments[aIdx].PreviewURL
													}
													if nq.Attachments[aIdx].Path == "" && oq.Attachments[aIdx].Path != "" {
														nq.Attachments[aIdx].Path = oq.Attachments[aIdx].Path
													}
													if (nq.Attachments[aIdx].Type == "" || strings.HasPrefix(nq.Attachments[aIdx].Type, ".")) && oq.Attachments[aIdx].Type != "" {
														nq.Attachments[aIdx].Type = oq.Attachments[aIdx].Type
													}
												}
											}
										}
									}
									break
								}
							}
						}

						ntIDSet := make(map[string]bool)
						ntPromptSet := make(map[string]bool)
						for _, q := range nt.QueuedPrompts {
							if q.ID != "" {
								ntIDSet[q.ID] = true
							}
							if p := strings.TrimSpace(q.Prompt); p != "" {
								ntPromptSet[p] = true
							}
						}
						for _, oq := range ot.QueuedPrompts {
							trimmedPrompt := strings.TrimSpace(oq.Prompt)
							if !ntIDSet[oq.ID] && !ntPromptSet[trimmedPrompt] && strings.HasPrefix(oq.ID, "q-") {
								nt.QueuedPrompts = append(nt.QueuedPrompts, oq)
								if oq.ID != "" {
									ntIDSet[oq.ID] = true
								}
								if trimmedPrompt != "" {
									ntPromptSet[trimmedPrompt] = true
								}
							}
						}
					}
				}

				for i := range nt.QueuedPrompts {
					nq := &nt.QueuedPrompts[i]
					for aIdx := range nq.Attachments {
						att := &nq.Attachments[aIdx]
						if att.Key == "" && (att.URL == "" || !strings.HasPrefix(att.URL, "http")) {
							allPool := append([]proto.TaskAttachment(nil), nt.Attachments...)
							if ot != nil {
								allPool = append(allPool, ot.Attachments...)
							}
							for _, ta := range allPool {
								if (ta.Name != "" && ta.Name == att.Name) || (ta.Path != "" && strings.HasSuffix(ta.Path, att.Name)) {
									if ta.Key != "" {
										att.Key = ta.Key
									}
									if ta.URL != "" {
										att.URL = ta.URL
									}
									if ta.PreviewURL != "" {
										att.PreviewURL = ta.PreviewURL
									}
									if ta.Path != "" {
										att.Path = ta.Path
									}
									if ta.Type != "" {
										att.Type = ta.Type
									}
									break
								}
							}
						}
					}
				}

				if len(nt.QueuedPrompts) > 0 {
					consumedUserPrompts := make(map[string]bool)
					for _, ch := range nt.ChatHistory {
						if ch.Role == "user" && strings.TrimSpace(ch.Content) != "" {
							consumedUserPrompts[strings.TrimSpace(ch.Content)] = true
						}
					}
					deduped := make([]proto.QueuedPromptItem, 0, len(nt.QueuedPrompts))
					seenIDs := make(map[string]bool)
					seenPrompts := make(map[string]bool)
					for _, q := range nt.QueuedPrompts {
						p := strings.TrimSpace(q.Prompt)
						if p == "" && len(q.Attachments) == 0 {
							continue
						}
						if p != "" && consumedUserPrompts[p] {
							continue
						}
						if (q.ID != "" && seenIDs[q.ID]) || (p != "" && seenPrompts[p]) {
							continue
						}
						if q.ID != "" {
							seenIDs[q.ID] = true
						}
						if p != "" {
							seenPrompts[p] = true
						}
						deduped = append(deduped, q)
					}
					nt.QueuedPrompts = deduped
				}
				if len(nt.QueuedPrompts) > 0 && nt.Status != proto.StatusPaused && nt.Status != proto.StatusFailed {
					nt.Status = proto.StatusRunning
				}
				if pendingAction, hasPending := pendingStageByTask[nt.ID]; hasPending {
					if nt.ActionPending == "" {
						nt.ActionPending = pendingAction
					}
					switch pendingAction {
					case "reject_gate":
						if nt.Status == proto.StatusWaitingApproval {
							nt.Status = proto.StatusPaused
							nt.PendingApproval = nil
							if ot != nil && ot.CurrentStage != "" {
								nt.CurrentStage = ot.CurrentStage
							}
						}
					case "approve_gate", "approve_readonly":
						wasWaiting := nt.Status == proto.StatusWaitingApproval
						nt.PendingApproval = nil
						if pendingAction == "approve_readonly" {
							nt.ApprovalMode = "read-only"
						}
						if nt.Status != proto.StatusRunning && nt.Status != proto.StatusPaused && nt.Status != proto.StatusFailed {
							nt.Status = proto.StatusRunning
						}
						if wasWaiting && ot != nil && ot.CurrentStage != "" {
							nt.CurrentStage = ot.CurrentStage
						}
					default:
						if nt.Status != proto.StatusRunning && nt.Status != proto.StatusPaused && nt.Status != proto.StatusFailed {
							nt.Status = proto.StatusRunning
						}
					}
				}
			}
		}

		filteredTasks := make([]*proto.Task, 0, len(req.Tasks))
		reportedMap := make(map[string]bool, len(req.Tasks))
		for _, t := range req.Tasks {
			if t == nil {
				continue
			}
			if b.isTaskDeletedLocked(deviceID, t) {
				hasPendingDel := false
				for _, pAct := range b.pendingActions[deviceID] {
					if pAct != nil && (pAct.TaskID == t.ID || proto.StripEnginePrefix(pAct.TaskID) == proto.StripEnginePrefix(t.ID)) && pAct.Action == "delete" {
						hasPendingDel = true
						break
					}
				}
				if !hasPendingDel {
					for _, hAct := range b.actionHistory {
						if hAct != nil && strings.HasPrefix(hAct.ID, deletePrefix) && (hAct.TaskID == t.ID || proto.StripEnginePrefix(hAct.TaskID) == proto.StripEnginePrefix(t.ID)) && hAct.Action == "delete" && (strings.EqualFold(hAct.Status, "ACKED") || strings.EqualFold(hAct.Status, "completed")) {
							hasPendingDel = true
							break
						}
					}
				}
				if !hasPendingDel {
					delCmd := &proto.ActionCommand{
						ID:        fmt.Sprintf("%s%s-%d", deletePrefix, t.ID, time.Now().UnixNano()),
						TaskID:    t.ID,
						Action:    "delete",
						Status:    "pending",
						CreatedAt: time.Now(),
					}
					b.pendingActions[deviceID] = append(b.pendingActions[deviceID], delCmd)
					b.actionHistory[delCmd.ID] = delCmd
					b.deletionStateDirty = true
				}
				continue
			}
			filteredTasks = append(filteredTasks, t)
			reportedMap[t.ID] = true
		}
		acceptedTasks := filteredTasks

		if oldTasks, exists := b.clientTasks[deviceID]; exists {
			for _, ot := range oldTasks {
				if ot != nil && !reportedMap[ot.ID] && time.Since(ot.CreatedAt) < 60*time.Second {
					if !b.isTaskDeletedLocked(deviceID, ot) {
						filteredTasks = append([]*proto.Task{ot}, filteredTasks...)
						reportedMap[ot.ID] = true
					}
				}
			}
		}

		b.clientTasks[deviceID] = filteredTasks
		b.clientHostname[deviceID] = req.Hostname
		reposChanged := false
		if req.AvailableRepos != nil {
			reposChanged = !slices.Equal(prevRepos, req.AvailableRepos)
			b.clientRepos[deviceID] = req.AvailableRepos
			if len(req.AvailableRepos) == 0 {
				delete(b.clientRepoDetails, deviceID)
			}
		}
		if req.RepoDetails != nil {
			rdMap := make(map[string]proto.RepoSummary)
			for _, rd := range req.RepoDetails {
				if rd.Name != "" {
					rdMap[rd.Name] = rd
				}
			}
			b.clientRepoDetails[deviceID] = rdMap
		}
		if req.SourcePlugins != nil {
			b.clientSourcePlugins[deviceID] = req.SourcePlugins
		}
		if len(req.SourceItems) > 0 {
			if b.clientSourceItems[deviceID] == nil {
				b.clientSourceItems[deviceID] = make(map[string][]proto.SourceItem)
			}
			for pluginID, items := range req.SourceItems {
				b.clientSourceItems[deviceID][pluginID] = items
				b.RegisterSourceItemsAssets(deviceID, items...)
			}
		}
		for _, res := range req.SourceResults {
			if res.Error == "" {
				if res.PluginID != "" && len(res.Items) > 0 {
					if b.clientSourceItems[deviceID] == nil {
						b.clientSourceItems[deviceID] = make(map[string][]proto.SourceItem)
					}
					b.clientSourceItems[deviceID][res.PluginID] = res.Items
					b.RegisterSourceItemsAssets(deviceID, res.Items...)
				}
				if res.Item != nil {
					b.RegisterSourceItemsAssets(deviceID, *res.Item)
				}
			}
			if res.RequestID != "" {
				if ch, ok := b.sourceWaiters[res.RequestID]; ok {
					select {
					case ch <- res:
					default:
					}
					delete(b.sourceWaiters, res.RequestID)
				}
			}
		}
		if len(req.Engines) > 0 {
			b.clientEngines[deviceID] = req.Engines
		}
		if req.DoctorReport != nil {
			b.clientDoctor[deviceID] = req.DoctorReport
		}
		b.lastHeartbeat[deviceID] = time.Now()

		anyTaskChanged := len(filteredTasks) != len(oldTaskMap)
		anyStructuralChange := anyTaskChanged
		var pushEvents []webPushEvent
		for _, t := range acceptedTasks {
			if t != nil && t.ID != "" {
				t.SyncLastMessageMeta()
				b.SetTaskDevice(t.ID, deviceID)
				prev := oldTaskMap[t.ID]
				if ev, shouldPush := buildTaskWebPushEvent(deviceID, prev, t, wasOnline); shouldPush {
					pushEvents = append(pushEvents, ev)
				}
				if prev == nil || prev.Status != t.Status || prev.IsArchived != t.IsArchived ||
					prev.IsPinned != t.IsPinned || prev.Title != t.Title || prev.ActionPending != t.ActionPending ||
					(len(prev.ChatHistory) == 0 && len(t.ChatHistory) > 0) {
					anyStructuralChange = true
				}
				if taskSnapshotChanged(prev, t) {
					anyTaskChanged = true
					b.BroadcastTask(deviceID, t)
				} else if prev != nil {
					t.SyncRevision = prev.SyncRevision
				}
			}
		}
		nextTasksDigest := b.deviceTasksHomeDigestLocked(deviceID)
		if anyTaskChanged || reposChanged || !wasOnline || prevTasksDigest != nextTasksDigest {
			b.InvalidateDeviceCachesLocked(deviceID)
		}
		if !wasOnline {
			b.NotifyHomeEvent(deviceID, "devices")
		} else if prevTasksDigest != nextTasksDigest {
			b.NotifyHomeEvent(deviceID, "tasks")
		}

		if len(req.CompletedActions) > 0 {
			for _, ack := range req.CompletedActions {
				if ack.Action == proto.AgentUpdateAction {
					continue
				}
				if proto.IsNativeTaskID(ack.TaskID) && ack.Action != "delete" {
					b.acceptNativeACKLocked(deviceID, ack)
					continue
				}
				if ack.ID != "" {
					if ch, ok := b.actionWaiters[ack.ID]; ok {
						delete(b.actionWaiters, ack.ID)
						select {
						case ch <- ack:
						default:
						}
					}
				}
				var act *proto.ActionCommand
				if existing, exists := b.actionHistory[ack.ID]; exists {
					if existing.Action == "delete" && strings.HasPrefix(existing.ID, "act-del-") && !strings.HasPrefix(existing.ID, deletePrefix) {
						continue
					}
					act = existing
					act.Status = strings.ToLower(ack.Status)
					act.ErrorMessage = ack.Error
					act.CompletedAt = time.Now()
				}
				if strings.EqualFold(ack.Status, "failed") {
					actionName := ack.Action
					if actionName == "" && act != nil {
						actionName = act.Action
					}
					if actionName == "claim" {
						targetTaskID := ack.TaskID
						if targetTaskID == "" && act != nil {
							targetTaskID = act.TaskID
							if targetTaskID == "" && act.Payload != nil {
								targetTaskID, _ = act.Payload["task_id"].(string)
							}
						}
						if targetTaskID != "" {
							for _, t := range b.clientTasks[deviceID] {
								if t != nil && t.ID == targetTaskID {
									t.Status = proto.StatusFailed
									t.ErrorMessage = ack.Error
									t.CurrentStage = fmt.Sprintf("❌ 任务建单失败: %s", ack.Error)
									t.LogSummary = append(t.LogSummary, fmt.Sprintf("❌ 本地调度执行失败: %s", ack.Error))
									t.UpdatedAt = time.Now()
									b.BroadcastTask(deviceID, t)
									break
								}
							}
						}
					}
				} else if strings.EqualFold(ack.Status, "acked") || strings.EqualFold(ack.Status, "completed") {
					targetTaskID := ack.TaskID
					if targetTaskID == "" && act != nil {
						targetTaskID = act.TaskID
					}
					if targetTaskID != "" && act != nil && (act.Action == "pause" || act.Action == "stop") {
						for _, t := range b.clientTasks[deviceID] {
							if t != nil && t.ID == targetTaskID {
								t.Status = proto.StatusPaused
								t.CurrentStage = "⏸️ 排查进程已平滑中止"
								t.UpdatedAt = time.Now()
								b.BroadcastTask(deviceID, t)
								break
							}
						}
					}
				}

				if pendingList, ok := b.pendingActions[deviceID]; ok {
					newPending := make([]*proto.ActionCommand, 0, len(pendingList))
					for _, pAct := range pendingList {
						if pAct == nil {
							continue
						}
						if pAct.ID == ack.ID {
							if pAct.Action == "delete" {
								b.deletionStateDirty = true
							}
							continue
						}
						newPending = append(newPending, pAct)
					}
					b.pendingActions[deviceID] = newPending
				}
			}
		}

		if b.deletionStateDirty {
			if err := b.persistDeletionsLocked(); err != nil {
				log.Printf("[AgentServer] 无法保存会话删除记录: %v", err)
				return heartbeatOutcome{errStatus: http.StatusServiceUnavailable, errMsg: "无法保存会话删除记录，请重试"}
			}
			b.deletionStateDirty = false
		}

		pending := b.pendingActions[deviceID]
		actions := pending[:0]
		for _, act := range pending {
			if act == nil {
				continue
			}
			if act.Action == "refresh_engines" && time.Since(act.CreatedAt) >= engineRefreshTimeout {
				continue
			}
			if act.Action == "room_prompt" && act.TaskID != "" && b.isTaskDeletedLocked(deviceID, &proto.Task{ID: act.TaskID}) {
				act.TaskID = ""
				if act.Payload != nil {
					act.Payload["localTaskId"] = ""
				}
			}
			if act.Action != "delete" && b.isTaskDeletedLocked(deviceID, &proto.Task{ID: act.TaskID}) {
				delete(b.actionHistory, act.ID)
				continue
			}
			if act.Status == "pending" {
				act.Status = "delivered"
			}
			actions = append(actions, act)
		}
		clear(pending[len(actions):])
		b.pendingActions[deviceID] = actions

		for k, lastTime := range b.lastHeartbeat {
			if time.Since(lastTime) > 7*24*time.Hour {
				delete(b.clientTasks, k)
				delete(b.clientHostname, k)
				delete(b.clientRepos, k)
				delete(b.clientRepoDetails, k)
				delete(b.clientDoctor, k)
				delete(b.clientEngines, k)
				delete(b.agentRuntimes, k)
				delete(b.lastHeartbeat, k)
				var pendingDeletes []*proto.ActionCommand
				for _, act := range b.pendingActions[k] {
					if act != nil && act.Action == "delete" {
						pendingDeletes = append(pendingDeletes, act)
					}
				}
				if len(pendingDeletes) == 0 {
					delete(b.pendingActions, k)
				} else {
					b.pendingActions[k] = pendingDeletes
				}
				if b.sqlite != nil && len(pendingDeletes) == 0 {
					_ = b.sqlite.deleteDevice(k)
				}
			}
		}

		if len(b.actionHistory) > 2000 {
			cutoff := time.Now().Add(-24 * time.Hour)
			for id, act := range b.actionHistory {
				if act == nil || (act.Action != "delete" && act.CreatedAt.Before(cutoff)) {
					delete(b.actionHistory, id)
				}
			}
		}
		if len(b.deletedTasks) > 1000 {
			cutoffDel := time.Now().Add(-60 * 24 * time.Hour)
			for key, ts := range b.deletedTasks {
				if !ts.IsZero() && ts.Before(cutoffDel) {
					delete(b.deletedTasks, key)
					b.deletionStateDirty = true
				}
			}
		}

		activeSubscribedTasks := b.GetActiveSubscribedTasks(deviceID)
		update := b.observeAgentUpdateLocked(deviceID, req.AgentRuntime, req.CompletedActions, len(actions) == 0)
		b.persistDeviceLocked(deviceID, !wasOnline || anyStructuralChange || reposChanged || len(req.CompletedActions) > 0 || len(actions) > 0)

		respBytes, encErr := json.Marshal(proto.HeartbeatResponse{
			AgentUpdate:           update,
			Code:                  0,
			Message:               "success",
			Actions:               actions,
			ActiveSubscribedTasks: activeSubscribedTasks,
			NeedMetaSync:          !wasOnline,
		})
		if encErr != nil {
			return heartbeatOutcome{
				errStatus:  http.StatusInternalServerError,
				errMsg:     "encode heartbeat response failed",
				pushEvents: pushEvents,
			}
		}
		return heartbeatOutcome{
			respBytes:  respBytes,
			pushEvents: pushEvents,
		}
	}()

	// Dispatch WebPush notifications and write the HTTP response outside b.mu
	// to avoid lock-order inversion with PairingStore (ps.mu <-> b.mu).
	if len(outcome.pushEvents) > 0 {
		s.dispatchWebPushEvents(outcome.pushEvents)
	}
	if outcome.errStatus != 0 {
		writeError(w, outcome.errStatus, outcome.errMsg)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(outcome.respBytes)
}

// ============================================================================
// 3. 控制台会话与任务查询/派单/控制
// ============================================================================

func (s *Server) HandleGetStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.pairing.AuthenticateSession(r)
	if !ok || sess == nil {
		writeSuccess(w, map[string]any{
			"bound":       false,
			"active":      false,
			"clientCount": 0,
			"devices":     []proto.PairedDeviceInfo{},
		})
		return
	}
	devices := s.enrichSessionDevices(s.pairing.SessionDevices(sess, s.broker.DeviceStatus))
	activeCount := 0
	for _, d := range devices {
		if d.Online {
			activeCount++
		}
	}
	writeSuccess(w, map[string]any{
		"bound":       len(devices) > 0,
		"active":      activeCount > 0,
		"clientCount": activeCount,
		"devices":     devices,
		"sessionId":   sess.SessionID,
	})
}

const (
	maxSessionTasksCacheEntries = 256
	sessionTasksCacheTTL        = 10 * time.Minute
)

func (s *Server) HandleGetTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	deviceID := r.URL.Query().Get("deviceId")
	deviceIDs, ok := boundDeviceIDs(w, sess, deviceID)
	if !ok {
		return
	}
	cacheKey := sessionDeviceKey{sessionID: sess.SessionID, deviceID: deviceID}
	projectKey := sess.projectKey(deviceIDs[0])

	b := s.broker
	isRefresh := r.URL.Query().Get("refresh") == "true"
	if !isRefresh {
		b.mu.RLock()
		if cached, ok := b.sessionTasksCache[cacheKey]; ok &&
			slices.Equal(cached.deviceIDs, deviceIDs) && time.Since(cached.cachedAt) < sessionTasksCacheTTL {
			activeClients, activeHost := b.getActiveClientInfoLocked(deviceIDs)
			tasks := cached.tasks
			total := cached.total
			repos := cached.availableRepos
			customProjects := filterAllowedProjects(sess, deviceIDs, b.getSessionProjectsLocked(projectKey))
			repoDetails := cached.repoDetails
			b.mu.RUnlock()
			writeSuccess(w, map[string]any{
				"tasks":          tasks,
				"total":          total,
				"clientCount":    activeClients,
				"clientHostname": activeHost,
				"availableRepos": repos,
				"customProjects": customProjects,
				"repoDetails":    repoDetails,
			})
			return
		}
		b.mu.RUnlock()
	}

	b.mu.RLock()
	type scopedTask struct {
		task     *proto.Task
		deviceID string
		hostname string
	}
	var allTasks []scopedTask
	activeClientCount := 0
	var activeHostname string
	var availableRepos []string
	repoSeen := make(map[string]bool)
	repoDetails := make(map[string]proto.RepoSummary)
	cutoff7d := time.Now().Add(-7 * 24 * time.Hour)

	for _, devID := range deviceIDs {
		devHostname := b.clientHostname[devID]
		online, _, _ := b.deviceStatusLocked(devID)
		if online {
			activeClientCount++
			if activeHostname == "" && devHostname != "" {
				activeHostname = devHostname
			}
		}
		if online || deviceID != "" {
			details := b.clientRepoDetails[devID]
			for _, repo := range b.clientRepos[devID] {
				if !sess.RepoAllowed(devID, repo) {
					continue
				}
				if detail, known := details[repo]; deviceID != "" && known && detail.Path == "" {
					continue
				}
				if !repoSeen[repo] {
					repoSeen[repo] = true
					availableRepos = append(availableRepos, repo)
				}
			}
			for name, rd := range details {
				if !sess.RepoAllowed(devID, name) {
					continue
				}
				if deviceID == "" || rd.Path != "" {
					repoDetails[name] = rd
				}
			}
		}
		for _, t := range b.clientTasks[devID] {
			if t == nil {
				continue
			}
			if !sess.RepoAllowed(devID, t.RepoName) {
				continue
			}
			if !t.UpdatedAt.IsZero() && t.UpdatedAt.Before(cutoff7d) {
				continue
			}
			allTasks = append(allTasks, scopedTask{
				task:     t,
				deviceID: devID,
				hostname: devHostname,
			})
		}
	}

	dedupedTasks := make([]scopedTask, 0, len(allTasks))
	seenIDs := make(map[string]bool)
	seenNativeIDs := make(map[string]bool)
	for _, item := range allTasks {
		t := item.task
		if t == nil || t.ID == "" {
			continue
		}
		bareID := proto.StripEnginePrefix(t.ID)
		if seenIDs[t.ID] {
			continue
		}
		if t.NativeSessionID != "" && seenNativeIDs[t.NativeSessionID] {
			continue
		}
		if bareID != "" && bareID != t.ID && seenNativeIDs[bareID] {
			continue
		}
		seenIDs[t.ID] = true
		if t.NativeSessionID != "" {
			seenNativeIDs[t.NativeSessionID] = true
		} else if bareID != "" {
			seenNativeIDs[bareID] = true
		}
		dedupedTasks = append(dedupedTasks, item)
	}
	allTasks = dedupedTasks

	for _, item := range allTasks {
		t := item.task
		if t != nil && t.RepoName != "" {
			existing, ok := repoDetails[t.RepoName]
			if !ok {
				existing = proto.RepoSummary{Name: t.RepoName}
			}
			if existing.Path == "" && t.RepoPath != "" {
				existing.Path = t.RepoPath
			}
			if existing.BaseBranch == "" && t.BaseBranch != "" {
				existing.BaseBranch = t.BaseBranch
			}
			repoDetails[t.RepoName] = existing
		}
	}

	tasksSnapshot := make([]*proto.Task, len(allTasks))
	for i, item := range allTasks {
		t := item.task
		if t != nil {
			tCopy := *t
			tCopy.SyncLastMessageMeta()
			tCopy.ChatHistory = nil
			tCopy.DiffSummary = ""
			tCopy.LogSummary = nil
			tCopy.DeviceID = item.deviceID
			tCopy.ClientHostname = item.hostname
			tasksSnapshot[i] = &tCopy
		}
	}
	slices.SortFunc(tasksSnapshot, func(a, b *proto.Task) int {
		if a == nil && b == nil {
			return 0
		}
		if a == nil {
			return 1
		}
		if b == nil {
			return -1
		}
		ta := a.UpdatedAt
		if ta.IsZero() {
			ta = a.CreatedAt
		}
		tb := b.UpdatedAt
		if tb.IsZero() {
			tb = b.CreatedAt
		}
		if !tb.Equal(ta) {
			if tb.After(ta) {
				return 1
			}
			return -1
		}
		return strings.Compare(a.ID, b.ID)
	})
	customProjects := filterAllowedProjects(sess, deviceIDs, b.getSessionProjectsLocked(projectKey))
	b.mu.RUnlock()

	b.mu.Lock()
	now := time.Now()
	if _, exists := b.sessionTasksCache[cacheKey]; !exists && len(b.sessionTasksCache) >= maxSessionTasksCacheEntries {
		for k, entry := range b.sessionTasksCache {
			if entry == nil || now.Sub(entry.cachedAt) >= sessionTasksCacheTTL {
				delete(b.sessionTasksCache, k)
			}
		}
		if len(b.sessionTasksCache) >= maxSessionTasksCacheEntries {
			var oldestKey sessionDeviceKey
			var oldestTime time.Time
			first := true
			for k, entry := range b.sessionTasksCache {
				if first || entry == nil || entry.cachedAt.Before(oldestTime) {
					oldestKey = k
					if entry != nil {
						oldestTime = entry.cachedAt
					} else {
						oldestTime = time.Time{}
					}
					first = false
				}
			}
			if !first {
				delete(b.sessionTasksCache, oldestKey)
			}
		}
	}
	b.sessionTasksCache[cacheKey] = &sessionTasksCacheEntry{
		deviceIDs:      deviceIDs,
		tasks:          tasksSnapshot,
		total:          len(tasksSnapshot),
		availableRepos: availableRepos,
		repoDetails:    repoDetails,
		cachedAt:       now,
	}
	b.mu.Unlock()

	if isRefresh {
		b.mu.Lock()
		for _, devID := range deviceIDs {
			if lastTime, ok := b.lastHeartbeat[devID]; ok && time.Since(lastTime) < 35*time.Second {
				refreshCmd := &proto.ActionCommand{
					ID:        fmt.Sprintf("act-refresh-%d", time.Now().UnixNano()),
					Action:    "refresh_sessions",
					Status:    "pending",
					CreatedAt: time.Now(),
				}
				b.pendingActions[devID] = append(b.pendingActions[devID], refreshCmd)
				b.NotifyDeviceAction(devID)
			}
		}
		b.mu.Unlock()
	}

	writeSuccess(w, map[string]any{
		"tasks":          tasksSnapshot,
		"total":          len(tasksSnapshot),
		"clientCount":    activeClientCount,
		"clientHostname": activeHostname,
		"availableRepos": availableRepos,
		"customProjects": customProjects,
		"repoDetails":    repoDetails,
	})
}

func (s *Server) HandleProjects(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	deviceIDs, ok := boundDeviceIDs(w, sess, r.URL.Query().Get("deviceId"))
	if !ok {
		return
	}
	projectKey := sess.projectKey(deviceIDs[0])
	b := s.broker
	switch r.Method {
	case http.MethodGet:
		writeSuccess(w, map[string]any{"projects": filterAllowedProjects(sess, deviceIDs, b.GetSessionProjects(projectKey))})
	case http.MethodPost:
		var req ProjectReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		project := strings.TrimSpace(req.Project)
		if project == "" || (req.Action != "add" && req.Action != "remove") {
			writeError(w, http.StatusBadRequest, "请提供项目名称和有效操作")
			return
		}
		if !sessionAllowsProject(sess, deviceIDs, project) {
			writeError(w, http.StatusForbidden, "受限分享会话无权操作未授权项目")
			return
		}
		updated, err := b.updateSessionProject(projectKey, project, req.Action == "add")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "保存项目失败")
			return
		}
		writeSuccess(w, map[string]any{"message": "项目已同步", "projects": filterAllowedProjects(sess, deviceIDs, updated)})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) HandleInitProject(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	var req struct {
		Name     string `json:"name"`
		Path     string `json:"path,omitempty"`
		DeviceID string `json:"deviceId,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 64 || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		writeError(w, http.StatusBadRequest, "项目名称不合法（1-64位，不可含路径分隔符）")
		return
	}
	projPath := strings.TrimSpace(req.Path)
	if len(projPath) > 512 || strings.ContainsAny(projPath, "\r\n\t\x00") {
		writeError(w, http.StatusBadRequest, "项目路径不合法（最多 512 字符，不可含控制字符）")
		return
	}

	reqDev := strings.TrimSpace(req.DeviceID)
	if reqDev != "" {
		if !sess.OwnsDevice(reqDev) {
			writeError(w, http.StatusNotFound, "设备未绑定")
			return
		}
		if !sess.IsDeviceOwner(reqDev) {
			writeError(w, http.StatusForbidden, "受限分享会话禁止初始化新项目")
			return
		}
	} else if !sess.HasAnyOwnedDevice() {
		writeError(w, http.StatusForbidden, "受限分享会话禁止初始化新项目")
		return
	}

	b := s.broker
	b.mu.Lock()
	targetDevice := ""
	if reqDev != "" {
		if online, _, _ := b.deviceStatusLocked(reqDev); online {
			targetDevice = reqDev
		}
	} else {
		for _, devID := range sess.ActiveDeviceIDs() {
			if !sess.IsDeviceOwner(devID) {
				continue
			}
			if online, _, _ := b.deviceStatusLocked(devID); online {
				targetDevice = devID
				break
			}
		}
	}
	if targetDevice == "" {
		b.mu.Unlock()
		writeError(w, http.StatusServiceUnavailable, "目标设备当前离线，无法在工作区初始化项目")
		return
	}

	payload := map[string]any{"name": name}
	if projPath != "" {
		payload["path"] = projPath
	}
	waiter := make(chan proto.ActionACK, 1)
	cmd := &proto.ActionCommand{
		ID:        fmt.Sprintf("act-initproj-%d", time.Now().UnixNano()),
		Action:    "init_project",
		Payload:   payload,
		Status:    "pending",
		CreatedAt: time.Now(),
	}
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

	timer := time.NewTimer(12 * time.Second)
	defer timer.Stop()

	select {
	case ack := <-waiter:
		if strings.EqualFold(ack.Status, "failed") {
			msg := strings.TrimSpace(ack.Error)
			if msg == "" {
				msg = "初始化项目失败"
			}
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	case <-timer.C:
		cleanupWaiter()
		writeError(w, http.StatusGatewayTimeout, "等待本地设备初始化项目超时，请稍后刷新查看")
		return
	case <-r.Context().Done():
		cleanupWaiter()
		return
	}

	projectKey := sess.projectKey(targetDevice)
	updatedProjects, _ := b.updateSessionProject(projectKey, name, true)
	b.mu.Lock()
	if !slices.Contains(b.clientRepos[targetDevice], name) {
		b.clientRepos[targetDevice] = append(b.clientRepos[targetDevice], name)
	}
	if projPath != "" {
		if b.clientRepoDetails[targetDevice] == nil {
			b.clientRepoDetails[targetDevice] = make(map[string]proto.RepoSummary)
		}
		if existing, exists := b.clientRepoDetails[targetDevice][name]; !exists || existing.Path == "" {
			b.clientRepoDetails[targetDevice][name] = proto.RepoSummary{
				Name:       name,
				Path:       projPath,
				BaseBranch: "main",
			}
		}
	}
	b.InvalidateDeviceCachesLocked(targetDevice)
	b.mu.Unlock()
	b.NotifyHomeEvent(targetDevice, "tasks")

	respData := map[string]any{
		"project":  name,
		"deviceId": targetDevice,
		"projects": updatedProjects,
	}
	if projPath != "" {
		respData["path"] = projPath
	}
	writeSuccess(w, respData)
}

func (s *Server) HandleBrowseDirs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}

	reqDev := strings.TrimSpace(r.URL.Query().Get("deviceId"))
	reqPath := strings.TrimSpace(r.URL.Query().Get("path"))
	showHiddenRaw := strings.TrimSpace(r.URL.Query().Get("showHidden"))
	showHidden := showHiddenRaw == "1" || strings.EqualFold(showHiddenRaw, "true")

	if len(reqPath) > 512 || strings.ContainsAny(reqPath, "\r\n\t\x00") {
		writeError(w, http.StatusBadRequest, "目录路径格式不合法")
		return
	}

	if reqDev != "" {
		if !sess.OwnsDevice(reqDev) {
			writeError(w, http.StatusNotFound, "设备未绑定")
			return
		}
		if !sess.IsDeviceOwner(reqDev) {
			writeError(w, http.StatusForbidden, "受限分享会话禁止浏览本机目录")
			return
		}
	} else if !sess.HasAnyOwnedDevice() {
		writeError(w, http.StatusForbidden, "受限分享会话禁止浏览本机目录")
		return
	}

	b := s.broker
	b.mu.Lock()
	targetDevice := ""
	if reqDev != "" {
		if online, _, _ := b.deviceStatusLocked(reqDev); online {
			targetDevice = reqDev
		}
	} else {
		for _, devID := range sess.ActiveDeviceIDs() {
			if !sess.IsDeviceOwner(devID) {
				continue
			}
			if online, _, _ := b.deviceStatusLocked(devID); online {
				targetDevice = devID
				break
			}
		}
	}
	if targetDevice == "" {
		b.mu.Unlock()
		writeError(w, http.StatusServiceUnavailable, "目标设备当前离线，无法浏览本机目录")
		return
	}

	payload := map[string]any{
		"path":       reqPath,
		"showHidden": showHidden,
	}
	waiter := make(chan proto.ActionACK, 1)
	cmd := &proto.ActionCommand{
		ID:        fmt.Sprintf("act-lsdirs-%d", time.Now().UnixNano()),
		Action:    "list_dirs",
		Payload:   payload,
		Status:    "pending",
		CreatedAt: time.Now(),
	}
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

	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()

	select {
	case ack := <-waiter:
		if strings.EqualFold(ack.Status, "failed") {
			msg := strings.TrimSpace(ack.Error)
			if msg == "" {
				msg = "读取目录失败"
			}
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		if len(ack.Result) == 0 {
			writeError(w, http.StatusNotImplemented, "目标设备的 airhelm 版本暂不支持目录浏览，请升级并重启本机 airhelm 后重试")
			return
		}
		var resp proto.ListDirsResponse
		if err := json.Unmarshal(ack.Result, &resp); err != nil {
			writeError(w, http.StatusInternalServerError, "解析目录列表失败")
			return
		}
		writeSuccess(w, resp)
	case <-timer.C:
		cleanupWaiter()
		writeError(w, http.StatusGatewayTimeout, "读取本地目录超时，请稍后重试或切换手动输入")
	case <-r.Context().Done():
		cleanupWaiter()
	}
}

func (s *Server) HandleDeviceConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodPut {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}

	reqDev := strings.TrimSpace(r.URL.Query().Get("deviceId"))
	var updatePayload map[string]any
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&updatePayload); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if reqDev == "" {
			if bodyDev, _ := updatePayload["deviceId"].(string); strings.TrimSpace(bodyDev) != "" {
				reqDev = strings.TrimSpace(bodyDev)
			}
		}
		delete(updatePayload, "deviceId")
	}

	if reqDev != "" {
		if !sess.OwnsDevice(reqDev) {
			writeError(w, http.StatusNotFound, "设备未绑定")
			return
		}
		if !sess.IsDeviceOwner(reqDev) {
			writeError(w, http.StatusForbidden, "受限分享会话无权查看或修改设备配置")
			return
		}
	} else if !sess.HasAnyOwnedDevice() {
		writeError(w, http.StatusForbidden, "受限分享会话无权查看或修改设备配置")
		return
	}

	b := s.broker
	b.mu.Lock()
	targetDevice := ""
	if reqDev != "" {
		if online, _, _ := b.deviceStatusLocked(reqDev); online {
			targetDevice = reqDev
		}
	} else {
		for _, devID := range sess.ActiveDeviceIDs() {
			if !sess.IsDeviceOwner(devID) {
				continue
			}
			if online, _, _ := b.deviceStatusLocked(devID); online {
				targetDevice = devID
				break
			}
		}
	}
	if targetDevice == "" {
		b.mu.Unlock()
		writeError(w, http.StatusServiceUnavailable, "目标设备当前离线，无法读取或更新设备配置")
		return
	}

	actionName := "get_config"
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		actionName = "update_config"
	}
	waiter := make(chan proto.ActionACK, 1)
	cmd := &proto.ActionCommand{
		ID:        fmt.Sprintf("act-cfg-%d", time.Now().UnixNano()),
		Action:    actionName,
		Payload:   updatePayload,
		Status:    "pending",
		CreatedAt: time.Now(),
	}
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

	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()

	select {
	case ack := <-waiter:
		if strings.EqualFold(ack.Status, "failed") {
			msg := strings.TrimSpace(ack.Error)
			if msg == "" {
				msg = "操作设备配置失败"
			}
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		if len(ack.Result) == 0 {
			writeError(w, http.StatusNotImplemented, "目标设备的 airhelm 版本暂不支持远程配置，请升级并重启本机 airhelm 后重试")
			return
		}
		var cfg proto.DeviceConfig
		if err := json.Unmarshal(ack.Result, &cfg); err != nil {
			writeError(w, http.StatusInternalServerError, "解析设备配置失败")
			return
		}
		if actionName == "update_config" {
			b.mu.Lock()
			b.InvalidateDeviceCachesLocked(targetDevice)
			b.mu.Unlock()
			b.NotifyHomeEvent(targetDevice, "tasks")
		}
		writeSuccess(w, map[string]any{
			"deviceId": targetDevice,
			"config":   cfg,
		})
	case <-timer.C:
		cleanupWaiter()
		writeError(w, http.StatusGatewayTimeout, "等待本地设备响应超时，请稍后重试")
	case <-r.Context().Done():
		cleanupWaiter()
	}
}

func extractTaskIDFromRequest(r *http.Request) string {
	taskID := r.URL.Query().Get("id")
	if taskID == "" {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) >= 4 {
			taskID = parts[3]
		}
	}
	return taskID
}

func (s *Server) HandleGetTaskDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireTaskSession(w, r)
	if !ok {
		return
	}
	taskID := extractTaskIDFromRequest(r)
	if taskID == "" {
		writeError(w, http.StatusBadRequest, "缺少任务 ID 参数")
		return
	}

	b := s.broker
	b.MarkDetailTaskActive(taskID)

	if ownerDev := b.GetTaskDevice(taskID); ownerDev != "" && !sess.OwnsDevice(ownerDev) &&
		(r.URL.Query().Get("deviceId") == "" || !proto.IsNativeTaskID(taskID)) {
		writeError(w, http.StatusForbidden, "无权访问此任务会话")
		return
	}

	tCopy := b.GetTaskByIDForSession(taskID, sess)
	if tCopy == nil {
		if s.taskForbiddenByGrant(sess, taskID) {
			writeError(w, http.StatusForbidden, "受限分享会话无权访问此仓库的任务")
			return
		}
		writeError(w, http.StatusNotFound, fmt.Sprintf("未找到编号为 %s 的任务", taskID))
		return
	}

	needsHydration := tCopy.DetailOmitted || (len(tCopy.ChatHistory) == 0 && !tCopy.NativeHistoryReady && proto.IsNativeTaskID(taskID))
	if needsHydration {
		subCh, unsub := b.SubscribeTask(taskID, sess.DeviceIDs)
		defer unsub()
		b.NotifyDeviceAction(tCopy.DeviceID)
		select {
		case updated := <-subCh:
			if updated != nil && (!updated.DetailOmitted || len(updated.ChatHistory) > 0) {
				tCopy = updated
			}
		case <-r.Context().Done():
			return
		case <-time.After(3500 * time.Millisecond):
		}
	}

	writeSuccess(w, tCopy)
}

func startSSE(w http.ResponseWriter) *http.ResponseController {
	controller := http.NewResponseController(w)
	// The server's request-wide deadline is unsuitable for an idle stream.
	_ = controller.SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	return controller
}

func writeSSEFrame(w http.ResponseWriter, controller *http.ResponseController, format string, args ...any) bool {
	_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
	defer func() { _ = controller.SetWriteDeadline(time.Time{}) }()
	_, err := fmt.Fprintf(w, format, args...)
	return err == nil && controller.Flush() == nil
}

type taskDeltaFrame struct {
	ID                  string                    `json:"id"`
	DeviceID            string                    `json:"deviceId,omitempty"`
	ClientHostname      string                    `json:"clientHostname,omitempty"`
	SyncRevision        uint64                    `json:"syncRevision,omitempty"`
	CurrentVersion      int                       `json:"currentVersion,omitempty"`
	Status              proto.TaskStatus          `json:"status"`
	CurrentStage        string                    `json:"currentStage"`
	CurrentExecutionID  string                    `json:"currentExecutionId,omitempty"`
	ActionPending       string                    `json:"actionPending,omitempty"`
	ErrorMessage        string                    `json:"errorMessage,omitempty"`
	Title               string                    `json:"title,omitempty"`
	Model               string                    `json:"model,omitempty"`
	Engine              string                    `json:"engine,omitempty"`
	Env                 string                    `json:"env,omitempty"`
	RepoName            string                    `json:"repoName,omitempty"`
	ReasoningEffort     string                    `json:"reasoningEffort,omitempty"`
	IsPinned            bool                      `json:"isPinned"`
	IsArchived          bool                      `json:"isArchived"`
	UpdatedAt           time.Time                 `json:"updatedAt"`
	LastMessageAt       time.Time                 `json:"lastMessageAt,omitempty"`
	LastMessageRole     string                    `json:"lastMessageRole,omitempty"`
	NativeControl       string                    `json:"nativeControl,omitempty"`
	NativeControlReason string                    `json:"nativeControlReason,omitempty"`
	NativeActiveTurnID  string                    `json:"nativeActiveTurnId,omitempty"`
	NativeHistoryReady  bool                      `json:"nativeHistoryReady"`
	NativeHistoryCursor string                    `json:"nativeHistoryCursor"`
	NativeCapabilities  *proto.NativeCapabilities `json:"nativeCapabilities,omitempty"`
	LastAction          *proto.ActionSummary      `json:"lastAction,omitempty"`
	PendingApproval     *proto.ApprovalRequest    `json:"pendingApproval,omitempty"`
	ApprovalMode        string                    `json:"approvalMode,omitempty"`
	ApprovalRules       []proto.ApprovalRule      `json:"approvalRules"`
	QueuedPrompts       []proto.QueuedPromptItem  `json:"queuedPrompts"`
	MRURL               string                    `json:"mrUrl,omitempty"`
	MRIID               int                       `json:"mrIid,omitempty"`
	MRStatus            string                    `json:"mrStatus,omitempty"`
	MRMerged            bool                      `json:"mrMerged"`
	MRClosed            bool                      `json:"mrClosed"`
	DiffChanged         bool                      `json:"diffChanged,omitempty"`
	DiffSummary         string                    `json:"diffSummary,omitempty"`
	BaseHistoryCount    int                       `json:"baseHistoryCount"`
	ReplaceFrom         int                       `json:"replaceFrom"`
	TailMessages        []proto.ChatMessage       `json:"tailMessages"`
}

func buildTaskDelta(prev, next *proto.Task) (*taskDeltaFrame, bool) {
	if prev == nil || next == nil || prev.ID == "" || prev.ID != next.ID {
		return nil, false
	}
	prevLen := len(prev.ChatHistory)
	nextLen := len(next.ChatHistory)
	if prevLen == 0 || nextLen < prevLen || nextLen-prevLen > 2 {
		return nil, false
	}
	if len(prev.LogSummary) != len(next.LogSummary) || len(prev.Attachments) != len(next.Attachments) {
		return nil, false
	}
	prefixEnd := prevLen - 1
	for i := 0; i < prefixEnd; i++ {
		pm, nm := prev.ChatHistory[i], next.ChatHistory[i]
		if pm.ID != nm.ID || pm.Role != nm.Role || pm.Status != nm.Status ||
			pm.Content != nm.Content || len(pm.Parts) != len(nm.Parts) ||
			pm.DiffSummary != nm.DiffSummary || pm.MRURL != nm.MRURL || pm.Error != nm.Error {
			return nil, false
		}
		for j := range nm.Parts {
			pp, np := pm.Parts[j], nm.Parts[j]
			if pp.ID != np.ID || pp.Status != np.Status || len(pp.Text) != len(np.Text) || len(pp.Output) != len(np.Output) {
				return nil, false
			}
		}
	}
	diffChanged := prev.DiffSummary != next.DiffSummary
	queued := next.QueuedPrompts
	if queued == nil {
		queued = []proto.QueuedPromptItem{}
	}
	frame := &taskDeltaFrame{
		ID:                  next.ID,
		DeviceID:            next.DeviceID,
		ClientHostname:      next.ClientHostname,
		SyncRevision:        next.SyncRevision,
		CurrentVersion:      next.CurrentVersion,
		Status:              next.Status,
		CurrentStage:        next.CurrentStage,
		CurrentExecutionID:  next.CurrentExecutionID,
		ActionPending:       next.ActionPending,
		ErrorMessage:        next.ErrorMessage,
		Title:               next.Title,
		Model:               next.Model,
		Engine:              next.Engine,
		Env:                 next.Env,
		RepoName:            next.RepoName,
		ReasoningEffort:     next.ReasoningEffort,
		IsPinned:            next.IsPinned,
		IsArchived:          next.IsArchived,
		UpdatedAt:           next.UpdatedAt,
		LastMessageAt:       next.LastMessageAt,
		LastMessageRole:     next.LastMessageRole,
		NativeControl:       next.NativeControl,
		NativeControlReason: next.NativeControlReason,
		NativeActiveTurnID:  next.NativeActiveTurnID,
		NativeHistoryReady:  next.NativeHistoryReady,
		NativeHistoryCursor: next.NativeHistoryCursor,
		NativeCapabilities:  next.NativeCapabilities,
		LastAction:          next.LastAction,
		PendingApproval:     next.PendingApproval,
		ApprovalMode:        next.ApprovalMode,
		ApprovalRules:       next.ApprovalRules,
		QueuedPrompts:       queued,
		MRURL:               next.MRURL,
		MRIID:               next.MRIID,
		MRStatus:            next.MRStatus,
		MRMerged:            next.MRMerged,
		MRClosed:            next.MRClosed,
		DiffChanged:         diffChanged,
		BaseHistoryCount:    prevLen,
		ReplaceFrom:         prefixEnd,
		TailMessages:        next.ChatHistory[prefixEnd:],
	}
	if diffChanged {
		frame.DiffSummary = next.DiffSummary
	}
	return frame, true
}

func (s *Server) HandleTaskSSE(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireTaskSession(w, r)
	if !ok {
		return
	}
	taskID := extractTaskIDFromRequest(r)
	if taskID == "" {
		writeError(w, http.StatusBadRequest, "缺少任务 ID 参数")
		return
	}

	skipInit := r.URL.Query().Get("skipInit") == "1" || r.URL.Query().Get("skipInit") == "true"
	deltaMode := r.URL.Query().Get("delta") == "1" || r.URL.Query().Get("delta") == "true"

	b := s.broker
	if ownerDev := b.GetTaskDevice(taskID); ownerDev != "" && !sess.OwnsDevice(ownerDev) &&
		(r.URL.Query().Get("deviceId") == "" || !proto.IsNativeTaskID(taskID)) {
		writeError(w, http.StatusForbidden, "无权访问此任务会话")
		return
	}
	initTask := b.GetTaskByIDForSession(taskID, sess)
	if initTask == nil && s.taskForbiddenByGrant(sess, taskID) {
		writeError(w, http.StatusForbidden, "受限分享会话无权访问此仓库的任务")
		return
	}

	controller := startSSE(w)

	taskCh, revokedCh, unsubscribe := b.SubscribeTaskSession(taskID, sess.SessionID, sess.DeviceIDs)
	defer unsubscribe()
	if initTask != nil && (initTask.DetailOmitted || (len(initTask.ChatHistory) == 0 && proto.IsNativeTaskID(taskID))) {
		b.NotifyDeviceAction(initTask.DeviceID)
	}

	var lastSent *proto.Task
	if skipInit {
		if !writeSSEFrame(w, controller, "event: ready\ndata: {\"ok\":true}\n\n") {
			return
		}
	} else if initTask != nil {
		if data, err := json.Marshal(initTask); err == nil && !writeSSEFrame(w, controller, "event: task\ndata: %s\n\n", data) {
			return
		}
		lastSent = initTask
	}

	pingTicker := time.NewTicker(15 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-revokedCh:
			return
		case <-pingTicker.C:
			if live := s.pairing.GetSessionSnapshot(sess.SessionID); live == nil || len(live.ActiveDeviceIDs()) == 0 {
				return
			}
			if !writeSSEFrame(w, controller, ": keepalive\n\n") {
				return
			}
		case t, ok := <-taskCh:
			if !ok {
				return
			}
			live := s.pairing.GetSessionSnapshot(sess.SessionID)
			if live == nil || len(live.ActiveDeviceIDs()) == 0 {
				return
			}
			if t != nil && t.DeviceID != "" && (!live.OwnsDevice(t.DeviceID) || !live.RepoAllowed(t.DeviceID, t.RepoName)) {
				continue
			}
			if deltaMode && lastSent != nil {
				if delta, ok := buildTaskDelta(lastSent, t); ok {
					if data, err := json.Marshal(delta); err == nil {
						if !writeSSEFrame(w, controller, "event: task_delta\ndata: %s\n\n", data) {
							return
						}
						lastSent = t
						continue
					}
				}
			}
			if data, err := json.Marshal(t); err == nil && !writeSSEFrame(w, controller, "event: task\ndata: %s\n\n", data) {
				return
			}
			lastSent = t
		}
	}
}

func (s *Server) HandleHomeSSE(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}

	controller := startSSE(w)

	evCh, revokedCh, unsubscribe := s.broker.SubscribeHomeSession(sess.SessionID, sess.DeviceIDs)
	defer unsubscribe()

	if !writeSSEFrame(w, controller, "event: ready\ndata: {\"ok\":true}\n\n") {
		return
	}

	pingTicker := time.NewTicker(15 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-revokedCh:
			return
		case <-pingTicker.C:
			if live := s.pairing.GetSessionSnapshot(sess.SessionID); live == nil || len(live.ActiveDeviceIDs()) == 0 {
				return
			}
			if !writeSSEFrame(w, controller, ": keepalive\n\n") {
				return
			}
		case ev, ok := <-evCh:
			if !ok {
				return
			}
			live := s.pairing.GetSessionSnapshot(sess.SessionID)
			if live == nil || len(live.ActiveDeviceIDs()) == 0 {
				return
			}
			if ev.DeviceID != "" && !live.OwnsDevice(ev.DeviceID) {
				continue
			}
			if data, err := json.Marshal(ev); err == nil && !writeSSEFrame(w, controller, "event: refresh\ndata: %s\n\n", data) {
				return
			}
		}
	}
}

// HandleDeviceActionsSSE streams instant wakeup events to an authenticated airhelm device whenever new actions arrive.
func (s *Server) HandleDeviceActionsSSE(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	deviceID, ok := s.pairing.AuthenticateDevice(r, r.Header.Get("X-Agent-Device-ID"), "")
	if !ok || deviceID == "" {
		writeError(w, http.StatusUnauthorized, "未授权的设备流订阅: 设备密钥无效")
		return
	}

	controller := startSSE(w)

	ch, unsubscribe := s.broker.SubscribeDeviceActions(deviceID)
	defer unsubscribe()

	wakeupFrame := func(reason string) string {
		payload := map[string]any{"reason": reason}
		if active := s.broker.GetActiveSubscribedTasks(deviceID); len(active) > 0 {
			payload["activeTasks"] = active
		}
		raw, _ := json.Marshal(payload)
		return string(raw)
	}

	if !writeSSEFrame(w, controller, "event: ready\ndata: {\"ok\":true}\n\n") {
		return
	}
	if (s.broker.HasPendingActions(deviceID) || len(s.broker.GetActiveSubscribedTasks(deviceID)) > 0) &&
		!writeSSEFrame(w, controller, "event: wakeup\ndata: %s\n\n", wakeupFrame("pending")) {
		return
	}

	pingTicker := time.NewTicker(15 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-pingTicker.C:
			if !writeSSEFrame(w, controller, ": keepalive\n\n") {
				return
			}
		case _, open := <-ch:
			if !open {
				return
			}
			if !writeSSEFrame(w, controller, "event: wakeup\ndata: %s\n\n", wakeupFrame("action")) {
				return
			}
		}
	}
}

func (s *Server) HandlePostTaskAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireTaskSession(w, r)
	if !ok {
		return
	}
	taskID := extractTaskIDFromRequest(r)
	if taskID == "" {
		writeError(w, http.StatusBadRequest, "缺少任务 ID 参数")
		return
	}

	bodyBytes, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 10<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid action body (read error): %v", err))
		return
	}
	var req ActionReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid action body: %v", err))
		return
	}
	if req.Payload == nil {
		req.Payload = make(map[string]any)
	}

	b := s.broker
	b.mu.Lock()
	defer b.mu.Unlock()

	targetDevice := ""
	native := proto.IsNativeTaskID(taskID)
	var targetTask *proto.Task
	for _, devID := range sess.DeviceIDs {
		for _, t := range b.clientTasks[devID] {
			if t != nil && t.ID == taskID {
				if native && targetDevice != "" && time.Since(b.lastHeartbeat[devID]) <= 35*time.Second && time.Since(b.lastHeartbeat[targetDevice]) <= 35*time.Second {
					writeError(w, http.StatusConflict, "多个在线设备上报了同一原生会话，无法确认控制目标")
					return
				}
				if native && targetDevice != "" && time.Since(b.lastHeartbeat[devID]) > 35*time.Second {
					break
				}
				targetDevice = devID
				targetTask = t
				break
			}
		}
		if targetDevice != "" && !native {
			break
		}
	}

	if targetDevice == "" {
		writeError(w, http.StatusNotFound, fmt.Sprintf("在已绑定设备中未找到任务 %s，请确认本地 airhelm 正在运行", taskID))
		return
	}
	if !sess.RepoAllowed(targetDevice, targetTask.RepoName) {
		writeError(w, http.StatusForbidden, "受限分享会话无权操作此仓库的任务")
		return
	}
	if reqRepo, _ := req.Payload["repo"].(string); strings.TrimSpace(reqRepo) != "" && !sess.RepoAllowed(targetDevice, reqRepo) {
		writeError(w, http.StatusForbidden, fmt.Sprintf("受限分享会话无权操作仓库【%s】", reqRepo))
		return
	}
	isExecAction := req.Action == "approve_gate" || req.Action == "approve_readonly" ||
		req.Action == "set_approval_mode" || req.Action == "clear_approval_rules" ||
		req.Action == "revert_file" || req.Action == "rollback_round" ||
		req.Action == "mount_repo" || req.Action == "prompt" ||
		req.Action == "correct" || req.Action == "chat" || req.Action == "steer" ||
		proto.IsNativePromptAction(req.Action)
	if !sess.IsDeviceOwner(targetDevice) && isExecAction {
		taskEngine := targetTask.Engine
		if reqAgent, _ := req.Payload["agent"].(string); strings.TrimSpace(reqAgent) != "" {
			taskEngine = strings.TrimSpace(reqAgent)
		}
		if taskEngine != "" && !sess.EngineAllowed(targetDevice, taskEngine) {
			writeError(w, http.StatusForbidden, fmt.Sprintf("受限分享会话无权使用引擎【%s】", taskEngine))
			return
		}
		ceiling := sess.ApprovalCeilingFor(targetDevice)
		switch req.Action {
		case "mount_repo":
			if ceiling == ApprovalCeilingReadOnly {
				writeError(w, http.StatusForbidden, "当前分享会话为只读权限，禁止切换挂载仓库并执行写入")
				return
			}
		case "approve_gate", "clear_approval_rules":
			if ceiling == ApprovalCeilingReadOnly {
				writeError(w, http.StatusForbidden, "当前分享会话为只读权限，禁止批准写入执行或修改审批规则")
				return
			}
		case "revert_file", "rollback_round":
			if ceiling == ApprovalCeilingReadOnly {
				writeError(w, http.StatusForbidden, "当前分享会话为只读权限，禁止回滚或修改工作区文件")
				return
			}
		case "set_approval_mode":
			modeStr, _ := req.Payload["approvalMode"].(string)
			eff, allowed, errMsg := sess.ClampApprovalForDevice(targetDevice, modeStr)
			if !allowed {
				writeError(w, http.StatusForbidden, errMsg)
				return
			}
			req.Payload["approvalMode"] = eff
		default:
			if req.Action != "approve_readonly" {
				rawMode, _ := req.Payload["approvalMode"].(string)
				effectiveMode := rawMode
				if strings.TrimSpace(effectiveMode) == "" {
					effectiveMode = targetTask.ApprovalMode
				}
				eff, allowed, errMsg := sess.ClampApprovalForDevice(targetDevice, effectiveMode)
				if !allowed {
					if strings.TrimSpace(rawMode) != "" {
						writeError(w, http.StatusForbidden, errMsg)
						return
					}
					// If caller didn't explicitly request an elevated mode, clamp existing task mode down to ceiling.
					eff = ceiling
				}
				if ceiling == ApprovalCeilingReadOnly {
					eff = ApprovalCeilingReadOnly
					targetTask.ApprovalMode = ApprovalCeilingReadOnly
				} else if targetTask.ApprovalMode == ApprovalCeilingAuto && eff != ApprovalCeilingAuto {
					targetTask.ApprovalMode = eff
				}
				if req.Payload == nil {
					req.Payload = map[string]any{}
				}
				req.Payload["approvalMode"] = eff
			}
		}
	}
	if time.Since(b.lastHeartbeat[targetDevice]) > 35*time.Second {
		writeError(w, http.StatusServiceUnavailable, "目标电脑设备已离线，无法下发实时控制指令")
		return
	}

	if native || targetTask.IsExternalMirror {
		s.dispatchNativeActionLocked(w, targetDevice, targetTask, req)
		return
	}

	if req.Action == "revert_file" {
		fp, _ := req.Payload["filePath"].(string)
		if strings.TrimSpace(fp) == "" {
			fp, _ = req.Payload["path"].(string)
		}
		fp = strings.TrimSpace(fp)
		if fp == "" {
			writeError(w, http.StatusBadRequest, "缺少要还原的文件路径 filePath")
			return
		}
		req.Payload["filePath"] = fp
	}

	prompt, _ := req.Payload["prompt"].(string)
	if req.Action == "correct" || req.Action == "prompt" || req.Action == "chat" {
		for _, existing := range b.pendingActions[targetDevice] {
			if existing.TaskID == taskID && existing.Action == req.Action {
				if ep, ok := existing.Payload["prompt"].(string); ok && ep == prompt && time.Since(existing.CreatedAt) < 5*time.Second {
					writeSuccess(w, map[string]any{
						"message":  "相同指令已在队列中，请勿重复发送",
						"actionId": existing.ID,
						"status":   existing.Status,
					})
					return
				}
			}
		}
	}

	if rawAtts, ok := req.Payload["attachments"]; ok && rawAtts != nil {
		actionAtts := proto.ParseTaskAttachments(rawAtts)
		actionAtts = s.enrichAttachmentDownloadURLsLocked(r.Context(), sess, actionAtts)
		req.Payload["attachments"] = actionAtts
	}

	cmd := &proto.ActionCommand{
		ID:        fmt.Sprintf("act-%d", time.Now().UnixNano()),
		TaskID:    taskID,
		Action:    req.Action,
		Payload:   req.Payload,
		Status:    "pending",
		CreatedAt: time.Now(),
	}
	b.pendingActions[targetDevice] = append(b.pendingActions[targetDevice], cmd)
	b.actionHistory[cmd.ID] = cmd
	b.SetTaskDevice(taskID, targetDevice)

	if targetTask != nil {
		targetTask.ActionPending = req.Action
		switch req.Action {
		case "pause", "stop":
			targetTask.CurrentStage = "⏸️ 正在下发中止指令至本地客户端..."
		case "rename":
			if newTitle, ok := req.Payload["title"].(string); ok && strings.TrimSpace(newTitle) != "" {
				targetTask.Title = strings.TrimSpace(newTitle)
			}
			targetTask.CurrentStage = "✏️ 任务标题已更新"
		case "switch_env", "update_env":
			if envStr, ok := req.Payload["env"].(string); ok && (envStr == "test" || envStr == "prod") {
				targetTask.Env = envStr
			}
			targetTask.CurrentStage = fmt.Sprintf("运行环境已切换为 %s", targetTask.Env)
		case "pin":
			targetTask.IsPinned = true
			targetTask.CurrentStage = "📌 会话已置顶"
		case "unpin":
			targetTask.IsPinned = false
			targetTask.CurrentStage = "会话已取消置顶"
		case "archive":
			targetTask.IsArchived = true
			targetTask.CurrentStage = "📦 会话已归档 (工作区现场完整保留)"
		case "unarchive":
			targetTask.IsArchived = false
			targetTask.CurrentStage = "会话已恢复至活跃列表"
		case "cancel_queue", "cancel_queued_prompt":
			promptID, _ := req.Payload["promptId"].(string)
			if promptID != "" {
				var remaining []proto.QueuedPromptItem
				for _, q := range targetTask.QueuedPrompts {
					if q.ID != promptID {
						remaining = append(remaining, q)
					}
				}
				targetTask.QueuedPrompts = remaining
				targetTask.CurrentStage = "已撤回排队指令"
			}
		case "approve_gate":
			targetTask.Status = proto.StatusRunning
			targetTask.PendingApproval = nil
			targetTask.CurrentStage = "✅ 已批准执行，正在启动..."
		case "approve_readonly":
			targetTask.ApprovalMode = "read-only"
			targetTask.Status = proto.StatusRunning
			targetTask.PendingApproval = nil
			targetTask.CurrentStage = "🔍 已切换只读分析模式，正在启动..."
		case "reject_gate":
			targetTask.Status = proto.StatusPaused
			targetTask.PendingApproval = nil
			targetTask.CurrentStage = "🛑 已拒绝此次写入操作"
		case "set_approval_mode":
			if modeStr, ok := req.Payload["approvalMode"].(string); ok && (modeStr == "auto" || modeStr == "ask" || modeStr == "read-only") {
				targetTask.ApprovalMode = modeStr
				targetTask.CurrentStage = fmt.Sprintf("执行权限已切换为 %s", modeStr)
			}
		case "clear_approval_rules":
			ruleID, _ := req.Payload["ruleId"].(string)
			if strings.TrimSpace(ruleID) == "" {
				targetTask.ApprovalRules = nil
			} else {
				var kept []proto.ApprovalRule
				for _, r := range targetTask.ApprovalRules {
					if r.ID != ruleID {
						kept = append(kept, r)
					}
				}
				targetTask.ApprovalRules = kept
			}
			targetTask.CurrentStage = "🛡️ 已更新本会话审批记忆规则"
		case "revert_file":
			fp, _ := req.Payload["filePath"].(string)
			targetTask.CurrentStage = fmt.Sprintf("↩️ 正在丢弃文件改动: %s...", fp)
		case "rollback_round":
			targetTask.CurrentStage = "↩️ 正在回滚本轮工作区改动..."
		default:
			isUrgent, _ := req.Payload["urgent"].(bool)
			isSteer, _ := req.Payload["steer"].(bool)
			urgent := isUrgent || isSteer
			actionAtts := proto.ParseTaskAttachments(req.Payload["attachments"])
			if len(actionAtts) > 0 {
				targetTask.Attachments = append(targetTask.Attachments, actionAtts...)
			}
			isQueued := (targetTask.Status == proto.StatusRunning || len(targetTask.QueuedPrompts) > 0) && !urgent
			if isQueued {
				alreadyQueued := false
				for _, q := range targetTask.QueuedPrompts {
					if strings.TrimSpace(q.Prompt) == strings.TrimSpace(prompt) {
						alreadyQueued = true
						break
					}
				}
				queueID, _ := req.Payload["queueId"].(string)
				if queueID == "" {
					queueID = fmt.Sprintf("q-%d", time.Now().UnixNano())
					req.Payload["queueId"] = queueID
				}
				if !alreadyQueued {
					targetTask.QueuedPrompts = append(targetTask.QueuedPrompts, proto.QueuedPromptItem{
						ID:          queueID,
						Prompt:      prompt,
						Repo:        targetTask.RepoName,
						Attachments: actionAtts,
						CreatedAt:   time.Now(),
					})
				}
			} else {
				if prompt != "" {
					hasRecentSame := false
					for i := len(targetTask.ChatHistory) - 1; i >= 0 && i >= len(targetTask.ChatHistory)-5; i-- {
						if targetTask.ChatHistory[i].Role == "user" && strings.TrimSpace(targetTask.ChatHistory[i].Content) == strings.TrimSpace(prompt) && (i == len(targetTask.ChatHistory)-1 || time.Since(targetTask.ChatHistory[i].CreatedAt) < 60*time.Second) {
							hasRecentSame = true
							break
						}
					}
					if !hasRecentSame {
						targetTask.ChatHistory = append(targetTask.ChatHistory, proto.ChatMessage{
							Role:        "user",
							Content:     prompt,
							CreatedAt:   time.Now(),
							Attachments: actionAtts,
						})
					}
				}
				targetTask.Status = proto.StatusRunning
				if urgent {
					targetTask.CurrentStage = "正在打断并执行新指令..."
				} else {
					targetTask.CurrentStage = "Thinking..."
				}
			}
			if envStr, ok := req.Payload["env"].(string); ok && envStr != "" {
				targetTask.Env = envStr
			}
			if modelStr, ok := req.Payload["model"].(string); ok && modelStr != "" {
				targetTask.Model = modelStr
			}
			if agentStr, ok := req.Payload["agent"].(string); ok && agentStr != "" {
				targetTask.Engine = agentStr
			}
			if modeStr, ok := req.Payload["approvalMode"].(string); ok && (modeStr == "auto" || modeStr == "ask" || modeStr == "read-only") {
				targetTask.ApprovalMode = modeStr
			}
		}

		b.SetTaskDevice(targetTask.ID, targetDevice)
		b.BroadcastTask(targetDevice, targetTask)
		b.NotifyHomeEvent(targetDevice, "tasks")
	}
	b.persistDeviceLocked(targetDevice, true)
	b.NotifyDeviceAction(targetDevice)

	writeSuccess(w, map[string]any{
		"message":  "控制指令已就绪，正在派发至本地电脑",
		"actionId": cmd.ID,
		"status":   "pending",
	})
}

func (s *Server) HandlePostClaim(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}

	bodyBytes, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 10<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid claim body (read error): %v", err))
		return
	}
	var req ClaimReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid claim body: %v", err))
		return
	}
	req.Input = strings.TrimSpace(req.Input)
	if req.Input == "" {
		writeError(w, http.StatusBadRequest, "排障内容不能为空")
		return
	}
	deviceIDs, ok := boundDeviceIDs(w, sess, req.DeviceID)
	if !ok {
		return
	}

	b := s.broker
	b.mu.Lock()
	defer b.mu.Unlock()

	targetDevice := ""
	resolvedRepoPath := ""
	resolvedApprovalMode := req.ApprovalMode
	missingReason := ""
	forbiddenReason := ""
	for _, devID := range deviceIDs {
		lastTime, ok := b.lastHeartbeat[devID]
		if !ok || time.Since(lastTime) >= 35*time.Second {
			continue
		}
		if !sess.IsDeviceOwner(devID) {
			if !sess.RepoAllowed(devID, req.Repo) {
				forbiddenReason = fmt.Sprintf("受限分享会话无权在仓库【%s】创建任务", req.Repo)
				continue
			}
			if req.Agent != "" && !sess.EngineAllowed(devID, req.Agent) {
				forbiddenReason = fmt.Sprintf("受限分享会话无权使用引擎【%s】", req.Agent)
				continue
			}
			effMode, modeAllowed, modeErr := sess.ClampApprovalForDevice(devID, req.ApprovalMode)
			if !modeAllowed {
				forbiddenReason = modeErr
				continue
			}
			resolvedApprovalMode = effMode
		} else {
			resolvedApprovalMode = req.ApprovalMode
		}
		candidateRepoPath := ""
		if req.Repo != "" && req.Repo != "未指定仓库" {
			if detail, known := b.clientRepoDetails[devID][req.Repo]; req.DeviceID != "" && known && detail.Path == "" {
				missingReason = fmt.Sprintf("所选设备上的仓库【%s】本地路径未就绪，请检查本地配置或工作区目录", req.Repo)
				continue
			} else if known && detail.Path != "" {
				candidateRepoPath = detail.Path
			}
			hasRepo := false
			for _, rp := range b.clientRepos[devID] {
				if rp == req.Repo {
					hasRepo = true
					break
				}
			}
			if !hasRepo {
				if rds, ok := b.clientRepoDetails[devID]; ok {
					if _, ok2 := rds[req.Repo]; ok2 {
						hasRepo = true
					}
				}
			}
			if !hasRepo {
				for _, t := range b.clientTasks[devID] {
					if t != nil && t.RepoName == req.Repo && t.RepoPath != "" {
						hasRepo = true
						candidateRepoPath = t.RepoPath
						break
					}
				}
			}
			if !hasRepo {
				missingReason = fmt.Sprintf("所选设备缺少目标仓库【%s】，请确认本地已配置或刷新仓库列表", req.Repo)
				continue
			}
		}
		if req.Agent != "" {
			hasEngine := false
			for _, eng := range b.clientEngines[devID] {
				if strings.EqualFold(eng.Value, req.Agent) {
					hasEngine = true
					break
				}
			}
			if !hasEngine && len(b.clientEngines[devID]) > 0 {
				missingReason = fmt.Sprintf("所选设备缺少可用引擎【%s】", req.Agent)
				continue
			}
		}
		targetDevice = devID
		resolvedRepoPath = candidateRepoPath
		break
	}

	if targetDevice == "" {
		if forbiddenReason != "" && missingReason == "" {
			writeError(w, http.StatusForbidden, forbiddenReason)
			return
		}
		if req.DeviceID != "" {
			if online, _, _ := b.deviceStatusLocked(req.DeviceID); !online {
				writeError(w, http.StatusServiceUnavailable, "所选设备已离线，无法发起会话")
			} else if forbiddenReason != "" {
				writeError(w, http.StatusForbidden, forbiddenReason)
			} else if missingReason != "" {
				writeError(w, http.StatusServiceUnavailable, missingReason)
			} else {
				writeError(w, http.StatusServiceUnavailable, "所选设备缺少目标仓库或可用引擎")
			}
			return
		}
		if req.Repo != "" && req.Repo != "未指定仓库" {
			writeError(w, http.StatusServiceUnavailable, fmt.Sprintf("未在已绑定设备中检测到包含【%s】仓库且运行中的 airhelm，请确认本地守护节点已启动", req.Repo))
		} else {
			writeError(w, http.StatusServiceUnavailable, "未检测到在线的已绑定电脑设备，请在本地终端执行 `airhelm up -d`")
		}
		return
	}

	req.ApprovalMode = resolvedApprovalMode
	if !sess.IsDeviceOwner(targetDevice) && req.Agent == "" {
		if g := sess.DeviceGrantFor(targetDevice); g != nil && len(g.AllowedEngines) > 0 {
			picked := ""
			for _, eng := range b.clientEngines[targetDevice] {
				if sess.EngineAllowed(targetDevice, eng.Value) {
					picked = eng.Value
					break
				}
			}
			if picked == "" {
				picked = g.AllowedEngines[0]
			}
			req.Agent = picked
		}
	}

	trimmedInput := strings.TrimSpace(req.Input)
	taskID := strings.TrimSpace(req.TaskID)
	if taskID != "" {
		if ownerDev := b.GetTaskDevice(taskID); ownerDev != "" && ownerDev != targetDevice {
			taskID = proto.GenerateTaskID()
		}
	} else {
		taskID = proto.GenerateTaskID()
	}
	title := proto.ExtractSmartTitle(trimmedInput)

	claimAtts := proto.ParseTaskAttachments(req.Attachments)
	claimAtts = s.enrichAttachmentDownloadURLsLocked(r.Context(), sess, claimAtts)

	payload := map[string]any{
		"input":         req.Input,
		"agent":         req.Agent,
		"model":         req.Model,
		"repo":          req.Repo,
		"env":           req.Env,
		"approval_mode": req.ApprovalMode,
		"task_id":       taskID,
		"attachments":   claimAtts,
	}
	if resolvedRepoPath != "" {
		payload["repo_path"] = resolvedRepoPath
	}

	cmd := &proto.ActionCommand{
		ID:        fmt.Sprintf("claim-%d", time.Now().UnixNano()),
		Action:    "claim",
		Payload:   payload,
		Status:    "pending",
		CreatedAt: time.Now(),
	}

	b.pendingActions[targetDevice] = append(b.pendingActions[targetDevice], cmd)
	b.actionHistory[cmd.ID] = cmd
	b.SetTaskDevice(taskID, targetDevice)

	optimisticTask := &proto.Task{
		ID:            taskID,
		SourceType:    "chat",
		SourceID:      taskID,
		Title:         title,
		Severity:      "一般",
		Priority:      "P2",
		Status:        proto.StatusRunning,
		RepoName:      req.Repo,
		Engine:        req.Agent,
		Model:         req.Model,
		Env:           req.Env,
		ApprovalMode:  req.ApprovalMode,
		RawContent:    req.Input,
		CurrentPrompt: req.Input,
		CurrentStage:  "🚀 正在切出隔离分支并初始化工作区...",
		Attachments:   claimAtts,
		ChatHistory: []proto.ChatMessage{
			{Role: "user", Content: req.Input, CreatedAt: time.Now(), Attachments: claimAtts},
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
		LogSummary: []string{
			fmt.Sprintf("🚀 任务已派发至本地 Agent，正在为 %s 切出隔离分支并拉起模型推进...", taskID),
		},
	}

	exists := false
	for _, t := range b.clientTasks[targetDevice] {
		if t != nil && t.ID == taskID {
			exists = true
			break
		}
	}
	if !exists {
		b.clientTasks[targetDevice] = append([]*proto.Task{optimisticTask}, b.clientTasks[targetDevice]...)
	}
	b.InvalidateDeviceCachesLocked(targetDevice)
	b.persistDeviceLocked(targetDevice, true)
	b.NotifyHomeEvent(targetDevice, "tasks")
	b.NotifyDeviceAction(targetDevice)

	writeSuccess(w, map[string]any{
		"message":  "排障任务已成功下发至本地守护进程",
		"actionId": cmd.ID,
		"taskId":   taskID,
		"deviceId": targetDevice,
		"status":   "pending",
	})
}

func (s *Server) HandleGetEngines(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	targetEngine := r.URL.Query().Get("engine")
	refresh := r.URL.Query().Get("refresh")
	requestedRefresh := refresh == "true" || refresh == "1"

	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	targetDevice := r.URL.Query().Get("deviceId")
	deviceIDs, ok := boundDeviceIDs(w, sess, targetDevice)
	if !ok {
		return
	}

	b := s.broker
	b.mu.Lock()
	defer b.mu.Unlock()

	if targetDevice == "" {
		latestHeartbeat := time.Time{}
		for _, devID := range deviceIDs {
			if lastTime := b.lastHeartbeat[devID]; lastTime.After(latestHeartbeat) {
				targetDevice = devID
				latestHeartbeat = lastTime
			}
		}
		if targetDevice == "" && len(deviceIDs) > 0 {
			targetDevice = deviceIDs[0]
		}
	}
	if targetEngine != "" && !sess.EngineAllowed(targetDevice, targetEngine) {
		writeError(w, http.StatusForbidden, fmt.Sprintf("受限分享会话无权使用引擎【%s】", targetEngine))
		return
	}
	online, _, _ := b.deviceStatusLocked(targetDevice)
	engines := b.clientEngines[targetDevice]
	if targetEngine != "" && !proto.SupportsEngineQuotaRefresh(targetEngine) {
		scopedSupported := false
		for _, eng := range engines {
			if eng.Value == targetEngine && eng.ScopedQuotaRefresh {
				scopedSupported = true
				break
			}
		}
		if !scopedSupported {
			writeError(w, http.StatusBadRequest, "该平台不支持站内额度刷新")
			return
		}
	}
	refreshing := false
	if online {
		for _, action := range b.pendingActions[targetDevice] {
			if action != nil && action.Action == "refresh_engines" && time.Since(action.CreatedAt) < engineRefreshTimeout {
				scope, _ := action.Payload["engine"].(string)
				refreshing = scope == "" || scope == targetEngine
				if requestedRefresh && !refreshing {
					writeError(w, http.StatusConflict, "另一平台正在刷新，请稍后重试")
					return
				}
				break
			}
		}
		if !refreshing && requestedRefresh {
			now := time.Now()
			action := &proto.ActionCommand{
				ID:        fmt.Sprintf("act-eng-%d", now.UnixNano()),
				Action:    "refresh_engines",
				Status:    "pending",
				CreatedAt: now,
			}
			if targetEngine != "" {
				supported := false
				for _, engine := range engines {
					if engine.Value == targetEngine && engine.ScopedQuotaRefresh {
						supported = true
						break
					}
				}
				if !supported {
					writeError(w, http.StatusConflict, "请更新本机 Agent 后再刷新单个平台额度")
					return
				}
				action.Payload = map[string]any{"engine": targetEngine}
			}
			b.pendingActions[targetDevice] = append(b.pendingActions[targetDevice], action)
			b.NotifyDeviceAction(targetDevice)
			refreshing = true
		}
	}

	if len(engines) == 0 {
		engines = proto.DefaultEngineCatalog(nil)
	}
	if !sess.IsDeviceOwner(targetDevice) {
		filtered := make([]proto.EngineInfo, 0, len(engines))
		for _, eng := range engines {
			if sess.EngineAllowed(targetDevice, eng.Value) {
				filtered = append(filtered, eng)
			}
		}
		engines = filtered
	}
	writeSuccess(w, map[string]any{
		"engines":    engines,
		"refreshing": refreshing,
		"online":     online,
	})
}

func (s *Server) HandleDeleteTask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireTaskSession(w, r)
	if !ok {
		return
	}

	taskID := r.URL.Query().Get("id")
	if taskID == "" {
		var req struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		taskID = req.ID
	}
	if taskID == "" {
		writeError(w, http.StatusBadRequest, "缺少任务 ID 参数")
		return
	}

	b := s.broker
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.deletionStateErr != nil {
		writeError(w, http.StatusServiceUnavailable, "会话删除记录不可用")
		return
	}

	targetDevice := ""
	var matchedTask *proto.Task
	for _, devID := range sess.DeviceIDs {
		for _, t := range b.clientTasks[devID] {
			if t != nil && (t.ID == taskID || proto.StripEnginePrefix(t.ID) == proto.StripEnginePrefix(taskID)) {
				targetDevice = devID
				matchedTask = t
				break
			}
		}
		if matchedTask != nil {
			break
		}
	}

	if matchedTask == nil {
		writeError(w, http.StatusNotFound, "任务不存在或您无权删除此任务")
		return
	}
	if !sess.IsDeviceOwner(targetDevice) {
		writeError(w, http.StatusForbidden, "受限分享会话禁止删除任务")
		return
	}

	previousDeleted := b.deletedTasks
	b.deletedTasks = maps.Clone(previousDeleted)
	now := time.Now()
	for _, id := range []string{matchedTask.ID, proto.StripEnginePrefix(matchedTask.ID), matchedTask.NativeSessionID} {
		if id != "" {
			b.deletedTasks[deletionKey(targetDevice, id)] = now
		}
	}

	previousActions := b.pendingActions[targetDevice]
	var remainingActions, discardedActions []*proto.ActionCommand
	hasPendingDelete := false
	for _, act := range previousActions {
		if act == nil {
			continue
		}
		if b.isTaskDeletedLocked(targetDevice, &proto.Task{ID: act.TaskID}) {
			if act.Action != "delete" {
				discardedActions = append(discardedActions, act)
				continue
			}
			if proto.StripEnginePrefix(act.TaskID) == proto.StripEnginePrefix(matchedTask.ID) {
				hasPendingDelete = true
			}
		}
		remainingActions = append(remainingActions, act)
	}
	var newDelete *proto.ActionCommand
	if !hasPendingDelete {
		newDelete = &proto.ActionCommand{
			ID:        fmt.Sprintf("%s%s-%d", deleteActionPrefix(targetDevice), matchedTask.ID, now.UnixNano()),
			TaskID:    matchedTask.ID,
			Action:    "delete",
			Status:    "pending",
			CreatedAt: now,
		}
		remainingActions = append(remainingActions, newDelete)
	}
	b.pendingActions[targetDevice] = remainingActions

	if err := b.persistDeletionsLocked(); err != nil {
		b.deletedTasks = previousDeleted
		b.pendingActions[targetDevice] = previousActions
		writeError(w, http.StatusServiceUnavailable, "无法保存会话删除记录，请重试")
		return
	}
	b.deletionStateDirty = false

	for _, act := range discardedActions {
		delete(b.actionHistory, act.ID)
	}
	if newDelete != nil {
		b.actionHistory[newDelete.ID] = newDelete
	}

	remaining := make([]*proto.Task, 0, len(b.clientTasks[targetDevice]))
	for _, t := range b.clientTasks[targetDevice] {
		if t != nil && !b.isTaskDeletedLocked(targetDevice, t) {
			remaining = append(remaining, t)
		}
	}
	b.clientTasks[targetDevice] = remaining
	b.InvalidateDeviceCachesLocked(targetDevice)
	b.persistDeviceLocked(targetDevice, true)
	b.DeleteTaskAssetsMemory(matchedTask)
	if b.sqlite != nil {
		b.sqlite.clearRoomAgentLocalTaskID(targetDevice, matchedTask.ID)
	}
	b.NotifyHomeEvent(targetDevice, "tasks")
	if newDelete != nil {
		b.NotifyDeviceAction(targetDevice)
	}

	s.deleteAssetTargetsAsync([]string{matchedTask.ID}, nil)

	writeSuccess(w, map[string]any{"id": taskID, "deleted": true, "message": "任务及本地隔离工作区已进入销毁流程"})
}

func filterOwnerDeviceIDs(w http.ResponseWriter, sess *SessionRecord, deviceIDs []string, errMsg string) ([]string, bool) {
	var owned []string
	for _, id := range deviceIDs {
		if sess.IsDeviceOwner(id) {
			owned = append(owned, id)
		}
	}
	if len(owned) == 0 {
		writeError(w, http.StatusForbidden, errMsg)
		return nil, false
	}
	return owned, true
}

func (s *Server) HandleGetDoctor(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	deviceIDs, ok := boundDeviceIDs(w, sess, r.URL.Query().Get("deviceId"))
	if !ok {
		return
	}
	deviceIDs, ok = filterOwnerDeviceIDs(w, sess, deviceIDs, "受限分享会话禁止查看本机环境体检")
	if !ok {
		return
	}

	b := s.broker
	b.mu.RLock()
	defer b.mu.RUnlock()

	activeClientCount := 0
	var activeHostname string
	var latestDoctor *proto.DoctorReport
	for _, devID := range deviceIDs {
		if online, _, hostname := b.deviceStatusLocked(devID); online {
			activeClientCount++
			if latestDoctor == nil && activeHostname == "" {
				activeHostname = hostname
			}
			if latestDoctor == nil && b.clientDoctor[devID] != nil {
				latestDoctor = b.clientDoctor[devID]
				activeHostname = hostname
			}
		}
	}

	if activeClientCount == 0 {
		writeSuccess(w, map[string]any{
			"isOnline":    false,
			"clientCount": 0,
			"hostname":    "",
			"message":     "当前未检测到已绑定的活跃设备 (离线)",
			"tip":         "请在本地终端执行 `airhelm up -d` 启动守护节点",
		})
		return
	}

	writeSuccess(w, map[string]any{
		"isOnline":    true,
		"clientCount": activeClientCount,
		"hostname":    activeHostname,
		"report":      latestDoctor,
	})
}

func (s *Server) HandlePostDoctorRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	deviceIDs, ok := boundDeviceIDs(w, sess, r.URL.Query().Get("deviceId"))
	if !ok {
		return
	}
	deviceIDs, ok = filterOwnerDeviceIDs(w, sess, deviceIDs, "受限分享会话禁止触发本机环境体检")
	if !ok {
		return
	}

	b := s.broker
	b.mu.Lock()
	defer b.mu.Unlock()

	targetDevice := ""
	for _, devID := range deviceIDs {
		if online, _, _ := b.deviceStatusLocked(devID); online {
			targetDevice = devID
			break
		}
	}
	if targetDevice == "" {
		writeError(w, http.StatusServiceUnavailable, "当前没有在线的已绑定设备，无法下发实时刷新体检指令")
		return
	}

	cmd := &proto.ActionCommand{
		ID:        fmt.Sprintf("act-doc-%d", time.Now().UnixNano()),
		Action:    "refresh_doctor",
		Status:    "pending",
		CreatedAt: time.Now(),
	}
	b.pendingActions[targetDevice] = append(b.pendingActions[targetDevice], cmd)
	b.actionHistory[cmd.ID] = cmd
	b.NotifyDeviceAction(targetDevice)

	writeSuccess(w, map[string]any{
		"message":   "体检刷新指令已下发",
		"actionId":  cmd.ID,
		"refreshed": true,
	})
}

func taskSnapshotChanged(prev, next *proto.Task) bool {
	if prev == nil || next == nil {
		return prev != next
	}
	if prev.Status != next.Status ||
		prev.CurrentStage != next.CurrentStage ||
		prev.CurrentVersion != next.CurrentVersion ||
		prev.ActionPending != next.ActionPending ||
		!prev.UpdatedAt.Equal(next.UpdatedAt) ||
		!prev.LastMessageAt.Equal(next.LastMessageAt) ||
		prev.Title != next.Title ||
		prev.Model != next.Model ||
		prev.Env != next.Env ||
		prev.ReasoningEffort != next.ReasoningEffort ||
		prev.IsPinned != next.IsPinned ||
		prev.IsArchived != next.IsArchived ||
		prev.NativeControl != next.NativeControl ||
		prev.NativeControlReason != next.NativeControlReason ||
		prev.NativeActiveTurnID != next.NativeActiveTurnID ||
		prev.NativeHistoryReady != next.NativeHistoryReady ||
		prev.NativeHistoryCursor != next.NativeHistoryCursor ||
		prev.DetailOmitted != next.DetailOmitted ||
		prev.ErrorMessage != next.ErrorMessage ||
		prev.DiffSummary != next.DiffSummary ||
		prev.MRStatus != next.MRStatus ||
		prev.ParentTaskID != next.ParentTaskID ||
		prev.OrchLabel != next.OrchLabel ||
		prev.OrchRound != next.OrchRound ||
		prev.OrchAutoReturn != next.OrchAutoReturn ||
		prev.ApprovalMode != next.ApprovalMode ||
		len(prev.ApprovalRules) != len(next.ApprovalRules) ||
		len(prev.ChatHistory) != len(next.ChatHistory) ||
		len(prev.QueuedPrompts) != len(next.QueuedPrompts) ||
		len(prev.LogSummary) != len(next.LogSummary) ||
		len(prev.Attachments) != len(next.Attachments) {
		return true
	}
	if (prev.PendingApproval == nil) != (next.PendingApproval == nil) {
		return true
	}
	if prev.PendingApproval != nil && prev.PendingApproval.ID != next.PendingApproval.ID {
		return true
	}
	if (prev.LastAction == nil) != (next.LastAction == nil) {
		return true
	}
	if prev.LastAction != nil && *prev.LastAction != *next.LastAction {
		return true
	}
	if (prev.NativeCapabilities == nil) != (next.NativeCapabilities == nil) {
		return true
	}
	if prev.NativeCapabilities != nil && *prev.NativeCapabilities != *next.NativeCapabilities {
		return true
	}
	for i := range next.QueuedPrompts {
		if prev.QueuedPrompts[i].ID != next.QueuedPrompts[i].ID || prev.QueuedPrompts[i].Prompt != next.QueuedPrompts[i].Prompt {
			return true
		}
	}
	if n := len(next.ChatHistory); n > 0 {
		pm, nm := prev.ChatHistory[n-1], next.ChatHistory[n-1]
		if pm.ID != nm.ID || pm.Status != nm.Status || pm.Content != nm.Content || len(pm.Parts) != len(nm.Parts) {
			return true
		}
		if (pm.Usage == nil) != (nm.Usage == nil) || (pm.Usage != nil && *pm.Usage != *nm.Usage) {
			return true
		}
		if pn := len(nm.Parts); pn > 0 {
			pp, np := pm.Parts[pn-1], nm.Parts[pn-1]
			if pp.ID != np.ID || pp.Status != np.Status || len(pp.Text) != len(np.Text) || len(pp.Input) != len(np.Input) || len(pp.Output) != len(np.Output) {
				return true
			}
		}
	}
	return false
}

func sessionAllowsProject(sess *SessionRecord, deviceIDs []string, project string) bool {
	for _, devID := range deviceIDs {
		if sess.RepoAllowed(devID, project) {
			return true
		}
	}
	return false
}

func filterAllowedProjects(sess *SessionRecord, deviceIDs []string, projects []string) []string {
	if len(projects) == 0 {
		return projects
	}
	allOwner := len(deviceIDs) > 0
	for _, devID := range deviceIDs {
		if !sess.IsDeviceOwner(devID) {
			allOwner = false
			break
		}
	}
	if allOwner {
		return projects
	}
	out := make([]string, 0, len(projects))
	for _, p := range projects {
		if sessionAllowsProject(sess, deviceIDs, p) {
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) taskForbiddenByGrant(sess *SessionRecord, taskID string) bool {
	if sess == nil || taskID == "" || s.broker == nil {
		return false
	}
	b := s.broker
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, devID := range sess.DeviceIDs {
		if !sess.OwnsDevice(devID) {
			continue
		}
		for _, t := range b.clientTasks[devID] {
			if t != nil && t.ID == taskID && !sess.RepoAllowed(devID, t.RepoName) {
				return true
			}
		}
	}
	return false
}

func boundDeviceIDs(w http.ResponseWriter, sess *SessionRecord, deviceID string) ([]string, bool) {
	if deviceID == "" {
		active := sess.ActiveDeviceIDs()
		if len(active) == 0 {
			writeError(w, http.StatusUnauthorized, "设备授权已过期或已解除绑定")
			return nil, false
		}
		return active, true
	}
	if !sess.OwnsDevice(deviceID) {
		writeError(w, http.StatusNotFound, "设备未绑定")
		return nil, false
	}
	return []string{deviceID}, true
}

func (s *Server) requireTaskSession(w http.ResponseWriter, r *http.Request) (*SessionRecord, bool) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return nil, false
	}
	deviceIDs, ok := boundDeviceIDs(w, sess, r.URL.Query().Get("deviceId"))
	if !ok {
		return nil, false
	}
	sess.DeviceIDs = deviceIDs
	return sess, true
}

func (s *Server) requireAdminSession(w http.ResponseWriter, r *http.Request) (*SessionRecord, bool) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return nil, false
	}
	if !s.pairing.IsAdminSession(sess.SessionID) {
		writeError(w, http.StatusForbidden, "仅服务器管理员可执行此操作")
		return nil, false
	}
	return sess, true
}

func (s *Server) HandleAdminEnrollTokens(w http.ResponseWriter, r *http.Request) {
	_, ok := s.requireAdminSession(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeSuccess(w, map[string]any{
			"enrollMode": s.currentEnrollMode(),
			"tokens":     s.pairing.ListEnrollTokens(),
		})
	case http.MethodPost:
		var req proto.CreateEnrollTokenRequest
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		ttlMin := req.TTLMinutes
		if ttlMin <= 0 {
			ttlMin = 10
		}
		ttl := time.Duration(ttlMin) * time.Minute
		raw, info, err := s.pairing.CreateEnrollToken(req.Label, ttl)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeSuccess(w, proto.CreateEnrollTokenResponse{
			Token:     raw,
			Info:      info,
			ExpiresIn: int(ttl.Seconds()),
		})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeError(w, http.StatusBadRequest, "缺少准入码 ID")
			return
		}
		deleted, err := s.pairing.DeleteEnrollToken(id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeSuccess(w, map[string]any{"deleted": deleted})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) HandleAdminDevices(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireAdminSession(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeSuccess(w, map[string]any{
		"devices": s.pairing.AdminListDevices(sess, s.broker.DeviceStatus),
	})
}

func (s *Server) HandleAdminRevokeDevice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	_, ok := s.requireAdminSession(w, r)
	if !ok {
		return
	}
	var req proto.AdminRevokeDeviceRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	devID := strings.TrimSpace(req.DeviceID)
	if devID == "" {
		writeError(w, http.StatusBadRequest, "缺少 deviceId")
		return
	}
	revoked, err := s.RevokeDevice(devID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !revoked {
		writeError(w, http.StatusNotFound, "未找到该设备")
		return
	}
	writeSuccess(w, map[string]any{"revoked": true, "deviceId": devID})
}

// ServerStats 返回当前节点的轻量运行统计，供外部嵌入方读取
func (s *Server) ServerStats() ServerStats {
	devCount, sessCount, tokCount := s.pairing.AdminCounts()
	return ServerStats{
		EnrollMode:        s.currentEnrollMode(),
		DeviceCount:       devCount,
		OnlineDeviceCount: s.broker.OnlineDeviceCount(),
		SessionCount:      sessCount,
		PendingTokenCount: tokCount,
		ActiveSSECount:    s.broker.ActiveSSECount(),
	}
}

// ListDevices 返回当前已注册设备的状态与会话统计快照
func (s *Server) ListDevices() []DeviceSummary {
	return s.pairing.ListDeviceSummaries(s.broker.DeviceStatus)
}

// CreateEnrollToken 生成一次性设备准入码
func (s *Server) CreateEnrollToken(label string, ttl time.Duration) (string, proto.EnrollTokenInfo, error) {
	return s.pairing.CreateEnrollToken(label, ttl)
}

// ListEnrollTokens 列出尚未过期的一次性准入码
func (s *Server) ListEnrollTokens() []proto.EnrollTokenInfo {
	return s.pairing.ListEnrollTokens()
}

// DeleteEnrollToken 删除指定 ID 的准入码
func (s *Server) DeleteEnrollToken(id string) (bool, error) {
	return s.pairing.DeleteEnrollToken(id)
}

// DisconnectDevice 立即断开指定设备的所有活跃 SSE 订阅
func (s *Server) DisconnectDevice(deviceID string) {
	devID := strings.TrimSpace(deviceID)
	if devID == "" {
		return
	}
	s.broker.RevokeSubscriptions("", devID)
}

// RevokeDevice 彻底吊销设备凭据并清理其会话、缓存与房间绑定
func (s *Server) RevokeDevice(deviceID string) (bool, error) {
	devID := strings.TrimSpace(deviceID)
	if devID == "" {
		return false, nil
	}
	revoked, deletedSessions, err := s.pairing.AdminRevokeDevice(devID)
	if err != nil || !revoked {
		return revoked, err
	}
	b := s.broker
	b.mu.Lock()
	taskIDs, assetKeys := b.CleanupDeviceDataLocked(devID)
	b.mu.Unlock()
	b.RevokeSubscriptions("", devID)
	b.NotifyHomeEvent(devID, "devices")
	s.deleteAssetTargetsAsync(taskIDs, assetKeys)

	for _, sid := range deletedSessions {
		s.cleanupRemovedSession(sid)
	}

	if b.sqlite != nil {
		if roomIDs, rErr := b.sqlite.deleteRoomAgentsByDevice(devID); rErr == nil {
			for _, rid := range roomIDs {
				b.NotifyRoomEvent(rid, "agent_revoked")
			}
		}
	}
	return true, nil
}
