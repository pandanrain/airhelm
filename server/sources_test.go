package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func TestSourcePluginsListAndLiveQuery(t *testing.T) {
	dir := t.TempDir()
	srv := New(Config{DataDir: dir, BinDir: dir})
	defer srv.Close()

	deviceID := "dev-src-1"
	secret := "source-plugin-device-secret-123456"

	// 1. Register device via heartbeat advertising a source plugin
	hbBody, _ := json.Marshal(proto.HeartbeatRequest{
		DeviceID: deviceID,
		Hostname: "mac-src",
		SourcePlugins: []proto.SourcePluginDescriptor{
			{ID: "github-issues", Name: "GitHub Issues", Icon: "issue", HasDetail: true, SupportsQuery: true},
		},
	})
	hbReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbBody))
	hbReq.Header.Set("X-Agent-Device-ID", deviceID)
	hbReq.Header.Set("Authorization", "Bearer "+secret)
	hbRec := httptest.NewRecorder()
	srv.HandleHeartbeat(hbRec, hbReq)
	if hbRec.Code != http.StatusOK {
		t.Fatalf("heartbeat failed: %d %s", hbRec.Code, hbRec.Body.String())
	}

	// 2. Pair a browser session
	pairStart, err := srv.Pairing().StartPair(deviceID, "mac-src")
	if err != nil {
		t.Fatal(err)
	}
	sessToken, _, err := srv.Pairing().ConfirmPair(pairStart.ShortCode, "iPhone", nil, srv.broker.DeviceStatus)
	if err != nil {
		t.Fatal(err)
	}

	// 3. Query /api/agent/sources/plugins
	pReq := httptest.NewRequest(http.MethodGet, "/api/agent/sources/plugins?deviceId="+deviceID, nil)
	pReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: sessToken})
	pRec := httptest.NewRecorder()
	srv.HandleGetSourcePlugins(pRec, pReq)
	if pRec.Code != http.StatusOK {
		t.Fatalf("HandleGetSourcePlugins status=%d body=%s", pRec.Code, pRec.Body.String())
	}
	var pOut struct {
		Data struct {
			Plugins []proto.SourcePluginDescriptor `json:"plugins"`
		} `json:"data"`
	}
	if err := json.Unmarshal(pRec.Body.Bytes(), &pOut); err != nil || len(pOut.Data.Plugins) != 1 || pOut.Data.Plugins[0].ID != "github-issues" {
		t.Fatalf("unexpected plugins response: %s", pRec.Body.String())
	}

	// 4. Simulate device replying to refresh_source asynchronously while HandleGetSourceItems waits
	go func() {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			srv.broker.mu.RLock()
			var reqID string
			var gotAssignee string
			for _, act := range srv.broker.pendingActions[deviceID] {
				if act != nil && act.Action == "refresh_source" {
					reqID, _ = act.Payload["requestId"].(string)
					switch v := act.Payload["params"].(type) {
					case json.RawMessage:
						var pMap map[string]any
						if json.Unmarshal(v, &pMap) == nil {
							gotAssignee, _ = pMap["assignee"].(string)
						}
					case map[string]any:
						gotAssignee, _ = v["assignee"].(string)
					}
					break
				}
			}
			srv.broker.mu.RUnlock()
			if reqID != "" {
				replyBody, _ := json.Marshal(proto.HeartbeatRequest{
					DeviceID: deviceID,
					Hostname: "mac-src",
					SourceResults: []proto.SourceQueryResult{
						{
							RequestID: reqID,
							PluginID:  "github-issues",
							Items: []proto.SourceItem{
								{ID: "99", PluginID: "github-issues", Title: "Add plugin docs", Author: gotAssignee, Severity: "medium"},
							},
						},
					},
				})
				r2 := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(replyBody))
				r2.Header.Set("X-Agent-Device-ID", deviceID)
				r2.Header.Set("Authorization", "Bearer "+secret)
				srv.HandleHeartbeat(httptest.NewRecorder(), r2)
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()

	iReq := httptest.NewRequest(http.MethodGet, `/api/agent/sources/items?pluginId=github-issues&deviceId=`+deviceID+`&params=%7B%22assignee%22%3A%22alice%22%7D`, nil)
	iReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: sessToken})
	iRec := httptest.NewRecorder()
	srv.HandleGetSourceItems(iRec, iReq)
	if iRec.Code != http.StatusOK {
		t.Fatalf("HandleGetSourceItems status=%d body=%s", iRec.Code, iRec.Body.String())
	}
	var iOut struct {
		Data struct {
			Items []proto.SourceItem `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(iRec.Body.Bytes(), &iOut); err != nil || len(iOut.Data.Items) != 1 || iOut.Data.Items[0].ID != "99" || iOut.Data.Items[0].Author != "alice" {
		t.Fatalf("unexpected items response: %s", iRec.Body.String())
	}

	// 5. Simulate device replying to fetch_source_ui
	go func() {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			srv.broker.mu.RLock()
			var reqID string
			for _, act := range srv.broker.pendingActions[deviceID] {
				if act != nil && act.Action == "fetch_source_ui" {
					reqID, _ = act.Payload["requestId"].(string)
					break
				}
			}
			srv.broker.mu.RUnlock()
			if reqID != "" {
				replyBody, _ := json.Marshal(proto.HeartbeatRequest{
					DeviceID: deviceID,
					Hostname: "mac-src",
					SourceResults: []proto.SourceQueryResult{
						{
							RequestID: reqID,
							PluginID:  "github-issues",
							HTML:      "<!doctype html><html><body>custom-ui</body></html>",
							Hash:      "deadbeef",
						},
					},
				})
				r2 := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(replyBody))
				r2.Header.Set("X-Agent-Device-ID", deviceID)
				r2.Header.Set("Authorization", "Bearer "+secret)
				srv.HandleHeartbeat(httptest.NewRecorder(), r2)
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()

	uiReq := httptest.NewRequest(http.MethodGet, `/api/agent/sources/ui?pluginId=github-issues&deviceId=`+deviceID, nil)
	uiReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: sessToken})
	uiRec := httptest.NewRecorder()
	srv.HandleGetSourceUI(uiRec, uiReq)
	if uiRec.Code != http.StatusOK || !strings.Contains(uiRec.Body.String(), "custom-ui") || !strings.Contains(uiRec.Body.String(), "deadbeef") {
		t.Fatalf("HandleGetSourceUI status=%d body=%s", uiRec.Code, uiRec.Body.String())
	}
}
