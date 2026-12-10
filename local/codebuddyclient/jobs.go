package codebuddyclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type JobsClient struct {
	base, tokenFile string
	http            *http.Client
}

type Job struct {
	ID             string `json:"id"`
	SessionID      string `json:"sessionId"`
	Name           string `json:"name"`
	Cwd            string `json:"cwd"`
	State          string `json:"state"`
	Status         string `json:"status"`
	Alive          bool   `json:"alive"`
	ForegroundHeld bool   `json:"foregroundHeld"`
	StartedAt      int64  `json:"startedAt"`
	UpdatedAt      int64  `json:"updatedAt"`
}

// DetectJobsEndpoint 探查本机运行的 CodeBuddy HTTP API 端点和令牌文件
func DetectJobsEndpoint() (string, string) {
	if apiURL := os.Getenv("CODEBUDDY_API_URL"); apiURL != "" {
		return apiURL, os.Getenv("CODEBUDDY_TOKEN_FILE")
	}
	home := GetCodeBuddyHome()
	if home == "" {
		return "", ""
	}
	portFile := filepath.Join(home, "web-ui-port.json")
	data, err := os.ReadFile(portFile)
	if err != nil {
		return "", ""
	}
	var portInfo struct {
		Port  int   `json:"port"`
		Ports []int `json:"ports"`
	}
	if err := json.Unmarshal(data, &portInfo); err != nil {
		return "", ""
	}
	targetPort := portInfo.Port
	if targetPort == 0 && len(portInfo.Ports) > 0 {
		targetPort = portInfo.Ports[0]
	}
	if targetPort <= 0 {
		return "", ""
	}
	apiURL := fmt.Sprintf("http://127.0.0.1:%d", targetPort)
	tokenFile := os.Getenv("CODEBUDDY_TOKEN_FILE")
	return apiURL, tokenFile
}

