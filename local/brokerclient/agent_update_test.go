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
		cfg:          &config.AgentConfig{RemoteControl: config.RemoteControlConfig{GovServerURL: server.URL}},
		httpClient:   server.Client(),
		agentRuntime: &proto.AgentRuntimeInfo{BootID: "boot", Revision: "current"},
		updateClient: &http.Client{},
	}
	resp, verified, err := c.postHeartbeat(proto.HeartbeatRequest{})
	if err != nil || verified || <-received {
		t.Fatalf("fallback heartbeat advertised maintenance capability: %v %v", verified, err)
	}
	resp.Body.Close()

	c.updateClient = server.Client()
	resp, verified, err = c.postHeartbeat(proto.HeartbeatRequest{})
	if err != nil || !verified || !<-received {
		t.Fatalf("verified heartbeat did not advertise maintenance capability: %v %v", verified, err)
	}
	resp.Body.Close()
}
