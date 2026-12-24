package brokerclient

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/proto"
)

func TestRemoteUpdateCapabilityRequiresVerifiedHeartbeat(t *testing.T) {
	received := make(chan bool, 2)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req proto.HeartbeatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("reading heartbeat: %v", err)
		}
		received <- req.AgentRuntime != nil
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := &BrokerClient{
		cfg:          &config.AgentConfig{RemoteControl: config.RemoteControlConfig{ServerURL: server.URL}},
		httpClient:   server.Client(),
		agentRuntime: &proto.AgentRuntimeInfo{BootID: "boot", Revision: "current"},
		updateClient: &http.Client{},
	}
	resp, verified, err := c.postHeartbeat(proto.HeartbeatRequest{})
	if err == nil || verified {
		if resp != nil {
			resp.Body.Close()
		}
		t.Fatalf("untrusted certificate heartbeat should fail without insecure fallback: verified=%v err=%v", verified, err)
	}
	select {
	case <-received:
		t.Fatalf("untrusted certificate heartbeat must not fall back to insecure request")
	default:
	}

	c.updateClient = server.Client()
	resp, verified, err = c.postHeartbeat(proto.HeartbeatRequest{})
	if err != nil || !verified || !<-received {
		t.Fatalf("verified heartbeat did not advertise maintenance capability: %v %v", verified, err)
	}
	resp.Body.Close()
}

func TestEnableEmbeddedUpdatesAllowsLoopbackHTTPOnly(t *testing.T) {
	noop := func(proto.AgentUpdateOrder) error { return nil }

	remoteHTTP := NewBrokerClient(&config.AgentConfig{
		WorkspaceRoot: t.TempDir(),
		RemoteControl: config.RemoteControlConfig{ServerURL: "http://relay.example.com"},
	})
	remoteHTTP.EnableEmbeddedUpdates(noop)
	if remoteHTTP.agentRuntime != nil {
		t.Fatalf("expected non-loopback HTTP not to enable embedded updates")
	}

	localHTTP := NewBrokerClient(&config.AgentConfig{
		WorkspaceRoot: t.TempDir(),
		RemoteControl: config.RemoteControlConfig{ServerURL: "http://127.0.0.1:6790"},
	})
	localHTTP.EnableEmbeddedUpdates(noop)
	if localHTTP.agentRuntime == nil || localHTTP.agentRuntime.BootID == "" {
		t.Fatalf("expected loopback embedded relay to advertise AgentRuntimeInfo")
	}
	resp := &BrokerClient{
		cfg:          localHTTP.cfg,
		httpClient:   localHTTP.httpClient,
		updateClient: localHTTP.updateClient,
		agentRuntime: localHTTP.agentRuntime,
	}
	if resp.agentRuntime.Revision == "" {
		t.Fatalf("expected fallback revision to be populated")
	}
}