func readCodeBuddySettingsPassword() string {
	home := GetCodeBuddyHome()
	if home == "" {
		return ""
	}
	settingsFile := filepath.Join(home, "settings.json")
	data, err := os.ReadFile(settingsFile)
	if err != nil {
		return ""
	}
	var settings struct {
		Gateway struct {
			Password string `json:"password"`
		} `json:"gateway"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return ""
	}
	return settings.Gateway.Password
}

func NewJobsClient(base, tokenFile string) (*JobsClient, error) {
	u, err := url.Parse(base)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("CodeBuddy HTTP API 需要本机 URL")
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("CodeBuddy HTTP API 需要回环 IP")
	}
	if tokenFile != "" && !filepath.IsAbs(tokenFile) {
		return nil, fmt.Errorf("CodeBuddy HTTP API 需要令牌文件绝对路径")
	}
	return &JobsClient{
		base: strings.TrimSuffix(u.String(), "/"), tokenFile: tokenFile,
		http: &http.Client{
			Transport:     &http.Transport{ResponseHeaderTimeout: 15 * time.Second, IdleConnTimeout: 60 * time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (c *JobsClient) request(ctx context.Context, method, route string, payload any) (*http.Response, error) {
	var token string
	if c.tokenFile != "" {
		raw, err := os.ReadFile(c.tokenFile)
		if err != nil || len(bytes.TrimSpace(raw)) == 0 {
			return nil, fmt.Errorf("无法读取 CodeBuddy HTTP API 令牌")
		}
		token = strings.TrimSpace(string(raw))
	} else {
		token = os.Getenv("CODEBUDDY_GATEWAY_PASSWORD")
		if token == "" {
			token = os.Getenv("CODEBUDDY_TOKEN")
		}
		if token == "" {
			token = readCodeBuddySettingsPassword()
		}
	}
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+"/api/v1/jobs"+route, body)
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("X-CodeBuddy-Request", "1")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if route == "/events" {
		req.Header.Set("Accept", "text/event-stream")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, fmt.Errorf("CodeBuddy HTTP API 返回 %s", resp.Status)
	}
	return resp, nil
}

func (c *JobsClient) call(ctx context.Context, method, route string, payload, result any) error {
	resp, err := c.request(ctx, method, route, payload)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&envelope); err != nil {
		return err
	}
	if len(envelope.Data) == 0 || bytes.Equal(envelope.Data, []byte("null")) {
		return fmt.Errorf("CodeBuddy 未返回操作结果")
	}
	return json.Unmarshal(envelope.Data, result)
}

func (c *JobsClient) List(ctx context.Context) ([]Job, error) {
	var out struct {
		Jobs []Job `json:"jobs"`
	}
	err := c.call(ctx, http.MethodGet, "?all=true", nil, &out)
	return out.Jobs, err
}

func (c *JobsClient) IsResumable(ctx context.Context, sessionID, cwd string) (bool, error) {
	if !filepath.IsAbs(cwd) {
		return false, nil
	}
	params := url.Values{"cwd": {cwd}, "limit": {"50"}}
	offset := 0
	for {
		params.Set("offset", strconv.Itoa(offset))
		var page struct {
			Candidates []struct {
				SessionID string `json:"sessionId"`
			} `json:"candidates"`
			NextOffset *int `json:"nextOffset"`
		}
		if err := c.call(ctx, http.MethodGet, "/resumable?"+params.Encode(), nil, &page); err != nil {
			return false, err
		}
		for _, candidate := range page.Candidates {
			if candidate.SessionID == sessionID {
				return true, nil
			}
		}
		if page.NextOffset == nil || *page.NextOffset <= offset {
			return false, nil
		}
		offset = *page.NextOffset
	}
}

func (c *JobsClient) Respawn(ctx context.Context, job Job) (Job, error) {
	var result struct {
		Job Job `json:"job"`
	}
	err := c.call(ctx, http.MethodPost, "/"+url.PathEscape(job.ID)+"/respawn", nil, &result)
	if err == nil && (result.Job.ID == "" || result.Job.SessionID != job.SessionID) {
		err = fmt.Errorf("CodeBuddy 未确认恢复了指定后台任务")
	}
	return result.Job, err
}

func (c *JobsClient) Resume(ctx context.Context, sessionID, cwd string) (Job, error) {
	var job Job
	err := c.call(ctx, http.MethodPost, "/resume?"+url.Values{"cwd": {cwd}}.Encode(), map[string]string{"sessionId": sessionID}, &job)
	if err == nil && (job.ID == "" || job.SessionID != sessionID) {
		err = fmt.Errorf("CodeBuddy 未确认恢复了指定会话")
	}
	return job, err
}

func (c *JobsClient) Reply(ctx context.Context, jobID, prompt string) error {
	var out struct {
		Delivered bool `json:"delivered"`
		Saved     bool `json:"saved"`
	}
	err := c.call(ctx, http.MethodPost, "/"+url.PathEscape(jobID)+"/reply", map[string]string{"text": prompt}, &out)
	if err == nil && !out.Delivered && !out.Saved {
		err = fmt.Errorf("CodeBuddy 未确认接收消息")
	}
	return err
}

func (c *JobsClient) Stop(ctx context.Context, jobID string) error {
	var out struct {
		Stopped bool `json:"stopped"`
	}
	err := c.call(ctx, http.MethodPost, "/"+url.PathEscape(jobID)+"/stop", nil, &out)
	if err == nil && !out.Stopped {
		err = fmt.Errorf("CodeBuddy 未确认停止任务")
	}
	return err
}

func (c *JobsClient) Rename(ctx context.Context, jobID, name string) (Job, error) {
	var result struct {
		Job Job `json:"job"`
	}
	err := c.call(ctx, http.MethodPatch, "/"+url.PathEscape(jobID)+"/name", map[string]string{"name": name}, &result)
	return result.Job, err
}

func (c *JobsClient) Delete(ctx context.Context, jobID string) error {
	var out struct {
		Deleted bool   `json:"deleted"`
		Reason  string `json:"reason"`
	}
	err := c.call(ctx, http.MethodDelete, "/"+url.PathEscape(jobID), nil, &out)
	if err == nil && !out.Deleted && out.Reason != "" {
		return fmt.Errorf("CodeBuddy 拒绝删除任务: %s", out.Reason)
	}
	return err
}

func (c *JobsClient) Watch(ctx context.Context, onChange func()) error {
	resp, err := c.request(ctx, http.MethodGet, "/events", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 4096), 8<<20)
	var event string
	for scanner.Scan() {
		line := scanner.Text()
		if name, ok := strings.CutPrefix(line, "event:"); ok {
			event = strings.TrimSpace(name)
		}
		if line == "" {
			switch event {
			case "snapshot", "added", "changed", "removed":
				onChange()
			}
			event = ""
		}
	}
	return scanner.Err()
}
