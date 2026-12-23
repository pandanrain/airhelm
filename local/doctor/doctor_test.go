package doctor

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/creds"
)

func TestBuildSecurityCategory(t *testing.T) {
	rootDir := t.TempDir()
	t.Setenv("AIRHELM_DIR", rootDir)
	cDir := creds.Dir()
	if err := os.MkdirAll(cDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cDir, "agent-device.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	pDir := filepath.Join(rootDir, "plugins", "demo")
	if err := os.MkdirAll(pDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pDir, "plugin.yaml"), []byte("id: demo\nname: Demo\ncommand: [\"node\",\"run.mjs\"]\nui: ui.html\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pDir, "ui.html"), []byte("<html></html>"), 0644); err != nil {
		t.Fatal(err)
	}

	var cfg doctorConfigSummary
	cfg.ApprovalMode = "ask"
	cfg.RemoteControl.StrictTLS = true

	cat, logText, hasWarn := buildSecurityCategory(cfg, "https://airhelm.example.com")
	if hasWarn || cat.Status != StatusOk {
		t.Fatalf("expected ok security category, got status=%s hasWarn=%v log=%s", cat.Status, hasWarn, logText)
	}
	if !strings.Contains(logText, "sandbox=\"allow-scripts\"") {
		t.Fatalf("expected sandbox count in log: %s", logText)
	}

	// Non-loopback HTTP + auto mode + wide creds perm should trigger warnings.
	cfg.ApprovalMode = "auto"
	cfg.RemoteControl.StrictTLS = false
	cfg.RemoteControl.InsecureSkipVerify = true
	if runtime.GOOS != "windows" {
		_ = os.Chmod(cDir, 0755)
	}
	catWarn, _, hasWarn2 := buildSecurityCategory(cfg, "https://relay.example.com")
	if !hasWarn2 || catWarn.Status != StatusWarn {
		t.Fatalf("expected warn security category, got status=%s hasWarn=%v", catWarn.Status, hasWarn2)
	}
}

func TestTokenExpiryStatus(t *testing.T) {
	payload := func(json string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(json))
	}
	for _, tc := range []struct {
		name  string
		token any
		want  CheckStatus
	}{
		{"missing", nil, StatusWarn},
		{"malformed", "invalid", StatusWarn},
		{"missing expiry", payload(`{"sub":"user"}`) + ".sig", StatusWarn},
		{"expired", payload(`{"exp":99}`) + ".sig", StatusWarn},
		{"at expiry", payload(`{"exp":100}`) + ".sig", StatusWarn},
		{"valid", payload(`{"exp":101}`) + ".sig", StatusOk},
		{"valid JWT", "header." + payload(`{"exp":101}`) + ".sig", StatusOk},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, _ := tokenExpiryStatus(tc.token, time.Unix(100, 0)); got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestRunDoctorWithLang(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AIRHELM_DIR", "")

	enRep := RunDoctorWithLang("1.4.3", "en")
	if len(enRep.Categories) != 4 {
		t.Fatalf("expected 4 categories in en report, got %d", len(enRep.Categories))
	}
	if enRep.Categories[3].Title != "Security & Exposure Check" {
		t.Fatalf("expected English security title, got %q", enRep.Categories[3].Title)
	}
	for _, r := range enRep.Summary {
		if r >= 0x4e00 && r <= 0x9fff {
			t.Fatalf("unexpected Chinese rune in en summary: %q", enRep.Summary)
		}
	}

	zhRep := RunDoctorWithLang("1.4.3", "zh")
	if zhRep.Categories[3].Title != "安全边界与暴露自检" {
		t.Fatalf("expected Chinese security title, got %q", zhRep.Categories[3].Title)
	}
}
