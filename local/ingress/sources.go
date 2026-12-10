package ingress

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/local/model"
)

var (
	feishuTokenMu         sync.Mutex
	feishuUserCacheMu     sync.RWMutex
	feishuUserCache       = make(map[string]string)
	feishuMembersSyncedAt = make(map[string]time.Time)
	ingressHTTPClient     = &http.Client{Timeout: 10 * time.Second}
)

func readProviderCred(provider string) (map[string]any, error) {
	return creds.ReadProvider("", provider)
}

func saveProviderCred(provider string, data map[string]any) error {
	return creds.WriteProvider("", provider, data)
}

// GetFeishuTenantToken 获取有效的飞书租户凭据 (自动按需续期)
func GetFeishuTenantToken() (string, error) {
	return GetFeishuTenantTokenWithOptions(false)
}

// GetFeishuTenantTokenWithOptions 获取飞书租户凭据，支持强制刷新
func GetFeishuTenantTokenWithOptions(forceRefresh bool) (string, error) {
	feishuTokenMu.Lock()
	defer feishuTokenMu.Unlock()

	fs, err := readProviderCred(creds.ProviderFeishu)
	if err != nil || fs == nil {
		return "", fmt.Errorf("未配置 feishu 凭据 (~/.airhelm/creds/feishu.json)")
	}

	appID, _ := fs["appId"].(string)
	appSecret, _ := fs["appSecret"].(string)
	token, _ := fs["tenantAccessToken"].(string)
	var expiresAt int64
	if exp, ok := fs["tokenExpiresAt"].(float64); ok {
		expiresAt = int64(exp)
		// 毫秒时间戳 (如 13 位数字) 自动转为秒
		if expiresAt > 1e11 {
			expiresAt = expiresAt / 1000
		}
	}

	// 提前 300 秒续期 (非强制刷新时)
	if !forceRefresh && token != "" && expiresAt > time.Now().Unix()+300 {
		return token, nil
	}

	if appID == "" || appSecret == "" {
		if token != "" && !forceRefresh {
			return token, nil
		}
		return "", fmt.Errorf("飞书 appId 或 appSecret 为空，无法刷新 token")
	}

	// 调用内部 tenant_access_token 刷新接口
	postBody, _ := json.Marshal(map[string]string{
		"app_id":     appID,
		"app_secret": appSecret,
	})
	resp, err := http.Post("https://open.feishu.cn/open-apis/auth/v3/tenant_access_token/internal",
		"application/json", bytes.NewReader(postBody))
	if err != nil {
		return "", fmt.Errorf("刷新飞书凭据网络错误: %v", err)
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	var tokenResp struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
		Expire            int64  `json:"expire"`
	}
	if err := json.Unmarshal(bodyBytes, &tokenResp); err != nil || tokenResp.Code != 0 {
		return "", fmt.Errorf("飞书凭据刷新失败: code=%d msg=%s", tokenResp.Code, tokenResp.Msg)
	}

	// 更新并持久化 (使用毫秒戳保持与前端及 JS 脚本基准统一)
	fs["tenantAccessToken"] = tokenResp.TenantAccessToken
	fs["tokenExpiresAt"] = (time.Now().Unix() + tokenResp.Expire) * 1000
	fs["updatedAt"] = time.Now().Format(time.RFC3339)
	_ = saveProviderCred(creds.ProviderFeishu, fs)

	return tokenResp.TenantAccessToken, nil
}

