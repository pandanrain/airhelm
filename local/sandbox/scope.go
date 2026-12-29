package sandbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/paths"
)

// Policy 描述单次无头模型执行的最小权限作用域
type Policy struct {
	TaskID        string
	TaskEnv       string
	AllowProdRead bool
	AllowedMCPs   []string
	BlockedTools  []string
}

var sensitiveEnvPrefixes = []string{
	"AIRHELM_TOKEN=",
	"AIRHELM_CREDS_DIR=",
	"GITLAB_TOKEN=",
	"GLAB_TOKEN=",
	"GH_TOKEN=",
	"GITHUB_TOKEN=",
}

// ResolvePolicy 根据任务来源和目标环境推导最小授权作用域
func ResolvePolicy(task *model.Task, nativeContinuation bool) Policy {
	if task == nil {
		return Policy{
			TaskEnv:     "test",
			AllowedMCPs: []string{"relay"},
		}
	}

	envName := strings.ToLower(strings.TrimSpace(task.Env))
	if envName == "" {
		envName = "test"
	}
	allowProd := envName == "prod"

	allowed := []string{"relay"}
	srcType := strings.ToLower(strings.TrimSpace(task.SourceType))
	if srcType != "" && srcType != "chat" && !slices.Contains(allowed, srcType) {
		allowed = append(allowed, srcType)
	}

	return Policy{
		TaskID:        task.ID,
		TaskEnv:       envName,
		AllowProdRead: allowProd,
		AllowedMCPs:   allowed,
	}
}

// PrepareScopedCredsDir 为当前任务生成按作用域裁剪后的临时凭据目录 (<AIRHELM_DIR>/run/sessions/<taskID>/creds)
func PrepareScopedCredsDir(taskID string, policy Policy) (string, func(), error) {
	return PrepareScopedCredsDirForDir("", taskID, policy)
}

// PrepareScopedCredsDirForDir 为指定根目录下的任务生成按作用域裁剪后的临时凭据目录
func PrepareScopedCredsDirForDir(rootDir, taskID string, policy Policy) (string, func(), error) {
	scopedDir := filepath.Join(paths.TaskSessionDirForDir(rootDir, taskID), "creds")
	_ = os.RemoveAll(scopedDir)
	if err := os.MkdirAll(scopedDir, 0700); err != nil {
		return "", func() {}, err
	}

	all := creds.LoadAllForDir(rootDir)

	// 1. Relay 凭据
	if slices.Contains(policy.AllowedMCPs, "relay") && len(all.Relay) > 0 {
		relayCopy := make(map[string]any, len(all.Relay))
		for k, v := range all.Relay {
			relayCopy[k] = v
		}
		writeScopedJSON(filepath.Join(scopedDir, "relay.json"), relayCopy)
	}

	// 2. 插件/外部 Provider 凭据：仅注入当前任务作用域允许的 provider，且剥离明文密码/高敏 Secret
	for providerName, data := range all.Providers {
		if !slices.Contains(policy.AllowedMCPs, providerName) || len(data) == 0 {
			continue
		}
		copyObj := make(map[string]any, len(data))
		hasToken, _ := data["tenantAccessToken"].(string)
		if strings.TrimSpace(hasToken) == "" {
			hasToken, _ = data["accessToken"].(string)
		}
		for k, v := range data {
			if k == "password" || k == "passwordHash" {
				continue
			}
			if (k == "appSecret" || k == "clientSecret") && strings.TrimSpace(hasToken) != "" {
				continue
			}
			copyObj[k] = v
		}
		writeScopedJSON(filepath.Join(scopedDir, providerName+".json"), copyObj)
	}

	cleanup := func() {
		_ = os.RemoveAll(scopedDir)
	}
	return scopedDir, cleanup, nil
}

func writeScopedJSON(path string, obj map[string]any) {
	raw, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, raw, 0600)
}

// StripSensitiveEnv 从环境变量列表中剥离宿主机高敏凭据变量（如 AIRHELM_TOKEN、GITLAB_TOKEN 等）
func StripSensitiveEnv(baseEnv []string) []string {
	out := make([]string, 0, len(baseEnv))
	for _, entry := range baseEnv {
		key, _, _ := strings.Cut(entry, "=")
		upperPrefix := strings.ToUpper(key) + "="
		skip := false
		for _, prefix := range sensitiveEnvPrefixes {
			if upperPrefix == prefix {
				skip = true
				break
			}
		}
		if !skip {
			out = append(out, entry)
		}
	}
	return out
}

// BuildChildEnv 剔除宿主敏感凭据环境变量，并注入受控的任务作用域策略变量
func BuildChildEnv(baseEnv []string, scopedCredsDir string, policy Policy) []string {
	stripped := StripSensitiveEnv(baseEnv)
	out := make([]string, 0, len(stripped)+8)
	for _, entry := range stripped {
		if strings.HasPrefix(entry, "AIRHELM_SANDBOX_SCOPED=") ||
			strings.HasPrefix(entry, "AIRHELM_TASK_ID=") ||
			strings.HasPrefix(entry, "AIRHELM_TASK_ENV=") ||
			strings.HasPrefix(entry, "AIRHELM_ALLOW_PROD_READ=") ||
			strings.HasPrefix(entry, "AIRHELM_ALLOWED_MCPS=") ||
			strings.HasPrefix(entry, "AIRHELM_BLOCKED_MCP_TOOLS=") {
			continue
		}
		out = append(out, entry)
	}

	allowProdStr := "0"
	if policy.AllowProdRead {
		allowProdStr = "1"
	}

	out = append(out,
		"AIRHELM_SANDBOX_SCOPED=1",
		"AIRHELM_TASK_ID="+policy.TaskID,
		"AIRHELM_TASK_ENV="+policy.TaskEnv,
		"AIRHELM_ALLOW_PROD_READ="+allowProdStr,
		"AIRHELM_ALLOWED_MCPS="+strings.Join(policy.AllowedMCPs, ","),
		"AIRHELM_BLOCKED_MCP_TOOLS="+strings.Join(policy.BlockedTools, ","),
	)
	if scopedCredsDir != "" {
		out = append(out, "AIRHELM_CREDS_DIR="+scopedCredsDir)
	}
	return out
}
