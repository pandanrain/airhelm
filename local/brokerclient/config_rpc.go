package brokerclient

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/proto"
)

var validEngineNameRe = regexp.MustCompile(`^[a-zA-Z0-9_.\-]+$`)

func (c *BrokerClient) getDeviceConfigSnapshot() proto.DeviceConfig {
	cfg := c.cfg
	if cfg == nil {
		cfg = config.DefaultConfig()
	}
	webhooks := make([]proto.DeviceWebhookConfig, 0, len(cfg.Notifications.Webhooks))
	for _, wh := range cfg.Notifications.Webhooks {
		enabled := true
		if wh.Enabled != nil {
			enabled = *wh.Enabled
		}
		events := append([]string(nil), wh.Events...)
		webhooks = append(webhooks, proto.DeviceWebhookConfig{
			Name:      wh.Name,
			URL:       wh.URL,
			Type:      wh.Type,
			Events:    events,
			HasSecret: strings.TrimSpace(wh.Secret) != "",
			Enabled:   enabled,
		})
	}
	timeoutSec := cfg.HeadlessTimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 600
	}
	return proto.DeviceConfig{
		WorkspaceRoot:        cfg.WorkspaceRoot,
		DefaultEngine:        cfg.DefaultEngine,
		ApprovalMode:         cfg.ApprovalMode,
		HeadlessTimeoutSec:   timeoutSec,
		MaxConcurrentSlots:   cfg.GetMaxConcurrentSlots(),
		MaxWorktrees:         cfg.GetMaxWorktrees(),
		WorktreeIdleTTLHours: int(cfg.GetWorktreeIdleTTL().Hours()),
		Webhooks:             webhooks,
	}
}