// FetchAssignedZentaoBugs 获取当前分配给登录用户的有效禅道 Bug 列表
func FetchAssignedZentaoBugs() ([]model.ZentaoBugItem, error) {
	zt, err := readProviderCred(creds.ProviderZentao)
	if err != nil || zt == nil {
		return nil, fmt.Errorf("尚未配置禅道凭据 (~/.airhelm/creds/zentao.json)")
	}

	zentaoURL, _ := zt["zentaoUrl"].(string)
	if zentaoURL == "" {
		return nil, fmt.Errorf("禅道服务地址 zentaoUrl 未配置")
	}
	zentaoURL = strings.TrimRight(zentaoURL, "/")

	sid, _ := zt["zentaosid"].(string)
	if sid == "" {
		return nil, fmt.Errorf("禅道会话 zentaosid 为空")
	}

	reqURL := fmt.Sprintf("%s/my-work-bug-assignedTo.json?page=1&recPerPage=30", zentaoURL)
	req, err := http.NewRequest(http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cookie", fmt.Sprintf("zentaosid=%s; keepLogin=on", sid))
	req.Header.Set("User-Agent", "Airhelm/1.0")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接禅道服务失败: %v", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var rawRes struct {
		Status string `json:"status"`
		Data   any    `json:"data"`
		MD5    string `json:"md5"`
	}
	if err := json.Unmarshal(bodyBytes, &rawRes); err != nil {
		return nil, fmt.Errorf("解析禅道响应失败: %v", err)
	}

	var dataMap map[string]any
	switch v := rawRes.Data.(type) {
	case string:
		if err := json.Unmarshal([]byte(v), &dataMap); err != nil {
			return nil, fmt.Errorf("解析禅道 data 字符串失败: %v", err)
		}
	case map[string]any:
		dataMap = v
	default:
		return nil, fmt.Errorf("禅道未返回预期数据结构 (可能登录已失效)")
	}

	rawBugs := dataMap["bugs"]
	var bugList []map[string]any
	if bMap, ok := rawBugs.(map[string]any); ok {
		for _, b := range bMap {
			if m, ok := b.(map[string]any); ok {
				bugList = append(bugList, m)
			}
		}
	} else if bSlice, ok := rawBugs.([]any); ok {
		for _, b := range bSlice {
			if m, ok := b.(map[string]any); ok {
				bugList = append(bugList, m)
			}
		}
	}

	var results []model.ZentaoBugItem
	for _, b := range bugList {
		idVal := b["id"]
		var id int
		switch v := idVal.(type) {
		case float64:
			id = int(v)
		case string:
			id, _ = strconv.Atoi(v)
		}
		if id == 0 {
			continue
		}

		title, _ := b["title"].(string)
		status, _ := b["status"].(string)
		openedBy, _ := b["openedBy"].(string)
		assignedDate, _ := b["assignedDate"].(string)
		if assignedDate == "" || strings.HasPrefix(assignedDate, "0000-00-00") {
			if openedDate, _ := b["openedDate"].(string); openedDate != "" && !strings.HasPrefix(openedDate, "0000-00-00") {
				assignedDate = openedDate
			}
		}
		steps, _ := b["steps"].(string)
		productName, _ := b["productName"].(string)

		var sev int
		switch v := b["severity"].(type) {
		case float64:
			sev = int(v)
		case string:
			sev, _ = strconv.Atoi(v)
		}

		var pri int
		switch v := b["pri"].(type) {
		case float64:
			pri = int(v)
		case string:
			pri, _ = strconv.Atoi(v)
		}

		var prod int
		switch v := b["product"].(type) {
		case float64:
			prod = int(v)
		case string:
			prod, _ = strconv.Atoi(v)
		}

		results = append(results, model.ZentaoBugItem{
			ID:           id,
			Title:        title,
			Severity:     sev,
			Pri:          pri,
			Status:       status,
			OpenedBy:     openedBy,
			AssignedDate: assignedDate,
			Steps:        steps,
			Product:      prod,
			ProductName:  productName,
			URL:          fmt.Sprintf("%s/bug-view-%d.html", zentaoURL, id),
		})
	}

	// 按 Bug ID 倒序排列 (最新的在前)
	sort.Slice(results, func(i, j int) bool {
		return results[i].ID > results[j].ID
	})

	return results, nil
}

