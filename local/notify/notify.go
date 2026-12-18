package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/local/config"
)

const (
	EventCompleted       = "completed"
	EventFailed          = "failed"
	EventWaitingApproval = "waiting_approval"
)

type Event struct {
	Type      string    `json:"type"`
	TaskID    string    `json:"taskId"`
	Title     string    `json:"title"`
	Repo      string    `json:"repo,omitempty"`
	Engine    string    `json:"engine,omitempty"`
	Status    string    `json:"status"`
	Summary   string    `json:"summary,omitempty"`
	TaskURL   string    `json:"taskUrl,omitempty"`
	Hostname  string    `json:"hostname,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

var defaultClient = &http.Client{
	Timeout: 8 * time.Second,
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func hostMatchesDomain(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func DetectType(rawURL, explicit string) string {
	t := strings.ToLower(strings.TrimSpace(explicit))
	switch t {
	case "feishu", "lark":
		return "feishu"
	case "slack":
		return "slack"
	case "discord":
		return "discord"
	case "webhook", "json":
		return "webhook"
	}
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "webhook"
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case hostMatchesDomain(host, "feishu.cn") || hostMatchesDomain(host, "larksuite.com"):
		return "feishu"
	case hostMatchesDomain(host, "hooks.slack.com"):
		return "slack"
	case hostMatchesDomain(host, "discord.com") || hostMatchesDomain(host, "discordapp.com"):
		return "discord"
	default:
		return "webhook"
	}
}

func EventAllowed(wh config.WebhookConfig, eventType string) bool {
	if wh.Enabled != nil && !*wh.Enabled {
		return false
	}
	if strings.TrimSpace(wh.URL) == "" {
		return false
	}
	if len(wh.Events) == 0 {
		return true
	}
	target := strings.ToLower(strings.TrimSpace(eventType))
	for _, ev := range wh.Events {
		n := strings.ToLower(strings.TrimSpace(ev))
		if n == "*" || n == "all" || n == target {
			return true
		}
	}
	return false
}

func eventHeader(ev Event) (emoji, label, feishuTemplate string, discordColor int) {
	switch ev.Type {
	case EventWaitingApproval:
		return "🛡️", "Approval Required", "orange", 0xf59e0b
	case EventFailed:
		return "❌", "Task Failed", "red", 0xef4444
	default:
		return "✅", "Task Completed", "green", 0x10b981
	}
}

func BuildPayload(kind string, ev Event) ([]byte, error) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	emoji, label, feishuTpl, discordColor := eventHeader(ev)
	title := strings.TrimSpace(ev.Title)
	if title == "" {
		title = ev.TaskID
	}

	var metaLines []string
	if ev.Repo != "" {
		metaLines = append(metaLines, fmt.Sprintf("Repo: %s", ev.Repo))
	}
	if ev.Engine != "" {
		metaLines = append(metaLines, fmt.Sprintf("Engine: %s", ev.Engine))
	}
	if ev.Hostname != "" {
		metaLines = append(metaLines, fmt.Sprintf("Host: %s", ev.Hostname))
	}
	metaText := strings.Join(metaLines, " · ")

	summary := strings.TrimSpace(ev.Summary)
	if len([]rune(summary)) > 280 {
		r := []rune(summary)
		summary = string(r[:280]) + "..."
	}

	switch kind {
	case "feishu":
		mdParts := []string{fmt.Sprintf("**%s**", title)}
		if metaText != "" {
			mdParts = append(mdParts, metaText)
		}
		if summary != "" {
			mdParts = append(mdParts, summary)
		}
		elements := []any{
			map[string]any{"tag": "markdown", "content": strings.Join(mdParts, "\n\n")},
		}
		if ev.TaskURL != "" {
			elements = append(elements, map[string]any{
				"tag": "action",
				"actions": []any{
					map[string]any{
						"tag":  "button",
						"text": map[string]any{"tag": "plain_text", "content": "Open in Airhelm"},
						"type": "primary",
						"url":  ev.TaskURL,
					},
				},
			})
		}
		return json.Marshal(map[string]any{
			"msg_type": "interactive",
			"card": map[string]any{
				"header": map[string]any{
					"template": feishuTpl,
					"title":    map[string]any{"tag": "plain_text", "content": fmt.Sprintf("%s Airhelm · %s", emoji, label)},
				},
				"elements": elements,
			},
		})

	case "slack":
		lines := []string{fmt.Sprintf("*%s Airhelm · %s*", emoji, label), fmt.Sprintf("*%s*", title)}
		if metaText != "" {
			lines = append(lines, metaText)
		}
		if summary != "" {
			lines = append(lines, "> "+strings.ReplaceAll(summary, "\n", "\n> "))
		}
		blocks := []any{
			map[string]any{
				"type": "section",
				"text": map[string]any{"type": "mrkdwn", "text": strings.Join(lines, "\n")},
			},
		}
		if ev.TaskURL != "" {
			blocks = append(blocks, map[string]any{
				"type": "actions",
				"elements": []any{
					map[string]any{
						"type": "button",
						"text": map[string]any{"type": "plain_text", "text": "Open in Airhelm"},
						"url":  ev.TaskURL,
					},
				},
			})
		}
		return json.Marshal(map[string]any{
			"text":   fmt.Sprintf("%s Airhelm %s: %s", emoji, label, title),
			"blocks": blocks,
		})

	case "discord":
		descParts := []string{}
		if metaText != "" {
			descParts = append(descParts, metaText)
		}
		if summary != "" {
			descParts = append(descParts, summary)
		}
		embed := map[string]any{
			"title":       fmt.Sprintf("%s %s · %s", emoji, label, title),
			"description": strings.Join(descParts, "\n\n"),
			"color":       discordColor,
			"timestamp":   ev.Timestamp.Format(time.RFC3339),
		}
		if ev.TaskURL != "" {
			embed["url"] = ev.TaskURL
		}
		return json.Marshal(map[string]any{"embeds": []any{embed}})

	default:
		return json.Marshal(map[string]any{
			"event":     ev.Type,
			"taskId":    ev.TaskID,
			"title":     title,
			"repo":      ev.Repo,
			"engine":    ev.Engine,
			"status":    ev.Status,
			"summary":   summary,
			"taskUrl":   ev.TaskURL,
			"hostname":  ev.Hostname,
			"timestamp": ev.Timestamp.Format(time.RFC3339),
		})
	}
}

func Send(ctx context.Context, wh config.WebhookConfig, ev Event) error {
	rawURL := strings.TrimSpace(wh.URL)
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("invalid webhook URL %q", wh.URL)
	}
	kind := DetectType(rawURL, wh.Type)
	body, err := BuildPayload(kind, ev)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Airhelm-Notifier/1.0")
	req.Header.Set("X-Airhelm-Event", ev.Type)
	if sec := strings.TrimSpace(wh.Secret); sec != "" {
		mac := hmac.New(sha256.New, []byte(sec))
		_, _ = mac.Write(body)
		req.Header.Set("X-Airhelm-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}

	resp, err := defaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook %s returned HTTP %d", parsed.Host, resp.StatusCode)
	}
	return nil
}

func DispatchAll(ctx context.Context, cfg config.NotificationsConfig, ev Event) []error {
	var matching []config.WebhookConfig
	for _, wh := range cfg.Webhooks {
		if EventAllowed(wh, ev.Type) {
			matching = append(matching, wh)
		}
	}
	if len(matching) == 0 {
		return nil
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for _, wh := range matching {
		wh := wh
		wg.Add(1)
		go func() {
			defer wg.Done()
			reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			if err := Send(reqCtx, wh, ev); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return errs
}
