package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/proto"
)

type AssetPresignReq struct {
	TaskID string `json:"taskId"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Size   int64  `json:"size"`
}

func (s *Server) authenticateAssetCaller(r *http.Request) (sess *SessionRecord, deviceID string, ok bool) {
	if sess, ok := s.pairing.AuthenticateSession(r); ok && sess != nil {
		return sess, "", true
	}
	if devID, ok := s.pairing.AuthenticateDevice(r, "", ""); ok {
		return nil, devID, true
	}
	return nil, "", false
}

func (s *Server) HandlePostAssetPresign(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, devID, ok := s.authenticateAssetCaller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "未授权的访问请求: 请先完成设备扫码绑定")
		return
	}

	var req AssetPresignReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		req.Name = "attachment.png"
	}

	if s.cfg.AssetStore == nil || !s.cfg.AssetStore.IsAvailable() {
		writeError(w, http.StatusServiceUnavailable, "附件存储未就绪")
		return
	}

	uploadURL, key, err := s.cfg.AssetStore.GetPresignedUploadURL(r.Context(), req.TaskID, req.Name, req.Type)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrPresignUnsupported) {
			status = http.StatusNotImplemented
		}
		writeError(w, status, err.Error())
		return
	}

	sessID := ""
	if sess != nil {
		sessID = sess.SessionID
	}
	s.broker.RegisterAsset(key, devID, sessID, req.TaskID)
	previewURL := fmt.Sprintf("/api/agent/assets/view?key=%s", url.QueryEscape(key))

	writeSuccess(w, map[string]any{
		"uploadUrl":  uploadURL,
		"key":        key,
		"previewUrl": previewURL,
		"name":       filepath.Base(req.Name),
		"type":       req.Type,
	})
}

func (s *Server) HandlePostAssetUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, devID, ok := s.authenticateAssetCaller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "未授权的访问请求: 请先完成设备扫码绑定")
		return
	}

	if err := r.ParseMultipartForm(25 * 1024 * 1024); err != nil {
		writeError(w, http.StatusBadRequest, "解析上传表单失败: "+err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "未找到上传文件")
		return
	}
	defer file.Close()

	taskID := r.FormValue("taskId")
	data, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取上传数据失败: "+err.Error())
		return
	}
	contentType := header.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "image/png"
	}

	if s.cfg.AssetStore == nil || !s.cfg.AssetStore.IsAvailable() {
		writeError(w, http.StatusServiceUnavailable, "附件存储未就绪")
		return
	}

	targetDevID := devID
	if targetDevID == "" && taskID != "" {
		targetDevID = s.broker.GetTaskDevice(taskID)
	}
	if targetDevID == "" && sess != nil {
		if active := sess.ActiveDeviceIDs(); len(active) > 0 {
			targetDevID = active[0]
		}
	}
	if s.cfg.Hooks != nil && s.cfg.Hooks.AllowAssetUpload != nil && targetDevID != "" {
		var used int64
		if sizer, ok := s.cfg.AssetStore.(interface{ KeySizeBytes(string) int64 }); ok {
			for _, k := range s.broker.DeviceAssetKeys(targetDevID) {
				used += sizer.KeySizeBytes(k)
			}
		}
		if err := s.cfg.Hooks.AllowAssetUpload(targetDevID, used, int64(len(data))); err != nil {
			writeError(w, http.StatusRequestEntityTooLarge, err.Error())
			return
		}
	}

	key, viewURL, err := s.cfg.AssetStore.UploadDirect(r.Context(), taskID, header.Filename, data, contentType)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	sessID := ""
	if sess != nil {
		sessID = sess.SessionID
	}
	s.broker.RegisterAsset(key, targetDevID, sessID, taskID)

	writeSuccess(w, map[string]any{
		"key":        key,
		"url":        viewURL,
		"previewUrl": viewURL,
		"name":       header.Filename,
		"size":       len(data),
		"type":       contentType,
	})
}

func (s *Server) HandleGetAssetView(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	key := r.URL.Query().Get("key")
	if key == "" {
		writeError(w, http.StatusBadRequest, "缺少 key 参数")
		return
	}

	sess, devID, ok := s.authenticateAssetCaller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "未授权的访问请求: 请先扫码绑定设备")
		return
	}
	if sess != nil {
		if !s.broker.CanSessionAccessAsset(key, sess) &&
			!(s.broker.sqlite != nil && s.broker.sqlite.canSessionsAccessRoomAsset(key, s.roomPeerSessionIDs(sess))) {
			writeError(w, http.StatusForbidden, "越权访问: 您没有权限查看此任务附件")
			return
		}
	} else if !s.broker.CanDeviceAccessAsset(key, devID) {
		writeError(w, http.StatusForbidden, "越权访问: 设备无权查看此任务附件")
		return
	}

	if s.cfg.AssetStore == nil || !s.cfg.AssetStore.IsAvailable() {
		writeError(w, http.StatusServiceUnavailable, "附件存储未就绪")
		return
	}

	reader, contentType, contentLength, err := s.cfg.AssetStore.GetObjectStream(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer reader.Close()

	ext := strings.ToLower(filepath.Ext(key))
	isSVG := ext == ".svg" || strings.Contains(strings.ToLower(contentType), "image/svg+xml")
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		switch ext {
		case ".png":
			w.Header().Set("Content-Type", "image/png")
		case ".jpg", ".jpeg":
			w.Header().Set("Content-Type", "image/jpeg")
		case ".gif":
			w.Header().Set("Content-Type", "image/gif")
		case ".webp":
			w.Header().Set("Content-Type", "image/webp")
		case ".svg":
			w.Header().Set("Content-Type", "image/svg+xml")
		default:
			w.Header().Set("Content-Type", "application/octet-stream")
		}
	}
	if isSVG {
		// Prevent inline SVG script execution on the relay origin.
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.Header().Set("Content-Disposition", "attachment")
	} else {
		w.Header().Set("Content-Disposition", "inline")
	}
	if contentLength > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(contentLength, 10))
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = io.Copy(w, reader)
}

func (s *Server) HandleDeleteTaskAssets(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, devID, ok := s.authenticateAssetCaller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "未授权请求")
		return
	}
	taskID := strings.TrimSpace(r.URL.Query().Get("taskId"))
	if taskID == "" || taskID == "temp" || strings.HasPrefix(taskID, "room_") || strings.ContainsAny(taskID, "/\\") || strings.Contains(taskID, "..") {
		writeError(w, http.StatusBadRequest, "无效的 taskId 参数")
		return
	}
	ownerDev := s.broker.GetTaskDevice(taskID)
	if sess != nil {
		if ownerDev == "" {
			for _, candidateDev := range sess.DeviceIDs {
				if sess.IsDeviceOwner(candidateDev) && s.broker.WasTaskDeletedByDevice(candidateDev, taskID) {
					ownerDev = candidateDev
					break
				}
			}
		}
		if ownerDev == "" {
			writeError(w, http.StatusForbidden, "无法校验该任务附件归属")
			return
		}
		if !sess.OwnsDevice(ownerDev) {
			writeError(w, http.StatusForbidden, "无权删除该任务附件")
			return
		}
		if !sess.IsDeviceOwner(ownerDev) {
			writeError(w, http.StatusForbidden, "受限分享会话禁止删除任务附件")
			return
		}
	} else {
		if devID == "" {
			writeError(w, http.StatusForbidden, "无权删除该任务附件")
			return
		}
		if ownerDev != "" && ownerDev != devID {
			writeError(w, http.StatusForbidden, "无权删除该任务附件")
			return
		}
		if ownerDev == "" && !s.broker.WasTaskDeletedByDevice(devID, taskID) {
			writeError(w, http.StatusForbidden, "无权删除该任务附件")
			return
		}
	}
	if s.cfg.AssetStore != nil && s.cfg.AssetStore.IsAvailable() {
		safego.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_ = s.cfg.AssetStore.DeleteTaskAssets(ctx, taskID)
		})
	}
	writeSuccess(w, map[string]any{"deleted": true})
}

func (s *Server) enrichAttachmentDownloadURLsLocked(ctx context.Context, sess *SessionRecord, atts []proto.TaskAttachment) []proto.TaskAttachment {
	if len(atts) == 0 || s.cfg.AssetStore == nil || !s.cfg.AssetStore.IsAvailable() {
		return atts
	}
	var safeAtts []proto.TaskAttachment
	for _, att := range atts {
		if att.Key != "" {
			if sess != nil && !s.broker.canSessionAccessAssetLocked(att.Key, sess) {
				continue
			}
			if att.URL == "" || strings.HasPrefix(att.URL, "/") {
				if viewURL, err := s.cfg.AssetStore.GetPresignedViewURL(ctx, att.Key); err == nil && viewURL != "" {
					att.URL = viewURL
					if att.PreviewURL == "" {
						att.PreviewURL = viewURL
					}
				}
			}
		}
		safeAtts = append(safeAtts, att)
	}
	return safeAtts
}
