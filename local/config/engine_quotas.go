package config

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/local/codexclient"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/proto"
)

func SupportsEngineQuotaRefresh(engine string) bool {
	return proto.SupportsEngineQuotaRefresh(engine)
}

// ProbeEngineQuotas reads only the requested provider's quota and refreshes dynamic models,
// or probes all providers when target is empty.
func (c *AgentConfig) ProbeEngineQuotas(sharedCodex *codexclient.Client, target string) []EngineInfo {
	engines := c.DiscoverEngines()
	probes := map[string]func(*EngineInfo){
		"antigravity": probeAntigravityQuota,
		"codex":       func(engine *EngineInfo) { probeCodexQuota(engine, sharedCodex, c.RemoteControl.CodexSocket) },
		"deepseek":    probeDeepSeekBalance,
	}
	type modelProbeResult struct {
		models []EngineModelOption
		source string
	}
	modelResults := make([]modelProbeResult, len(engines))
	var pending sync.WaitGroup
	for i := range engines {
		idx := i
		engine := &engines[idx]
		probe := probes[engine.Value]
		if target != "" && target != engine.Value {
			continue
		}
		if probe == nil {
			// External engine plugins already ran `probe` inside DiscoverEngines().
			if engine.ScopedQuotaRefresh {
				engine.BalanceSource = "external_plugin_probe"
				engine.CheckedAt = time.Now().Format(time.RFC3339Nano)
			}
			continue
		}
		if !engine.Available {
			continue
		}
		// Refresh dynamic models for targeted engine (or all engines during full refresh),
		// without marking unsupported quota engines (like codebuddy) with CheckedAt.
		if probe != nil || target == "" {
			engineName := engine.Value
			pending.Add(1)
			safego.Go(func() {
				defer pending.Done()
				models, source := c.probeSingleEngineModels(engineName, sharedCodex)
				if len(models) > 0 {
					setCachedEngineModels(engineName, models, source)
					modelResults[idx] = modelProbeResult{models: models, source: source}
				}
			})
		}
		pending.Add(1)
		safego.Go(func() {
			defer pending.Done()
			probe(engine)
			engine.CheckedAt = time.Now().Format(time.RFC3339Nano)
		})
	}
	pending.Wait()
	for i, res := range modelResults {
		if len(res.models) > 0 {
			applyDiscoveredModels(&engines[i], res.models, res.source)
		}
	}
	return engines
}

// LookAntigravityPath finds the CLI from both terminal and launchd environments.
func LookAntigravityPath() (string, error) {
	if custom := os.Getenv("ANTIGRAVITY_BIN"); custom != "" {
		if path, err := exec.LookPath(custom); err == nil {
			return path, nil
		}
	}
	if path, err := exec.LookPath("agy"); err == nil {
		return path, nil
	}
	var candidates []string
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".local", "bin", "agy"), filepath.Join(home, ".gemini", "bin", "agy"))
	}
	candidates = append(candidates, "/usr/local/bin/agy", "/opt/homebrew/bin/agy")
	for _, candidate := range candidates {
		if path, err := exec.LookPath(candidate); err == nil {
			return path, nil
		}
	}
	if path, err := exec.LookPath("antigravity"); err == nil {
		// Some earlier installations exposed a standalone CLI named antigravity.
		if resolved, err := filepath.EvalSymlinks(path); err == nil &&
			!strings.Contains(path, ".app/Contents/") && !strings.Contains(resolved, ".app/Contents/") {
			return path, nil
		}
	}
	return "", fmt.Errorf("未找到 Antigravity CLI (agy)，请在当前设备安装 Antigravity CLI，或检查已安装的 agy 是否可执行")
}

