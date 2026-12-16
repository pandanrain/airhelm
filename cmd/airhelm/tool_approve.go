package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/daemon"
)

type hookStdinPayload struct {
	ToolName  string          `json:"tool_name"`
	ToolName2 string          `json:"toolName"`
	ToolInput json.RawMessage `json:"tool_input"`
	Arguments json.RawMessage `json:"arguments"`
	Input     json.RawMessage `json:"input"`
}

func handleInternalToolApproveCommand(args []string) int {
	fs := flag.NewFlagSet("_tool-approve", flag.ContinueOnError)
	engine := fs.String("engine", "", "engine name (claude | antigravity)")
	taskIDFlag := fs.String("task-id", "", "airhelm task id")
	_ = fs.Parse(args)

	taskID := strings.TrimSpace(*taskIDFlag)
	if taskID == "" {
		taskID = strings.TrimSpace(os.Getenv("AIRHELM_TOOL_APPROVAL_TASK_ID"))
	}
	if taskID == "" {
		taskID = strings.TrimSpace(os.Getenv("AIRHELM_TASK_ID"))
	}

	rawStdin, _ := io.ReadAll(io.LimitReader(os.Stdin, 512<<10))
	var parsed hookStdinPayload
	_ = json.Unmarshal(rawStdin, &parsed)

	toolName := strings.TrimSpace(parsed.ToolName)
	if toolName == "" {
		toolName = strings.TrimSpace(parsed.ToolName2)
	}
	rawInput := parsed.ToolInput
	if len(rawInput) == 0 {
		rawInput = parsed.Arguments
	}
	if len(rawInput) == 0 {
		rawInput = parsed.Input
	}

	command, summary := extractHookToolPreview(toolName, rawInput)

	// If not running under an Airhelm managed task, allow without blocking.
	if taskID == "" {
		writePreToolUseDecision("allow", "")
		return 0
	}

	sockPath := strings.TrimSpace(os.Getenv("AIRHELM_SOCKET"))
	if sockPath == "" {
		sockPath = daemon.GetSocketPath()
	}

	reqBody, _ := json.Marshal(map[string]any{
		"taskId":   taskID,
		"engine":   strings.TrimSpace(*engine),
		"toolName": toolName,
		"command":  command,
		"summary":  summary,
		"rawInput": strings.TrimSpace(string(rawInput)),
	})

	httpClient := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		},
		Timeout: 16 * time.Minute,
	}

	resp, err := httpClient.Post("http://unix/api/ipc/approval/tool", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		// Fail closed on IPC error so high-risk tools do not slip through silently.
		writePreToolUseDecision("deny", fmt.Sprintf("Airhelm approval daemon unreachable: %v", err))
		return 0
	}
	defer resp.Body.Close()

	var result struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil {
		writePreToolUseDecision("deny", "invalid approval response from Airhelm daemon")
		return 0
	}

	if strings.EqualFold(result.Decision, "allow") {
		writePreToolUseDecision("allow", result.Reason)
		return 0
	}
	reason := strings.TrimSpace(result.Reason)
	if reason == "" {
		reason = "denied by user in Airhelm"
	}
	writePreToolUseDecision("deny", reason)
	return 0
}

func extractHookToolPreview(toolName string, rawInput json.RawMessage) (command, summary string) {
	if len(rawInput) == 0 {
		return "", ""
	}
	var m map[string]any
	if json.Unmarshal(rawInput, &m) != nil || m == nil {
		return "", strings.TrimSpace(string(rawInput))
	}
	for _, k := range []string{"command", "CommandLine", "cmd"} {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), ""
		}
	}
	for _, k := range []string{"file_path", "path", "TargetFile", "AbsolutePath"} {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return "", fmt.Sprintf("%s -> %s", toolName, strings.TrimSpace(v))
		}
	}
	return "", ""
}

func writePreToolUseDecision(decision, reason string) {
	out := map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":            "PreToolUse",
			"permissionDecision":       decision,
			"permissionDecisionReason": reason,
		},
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}
