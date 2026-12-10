package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/pandanrain/airhelm/local/daemonipc"
	"github.com/pandanrain/airhelm/local/model"
)

type IPCClient struct {
	client   *http.Client
	sockPath string
}

func NewIPCClient() *IPCClient {
	sockPath := os.Getenv("GOV_AGENT_SOCKET")
	if sockPath == "" {
		sockPath = GetSocketPath()
	}
	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		},
		Timeout: 60 * time.Second,
	}
	return &IPCClient{
		client:   client,
		sockPath: sockPath,
	}
}

// IsDaemonRunning 快速探测守护进程是否健康运行
func (c *IPCClient) IsDaemonRunning() bool {
	return daemonipc.IsDaemonRunning()
}

// RequestStop 向守护进程请求受控优雅停机
func (c *IPCClient) RequestStop() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix/api/ipc/stop", nil)
	if err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

// EnsureDaemonRunning 若守护进程未运行，自动在后台拉起
func (c *IPCClient) EnsureDaemonRunning() error {
	if c.IsDaemonRunning() {
		return nil
	}

	execPath, err := os.Executable()
	if err != nil {
		execPath = "gov"
	}

	logFile := daemonipc.GetLogPath()
	_ = os.MkdirAll(filepath.Dir(logFile), 0755)

	f, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("创建守护进程日志失败: %v", err)
	}

	cmd := exec.Command(execPath, "agent", "daemon", "run")
	cmd.Stdout = f
	cmd.Stderr = f
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // 完全脱离当前终端会话

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("拉起后台守护进程失败: %v", err)
	}

	// 轮询等待 socket 就绪 (最多 3 秒)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
		if c.IsDaemonRunning() {
			return nil
		}
	}

	return fmt.Errorf("守护进程启动超时，可查看日志: %s", logFile)
}

func (c *IPCClient) ListTasks() ([]*model.Task, error) {
	resp, err := c.client.Get("http://unix/api/ipc/tasks")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var res struct {
		Code    int           `json:"code"`
		Message string        `json:"message"`
		Tasks   []*model.Task `json:"tasks"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	if res.Code != 0 {
		return nil, fmt.Errorf("%s", res.Message)
	}
	return res.Tasks, nil
}

func (c *IPCClient) CreateCustomTask(description, repo, agent string, interactive bool, extra ...any) (*model.Task, error) {
	reqMap := map[string]any{
		"description": description,
		"repo":        repo,
		"agent":       agent,
		"interactive": interactive,
	}
	if len(extra) > 0 {
		if cid, ok := extra[0].(string); ok && cid != "" {
			reqMap["taskId"] = cid
		}
	}
	if len(extra) > 1 && extra[1] != nil {
		reqMap["attachments"] = extra[1]
	}
	body, _ := json.Marshal(reqMap)
	resp, err := c.client.Post("http://unix/api/ipc/tasks/new", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var res struct {
		Code    int         `json:"code"`
		Message string      `json:"message"`
		Task    *model.Task `json:"task"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	if res.Code != 0 {
		return res.Task, fmt.Errorf("%s", res.Message)
	}
	return res.Task, nil
}


func (c *IPCClient) PauseTask(taskID string) error {
	body, _ := json.Marshal(map[string]any{"taskId": taskID})
	resp, err := c.client.Post("http://unix/api/ipc/tasks/pause", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var res struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return err
	}
	if res.Code != 0 {
		return fmt.Errorf("%s", res.Message)
	}
	return nil
}

func (c *IPCClient) CorrectTask(taskID, prompt, repo string, agent ...string) (*model.Task, error) {
	payload := map[string]any{
		"taskId": taskID,
		"prompt": prompt,
		"repo":   repo,
	}
	if len(agent) > 0 && agent[0] != "" {
		payload["agent"] = agent[0]
	}
	body, _ := json.Marshal(payload)
	resp, err := c.client.Post("http://unix/api/ipc/tasks/correct", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var res struct {
		Code    int         `json:"code"`
		Message string      `json:"message"`
		Task    *model.Task `json:"task"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	if res.Code != 0 {
		return nil, fmt.Errorf("%s", res.Message)
	}
	return res.Task, nil
}

func (c *IPCClient) DeleteTask(taskID string) error {
	body, _ := json.Marshal(map[string]any{
		"task_id": taskID,
	})
	resp, err := c.client.Post("http://unix/api/ipc/tasks/delete", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	b, _ := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	var res struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return err
	}
	if res.Code != 0 {
		return fmt.Errorf("%s", res.Message)
	}
	return nil
}