// FetchZentaoBugDetail 获取指定 Bug 的完整详情
func FetchZentaoBugDetail(bugID int) (*model.ZentaoBugItem, error) {
	zt, err := readProviderCred(creds.ProviderZentao)
	if err != nil || zt == nil {
		return nil, fmt.Errorf("尚未配置禅道凭据 (~/.airhelm/creds/zentao.json)")
	}

	zentaoURL, _ := zt["zentaoUrl"].(string)
	if zentaoURL == "" {
		return nil, fmt.Errorf("禅道服务地址 zentaoUrl 未配置")
	}
	zentaoURL = strings.TrimRight(zentaoURL, "/")
	sid, _ := zt["zentaosid"].(string)

	reqURL := fmt.Sprintf("%s/bug-view-%d.json", zentaoURL, bugID)
	req, err := http.NewRequest(http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cookie", fmt.Sprintf("zentaosid=%s; keepLogin=on", sid))
	req.Header.Set("User-Agent", "Airhelm/1.0")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var rawRes struct {
		Status string `json:"status"`
		Data   any    `json:"data"`
	}
	if err := json.Unmarshal(bodyBytes, &rawRes); err != nil {
		return nil, err
	}

	var dataMap map[string]any
	switch v := rawRes.Data.(type) {
	case string:
		_ = json.Unmarshal([]byte(v), &dataMap)
	case map[string]any:
		dataMap = v
	}

	bugMap, _ := dataMap["bug"].(map[string]any)
	if bugMap == nil {
		return nil, fmt.Errorf("未找到 Bug #%d 的详情数据", bugID)
	}

	title, _ := bugMap["title"].(string)
	status, _ := bugMap["status"].(string)
	openedBy, _ := bugMap["openedBy"].(string)
	assignedDate, _ := bugMap["assignedDate"].(string)
	steps, _ := bugMap["steps"].(string)
	productName, _ := bugMap["productName"].(string)

	var sev, pri, prod int
	if s, ok := bugMap["severity"].(float64); ok {
		sev = int(s)
	}
	if p, ok := bugMap["pri"].(float64); ok {
		pri = int(p)
	}
	if pr, ok := bugMap["product"].(float64); ok {
		prod = int(pr)
	}

	var files []string
	if filesMap, ok := dataMap["files"].(map[string]any); ok {
		for _, f := range filesMap {
			if fm, ok := f.(map[string]any); ok {
				if title, ok := fm["title"].(string); ok && title != "" {
					files = append(files, title)
				}
			}
		}
	}

	return &model.ZentaoBugItem{
		ID:           bugID,
		Title:        title,
		Severity:     sev,
		Pri:          pri,
		Status:       status,
		OpenedBy:     openedBy,
		AssignedDate: assignedDate,
		Steps:        steps,
		Product:      prod,
		ProductName:  productName,
		URL:          fmt.Sprintf("%s/bug-view-%d.html", zentaoURL, bugID),
		Files:        files,
	}, nil
}

// FetchFeishuMessageImage 下载飞书消息内的图片或资源文件并返回其二进制、类型及错误
func FetchFeishuMessageImage(messageID, imageKey string) ([]byte, string, error) {
	if messageID == "" || imageKey == "" {
		return nil, "", fmt.Errorf("messageID 与 imageKey 不能为空")
	}

	token, err := GetFeishuTenantToken()
	if err != nil {
		return nil, "", err
	}

	download := func(tok string) (int, string, []byte, error) {
		reqURL := fmt.Sprintf("https://open.feishu.cn/open-apis/im/v1/messages/%s/resources/%s?type=image", messageID, imageKey)
		req, err := http.NewRequest(http.MethodGet, reqURL, nil)
		if err != nil {
			return 0, "", nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)

		client := &http.Client{Timeout: 15 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return 0, "", nil, err
		}
		defer resp.Body.Close()

		contentType := resp.Header.Get("Content-Type")
		bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 5*1024*1024)) // 限制单张最大 5MB
		if err != nil {
			return resp.StatusCode, "", nil, err
		}
		return resp.StatusCode, contentType, bodyBytes, nil
	}

	status, contentType, data, err := download(token)
	if err != nil {
		return nil, "", err
	}

	// Token 失效重试
	if status == http.StatusUnauthorized || (status == http.StatusBadRequest && len(data) < 200 && strings.Contains(string(data), "9999166")) {
		newToken, refreshErr := GetFeishuTenantTokenWithOptions(true)
		if refreshErr == nil {
			status, contentType, data, err = download(newToken)
		}
	}

	if status != http.StatusOK {
		return nil, "", fmt.Errorf("下载飞书图片失败: status=%d resp=%s", status, string(data))
	}

	if contentType == "" || contentType == "application/octet-stream" {
		contentType = "image/png"
	}
	return data, contentType, nil
}

