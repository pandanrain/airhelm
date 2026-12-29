package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/config"
)

func TestDetectTypeAndEventFilter(t *testing.T) {
	if got := DetectType("https://open.feishu.cn/open-apis/bot/v2/hook/abc", ""); got != "feishu" {
		t.Fatalf("expected feishu, got %s", got)
	}
	if got := DetectType("https://hooks.slack.com/services/T0/B0/XX", ""); got != "slack" {
		t.Fatalf("expected slack, got %s", got)
	}
	if got := DetectType("https://discord.com/api/webhooks/123/abc", ""); got != "discord" {
		t.Fatalf("expected discord, got %s", got)
	}
	if got := DetectType("https://example.com/hook", ""); got != "webhook" {
		t.Fatalf("expected webhook, got %s", got)
	}

	disabled := false
	if EventAllowed(config.WebhookConfig{URL: "https://a.test", Enabled: &disabled}, EventCompleted) {
		t.Fatal("disabled webhook should not fire")
	}
	wh := config.WebhookConfig{URL: "https://a.test", Events: []string{EventWaitingApproval}}
	if !EventAllowed(wh, EventWaitingApproval) || EventAllowed(wh, EventCompleted) {
		t.Fatal("event filter mismatch")
	}
}

func TestDispatchSignedWebhookAndFormats(t *testing.T) {
	var gotBody []byte
	var gotSig string
	var gotEvent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-Airhelm-Signature")
		gotEvent = r.Header.Get("X-Airhelm-Event")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ev := Event{
		Type:      EventWaitingApproval,
		TaskID:    "codex:demo-1",
		Title:     "Fix login race condition",
		Repo:      "airhelm",
		Engine:    "codex",
		Status:    "WAITING_APPROVAL",
		Summary:   "Needs write approval to modify auth.go",
		TaskURL:   "https://demo.ts.net/tasks/codex%3Ademo-1",
		Hostname:  "mac-studio",
		Timestamp: time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC),
	}

	secret := "top-secret"
	errs := DispatchAll(context.Background(), config.NotificationsConfig{
		Webhooks: []config.WebhookConfig{
			{URL: srv.URL, Secret: secret},
		},
	}, ev)
	if len(errs) != 0 {
		t.Fatalf("unexpected DispatchAll errors: %v", errs)
	}
	if gotEvent != EventWaitingApproval {
		t.Fatalf("unexpected X-Airhelm-Event: %q", gotEvent)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(gotBody)
	expectedSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSig != expectedSig {
		t.Fatalf("signature mismatch: got %q want %q", gotSig, expectedSig)
	}
	if !strings.Contains(string(gotBody), "Fix login race condition") {
		t.Fatalf("missing title in payload: %s", string(gotBody))
	}

}

func TestBuildPayloadFormats(t *testing.T) {
	ev := Event{
		Type:      EventWaitingApproval,
		TaskID:    "codex:demo-1",
		Title:     "Fix login race condition",
		Repo:      "airhelm",
		Engine:    "codex",
		Status:    "WAITING_APPROVAL",
		Summary:   "Needs write approval to modify auth.go",
		TaskURL:   "https://demo.ts.net/tasks/codex%3Ademo-1",
		Hostname:  "mac-studio",
		Timestamp: time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC),
	}

	for _, kind := range []string{"feishu", "slack", "discord", "webhook"} {
		raw, err := BuildPayload(kind, ev)
		if err != nil || !json.Valid(raw) {
			t.Fatalf("invalid %s payload: err=%v raw=%s", kind, err, string(raw))
		}
		if (kind == "feishu" || kind == "slack") && strings.Contains(string(raw), "Open in Airhelm") {
			t.Fatalf("unexpected action button in %s payload: %s", kind, string(raw))
		}
	}
}

func TestSanitizeLocalFileLinks(t *testing.T) {
	input := strings.Join([]string{
		"[16:44:24] 网关与路由分发：[service.go](file:///Users/pandanrain/www/workspace/imchat/gate/service.go#L42) (`onData`) → [`handler.go`](file:///Users/pandanrain/www/workspace/imchat/route/logic/handler.go#L10-L20)",
		"括号路径：[doc.md](file:///Users/me/dir(1)/doc.md#L1) 与中文标签 [查看配置](file:///Users/me/cfg.yaml) 与空标签 [](file:///Users/me/empty.go#L9)",
		"图片 ![架构图](file:///Users/me/arch.png) 与外链 [PR #42](https://github.com/org/repo/pull/42)",
		"行内代码保留：`[keep.go](file:///Users/me/keep.go)`",
		"```md",
		"[fenced.go](file:///Users/me/fenced.go)",
		"```",
	}, "\n")

	got := sanitizeLocalFileLinks(input)
	expectedSubstrings := []string{
		"[16:44:24] 网关与路由分发：`service.go` (`onData`) → `handler.go`",
		"括号路径：`doc.md` 与中文标签 查看配置 与空标签 `empty.go`",
		"图片 架构图 与外链 [PR #42](https://github.com/org/repo/pull/42)",
		"行内代码保留：`[keep.go](file:///Users/me/keep.go)`",
		"[fenced.go](file:///Users/me/fenced.go)",
	}
	for _, want := range expectedSubstrings {
		if !strings.Contains(got, want) {
			t.Fatalf("missing expected text %q in sanitized output:\n%s", want, got)
		}
	}
	if strings.Contains(got, "file:///Users/pandanrain") || strings.Contains(got, "file:///Users/me/cfg.yaml") {
		t.Fatalf("local file:// URL leaked in sanitized output:\n%s", got)
	}
}