func probeAntigravityQuota(engine *EngineInfo) {
	engine.Balance = "余量读取失败"
	engine.QuotaDetails = "可在本机 Antigravity CLI 中运行 /usage 查看。"
	path, err := LookAntigravityPath()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--print", "/usage", "--output-format", "text")
	cmd.Dir = model.SafeDaemonWorkDir()
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if ctx.Err() == context.DeadlineExceeded {
		engine.QuotaDetails = "Antigravity CLI 查询超时，可重新刷新。"
		return
	}
	if err != nil {
		engine.QuotaDetails = "Antigravity CLI 执行 /usage 失败，请检查本机登录状态。"
		return
	}
	summary, detail, exhausted := parseAntigravityUsage(string(out))
	if summary == "" {
		engine.QuotaDetails = "Antigravity CLI 未返回 Gemini 额度，请在本机用 /usage 检查。"
		return
	}
	setQuota(engine, summary, detail, "antigravity_cli", exhausted)
}

// The Antigravity CLI reports each model group, quota window, remaining percentage and optional reset time.
var antigravityQuotaLine = regexp.MustCompile(`^([^\t]{1,80})\t+(Weekly Limit Remaining|Five Hour Limit Remaining)\t+([0-9]{1,3})%(?:\t+([^\t]+))?$`)
var antigravityGeminiGroup = regexp.MustCompile(`(?i)^gemini\b`)

func parseAntigravityUsage(report string) (summary, detail string, exhausted bool) {
	var rows []string
	minimum := 100
	for _, line := range strings.Split(report, "\n") {
		parts := antigravityQuotaLine.FindStringSubmatch(strings.TrimSpace(line))
		if parts == nil || !antigravityGeminiGroup.MatchString(parts[1]) {
			continue
		}
		remaining, _ := strconv.Atoi(parts[3])
		if remaining > 100 {
			continue
		}
		window := "每周"
		if parts[2] == "Five Hour Limit Remaining" {
			window = "5 小时"
		}
		reset, _ := time.Parse(time.RFC3339, parts[4])
		rows = append(rows, formatQuotaWindow(parts[1]+" · "+window, remaining, reset))
		minimum = min(minimum, remaining)
	}
	if len(rows) == 0 {
		return "", "", false
	}
	return fmt.Sprintf("Gemini 最低 %d%%", minimum), strings.Join(rows, "\n"), minimum == 0
}

type codexQuotaWindow struct {
	UsedPercent        *int  `json:"usedPercent"`
	WindowDurationMins int   `json:"windowDurationMins"`
	ResetsAt           int64 `json:"resetsAt"`
}

type codexQuotaSnapshot struct {
	Primary   *codexQuotaWindow `json:"primary"`
	Secondary *codexQuotaWindow `json:"secondary"`
	Credits   *struct {
		HasCredits bool   `json:"hasCredits"`
		Unlimited  bool   `json:"unlimited"`
		Balance    string `json:"balance"`
	} `json:"credits"`
}

