package brokerclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/notify"
	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/safego"
)

const maxNotifyTitleRunes = 200

func normalizeNotifyTitle(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return strings.TrimSpace(string(r[:maxRunes])) + "..."
}

func (c *BrokerClient) resolveTaskURL(taskID string) string {
	if strings.TrimSpace(taskID) == "" {
		return ""
	}
	base := ""
	if raw, err := os.ReadFile(filepath.Join(paths.RunDir(), "up-state.json")); err == nil {
		var st struct {
			MobileURL string `json:"mobileUrl"`
			WebURL    string `json:"webUrl"`
		}
		if json.Unmarshal(raw, &st) == nil {
			if strings.TrimSpace(st.MobileURL) != "" {
				base = strings.TrimSpace(st.MobileURL)
			} else if strings.TrimSpace(st.WebURL) != "" {
				base = strings.TrimSpace(st.WebURL)
			}
		}
	}
	if base == "" && c != nil && c.cfg != nil {
		base = strings.TrimSpace(c.cfg.RemoteControl.ServerURL)
	}
	base = strings.TrimRight(base, "/")
	if base == "" {
		return ""
	}
	return fmt.Sprintf("%s/tasks/%s", base, url.PathEscape(taskID))
}

func (c *BrokerClient) checkAndDispatchNotifications(tasks []*model.Task, hostname string) {
	if c == nil || c.cfg == nil || len(c.cfg.Notifications.Webhooks) == 0 {
		return
	}

	var events []notify.Event
	now := time.Now()

	c.notifyMu.Lock()
	if c.lastTaskStatus == nil {
		c.lastTaskStatus = make(map[string]model.TaskStatus, len(tasks))
	}
	if !c.notifySeeded {
		for _, t := range tasks {
			if t != nil && t.ID != "" {
				c.lastTaskStatus[t.ID] = t.Status
			}
		}
		c.notifySeeded = true
		c.notifyMu.Unlock()
		return
	}

	for _, t := range tasks {
		if t == nil || t.ID == "" {
			continue
		}
		prev, seen := c.lastTaskStatus[t.ID]
		c.lastTaskStatus[t.ID] = t.Status
		if seen && prev == t.Status {
			continue
		}

		// Native mirrored sessions discovered for the first time shouldn't spam historical completions.
		if !seen && t.IsExternalMirror && t.Status != model.StatusWaitingApproval {
			continue
		}
		// Newly discovered managed tasks older than 2 minutes are assumed pre-existing.
		if !seen && !t.CreatedAt.IsZero() && now.Sub(t.CreatedAt) > 2*time.Minute && t.Status != model.StatusWaitingApproval {
			continue
		}

		var evType string
		switch t.Status {
		case model.StatusWaitingApproval:
			evType = notify.EventWaitingApproval
		case model.StatusFinished:
			if !seen || prev == model.StatusRunning || prev == model.StatusWaitingApproval || prev == model.StatusQueued || prev == model.StatusClaimed || prev == model.StatusTesting || prev == model.StatusWaitingDisk {
				evType = notify.EventCompleted
			}
		case model.StatusFailed:
			if !seen || prev == model.StatusRunning || prev == model.StatusWaitingApproval || prev == model.StatusQueued || prev == model.StatusClaimed || prev == model.StatusTesting || prev == model.StatusWaitingDisk {
				evType = notify.EventFailed
			}
		}
		if evType == "" {
			continue
		}

		title := strings.TrimSpace(t.Title)
		if title == "" {
			title = strings.TrimSpace(t.CurrentPrompt)
		}
		if title == "" {
			title = strings.TrimSpace(t.RawContent)
		}
		title = normalizeNotifyTitle(title, maxNotifyTitleRunes)
		summary := strings.TrimSpace(t.ErrorMessage)
		if summary == "" && t.PendingApproval != nil {
			summary = strings.TrimSpace(t.PendingApproval.Prompt)
		}
		if summary == "" {
			summary = strings.TrimSpace(t.ResolutionComment)
		}
		if summary == "" && len(t.ChatHistory) > 0 {
			for i := len(t.ChatHistory) - 1; i >= 0; i-- {
				if t.ChatHistory[i].Role == "assistant" && strings.TrimSpace(t.ChatHistory[i].Content) != "" {
					summary = strings.TrimSpace(t.ChatHistory[i].Content)
					break
				}
			}
		}

		events = append(events, notify.Event{
			Type:      evType,
			TaskID:    t.ID,
			Title:     title,
			Repo:      t.RepoName,
			Engine:    t.Engine,
			Status:    string(t.Status),
			Summary:   summary,
			TaskURL:   c.resolveTaskURL(t.ID),
			Hostname:  hostname,
			Timestamp: now.UTC(),
		})
	}
	c.notifyMu.Unlock()

	if len(events) == 0 {
		return
	}
	notifs := c.cfg.Notifications
	safego.Go(func() {
		for _, ev := range events {
			_ = notify.DispatchAll(context.Background(), notifs, ev)
		}
	})
}
