package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func TestHandleGetTasks_SessionCacheBoundedAndTTLEviction(t *testing.T) {
	srv := New(Config{
		DataDir:        t.TempDir(),
		BinDir:         t.TempDir(),
		AdminDeviceIDs: []string{"dev-cache"},
	})
	defer func() { _ = srv.Close() }()

	const devID = "dev-cache"
	const devSecret = "dev-secret-cache-1234567890"

	// Register device and pair a session without binding a TCP listener.
	if _, ok := srv.pairing.AuthenticateDevice(&http.Request{
		Header: http.Header{"Authorization": []string{"Bearer " + devSecret}},
	}, devID, "mac-cache.local"); !ok {
		t.Fatalf("AuthenticateDevice failed")
	}
	pairResp, err := srv.pairing.StartPairWithGrant(devID, "mac-cache.local", nil)
	if err != nil {
		t.Fatalf("StartPairWithGrant: %v", err)
	}
	rawToken, confirmResp, err := srv.pairing.ConfirmPair(pairResp.Code, "CacheTester", nil, srv.broker.DeviceStatus)
	if err != nil {
		t.Fatalf("ConfirmPair: %v", err)
	}

	b := srv.broker
	now := time.Now()

	// 1. Fill cache to maxSessionTasksCacheEntries with 10 expired entries and the rest fresh.
	b.mu.Lock()
	for i := 0; i < maxSessionTasksCacheEntries; i++ {
		ts := now.Add(-1 * time.Minute)
		if i < 10 {
			ts = now.Add(-(sessionTasksCacheTTL + time.Minute))
		}
		b.sessionTasksCache[sessionDeviceKey{
			sessionID: fmt.Sprintf("sess-old-%03d", i),
			deviceID:  devID,
		}] = &sessionTasksCacheEntry{
			deviceIDs: []string{devID},
			cachedAt:  ts,
		}
	}
	b.clientTasks[devID] = []*proto.Task{
		{ID: "t-1", Title: "Demo", RepoName: "airhelm", UpdatedAt: now},
	}
	b.lastHeartbeat[devID] = now
	b.mu.Unlock()

	callGetTasks := func(deviceQuery string) {
		t.Helper()
		url := "/api/agent/tasks"
		if deviceQuery != "" {
			url += "?deviceId=" + deviceQuery
		}
		req := httptest.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("Authorization", "Bearer "+rawToken)
		rec := httptest.NewRecorder()
		srv.HandleGetTasks(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("HandleGetTasks status=%d body=%s", rec.Code, rec.Body.String())
		}
	}

	callGetTasks(devID)

	b.mu.RLock()
	sizeAfterTTL := len(b.sessionTasksCache)
	_, hasNew := b.sessionTasksCache[sessionDeviceKey{sessionID: confirmResp.SessionID, deviceID: devID}]
	_, hasExpired := b.sessionTasksCache[sessionDeviceKey{sessionID: "sess-old-000", deviceID: devID}]
	b.mu.RUnlock()

	if !hasNew {
		t.Fatalf("expected newly fetched session cache entry to exist")
	}
	if hasExpired {
		t.Fatalf("expected expired cache entry to be evicted when cache hit capacity")
	}
	if sizeAfterTTL != maxSessionTasksCacheEntries-10+1 {
		t.Fatalf("expected cache size=%d after evicting 10 expired + adding 1, got %d", maxSessionTasksCacheEntries-10+1, sizeAfterTTL)
	}

	// 2. Refill to full capacity with all-fresh entries, with one clearly oldest entry.
	b.mu.Lock()
	b.sessionTasksCache = make(map[sessionDeviceKey]*sessionTasksCacheEntry, maxSessionTasksCacheEntries)
	oldestKey := sessionDeviceKey{sessionID: "sess-oldest", deviceID: devID}
	b.sessionTasksCache[oldestKey] = &sessionTasksCacheEntry{
		deviceIDs: []string{devID},
		cachedAt:  now.Add(-5 * time.Minute),
	}
	for i := 1; i < maxSessionTasksCacheEntries; i++ {
		b.sessionTasksCache[sessionDeviceKey{
			sessionID: fmt.Sprintf("sess-fresh-%03d", i),
			deviceID:  devID,
		}] = &sessionTasksCacheEntry{
			deviceIDs: []string{devID},
			cachedAt:  now.Add(-10 * time.Second),
		}
	}
	b.mu.Unlock()

	callGetTasks(devID)

	b.mu.RLock()
	sizeAfterOldest := len(b.sessionTasksCache)
	_, hasOldest := b.sessionTasksCache[oldestKey]
	_, hasNew2 := b.sessionTasksCache[sessionDeviceKey{sessionID: confirmResp.SessionID, deviceID: devID}]
	b.mu.RUnlock()

	if sizeAfterOldest > maxSessionTasksCacheEntries {
		t.Fatalf("expected cache size <= %d, got %d", maxSessionTasksCacheEntries, sizeAfterOldest)
	}
	if hasOldest {
		t.Fatalf("expected oldest fresh entry to be evicted when cache is full")
	}
	if !hasNew2 {
		t.Fatalf("expected new entry present after evicting oldest")
	}
}
