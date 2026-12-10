package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func TestStreamWritesAfterServerDeadline(t *testing.T) {
	const serverTimeout = 100 * time.Millisecond
	release := make(chan struct{})
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		controller := startSSE(w)
		if !writeSSEFrame(w, controller, "first\n") {
			return
		}
		select {
		case <-release:
			writeSSEFrame(w, controller, "second\n")
		case <-r.Context().Done():
		}
	}))
	server.Config.WriteTimeout = serverTimeout
	server.Start()
	defer server.Close()
	client := server.Client()
	client.Timeout = 3 * time.Second
	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	if line, err := reader.ReadString('\n'); line != "first\n" || err != nil {
		t.Fatalf("first frame = %q, err = %v", line, err)
	}
	time.Sleep(2 * serverTimeout)
	close(release)
	if line, err := reader.ReadString('\n'); line != "second\n" || err != nil {
		t.Fatalf("second frame = %q, err = %v", line, err)
	}
}

func pairTestDeviceAndConfirm(t *testing.T, mux http.Handler, deviceID, deviceSecret, existingToken string) proto.PairConfirmResponse {
	t.Helper()
	startBody, _ := json.Marshal(proto.PairStartRequest{DeviceID: deviceID, Hostname: deviceID + ".local"})
	startReq := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", bytes.NewReader(startBody))
	startReq.Header.Set("Authorization", "Bearer "+deviceSecret)
	startRec := httptest.NewRecorder()
	mux.ServeHTTP(startRec, startReq)
	if startRec.Code != http.StatusOK {
		t.Fatalf("pair start %s status=%d body=%s", deviceID, startRec.Code, startRec.Body.String())
	}
	var startEnv struct {
		Data proto.PairStartResponse `json:"data"`
	}
	if err := json.Unmarshal(startRec.Body.Bytes(), &startEnv); err != nil {
		t.Fatal(err)
	}

	confirmBody, _ := json.Marshal(proto.PairConfirmRequest{Code: startEnv.Data.Code, Label: "test-browser"})
	confirmReq := httptest.NewRequest(http.MethodPost, "/api/agent/pair/confirm", bytes.NewReader(confirmBody))
	if existingToken != "" {
		confirmReq.Header.Set("Authorization", "Bearer "+existingToken)
	}
	confirmRec := httptest.NewRecorder()
	mux.ServeHTTP(confirmRec, confirmReq)
	if confirmRec.Code != http.StatusOK {
		t.Fatalf("pair confirm %s status=%d body=%s", deviceID, confirmRec.Code, confirmRec.Body.String())
	}
	var confirmEnv struct {
		Data proto.PairConfirmResponse `json:"data"`
	}
	if err := json.Unmarshal(confirmRec.Body.Bytes(), &confirmEnv); err != nil {
		t.Fatal(err)
	}
	return confirmEnv.Data
}