func TestFeishuLongSummaryPreservedAndCleaned(t *testing.T) {
	longSummary := strings.Join([]string{
		"**1. 代码逻辑层面：确定（服务端没有任何拉黑拦截）**",
		"已完整核查从网关接入到送礼落库推送的每一层代码，均未调用 `operate.CheckBlock` 或 `common.InBlock`：",
		"- 网关与路由分发：[service.go](file:///Users/pandanrain/www/workspace/imchat/gate/service.go#L100-L140) (`onData`) → [handler.go](file:///Users/pandanrain/www/workspace/imchat/route/logic/handler.go#L45-L90)",
		"- 业务逻辑处理：[gift.go](file:///Users/pandanrain/www/workspace/imchat/gift/logic/gift.go#L210-L280) → [wallet.go](file:///Users/pandanrain/www/workspace/imchat/wallet/logic/wallet.go#L30-L75)",
		"",
		"**2. 线上日志排查结论**",
		strings.Repeat("已核对线上网关日志与数据库落库记录，双方确实存在拉黑关系但服务端送礼接口未校验黑名单。", 8),
		"",
		"**3. 建议修复方案**",
		"在送礼前置校验处增加 `operate.CheckBlock` 双向黑名单拦截，并返回明确错误码。",
	}, "\n")

	ev := Event{
		Type:     EventCompleted,
		TaskID:   "agy:demo-1",
		Title:    "[16:44:24] 备用客服账号1 (@木鱼): ID：87510640 平台：趣对聊 拉黑后仍可送礼排查",
		Repo:     "imchat",
		Engine:   "antigravity",
		Status:   "FINISHED",
		Summary:  longSummary,
		Hostname: "macbook",
	}

	raw, err := BuildPayload("feishu", ev)
	if err != nil {
		t.Fatalf("BuildPayload feishu failed: %v", err)
	}
	var payload struct {
		Card struct {
			Config struct {
				WideScreenMode bool `json:"wide_screen_mode"`
			} `json:"config"`
			Elements []struct {
				Content string `json:"content"`
			} `json:"elements"`
		} `json:"card"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal feishu payload: %v", err)
	}
	if !payload.Card.Config.WideScreenMode {
		t.Fatalf("expected wide_screen_mode=true in feishu card")
	}
	content := payload.Card.Elements[0].Content
	if strings.Contains(content, "file:///") {
		t.Fatalf("expected local file:// links to be sanitized in feishu card:\n%s", content)
	}
	if !strings.Contains(content, "`service.go`") || !strings.Contains(content, "`handler.go`") {
		t.Fatalf("expected file basenames rendered as inline code:\n%s", content)
	}
	if !strings.Contains(content, "**3. 建议修复方案**") || !strings.Contains(content, "双向黑名单拦截") {
		t.Fatalf("expected full summary without 280-rune truncation:\n%s", content)
	}
}

func TestTruncateMarkdownCodeFencesAndInlineBoundaries(t *testing.T) {
	// 1. Mid-code-block truncation should close the fence cleanly.
	var codeLines []string
	codeLines = append(codeLines, "Overview line", "```go")
	for i := 0; i < 40; i++ {
		codeLines = append(codeLines, "fmt.Println(\"line output content here\")")
	}
	codeLines = append(codeLines, "```")
	codeText := strings.Join(codeLines, "\n")

	truncated := truncateMarkdown(codeText, truncateOpts{maxRunes: 200})
	if len([]rune(truncated)) > 200 {
		t.Fatalf("truncated length %d exceeds budget 200:\n%s", len([]rune(truncated)), truncated)
	}
	if strings.Count(truncated, "```")%2 != 0 {
		t.Fatalf("expected balanced code fences after truncation:\n%s", truncated)
	}
	if !strings.HasSuffix(truncated, "\n```\n...") {
		t.Fatalf("expected closed code fence before ellipsis:\n%s", truncated)
	}

	// 2. Dangling empty fence opener right at the boundary should be dropped.
	dangling := strings.Repeat("a", 90) + "\n```go\n" + strings.Repeat("b", 120) + "\n```"
	gotDangling := truncateMarkdown(dangling, truncateOpts{maxRunes: 105})
	if strings.Contains(gotDangling, "```go") {
		t.Fatalf("expected empty dangling fence opener to be removed:\n%s", gotDangling)
	}

	// 3. Single long line should not cut inside a markdown web link or inline code span.
	singleLine := strings.Repeat("测试内容", 20) + " 请查看 [完整文档](https://example.com/very/long/path/to/documentation/page) 了解更多"
	gotSingle := truncateMarkdown(singleLine, truncateOpts{maxRunes: 110})
	if len([]rune(gotSingle)) > 110 {
		t.Fatalf("single-line truncation %d exceeds 110: %s", len([]rune(gotSingle)), gotSingle)
	}
	if strings.Contains(gotSingle, "[完整文档](https://example.com/") && !strings.Contains(gotSingle, ") ") {
		t.Fatalf("markdown link was sliced mid-URL: %s", gotSingle)
	}
}

func TestChannelPayloadPlatformLimits(t *testing.T) {
	// Construct a very large, escaping-heavy, multi-line summary (Chinese + HTML chars + links).
	var lines []string
	for i := 0; i < 400; i++ {
		lines = append(lines, "- 检查模块 <gate>&<route> 第 "+strings.Repeat("日志内容", 12)+" [handler.go](file:///Users/dev/project/handler.go#L12)")
	}
	hugeSummary := strings.Join(lines, "\n")
	hugeTitle := strings.Repeat("超长标题内容", 60)

	ev := Event{
		Type:     EventCompleted,
		TaskID:   "agy:huge",
		Title:    hugeTitle,
		Repo:     "imchat",
		Engine:   "antigravity",
		Status:   "FINISHED",
		Summary:  hugeSummary,
		Hostname: "macbook",
	}

	// Feishu: total JSON must stay well under 30KB.
	feishuRaw, err := BuildPayload("feishu", ev)
	if err != nil || !json.Valid(feishuRaw) {
		t.Fatalf("invalid feishu payload: err=%v", err)
	}
	if len(feishuRaw) >= 30*1024 {
		t.Fatalf("feishu payload size %d bytes exceeds 30KB limit", len(feishuRaw))
	}

	// Slack: section text must stay <= 3000 runes.
	slackRaw, err := BuildPayload("slack", ev)
	if err != nil || !json.Valid(slackRaw) {
		t.Fatalf("invalid slack payload: err=%v", err)
	}
	var slackPayload struct {
		Blocks []struct {
			Text struct {
				Text string `json:"text"`
			} `json:"text"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal(slackRaw, &slackPayload); err != nil {
		t.Fatalf("unmarshal slack payload: %v", err)
	}
	if got := len([]rune(slackPayload.Blocks[0].Text.Text)); got > 3000 {
		t.Fatalf("slack section.text length %d exceeds 3000 runes", got)
	}

	// Discord: embed title <= 256 runes, description <= 4096 runes.
	discordRaw, err := BuildPayload("discord", ev)
	if err != nil || !json.Valid(discordRaw) {
		t.Fatalf("invalid discord payload: err=%v", err)
	}
	var discordPayload struct {
		Embeds []struct {
			Title       string `json:"title"`
			Description string `json:"description"`
		} `json:"embeds"`
	}
	if err := json.Unmarshal(discordRaw, &discordPayload); err != nil {
		t.Fatalf("unmarshal discord payload: %v", err)
	}
	if got := len([]rune(discordPayload.Embeds[0].Title)); got > 256 {
		t.Fatalf("discord embed.title length %d exceeds 256 runes", got)
	}
	if got := len([]rune(discordPayload.Embeds[0].Description)); got > 4096 {
		t.Fatalf("discord embed.description length %d exceeds 4096 runes", got)
	}

	// Generic webhook: retains generous content (well above old 280-rune cap) and raw file links.
	whRaw, err := BuildPayload("webhook", ev)
	if err != nil || !json.Valid(whRaw) {
		t.Fatalf("invalid webhook payload: err=%v", err)
	}
	var whPayload struct {
		Summary string `json:"summary"`
	}
	if err := json.Unmarshal(whRaw, &whPayload); err != nil {
		t.Fatalf("unmarshal webhook payload: %v", err)
	}
	if len([]rune(whPayload.Summary)) <= 2000 || len([]rune(whPayload.Summary)) > webhookMaxSummaryRunes {
		t.Fatalf("unexpected webhook summary length: %d", len([]rune(whPayload.Summary)))
	}
	if !strings.Contains(whPayload.Summary, "file:///Users/dev/project/handler.go") {
		t.Fatalf("expected generic webhook to preserve raw summary links")
	}
}