// parseFeishuContent 解析飞书消息中的纯正文、图片 Key 列表和 @成员列表 (杜绝原始 JSON 杂质外显)
func parseFeishuContent(msgType, contentRaw string) (string, []string, []string) {
	contentRaw = strings.TrimSpace(contentRaw)
	if contentRaw == "" {
		return "", nil, nil
	}

	var imgKeys []string
	var mentions []string
	mentionMap := make(map[string]bool)

	addMention := func(name string) {
		name = strings.TrimSpace(strings.TrimPrefix(name, "@"))
		if name != "" && !mentionMap[name] {
			mentionMap[name] = true
			mentions = append(mentions, name)
		}
	}

	// 1. 如果是简单 text 消息
	if msgType == "text" {
		var textObj struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal([]byte(contentRaw), &textObj); err == nil && textObj.Text != "" {
			return strings.TrimSpace(textObj.Text), nil, nil
		}
		return contentRaw, nil, nil
	}

	// 2. 如果是 image 消息
	if msgType == "image" {
		var imgObj struct {
			ImageKey string `json:"image_key"`
		}
		if err := json.Unmarshal([]byte(contentRaw), &imgObj); err == nil && imgObj.ImageKey != "" {
			return "[图片附件]", []string{imgObj.ImageKey}, nil
		}
		return "[图片附件]", nil, nil
	}

	// 3. 如果是 post 富文本消息或包含通用 JSON 结构
	var rootMap map[string]any
	if err := json.Unmarshal([]byte(contentRaw), &rootMap); err != nil {
		// 不是合法 JSON，直接返回原字符串
		return contentRaw, nil, nil
	}

	// 提取语言层 (zh_cn 等) 或直接提取
	targetMap := rootMap
	for _, lang := range []string{"zh_cn", "en_us", "ja_jp"} {
		if sub, ok := rootMap[lang].(map[string]any); ok {
			targetMap = sub
			break
		}
	}

	var title string
	if t, ok := targetMap["title"].(string); ok {
		title = strings.TrimSpace(t)
	}

	var lines []string
	extractContentArray := func(rawArr any) {
		paragraphs, ok := rawArr.([]any)
		if !ok {
			return
		}
		for _, p := range paragraphs {
			elements, ok := p.([]any)
			if !ok {
				continue
			}
			var lineParts []string
			for _, el := range elements {
				elMap, ok := el.(map[string]any)
				if !ok {
					continue
				}
				tag, _ := elMap["tag"].(string)
				switch tag {
				case "text":
					if txt, ok := elMap["text"].(string); ok && txt != "" {
						lineParts = append(lineParts, txt)
					}
				case "at":
					userName, _ := elMap["user_name"].(string)
					if userName == "" {
						userName, _ = elMap["text"].(string)
					}
					cleanName := strings.TrimSpace(strings.TrimPrefix(userName, "@"))
					if cleanName != "" {
						addMention(cleanName)
						lineParts = append(lineParts, "@"+cleanName+" ")
					}
				case "a":
					txt, _ := elMap["text"].(string)
					href, _ := elMap["href"].(string)
					if txt != "" && href != "" && txt != href {
						lineParts = append(lineParts, fmt.Sprintf("%s (%s)", txt, href))
					} else if txt != "" {
						lineParts = append(lineParts, txt)
					} else if href != "" {
						lineParts = append(lineParts, href)
					}
				case "img":
					if ik, ok := elMap["image_key"].(string); ok && ik != "" {
						imgKeys = append(imgKeys, ik)
					}
				case "code_block":
					if txt, ok := elMap["text"].(string); ok && txt != "" {
						lineParts = append(lineParts, txt)
					}
				case "emotion":
					if emo, ok := elMap["emoji_type"].(string); ok && emo != "" {
						lineParts = append(lineParts, emo)
					}
				default:
					if txt, ok := elMap["text"].(string); ok && txt != "" {
						lineParts = append(lineParts, txt)
					}
				}
			}
			lineText := strings.TrimSpace(strings.Join(lineParts, ""))
			if lineText != "" {
				lines = append(lines, lineText)
			}
		}
	}

	if contentArr, ok := targetMap["content"]; ok {
		extractContentArray(contentArr)
	} else if contentArrV2, ok := targetMap["content_v2"]; ok {
		extractContentArray(contentArrV2)
	}

	var sb strings.Builder
	if title != "" {
		sb.WriteString(title)
		if len(lines) > 0 {
			sb.WriteString("\n")
		}
	}
	sb.WriteString(strings.Join(lines, "\n"))
	plainText := strings.TrimSpace(sb.String())

	// 若未解析出文字且有图片，给出一个清晰可读的摘要，避免空白或 JSON
	if plainText == "" {
		if len(imgKeys) > 0 {
			plainText = fmt.Sprintf("[包含 %d 张图片附件的飞书消息]", len(imgKeys))
		} else {
			// 最后保底：若 rootMap 中有 text
			if t, ok := rootMap["text"].(string); ok && t != "" {
				plainText = strings.TrimSpace(t)
			}
		}
	}

	return plainText, imgKeys, mentions
}

// isUserMentioned 判断目标用户是否被 @ 或提及
func isUserMentioned(targetUser string, mentions []string, plainText string) bool {
	target := strings.TrimSpace(strings.ToLower(targetUser))
	if target == "" {
		return true
	}
	for _, m := range mentions {
		clean := strings.TrimSpace(strings.ToLower(m))
		if clean == target || strings.Contains(clean, target) {
			return true
		}
	}
	lowerText := strings.ToLower(plainText)
	if strings.Contains(lowerText, "@"+target) || strings.Contains(lowerText, target) {
		return true
	}
	return false
}

