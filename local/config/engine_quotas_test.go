package config

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLookAntigravityPathFindsOfficialUserInstallWithMinimalPATH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX executable permissions")
	}
	userDir := t.TempDir()
	t.Setenv("HOME", userDir)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ANTIGRAVITY_BIN", filepath.Join(userDir, "not-executable"))
	if err := os.WriteFile(os.Getenv("ANTIGRAVITY_BIN"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	officialCLI := filepath.Join(userDir, ".local", "bin", "agy")
	if err := os.MkdirAll(filepath.Dir(officialCLI), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(officialCLI, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if path, err := LookAntigravityPath(); err != nil || path != officialCLI {
		t.Fatalf("LookAntigravityPath() = %q, %v, want %q", path, err, officialCLI)
	}
}

func TestProbeEngineQuotasScopesProviders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX CLI fixture")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, "agy")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf 'Gemini Models\\tWeekly Limit Remaining\\t72%%\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTIGRAVITY_BIN", path)

	for _, status := range DefaultConfig().ProbeEngineQuotas(nil, "codebuddy") {
		if status.CheckedAt != "" {
			t.Fatalf("unsupported target probed %s", status.Value)
		}
	}
	for _, status := range DefaultConfig().ProbeEngineQuotas(nil, "antigravity") {
		if status.Value == "antigravity" {
			if status.CheckedAt == "" || status.Balance != "Gemini 最低 72%" {
				t.Fatalf("Antigravity was not probed successfully: %+v", status)
			}
		} else if status.CheckedAt != "" {
			t.Fatalf("refreshing Antigravity also probed %s", status.Value)
		}
	}
}

func TestParseAntigravityUsage(t *testing.T) {
	report := "Gemini Models\tWeekly Limit Remaining\t72%\t2026-11-30T02:00:00Z\n" +
		"Claude and GPT models\tFive Hour Limit Remaining\t0%\t2026-11-25T18:00:00Z\n" +
		"gemini-4-hydrogen\tFive Hour Limit Remaining\t90%\n" +
		"Gemini Invalid\tWeekly Limit Remaining\t101%\n"
	summary, details, exhausted := parseAntigravityUsage(report)
	if summary != "Gemini 最低 72%" || exhausted ||
		!strings.Contains(details, "Gemini Models · 每周 剩余 72%") ||
		!strings.Contains(details, "gemini-4-hydrogen · 5 小时 剩余 90%") ||
		strings.Contains(details, "Claude") || strings.Contains(details, "Gemini Invalid") {
		t.Fatalf("unexpected quotas: %q, %q, exhausted=%v", summary, details, exhausted)
	}
	if summary, details, exhausted := parseAntigravityUsage("Claude Models\tWeekly Limit Remaining\t0%"); summary != "" || details != "" || exhausted {
		t.Fatalf("non-Gemini quota produced a balance: %q, %q, exhausted=%v", summary, details, exhausted)
	}
	if summary, _, exhausted := parseAntigravityUsage("Gemini Models\tWeekly Limit Remaining\t0%"); summary != "Gemini 最低 0%" || !exhausted {
		t.Fatalf("zero Gemini quota not reported as exhausted: %q, exhausted=%v", summary, exhausted)
	}
	if summary, _, _ := parseAntigravityUsage("Please log in to your account"); summary != "" {
		t.Fatalf("login output parsed as a quota: %q", summary)
	}
}

func TestFormatCodexQuota(t *testing.T) {
	var snapshot codexQuotaSnapshot
	err := json.Unmarshal([]byte(`{
		"primary":{"usedPercent":0,"windowDurationMins":300,"resetsAt":1795700000},
		"secondary":{"usedPercent":100,"windowDurationMins":10080},
		"credits":{"hasCredits":true,"balance":"15.00"}
	}`), &snapshot)
	if err != nil {
		t.Fatal(err)
	}
	summary, detail, exhausted := formatCodexQuota(snapshot)
	if summary != "5 小时 100% · 每周 0%" || !exhausted || !strings.Contains(detail, "重置") ||
		!strings.Contains(detail, "积分余额 15.00") {
		t.Fatalf("unexpected quota: %q, %q, exhausted=%v", summary, detail, exhausted)
	}
	if summary, _, _ := formatCodexQuota(codexQuotaSnapshot{Primary: &codexQuotaWindow{}}); summary != "" {
		t.Fatalf("missing usedPercent produced a quota: %q", summary)
	}
}

type quotaTestTransport func(*http.Request) (*http.Response, error)

func (transport quotaTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestFetchDeepSeekBalance(t *testing.T) {
	client := &http.Client{Transport: quotaTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Path != "/user/balance" || req.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Fatal("unexpected balance request")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body: io.NopCloser(strings.NewReader(`{"is_available":false,"balance_infos":[
				{"currency":"CNY","total_balance":"0.00","granted_balance":"0.00","topped_up_balance":"0.00"},
				{"currency":"USD","total_balance":"0.00"}
			]}`)),
		}, nil
	})}
	summary, details, exhausted, err := fetchDeepSeekBalance(context.Background(), client, "https://api.deepseek.com/user/balance", "fixture-key")
	if err != nil || summary != "API 余额 ¥0.00 · $0.00" || !exhausted ||
		!strings.Contains(details, "充值 ¥0.00 · 赠送 ¥0.00") {
		t.Fatalf("unexpected balance: %q, %q, exhausted=%v, err=%v", summary, details, exhausted, err)
	}
}

func TestProbeEngineQuotasRefreshesExternalEnginePlugin(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".airhelm")
	t.Setenv("AIRHELM_DIR", dir)
	pluginDir := filepath.Join(dir, "engines", "ext-demo")
	if err := os.MkdirAll(pluginDir, 0755); err != nil {
		t.Fatal(err)
	}
	manifest := "id: ext-demo\nname: Ext Demo\ncommand:\n  - python3\n  - ./run.py\n"
	if err := os.WriteFile(filepath.Join(pluginDir, "engine.yaml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	script := "#!/usr/bin/env python3\nimport json\nprint(json.dumps({'available': True, 'balance': '已就绪', 'balanceType': 'ok'}))\n"
	if err := os.WriteFile(filepath.Join(pluginDir, "run.py"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	cfg := DefaultConfig()
	engines := cfg.ProbeEngineQuotas(nil, "ext-demo")
	var found *EngineInfo
	for i := range engines {
		if engines[i].Value == "ext-demo" {
			found = &engines[i]
			break
		}
	}
	if found == nil {
		t.Fatal("expected ext-demo in ProbeEngineQuotas output")
	}
	if !found.ScopedQuotaRefresh || found.Balance != "已就绪" || found.BalanceSource != "external_plugin_probe" || found.CheckedAt == "" {
		t.Fatalf("unexpected external engine refresh state: %+v", *found)
	}
}