func probeCodexQuota(engine *EngineInfo, client *codexclient.Client, socket string) {
	engine.QuotaDetails = "可在 Codex 用量页或本机 CLI 的 /status 查看。"
	engine.Balance = "余量读取失败"
	if client == nil || !client.IsAlive() {
		if socket == "" {
			socket = codexclient.DetectSharedSocket()
		}
		var err error
		if socket != "" {
			client, err = codexclient.OpenShared(socket)
		} else {
			client, err = codexclient.NewClient()
		}
		if err != nil {
			return
		}
		defer client.Close()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var response struct {
		RateLimits          codexQuotaSnapshot            `json:"rateLimits"`
		RateLimitsByLimitID map[string]codexQuotaSnapshot `json:"rateLimitsByLimitId"`
	}
	if err := client.Call(ctx, "account/rateLimits/read", nil, &response); err != nil {
		return
	}
	snapshot, ok := response.RateLimitsByLimitID["codex"]
	if !ok {
		snapshot = response.RateLimits
	}
	if summary, detail, exhausted := formatCodexQuota(snapshot); summary != "" {
		setQuota(engine, summary, detail, "codex_app_server", exhausted)
	}
}

func formatCodexQuota(snapshot codexQuotaSnapshot) (summary, detail string, exhausted bool) {
	var labels, rows []string
	for i, window := range []*codexQuotaWindow{snapshot.Primary, snapshot.Secondary} {
		if window == nil || window.UsedPercent == nil || *window.UsedPercent < 0 {
			continue
		}
		label := []string{"主要周期", "次要周期"}[i]
		if mins := window.WindowDurationMins; mins > 0 {
			switch {
			case mins == 7*24*60:
				label = "每周"
			case mins%(24*60) == 0:
				label = fmt.Sprintf("%d 天", mins/(24*60))
			case mins%60 == 0:
				label = fmt.Sprintf("%d 小时", mins/60)
			default:
				label = fmt.Sprintf("%d 分钟", mins)
			}
		}
		remaining := max(0, 100-*window.UsedPercent)
		labels = append(labels, fmt.Sprintf("%s %d%%", label, remaining))
		var reset time.Time
		if window.ResetsAt > 0 {
			reset = time.Unix(window.ResetsAt, 0)
		}
		rows = append(rows, formatQuotaWindow(label, remaining, reset))
		exhausted = exhausted || remaining == 0
	}
	if credits := snapshot.Credits; credits != nil {
		creditSummary := ""
		switch {
		case credits.Unlimited:
			creditSummary = "积分不限量"
		case credits.Balance != "":
			creditSummary = "积分余额 " + credits.Balance
		}
		if creditSummary != "" {
			rows = append(rows, creditSummary)
			if len(labels) == 0 {
				labels = append(labels, creditSummary)
				exhausted = !credits.HasCredits && !credits.Unlimited
			}
		}
	}
	return strings.Join(labels, " · "), strings.Join(rows, "\n"), exhausted
}

func formatQuotaWindow(label string, remaining int, reset time.Time) string {
	line := fmt.Sprintf("%s 剩余 %d%%", label, remaining)
	if !reset.IsZero() {
		line += " · " + reset.Local().Format("01-02 15:04 MST") + " 重置"
	}
	return line
}

func probeDeepSeekBalance(engine *EngineInfo) {
	key := strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY"))
	if key == "" {
		engine.Balance = "未配置 API Key"
		engine.QuotaDetails = "使用本机 Agent 的 DEEPSEEK_API_KEY 查询开放平台 API 账户余额。"
		return
	}
	engine.Balance = "余额读取失败"
	engine.QuotaDetails = "请检查本机 Agent 的 DeepSeek API Key 或网络连接。"
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	summary, detail, exhausted, err := fetchDeepSeekBalance(ctx, client, "https://api.deepseek.com/user/balance", key)
	if err == nil {
		setQuota(engine, summary, detail, "deepseek_api", exhausted)
	}
}

func fetchDeepSeekBalance(ctx context.Context, client *http.Client, endpoint, key string) (summary, detail string, exhausted bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", "", false, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", false, fmt.Errorf("deepseek balance HTTP %d", resp.StatusCode)
	}
	var result struct {
		IsAvailable *bool `json:"is_available"`
		Balances    []struct {
			Currency string `json:"currency"`
			Total    string `json:"total_balance"`
			ToppedUp string `json:"topped_up_balance"`
			Granted  string `json:"granted_balance"`
		} `json:"balance_infos"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil {
		return "", "", false, err
	}
	var totals, rows []string
	for _, balance := range result.Balances {
		symbol := map[string]string{"CNY": "¥", "USD": "$"}[balance.Currency]
		if symbol == "" || balance.Total == "" {
			continue
		}
		totals = append(totals, symbol+balance.Total)
		row := "API 余额 " + symbol + balance.Total
		if balance.ToppedUp != "" && balance.Granted != "" {
			row += " · 充值 " + symbol + balance.ToppedUp + " · 赠送 " + symbol + balance.Granted
		}
		rows = append(rows, row)
	}
	if len(totals) == 0 || result.IsAvailable == nil {
		return "", "", false, fmt.Errorf("incomplete DeepSeek balance response")
	}
	return "API 余额 " + strings.Join(totals, " · "), strings.Join(rows, "\n"), !*result.IsAvailable, nil
}

func setQuota(engine *EngineInfo, summary, details, source string, exhausted bool) {
	engine.Balance, engine.QuotaDetails, engine.BalanceSource = summary, details, source
	engine.BalanceType = "sufficient"
	if exhausted {
		engine.BalanceType = "insufficient"
	}
}