func uploadAttachmentViaServer(taskID, filename string, data []byte, mimeType string) (string, string, error) {
	dc, err := creds.EnsureDeviceCreds("", "", "")
	if err != nil || dc == nil || dc.ServerURL == "" || dc.DeviceSecret == "" {
		return "", "", fmt.Errorf("agent device credentials unavailable")
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("taskId", taskID)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filepath.Base(filename)))
	if mimeType != "" {
		h.Set("Content-Type", mimeType)
	}
	part, err := mw.CreatePart(h)
	if err != nil {
		return "", "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", "", err
	}
	_ = mw.Close()

	uploadURL := strings.TrimRight(dc.ServerURL, "/") + "/api/agent/assets/upload"
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, &body)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Agent-Device-ID", dc.DeviceID)
	req.Header.Set("Authorization", "Bearer "+dc.DeviceSecret)

	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("upload HTTP %d", resp.StatusCode)
	}
	var out struct {
		Code int `json:"code"`
		Data struct {
			Key        string `json:"key"`
			ViewURL    string `json:"url"`
			PreviewURL string `json:"previewUrl"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Data.Key == "" {
		return "", "", fmt.Errorf("invalid upload response")
	}
	viewURL := out.Data.PreviewURL
	if viewURL == "" {
		viewURL = out.Data.ViewURL
	}
	return out.Data.Key, viewURL, nil
}

func processMessageAttachments(messageID string, imgKeys []string) []model.TaskAttachment {
	if len(imgKeys) == 0 {
		return nil
	}
	var attachments []model.TaskAttachment
	for idx, ik := range imgKeys {
		imgBytes, mimeType, imgErr := FetchFeishuMessageImage(messageID, ik)
		if imgErr != nil || len(imgBytes) == 0 {
			continue
		}
		ext := "png"
		if strings.Contains(mimeType, "jpeg") || strings.Contains(mimeType, "jpg") {
			ext = "jpg"
		} else if strings.Contains(mimeType, "webp") {
			ext = "webp"
		} else if strings.Contains(mimeType, "gif") {
			ext = "gif"
		}
		attName := fmt.Sprintf("feishu_%s_%d.%s", messageID, idx+1, ext)

		if assetKey, viewURL, upErr := uploadAttachmentViaServer(messageID, attName, imgBytes, mimeType); upErr == nil && assetKey != "" {
			attachments = append(attachments, model.TaskAttachment{
				Name:       attName,
				Size:       int64(len(imgBytes)),
				Type:       mimeType,
				Path:       filepath.Join(".agent_task_assets", attName),
				Key:        assetKey,
				URL:        viewURL,
				PreviewURL: viewURL,
			})
			continue
		}
		log.Printf("[sources] 飞书图片物料 %s 上传服务端失败或服务未就绪，跳过该图片附件注入", attName)
	}
	return attachments
}

// resolveFeishuDisplayName 统一解析用户群名片/真实姓名，并进行别名容错
func resolveFeishuDisplayName(rawID string, rawName string) string {
	name := strings.TrimSpace(rawName)
	feishuUserCacheMu.RLock()
	if cached, ok := feishuUserCache[rawID]; ok && cached != "" {
		name = cached
	}
	feishuUserCacheMu.RUnlock()

	if name == "" {
		name = rawID
	}

	// 别名映射：解决部分跨租户外部客服由于权限脱敏被显示为 "用户563887" 等情况
	aliasMap := map[string]string{
		"用户563887": "备用客服账号1",
	}
	if alias, ok := aliasMap[name]; ok {
		return alias
	}
	if alias, ok := aliasMap[rawID]; ok {
		return alias
	}

	if name == rawID && len(name) > 16 && strings.HasPrefix(name, "ou_") {
		return name[:12]
	}
	return name
}

// FetchFeishuIssueTopics 获取飞书群聊聚合后的“智能问题单元”
// 方案 1：飞书原生引用链聚类 (Thread / Root ID 引用树)，彻底消除 5 分钟机械时间截断与自然语言硬编码失败
func FetchFeishuIssueTopics(chatID string, topicLimit int, targetUser string, includeAttachments bool) ([]model.FeishuIssueTopic, error) {
	if topicLimit <= 0 {
		topicLimit = 1
	}
	if topicLimit > 20 {
		topicLimit = 20
	}

	token, err := GetFeishuTenantToken()
	if err != nil {
		return nil, err
	}

	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return nil, fmt.Errorf("群聊 chat_id 不能为空")
	}

	// 0. 尝试通过群成员接口预热群成员真实群名片/姓名 (im:chat.members，10 分钟缓存避免每轮心跳重拉)
	syncMembers := func(tok string) {
		feishuUserCacheMu.RLock()
		lastSync := feishuMembersSyncedAt[chatID]
		feishuUserCacheMu.RUnlock()
		if !lastSync.IsZero() && time.Since(lastSync) < 10*time.Minute {
			return
		}
		url := fmt.Sprintf("https://open.feishu.cn/open-apis/im/v1/chats/%s/members?member_id_type=open_id&page_size=100", chatID)
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := ingressHTTPClient.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		var memObj struct {
			Code int `json:"code"`
			Data struct {
				Items []struct {
					MemberID string `json:"member_id"`
					Name     string `json:"name"`
				} `json:"items"`
			} `json:"data"`
		}
		respB, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if json.Unmarshal(respB, &memObj) == nil && memObj.Code == 0 {
			feishuUserCacheMu.Lock()
			for _, m := range memObj.Data.Items {
				mid := strings.TrimSpace(m.MemberID)
				mname := strings.TrimSpace(m.Name)
				if mid != "" && mname != "" {
					feishuUserCache[mid] = mname
				}
			}
			feishuMembersSyncedAt[chatID] = time.Now()
			feishuUserCacheMu.Unlock()
		}
	}
	syncMembers(token)

	fetchMsgs := func(tok string) (int, string, []byte, error) {
		url := fmt.Sprintf("https://open.feishu.cn/open-apis/im/v1/messages?container_id_type=chat&container_id=%s&sort_type=ByCreateTimeDesc&page_size=50", chatID)
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return 0, "", nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return 0, "", nil, fmt.Errorf("请求飞书消息失败: %v", err)
		}
		defer resp.Body.Close()
		respBytes, _ := io.ReadAll(resp.Body)
		var resObj struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		_ = json.Unmarshal(respBytes, &resObj)
		return resObj.Code, resObj.Msg, respBytes, nil
	}

	code, msg, respBytes, err := fetchMsgs(token)
	if err != nil {
		return nil, err
	}

	if code == 99991663 || code == 99991664 {
		newToken, refreshErr := GetFeishuTenantTokenWithOptions(true)
		if refreshErr == nil {
			code, msg, respBytes, err = fetchMsgs(newToken)
			if err != nil {
				return nil, err
			}
		}
	}

	if code == 230001 {
		return nil, fmt.Errorf("群 ID 无效或未将机器人拉入该群 (code=230001): 请在飞书群【群设置 -> 智能助手/机器人】中添加本应用机器人后重试")
	}
	if code == 230027 {
		return nil, fmt.Errorf("应用缺少【应用身份】群消息读取权限 (code=230027): 您当前开通的是【用户身份】，请在飞书开放平台【权限管理 -> 开通权限】中搜索并开通【应用身份】的【获取群聊中所有的用户聊天消息】(im:message.group_msg)，并提交版本审核生效")
	}
	if code != 0 {
		return nil, fmt.Errorf("飞书消息接口错误: code=%d msg=%s", code, msg)
	}

	var resObj struct {
		Data struct {
			HasMore bool `json:"has_more"`
			Items   []struct {
				MessageID  string `json:"message_id"`
				RootID     string `json:"root_id"`
				ParentID   string `json:"parent_id"`
				ThreadID   string `json:"thread_id"`
				ChatID     string `json:"chat_id"`
				MsgType    string `json:"msg_type"`
				CreateTime string `json:"create_time"`
				Sender     struct {
					ID         string `json:"id"`
					SenderType string `json:"sender_type"`
				} `json:"sender"`
				Body struct {
					Content string `json:"content"`
				} `json:"body"`
				Mentions []struct {
					Key  string `json:"key"`
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"mentions"`
			} `json:"items"`
		} `json:"data"`
	}

	if err := json.Unmarshal(respBytes, &resObj); err != nil {
		return nil, fmt.Errorf("解析飞书消息失败: %v", err)
	}

	type parsedMsgItem struct {
		rawIndex    int
		messageID   string
		rootID      string
		parentID    string
		threadID    string
		chatID      string
		senderName  string
		senderID    string
		createTime  int64
		content     string
		msgType     string
		mentions    []string
		imageKeys   []string
		isMentioned bool
	}

	targetUser = strings.TrimSpace(targetUser)
	rawItems := resObj.Data.Items
	var parsedList []parsedMsgItem

	// 0. 全局挖掘 mentions 关系，补充映射字典
	feishuUserCacheMu.Lock()
	for _, item := range rawItems {
		for _, m := range item.Mentions {
			id := strings.TrimSpace(m.ID)
			name := strings.TrimSpace(m.Name)
			if id != "" && name != "" && !strings.HasPrefix(name, "@_") {
				feishuUserCache[id] = name
			}
		}
	}
	feishuUserCacheMu.Unlock()

	// 1. 深度解析所有原始消息 (ByCreateTimeDesc 倒序，index 0 为最新)
	for idx, item := range rawItems {
		cTimeMs, _ := strconv.ParseInt(item.CreateTime, 10, 64)
		plainContent, imgKeys, contentMentions := parseFeishuContent(item.MsgType, item.Body.Content)

		// 真实会话还原：将正文中的 @_user_1 等机器占位符替换为真实姓名
		for _, m := range item.Mentions {
			if m.Key != "" && m.Name != "" {
				plainContent = strings.ReplaceAll(plainContent, m.Key, "@"+m.Name+" ")
			}
		}

		var allMentions []string
		mentionSet := make(map[string]bool)
		for _, m := range item.Mentions {
			nm := strings.TrimSpace(m.Name)
			if nm != "" && !mentionSet[nm] {
				mentionSet[nm] = true
				allMentions = append(allMentions, nm)
			}
		}
		for _, m := range contentMentions {
			nm := strings.TrimSpace(m)
			if nm != "" && !mentionSet[nm] {
				mentionSet[nm] = true
				allMentions = append(allMentions, nm)
			}
		}

		isTargetMentioned := false
		if targetUser == "" || strings.EqualFold(targetUser, "admin") {
			isTargetMentioned = true
		} else {
			isTargetMentioned = isUserMentioned(targetUser, allMentions, plainContent)
		}

		// 匹配真实发送方群名片/昵称并容错
		senderName := resolveFeishuDisplayName(item.Sender.ID, "")

		parsedList = append(parsedList, parsedMsgItem{
			rawIndex:    idx,
			messageID:   item.MessageID,
			rootID:      item.RootID,
			parentID:    item.ParentID,
			threadID:    item.ThreadID,
			chatID:      chatID,
			senderName:  senderName,
			senderID:    item.Sender.ID,
			createTime:  cTimeMs,
			content:     plainContent,
			msgType:     item.MsgType,
			mentions:    allMentions,
			imageKeys:   imgKeys,
			isMentioned: isTargetMentioned,
		})
	}

	// 2. 方案 1：飞书原生引用链聚类 (Thread / Root ID 连通图)
	// 使用并查集 (Disjoint Set Union) 对具备直接回复、话题根、引用关联的消息进行强聚合，彻底杜绝自然语言解析硬编码
	parentMap := make(map[string]string)
	var findRoot func(string) string
	findRoot = func(x string) string {
		root := x
		for parentMap[root] != "" && parentMap[root] != root {
			root = parentMap[root]
		}
		curr := x
		for curr != root && parentMap[curr] != "" {
			nxt := parentMap[curr]
			parentMap[curr] = root
			curr = nxt
		}
		return root
	}
	unionSet := func(a, b string) {
		ra := findRoot(a)
		rb := findRoot(b)
		if ra != rb {
			parentMap[ra] = rb
		}
	}

	for _, m := range parsedList {
		parentMap[m.messageID] = m.messageID
	}

	// 2.1 基于飞书原生 root_id / parent_id 建立父子引用关系
	msgMap := make(map[string]parsedMsgItem)
	for _, m := range parsedList {
		msgMap[m.messageID] = m
	}

	for _, m := range parsedList {
		if m.rootID != "" {
			if _, exists := msgMap[m.rootID]; exists {
				unionSet(m.messageID, m.rootID)
			}
		}
		if m.parentID != "" {
			if _, exists := msgMap[m.parentID]; exists {
				unionSet(m.messageID, m.parentID)
			}
		}
	}

	// 2.2 紧邻短间隔连续发言辅助归并：同一发送人在 3 分钟内发出的连续消息归入同一单元
	timeSorted := make([]parsedMsgItem, len(parsedList))
	copy(timeSorted, parsedList)
	sort.Slice(timeSorted, func(i, j int) bool {
		return timeSorted[i].createTime < timeSorted[j].createTime
	})
	for i := 0; i < len(timeSorted)-1; i++ {
		curr := timeSorted[i]
		next := timeSorted[i+1]
		if curr.senderID != "" && curr.senderID == next.senderID {
			if next.createTime >= curr.createTime && (next.createTime-curr.createTime) <= 3*60*1000 {
				unionSet(curr.messageID, next.messageID)
			}
		}
	}

	// 2.3 归拢连通分量 (Clusters)
	clusterMap := make(map[string][]parsedMsgItem)
	for _, m := range parsedList {
		r := findRoot(m.messageID)
		clusterMap[r] = append(clusterMap[r], m)
	}

	// 2.4 筛选出包含目标触发 (isMentioned == true) 的讨论组
	var candidateClusters [][]parsedMsgItem
	for _, group := range clusterMap {
		hasTargetMention := false
		for _, m := range group {
			if m.isMentioned {
				hasTargetMention = true
				break
			}
		}
		if hasTargetMention {
			// 将组内消息按自然时间发生升序 (旧 -> 新) 排列
			sort.Slice(group, func(i, j int) bool {
				return group[i].createTime < group[j].createTime
			})
			candidateClusters = append(candidateClusters, group)
		}
	}

	// 2.5 按话题的最新消息时间倒序排列 (最新发生的排前面)
	sort.Slice(candidateClusters, func(i, j int) bool {
		lastI := candidateClusters[i][len(candidateClusters[i])-1].createTime
		lastJ := candidateClusters[j][len(candidateClusters[j])-1].createTime
		return lastI > lastJ
	})

	// 3. 构建规范的 FeishuIssueTopic
	var topics []model.FeishuIssueTopic
	for _, chain := range candidateClusters {
		// 寻找该链条内最新的触发锚点 (最后一条 isMentioned)
		var anchor parsedMsgItem
		for k := len(chain) - 1; k >= 0; k-- {
			if chain[k].isMentioned {
				anchor = chain[k]
				break
			}
		}
		if anchor.messageID == "" {
			anchor = chain[len(chain)-1]
		}

		var chainMentionItems []model.FeishuMentionItem
		var allAttachments []model.TaskAttachment
		var summaryLines []string

		for _, pMsg := range chain {
			var atts []model.TaskAttachment
			if includeAttachments && len(pMsg.imageKeys) > 0 {
				atts = processMessageAttachments(pMsg.messageID, pMsg.imageKeys)
				allAttachments = append(allAttachments, atts...)
			}

			mentionItem := model.FeishuMentionItem{
				MessageID:   pMsg.messageID,
				ChatID:      pMsg.chatID,
				SenderName:  pMsg.senderName,
				SenderID:    pMsg.senderID,
				CreateTime:  pMsg.createTime,
				Content:     pMsg.content,
				MsgType:     pMsg.msgType,
				Mentions:    pMsg.mentions,
				ImageKeys:   pMsg.imageKeys,
				Attachments: atts,
			}
			chainMentionItems = append(chainMentionItems, mentionItem)

			// 格式化为时间线清晰的综合摘要
			timeStr := time.UnixMilli(pMsg.createTime).Format("15:04:05")
			if len(chain) > 1 {
				roleLabel := pMsg.senderName
				if pMsg.isMentioned {
					roleLabel = fmt.Sprintf("%s (@我)", pMsg.senderName)
				}
				summaryLines = append(summaryLines, fmt.Sprintf("[%s] %s: %s", timeStr, roleLabel, pMsg.content))
			} else {
				summaryLines = append(summaryLines, pMsg.content)
			}
		}

		summary := strings.Join(summaryLines, "\n\n")

		topic := model.FeishuIssueTopic{
			TopicID:      "topic-" + anchor.messageID,
			AnchorMsgID:  anchor.messageID,
			ChatID:       chatID,
			SenderName:   anchor.senderName,
			SenderID:     anchor.senderID,
			CreateTime:   anchor.createTime,
			Summary:      summary,
			Mentions:     anchor.mentions,
			Messages:     chainMentionItems,
			Attachments:  allAttachments,
			ContextCount: len(chain) - 1,
		}

		topics = append(topics, topic)
		if len(topics) >= topicLimit {
			break
		}
	}

	return topics, nil
}

