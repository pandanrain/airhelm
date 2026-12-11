package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/notify"
)

func handleNotifyCommand(args []string) error {
	sub := "test"
	if len(args) > 0 {
		sub = strings.ToLower(strings.TrimSpace(args[0]))
	}
	if sub != "test" {
		return fmt.Errorf("unknown notify subcommand %q (supported: test)", sub)
	}

	cfg, err := config.LoadConfig()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if len(cfg.Notifications.Webhooks) == 0 {
		return fmt.Errorf("no notifications.webhooks configured in %s", config.GetConfigPath())
	}
	host, _ := os.Hostname()
	ev := notify.Event{
		Type:      notify.EventCompleted,
		TaskID:    "test-notification",
		Title:     "Airhelm Webhook Connectivity Check",
		Repo:      "airhelm",
		Engine:    cfg.DefaultEngine,
		Status:    "FINISHED",
		Summary:   "Test notification triggered by `airhelm notify test`.",
		TaskURL:   strings.TrimRight(cfg.RemoteControl.ServerURL, "/"),
		Hostname:  host,
		Timestamp: time.Now().UTC(),
	}
	errs := notify.DispatchAll(context.Background(), cfg.Notifications, ev)
	if len(errs) > 0 {
		return errs[0]
	}
	fmt.Printf("✓ Sent test notification to %d configured webhook(s)\n", len(cfg.Notifications.Webhooks))
	return nil
}
