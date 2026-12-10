package codebuddyclient

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/model"
)

func TestLookCodeBuddyPath(t *testing.T) {
	p, err := LookCodeBuddyPath()
	if err != nil {
		t.Logf("codebuddy CLI 未在标准路径探查到 (可忽略): %v", err)
	} else {
		t.Logf("探查到 codebuddy CLI: %s", p)
	}
}

func TestParseSessionTranscript(t *testing.T) {
	tempDir := t.TempDir()
	jsonlPath := filepath.Join(tempDir, "test-session.jsonl")

	sampleContent := `{"id":"msg-u1","timestamp":1794554000000,"type":"message","role":"user","content":[{"type":"input_text","text":"请检查 git 状态并查看 README"}]}
{"id":"r1","timestamp":1794554001000,"type":"reasoning","rawContent":[{"type":"reasoning_text","text":"用户需要检查 git 状态并查看 README 内容。"}]}
{"id":"fc1","callId":"call-bash-1","name":"Bash","arguments":"{\"command\":\"git status\"}","timestamp":1794554002000,"type":"function_call"}
{"id":"fcr1","callId":"call-bash-1","name":"Bash","status":"completed","output":{"type":"text","text":"On branch main\nnothing to commit"},"timestamp":1794554003000,"type":"function_call_result"}
{"id":"fc2","callId":"call-read-1","name":"Read","arguments":"{\"path\":\"README.md\"}","timestamp":1794554004000,"type":"function_call"}
{"id":"fcr2","callId":"call-read-1","name":"Read","status":"completed","output":"# Governance Project","timestamp":1794554005000,"type":"function_call_result"}
{"id":"msg-a1","timestamp":1794554006000,"type":"message","role":"assistant","content":[{"type":"output_text","text":"已检查完毕，工作区干净，README 内容为 Governance Project。"}]}
`
	if err := os.WriteFile(jsonlPath, []byte(sampleContent), 0644); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}

	history, status, stage, err := ParseSessionTranscript(jsonlPath)
	if err != nil {
		t.Fatalf("ParseSessionTranscript 失败: %v", err)
	}

	if len(history) != 2 {
		t.Fatalf("期望解析出 2 条消息 (1 user + 1 assistant)，实际得到 %d 条", len(history))
	}

	userMsg := history[0]
	if userMsg.Role != "user" || userMsg.Content != "请检查 git 状态并查看 README" {
		t.Errorf("用户消息内容不匹配: %+v", userMsg)
	}

	assistMsg := history[1]
	if assistMsg.Role != "assistant" {
		t.Errorf("助手角色不匹配: %s", assistMsg.Role)
	}
	if assistMsg.Content != "已检查完毕，工作区干净，README 内容为 Governance Project。" {
		t.Errorf("助手回复内容不匹配: %s", assistMsg.Content)
	}

	// 验证 Parts 数量：1 reasoning log + 2 tools + 1 text = 4
	if len(assistMsg.Parts) != 4 {
		t.Fatalf("期望得到 4 个 Parts，实际得到 %d 个", len(assistMsg.Parts))
	}

	// 检查 reasoning
	if assistMsg.Parts[0].Kind != "log" || assistMsg.Parts[0].Text != "💭 用户需要检查 git 状态并查看 README 内容。" {
		t.Errorf("Reasoning part 不匹配: %+v", assistMsg.Parts[0])
	}

	// 检查 tool 1
	tool1 := assistMsg.Parts[1]
	if tool1.Kind != "tool" || tool1.Name != "Bash" || tool1.Status != "completed" || tool1.Output != "On branch main\nnothing to commit" {
		t.Errorf("Tool1 part 不匹配: %+v", tool1)
	}

	// 检查 tool 2
	tool2 := assistMsg.Parts[2]
	if tool2.Kind != "tool" || tool2.Name != "Read" || tool2.Status != "completed" || tool2.Output != "# Governance Project" {
		t.Errorf("Tool2 part 不匹配: %+v", tool2)
	}

	// 检查 text
	textPart := assistMsg.Parts[3]
	if textPart.Kind != "text" || textPart.Text != assistMsg.Content {
		t.Errorf("Text part 不匹配: %+v", textPart)
	}

	if status != model.StatusFinished {
		t.Errorf("状态期望 StatusFinished，实际为 %v", status)
	}
	t.Logf("最后阶段: %s", stage)
}