func TestAgentSSERevokeSingleDeviceAndWholeSession(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	ts := httptest.NewServer(mux)
	defer ts.Close()

	// Pair dev-1 and dev-2 to session A, and dev-1 to session B.
	dev1Secret := "dev-secret-1111111111111111"
	dev2Secret := "dev-secret-2222222222222222"
	sessA1 := pairTestDeviceAndConfirm(t, mux, "dev-1", dev1Secret, "")
	_ = pairTestDeviceAndConfirm(t, mux, "dev-2", dev2Secret, sessA1.SessionToken)
	sessB := pairTestDeviceAndConfirm(t, mux, "dev-1", dev1Secret, "")

	srv.broker.mu.Lock()
	srv.broker.clientTasks["dev-1"] = []*proto.Task{{ID: "task-1", DeviceID: "dev-1", Status: "RUNNING"}}
	srv.broker.taskDevices["task-1"] = "dev-1"
	srv.broker.clientTasks["dev-2"] = []*proto.Task{{ID: "task-2", DeviceID: "dev-2", Status: "RUNNING"}}
	srv.broker.taskDevices["task-2"] = "dev-2"
	srv.broker.mu.Unlock()

	openSSE := func(path, token string) (*http.Response, *bufio.Reader, <-chan string) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("open SSE %s: %v", path, err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("open SSE %s status=%d", path, resp.StatusCode)
		}
		reader := bufio.NewReader(resp.Body)
		lines := make(chan string, 16)
		go func() {
			defer close(lines)
			for {
				line, err := reader.ReadString('\n')
				if line != "" {
					lines <- line
				}
				if err != nil {
					if err != io.EOF {
						// stream closed
					}
					return
				}
			}
		}()
		return resp, reader, lines
	}

	waitFrame := func(lines <-chan string, substr string) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case line, ok := <-lines:
				if !ok {
					t.Fatalf("stream closed before receiving %q", substr)
				}
				if strings.Contains(line, substr) {
					return
				}
			case <-deadline:
				t.Fatalf("timed out waiting for %q", substr)
			}
		}
	}

	waitClosed := func(lines <-chan string, name string) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case line, ok := <-lines:
				if !ok {
					return
				}
				if strings.Contains(line, "revoked-secret-update") {
					t.Fatalf("%s received task update after revocation: %s", name, line)
				}
			case <-deadline:
				t.Fatalf("%s did not close after revocation", name)
			}
		}
	}

	// Open Task SSE for sessA (dev-1/task-1), Home SSE for sessA, and Task SSE for sessB (dev-1/task-1).
	respA, _, linesA := openSSE("/api/agent/tasks/stream?id=task-1", sessA1.SessionToken)
	defer respA.Body.Close()
	waitFrame(linesA, "task-1")

	respHomeA, _, linesHomeA := openSSE("/api/agent/events", sessA1.SessionToken)
	defer respHomeA.Body.Close()
	waitFrame(linesHomeA, "ready")

	respB, _, linesB := openSSE("/api/agent/tasks/stream?id=task-1", sessB.SessionToken)
	defer respB.Body.Close()
	waitFrame(linesB, "task-1")

	// 1. Revoke single device (dev-1) from session A -> sessA streams for dev-1 must close, sessB stays alive.
	revokeDevReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/agent/pair/revoke", strings.NewReader(`{"deviceId":"dev-1"}`))
	revokeDevReq.Header.Set("Authorization", "Bearer "+sessA1.SessionToken)
	revokeDevResp, err := ts.Client().Do(revokeDevReq)
	if err != nil {
		t.Fatal(err)
	}
	revokeDevResp.Body.Close()
	if revokeDevResp.StatusCode != http.StatusOK {
		t.Fatalf("revoke device status=%d", revokeDevResp.StatusCode)
	}

	// Broadcast sensitive update on dev-1: sessA must close without receiving it, sessB must receive it.
	srv.broker.BroadcastTask("dev-1", &proto.Task{ID: "task-1", DeviceID: "dev-1", Status: "COMPLETED", Title: "revoked-secret-update"})
	waitClosed(linesA, "sessA task SSE")
	waitClosed(linesHomeA, "sessA home SSE")
	waitFrame(linesB, "revoked-secret-update")

	// 2. Revoke entire session B (via all:true / logout) -> sessB stream must close immediately.
	respHomeB, _, linesHomeB := openSSE("/api/agent/events", sessB.SessionToken)
	defer respHomeB.Body.Close()
	waitFrame(linesHomeB, "ready")

	revokeSessReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/agent/pair/revoke", strings.NewReader(`{"all":true}`))
	revokeSessReq.Header.Set("Authorization", "Bearer "+sessB.SessionToken)
	revokeSessResp, err := ts.Client().Do(revokeSessReq)
	if err != nil {
		t.Fatal(err)
	}
	revokeSessResp.Body.Close()
	if revokeSessResp.StatusCode != http.StatusOK {
		t.Fatalf("revoke session status=%d", revokeSessResp.StatusCode)
	}

	srv.broker.BroadcastTask("dev-1", &proto.Task{ID: "task-1", DeviceID: "dev-1", Status: "COMPLETED", Title: "revoked-secret-update"})
	waitClosed(linesB, "sessB task SSE")
	waitClosed(linesHomeB, "sessB home SSE")
}
