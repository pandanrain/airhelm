package claudeclient

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestBuildHeadlessArgs(t *testing.T) {
	gotWrite := BuildHeadlessArgs("fix bug", "claude-sonnet-4-6", "sess-123", false)
	wantWrite := []string{
		"-p", "fix bug",
		"--output-format", "stream-json",
		"--verbose",
		"--model", "claude-sonnet-4-6",
		"--resume", "sess-123",
		"--permission-mode", "bypassPermissions",
	}
	if !reflect.DeepEqual(gotWrite, wantWrite) {
		t.Fatalf("write args = %#v, want %#v", gotWrite, wantWrite)
	}

	gotReadOnly := BuildHeadlessArgs("inspect", "", "", true)
	wantReadOnly := []string{
		"-p", "inspect",
		"--output-format", "stream-json",
		"--verbose",
		"--permission-mode", "plan",
	}
	if !reflect.DeepEqual(gotReadOnly, wantReadOnly) {
		t.Fatalf("readonly args = %#v, want %#v", gotReadOnly, wantReadOnly)
	}
}

func TestScanAndParseClaudeSessions(t *testing.T) {
	claudeHome := t.TempDir()
	t.Setenv("CLAUDE_HOME", claudeHome)

	projDir := filepath.Join(claudeHome, "projects", "-Users-dev-workspace-demo")
	if err := os.MkdirAll(projDir, 0755); err != nil {
		t.Fatal(err)
	}

	sessionID := "11111111-2222-3333-4444-555555555555"
	transcript := `{"type":"user","sessionId":"` + sessionID + `","cwd":"/Users/dev/workspace/demo","timestamp":"2026-12-10T01:00:00Z","message":{"role":"user","content":"Check auth middleware bug"}}
{"type":"assistant","sessionId":"` + sessionID + `","timestamp":"2026-12-10T01:00:02Z","message":{"role":"assistant","model":"claude-sonnet-4-6","content":[{"type":"tool_use","id":"call_1","name":"Read","input":{"file_path":"auth.go"}}]}}
{"type":"user","sessionId":"` + sessionID + `","timestamp":"2026-12-10T01:00:03Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1","content":"package auth"}]}}
{"type":"assistant","sessionId":"` + sessionID + `","timestamp":"2026-12-10T01:00:05Z","message":{"role":"assistant","model":"claude-sonnet-4-6","content":[{"type":"text","text":"Found the root cause in auth.go."}]}}
`
	sessionPath := filepath.Join(projDir, sessionID+".jsonl")
	if err := os.WriteFile(sessionPath, []byte(transcript), 0644); err != nil {
		t.Fatal(err)
	}

	sessions, err := ScanSessions(time.Now().Add(-24 * time.Hour))
	if err != nil {
		t.Fatalf("ScanSessions failed: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}
	if sessions[0].ID != sessionID || sessions[0].Cwd != "/Users/dev/workspace/demo" || sessions[0].Model != "claude-sonnet-4-6" {
		t.Fatalf("unexpected session summary: %+v", sessions[0])
	}

	if found := FindSessionFile(sessionID); found != sessionPath {
		t.Fatalf("FindSessionFile = %q, want %q", found, sessionPath)
	}

	history, _, _, err := ParseSessionTranscript(sessionPath)
	if err != nil {
		t.Fatalf("ParseSessionTranscript failed: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("expected 2 merged chat turns (user + assistant), got %d: %+v", len(history), history)
	}
	if history[0].Role != "user" || history[0].Content != "Check auth middleware bug" {
		t.Fatalf("unexpected user message: %+v", history[0])
	}
	if history[1].Role != "assistant" || history[1].Content != "Found the root cause in auth.go." {
		t.Fatalf("unexpected assistant message: %+v", history[1])
	}
	if len(history[1].Parts) != 2 || history[1].Parts[0].Kind != "tool" || history[1].Parts[0].Output != "package auth" {
		t.Fatalf("expected attached tool output in assistant parts, got %+v", history[1].Parts)
	}
}