func TestInspectSessionMeta(t *testing.T) {
	tempDir := t.TempDir()
	jsonlPath := filepath.Join(tempDir, "meta-session.jsonl")

	sampleContent := `{"id":"msg-u1","timestamp":1794554000000,"type":"message","role":"user","content":[{"type":"input_text","text":"测试标题提取"}]}
{"type":"ai-title","aiTitle":"自动生成的 AI 标题","timestamp":1794554001000}
{"type":"reasoning","providerData":{"requestModelId":"hy4flash-free"}}
`
	if err := os.WriteFile(jsonlPath, []byte(sampleContent), 0644); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}

	summary, err := inspectSessionMeta(jsonlPath, "meta-session", time.Now())
	if err != nil {
		t.Fatalf("inspectSessionMeta 失败: %v", err)
	}
	if summary.Title != "自动生成的 AI 标题" {
		t.Errorf("标题期望 '自动生成的 AI 标题'，实际为 '%s'", summary.Title)
	}
	if summary.Model != "hy4flash-free" {
		t.Errorf("模型期望 'hy4flash-free'，实际为 '%s'", summary.Model)
	}
}

func TestDeleteSession(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("CODEBUDDY_HOME", tempDir)

	projDir := filepath.Join(tempDir, "projects", "Users-test-workspace")
	if err := os.MkdirAll(projDir, 0755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}

	sessionID := "01a1e4a7-test-delete"
	jsonlFile := filepath.Join(projDir, sessionID+".jsonl")
	subDir := filepath.Join(projDir, sessionID)

	_ = os.WriteFile(jsonlFile, []byte("{}"), 0644)
	_ = os.MkdirAll(subDir, 0755)

	if err := DeleteSession(sessionID); err != nil {
		t.Fatalf("DeleteSession 失败: %v", err)
	}

	if _, err := os.Stat(jsonlFile); !os.IsNotExist(err) {
		t.Errorf("jsonl 文件仍存在未被删除")
	}
	if _, err := os.Stat(subDir); !os.IsNotExist(err) {
		t.Errorf("缓存子目录仍存在未被删除")
	}
}

func TestUpdateSessionTitleAndDeleteSessionWithJobsAPI(t *testing.T) {
	cbHome := t.TempDir()
	t.Setenv("CODEBUDDY_HOME", cbHome)

	sessionID := "cb-job-sync-1"
	projDir := filepath.Join(cbHome, "projects", "Users-test-workspace")
	if err := os.MkdirAll(projDir, 0755); err != nil {
		t.Fatal(err)
	}
	jsonlFile := filepath.Join(projDir, sessionID+".jsonl")
	subDir := filepath.Join(projDir, sessionID)
	_ = os.MkdirAll(subDir, 0755)

	var sb strings.Builder
	sb.WriteString(`{"id":"msg-u1","timestamp":1794554000000,"type":"message","role":"user","content":[{"type":"input_text","text":"初始问题"}]}` + "\n")
	for i := 0; i < 110; i++ {
		sb.WriteString(`{"type":"reasoning","rawContent":[{"type":"reasoning_text","text":"step"}]}` + "\n")
	}
	if err := os.WriteFile(jsonlFile, []byte(sb.String()), 0644); err != nil {
		t.Fatal(err)
	}

	var renamedTo string
	var stopped, deleted bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/jobs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"jobs": []Job{{
						ID:        "job-1",
						SessionID: sessionID,
						Name:      "旧名称",
						Alive:     true,
						Status:    "busy",
					}},
				},
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/jobs/job-1/name":
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			renamedTo = body.Name
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"job": Job{ID: "job-1", SessionID: sessionID, Name: body.Name}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/jobs/job-1/stop":
			stopped = true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"stopped": true},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/jobs/job-1":
			deleted = true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"deleted": true},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("CODEBUDDY_API_URL", srv.URL)
	t.Setenv("CODEBUDDY_GATEWAY_PASSWORD", "test-secret")

	if err := UpdateSessionTitle(sessionID, "同步后的标题"); err != nil {
		t.Fatalf("UpdateSessionTitle failed: %v", err)
	}
	if renamedTo != "同步后的标题" {
		t.Fatalf("expected Jobs API rename to '同步后的标题', got %q", renamedTo)
	}

	summary, err := inspectSessionMeta(jsonlFile, sessionID, time.Now())
	if err != nil {
		t.Fatalf("inspectSessionMeta failed: %v", err)
	}
	if summary.Title != "同步后的标题" {
		t.Fatalf("expected inspectSessionMeta to read updated title beyond 100 lines, got %q", summary.Title)
	}

	if err := DeleteSession(sessionID); err != nil {
		t.Fatalf("DeleteSession failed: %v", err)
	}
	if !stopped || !deleted {
		t.Fatalf("expected DeleteSession to stop (%v) and delete (%v) active job via Jobs API", stopped, deleted)
	}
	if _, err := os.Stat(jsonlFile); !os.IsNotExist(err) {
		t.Errorf("expected jsonl file to be deleted")
	}
	if _, err := os.Stat(subDir); !os.IsNotExist(err) {
		t.Errorf("expected subDir to be deleted")
	}
}