// FetchFeishuMessages 获取指定群聊中最新的消息 (支持 @用户 过滤、纯正文解析与图片附件提取)
func FetchFeishuMessages(chatID string, limit int, targetUser string, includeAttachments bool) ([]model.FeishuMentionItem, error) {
	topics, err := FetchFeishuIssueTopics(chatID, limit, targetUser, includeAttachments)
	if err != nil {
		return nil, err
	}
	var results []model.FeishuMentionItem
	for _, t := range topics {
		results = append(results, model.FeishuMentionItem{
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
	return results, nil
}

// FetchFeishuChatInfo 获取指定群聊的基础详情 (如群名称)
func FetchFeishuChatInfo(chatID string) (string, error) {
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return "", fmt.Errorf("群聊 chat_id 不能为空")
	}

	token, err := GetFeishuTenantToken()
	if err != nil {
		return "", err
	}

	fetchChat := func(tok string) (int, string, string, error) {
		url := fmt.Sprintf("https://open.feishu.cn/open-apis/im/v1/chats/%s", chatID)
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return 0, "", "", err
		}
		req.Header.Set("Authorization", "Bearer "+tok)

		client := &http.Client{Timeout: 8 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return 0, "", "", fmt.Errorf("请求飞书群信息失败: %v", err)
		}
		defer resp.Body.Close()

		respBytes, _ := io.ReadAll(resp.Body)
		var resObj struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
			Data struct {
				Name string `json:"name"`
			} `json:"data"`
		}
		_ = json.Unmarshal(respBytes, &resObj)
		return resObj.Code, resObj.Msg, resObj.Data.Name, nil
	}

	code, msg, name, err := fetchChat(token)
	if (code == 99991663 || code == 99991664) && err == nil {
		newToken, refreshErr := GetFeishuTenantTokenWithOptions(true)
		if refreshErr == nil {
			code, msg, name, err = fetchChat(newToken)
		}
	}
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("飞书群信息接口错误: code=%d msg=%s", code, msg)
	}
	return name, nil
}
