package hubclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDiscoverHubAndGetStatus(t *testing.T) {
	info, err := DiscoverHub()
	if err != nil {
		t.Skipf("当前环境未运行 Antigravity 官方 Hub: %v", err)
	}

	if info.HTTPPort <= 0 {
		t.Fatalf("预期 HTTPPort > 0, 实际: %d", info.HTTPPort)
	}
	if info.CSRFToken == "" {
		t.Fatalf("预期 CSRFToken 非空")
	}

	client, err := GetActiveClient()
	if err != nil {
		t.Fatalf("获取全局 HubClient 失败: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := client.GetStatus(ctx); err != nil {
		t.Fatalf("GetStatus 调用失败: %v", err)
	}

	projects, err := client.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects 调用失败: %v", err)
	}
	t.Logf("✓ 成功通过原生 Hub 协议查询到 %d 个项目: %v", len(projects), projects)
}

func TestGetCascadeTrajectoryData(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/exa.language_server_pb.LanguageServerService/GetCascadeTrajectory" {
			t.Fatalf("unexpected RPC path: %s", r.URL.Path)
		}
		if r.Header.Get("x-codeium-csrf-token") != "csrf-test" {
			t.Fatalf("missing CSRF token header")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status": "CASCADE_RUN_STATUS_IDLE",
			"numTotalSteps": 2,
			"trajectory": {
				"cascadeId": "cid-1",
				"steps": [
					{
						"type": "CORTEX_STEP_TYPE_USER_INPUT",
						"status": "CORTEX_STEP_STATUS_DONE",
						"metadata": {"createdAt": "2026-11-30T03:54:45Z"},
						"userInput": {
							"items": [{"text": "检查代码"}],
							"media": [{"uri": "/tmp/a.png", "mimeType": "image/png"}]
						}
					},
					{
						"type": "CORTEX_STEP_TYPE_PLANNER_RESPONSE",
						"status": "CORTEX_STEP_STATUS_DONE",
						"metadata": {"createdAt": "2026-11-30T03:54:50Z"},
						"plannerResponse": {
							"modifiedResponse": "已完成检查",
							"toolCalls": [{"id": "tc-1", "name": "view_file", "argumentsJson": "{\"Path\":\"/tmp/x.go\"}"}]
						}
					}
				]
			}
		}`))
	}))
	defer srv.Close()

	client := &HubClient{
		info: &HubInfo{
			CSRFToken: "csrf-test",
			BaseURL:   srv.URL,
		},
		httpClient: srv.Client(),
	}

	resp, err := client.GetCascadeTrajectoryData(context.Background(), "cid-1")
	if err != nil {
		t.Fatalf("GetCascadeTrajectoryData failed: %v", err)
	}
	if resp.Status != "CASCADE_RUN_STATUS_IDLE" || resp.Trajectory.CascadeID != "cid-1" {
		t.Fatalf("unexpected trajectory header: %#v", resp)
	}
	if len(resp.Trajectory.Steps) != 2 {
		t.Fatalf("expected 2 steps, got %d", len(resp.Trajectory.Steps))
	}
	if resp.Trajectory.Steps[0].UserInput == nil || resp.Trajectory.Steps[0].UserInput.Items[0].Text != "检查代码" {
		t.Fatalf("unexpected userInput: %#v", resp.Trajectory.Steps[0].UserInput)
	}
	if resp.Trajectory.Steps[1].PlannerResponse == nil || resp.Trajectory.Steps[1].PlannerResponse.ModifiedResponse != "已完成检查" {
		t.Fatalf("unexpected plannerResponse: %#v", resp.Trajectory.Steps[1].PlannerResponse)
	}
}
