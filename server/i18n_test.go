package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestLocaleParsing(t *testing.T) {
	cases := []struct {
		header string
		want   string
	}{
		{"", "zh"},
		{"zh-CN,zh;q=0.9,en;q=0.8", "zh"},
		{"en-US,en;q=0.9", "en"},
		{"en", "en"},
		{"en-US,en;q=0.9,zh-CN;q=0.8", "en"},
		{"zh;q=0.5, en;q=0.9", "en"},
		{"fr-FR,fr;q=0.9", "en"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/api/agent/rooms", nil)
		if tc.header != "" {
			req.Header.Set("Accept-Language", tc.header)
		}
		if got := requestLocale(req); got != tc.want {
			t.Errorf("requestLocale(%q) = %q, want %q", tc.header, got, tc.want)
		}
	}
}

func TestWriteErrorLocalizesByAcceptLanguage(t *testing.T) {
	handler := withLocale(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusBadRequest, "群聊名称不能为空")
	})

	// English Accept-Language returns translated English error.
	reqEN := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", nil)
	reqEN.Header.Set("Accept-Language", "en-US,en;q=0.9")
	recEN := httptest.NewRecorder()
	handler(recEN, reqEN)
	var bodyEN struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(recEN.Body.Bytes(), &bodyEN); err != nil {
		t.Fatalf("unmarshal en response: %v", err)
	}
	if bodyEN.Message != "Room name cannot be empty" {
		t.Fatalf("expected English error message, got %q", bodyEN.Message)
	}

	// Default / Chinese Accept-Language preserves Chinese message.
	reqZH := httptest.NewRequest(http.MethodPost, "/api/agent/rooms", nil)
	reqZH.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	recZH := httptest.NewRecorder()
	handler(recZH, reqZH)
	var bodyZH struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(recZH.Body.Bytes(), &bodyZH); err != nil {
		t.Fatalf("unmarshal zh response: %v", err)
	}
	if bodyZH.Message != "群聊名称不能为空" {
		t.Fatalf("expected Chinese error message, got %q", bodyZH.Message)
	}
}

func TestTranslateServerErrorENParameterized(t *testing.T) {
	cases := map[string]string{
		"尝试过于频繁，请 12 秒后再试":                          "Too many attempts. Please try again in 12 second(s).",
		"群里已存在 @devA，请换一个好区分的名字":                    "@devA already exists in this room. Please choose a different name.",
		"未找到编号为 TASK-1 的任务":                         "Task TASK-1 not found",
		"受限分享会话无权操作仓库【imchat】":                      "Shared session is not authorized to access repository [imchat]",
		"受限分享会话无权使用引擎【codex】":                       "Shared session is not authorized to use engine [codex]",
		"解析上传表单失败: unexpected EOF":                  "Failed to parse upload form: unexpected EOF",
		"预编译产物 airhelm-darwin-arm64 尚未发布，请先构建对应二进制": "Prebuilt binary airhelm-darwin-arm64 is not published yet. Build the target binary first.",
	}
	for zh, want := range cases {
		got := translateServerErrorEN(zh)
		if got != want {
			t.Errorf("translateServerErrorEN(%q) =\n  %q\nwant:\n  %q", zh, got, want)
		}
		if strings.ContainsAny(got, "请已未缺无") {
			t.Errorf("translated error still contains Chinese: %q", got)
		}
	}
}
