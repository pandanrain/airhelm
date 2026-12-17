package brokerclient

import (
	"bytes"
	"compress/gzip"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/executor"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/proto"
)

func isLoopbackHostname(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// EnableRemoteUpdates is configured by the daemon before starting its heartbeat loop.
func (c *BrokerClient) EnableRemoteUpdates(update func(proto.AgentUpdateOrder) error) {
	c.enableUpdates(update, false)
}

// EnableEmbeddedUpdates enables updates for the same-machine embedded relay on loopback HTTP.
func (c *BrokerClient) EnableEmbeddedUpdates(update func(proto.AgentUpdateOrder) error) {
	c.enableUpdates(update, true)
}

func (c *BrokerClient) enableUpdates(update func(proto.AgentUpdateOrder) error, allowLoopbackHTTP bool) {
	endpoint, err := url.Parse(c.cfg.RemoteControl.ServerURL)
	if err != nil || endpoint.Host == "" || endpoint.User != nil ||
		endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return
	}
	isHTTPS := endpoint.Scheme == "https"
	isEmbeddedLoopback := allowLoopbackHTTP && endpoint.Scheme == "http" && isLoopbackHostname(endpoint.Hostname())
	if !isHTTPS && !isEmbeddedLoopback {
		return
	}
	var revision string
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				revision = setting.Value
			}
		}
	}
	if revision == "" {
		if !isEmbeddedLoopback {
			return
		}
		revision = proto.Version
	}
	c.agentRuntime = &proto.AgentRuntimeInfo{
		Version: proto.Version, Revision: revision, BootID: fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano()),
		OS: runtime.GOOS, Arch: runtime.GOARCH,
	}
	c.updateAgent = update
	c.updateClient = &http.Client{
		Timeout:       c.httpClient.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (c *BrokerClient) postHeartbeat(body proto.HeartbeatRequest) (*http.Response, bool, error) {
	endpoint := strings.TrimRight(c.cfg.RemoteControl.ServerURL, "/") + "/api/agent/heartbeat"
	send := func(client *http.Client) (*http.Response, error) {
		bodyBytes, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload := bodyBytes
		useGzip := false
		if len(bodyBytes) >= 1024 {
			var gzBuf bytes.Buffer
			gz := gzip.NewWriter(&gzBuf)
			if _, wErr := gz.Write(bodyBytes); wErr == nil {
				if cErr := gz.Close(); cErr == nil && gzBuf.Len() < len(bodyBytes) {
					payload = gzBuf.Bytes()
					useGzip = true
				}
			}
		}
		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if useGzip {
			req.Header.Set("Content-Encoding", "gzip")
		}
		if c.deviceID != "" {
			req.Header.Set("X-Agent-Device-ID", c.deviceID)
		}
		if token := c.GetToken(); token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if enrollTok := c.GetEnrollToken(); enrollTok != "" {
			req.Header.Set("X-Agent-Enroll-Token", enrollTok)
		}
		if bootstrap := strings.TrimSpace(os.Getenv("AGENT_BOOTSTRAP_SECRET")); bootstrap != "" {
			req.Header.Set("X-Agent-Bootstrap-Token", bootstrap)
		}
		return client.Do(req)
	}
	if c.updateClient != nil {
		body.AgentRuntime = c.agentRuntime
		resp, err := send(c.updateClient)
		var certErr *tls.CertificateVerificationError
		if !errors.As(err, &certErr) {
			return resp, true, err
		}
		// Older private relays may use a self-signed certificate. Keep their
		// existing heartbeat behavior without advertising or accepting updates.
	}
	body.AgentRuntime = nil
	resp, err := send(c.httpClient)
	return resp, false, err
}

func (c *BrokerClient) dispatchAgentUpdate(order proto.AgentUpdateOrder) {
	if order.ID == "" || !time.Now().Before(order.ExpiresAt) || c.updateAgent == nil {
		return
	}
	c.inFlightMu.Lock()
	if c.inFlightActs[order.ID] {
		c.inFlightMu.Unlock()
		return
	}
	if ack, done := c.completedACKs[order.ID]; done {
		c.inFlightMu.Unlock()
		c.requeueCompletedACK(ack)
		return
	}
	otherWork := len(c.inFlightActs) != 0
	c.inFlightActs[order.ID] = true
	c.inFlightMu.Unlock()

	safego.Go(func() {
		defer func() {
			c.inFlightMu.Lock()
			delete(c.inFlightActs, order.ID)
			c.inFlightMu.Unlock()
		}()
		if otherWork || executor.GetManager().HasPendingWork() {
			c.recordACK(order.ID, "", proto.AgentUpdateAction, "FAILED", "设备有运行中或排队的任务，请在空闲时重试")
		} else if err := c.updateAgent(order); err != nil {
			c.recordACK(order.ID, "", proto.AgentUpdateAction, "FAILED", err.Error())
		} else {
			c.recordACK(order.ID, "", proto.AgentUpdateAction, "ACKED", "")
		}
		c.TriggerFastSync()
	})
}