func (c *BrokerClient) updateDeviceConfig(payload map[string]any) (*proto.DeviceConfig, error) {
	if c == nil || c.cfg == nil {
		return nil, fmt.Errorf("本地配置未初始化")
	}

	rawBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("无效的配置请求: %w", err)
	}
	var req proto.DeviceConfig
	if err := json.Unmarshal(rawBytes, &req); err != nil {
		return nil, fmt.Errorf("解析配置参数失败: %w", err)
	}

	// 1. workspace_root
	home, _ := os.UserHomeDir()
	wsRaw := strings.TrimSpace(req.WorkspaceRoot)
	if wsRaw != "" {
		if len(wsRaw) > 512 || strings.ContainsAny(wsRaw, "\r\n\t\x00") {
			return nil, fmt.Errorf("工作区目录路径格式不合法")
		}
		expanded := expandHomePath(wsRaw, home)
		absWS, absErr := filepath.Abs(expanded)
		if absErr != nil {
			return nil, fmt.Errorf("无法解析工作区目录: %w", absErr)
		}
		absWS = filepath.Clean(absWS)
		if model.IsProtectedUserPath(absWS) {
			return nil, fmt.Errorf("工作区目录不能指向受保护系统目录")
		}
		fi, statErr := os.Stat(absWS)
		if statErr != nil {
			return nil, fmt.Errorf("工作区目录不存在或无法访问: %s", absWS)
		}
		if !fi.IsDir() {
			return nil, fmt.Errorf("工作区路径不是目录: %s", absWS)
		}
		wsRaw = absWS
	}

	// 2. default_engine
	defEngine := strings.TrimSpace(req.DefaultEngine)
	if defEngine != "" {
		if len(defEngine) > 32 || !validEngineNameRe.MatchString(defEngine) {
			return nil, fmt.Errorf("默认引擎名称不合法")
		}
	}

	// 3. approval_mode
	approvalMode := strings.TrimSpace(req.ApprovalMode)
	switch approvalMode {
	case "", "auto", "ask", "read-only":
	default:
		return nil, fmt.Errorf("不支持的默认审批模式: %s", approvalMode)
	}

	// 4. numeric limits
	timeoutSec := req.HeadlessTimeoutSec
	if timeoutSec == 0 {
		timeoutSec = c.cfg.HeadlessTimeoutSec
		if timeoutSec <= 0 {
			timeoutSec = 600
		}
	}
	if timeoutSec < 60 || timeoutSec > 7200 {
		return nil, fmt.Errorf("单轮超时时间需在 60 ~ 7200 秒之间")
	}

	maxSlots := req.MaxConcurrentSlots
	if maxSlots == 0 {
		maxSlots = c.cfg.GetMaxConcurrentSlots()
	}
	if maxSlots < 1 || maxSlots > 32 {
		return nil, fmt.Errorf("并发执行槽上限需在 1 ~ 32 之间")
	}

	maxWorktrees := req.MaxWorktrees
	if maxWorktrees == 0 {
		maxWorktrees = c.cfg.GetMaxWorktrees()
	}
	if maxWorktrees < 1 || maxWorktrees > 100 {
		return nil, fmt.Errorf("活跃工作区上限需在 1 ~ 100 之间")
	}

	idleHours := req.WorktreeIdleTTLHours
	if idleHours == 0 {
		idleHours = int(c.cfg.GetWorktreeIdleTTL().Hours())
	}
	if idleHours < 1 || idleHours > 2160 {
		return nil, fmt.Errorf("空闲工作区回收阈值需在 1 ~ 2160 小时之间")
	}

	// 5. webhooks (preserve existing secret if blank and hasSecret is true)
	existingSecretsByURL := make(map[string]string, len(c.cfg.Notifications.Webhooks))
	for _, old := range c.cfg.Notifications.Webhooks {
		if strings.TrimSpace(old.URL) != "" && strings.TrimSpace(old.Secret) != "" {
			existingSecretsByURL[strings.TrimSpace(old.URL)] = old.Secret
		}
	}
	if len(req.Webhooks) > 20 {
		return nil, fmt.Errorf("最多支持配置 20 条 Webhook 通知")
	}
	nextWebhooks := make([]config.WebhookConfig, 0, len(req.Webhooks))
	for _, item := range req.Webhooks {
		u := strings.TrimSpace(item.URL)
		if u == "" {
			continue
		}
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			return nil, fmt.Errorf("Webhook URL 必须以 http:// 或 https:// 开头: %s", u)
		}
		whType := strings.TrimSpace(strings.ToLower(item.Type))
		switch whType {
		case "", "feishu", "slack", "discord", "webhook":
		default:
			return nil, fmt.Errorf("不支持的 Webhook 类型: %s", whType)
		}
		var cleanEvents []string
		for _, ev := range item.Events {
			ev = strings.TrimSpace(ev)
			switch ev {
			case "completed", "failed", "waiting_approval":
				cleanEvents = append(cleanEvents, ev)
			}
		}
		secret := strings.TrimSpace(item.Secret)
		if secret == "" && item.HasSecret {
			secret = existingSecretsByURL[u]
		}
		en := item.Enabled
		nextWebhooks = append(nextWebhooks, config.WebhookConfig{
			Name:    strings.TrimSpace(item.Name),
			URL:     u,
			Type:    whType,
			Events:  cleanEvents,
			Secret:  secret,
			Enabled: &en,
		})
	}

	prevWS := c.cfg.WorkspaceRoot
	if wsRaw != "" {
		c.cfg.WorkspaceRoot = wsRaw
	}
	if defEngine != "" {
		c.cfg.DefaultEngine = defEngine
	}
	c.cfg.ApprovalMode = approvalMode
	c.cfg.HeadlessTimeoutSec = timeoutSec
	c.cfg.MaxConcurrentSlots = maxSlots
	c.cfg.MaxWorktrees = maxWorktrees
	c.cfg.WorktreeIdleTTLHours = idleHours
	c.cfg.Notifications.Webhooks = nextWebhooks

	if err := config.SaveConfig(c.cfg); err != nil {
		return nil, fmt.Errorf("保存本地配置失败: %w", err)
	}

	if c.cfg.WorkspaceRoot != prevWS {
		c.cfg.InvalidateReposCache()
		c.cfg.DiscoverRepoSummaries(true)
	}
	c.metaMu.Lock()
	c.forceMetaSync = true
	c.metaMu.Unlock()

	snap := c.getDeviceConfigSnapshot()
	return &snap, nil
}
