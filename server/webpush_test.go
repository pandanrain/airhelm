package server

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func TestWebPush_VAPIDPersistenceAndJWT(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "airhelm-server.db")
	st, err := openBrokerSQLiteStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	mgr1 := newWebPushManager(st)
	pub1 := mgr1.PublicKey()
	if pub1 == "" {
		t.Fatal("expected generated VAPID public key")
	}

	// Re-open manager on the same DB; must load the exact same VAPID keypair.
	mgr2 := newWebPushManager(st)
	if got := mgr2.PublicKey(); got != pub1 {
		t.Fatalf("reloaded VAPID public key = %q, want %q", got, pub1)
	}

	authHeader, err := mgr2.buildVAPIDAuthHeader("https://fcm.googleapis.com/fcm/send/abc", time.Unix(1700000000, 0).UTC())
	if err != nil {
		t.Fatalf("buildVAPIDAuthHeader failed: %v", err)
	}
	if !strings.HasPrefix(authHeader, "vapid t=") || !strings.Contains(authHeader, ", k="+pub1) {
		t.Fatalf("unexpected VAPID auth header: %s", authHeader)
	}
}

func TestWebPush_AES128GCMRoundTrip(t *testing.T) {
	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	uaPubB64 := base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes())
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)
	authB64 := base64.RawURLEncoding.EncodeToString(authSecret)

	wantPayload := `{"title":"Approval Required","body":"repo · Fix bug","url":"/tasks/t-1"}`
	encrypted, err := encryptWebPushPayload([]byte(wantPayload), uaPubB64, authB64)
	if err != nil {
		t.Fatalf("encryptWebPushPayload failed: %v", err)
	}

	// Parse RFC 8188 / RFC 8291 header: salt(16) || rs(4) || idlen(1) || asPub(65) || ciphertext
	if len(encrypted) <= 16+4+1+65 {
		t.Fatalf("encrypted body too short: %d", len(encrypted))
	}
	salt := encrypted[0:16]
	rs := binary.BigEndian.Uint32(encrypted[16:20])
	if rs != webPushRecordSize {
		t.Fatalf("record size = %d, want %d", rs, webPushRecordSize)
	}
	idLen := int(encrypted[20])
	if idLen != 65 {
		t.Fatalf("keyid len = %d, want 65", idLen)
	}
	asPubBytes := encrypted[21 : 21+idLen]
	ciphertext := encrypted[21+idLen:]

	asPub, err := ecdh.P256().NewPublicKey(asPubBytes)
	if err != nil {
		t.Fatalf("invalid ephemeral server public key: %v", err)
	}
	ecdhSecret, err := uaPriv.ECDH(asPub)
	if err != nil {
		t.Fatalf("subscriber ECDH failed: %v", err)
	}

	prkKey := hkdfExtractSHA256(authSecret, ecdhSecret)
	keyInfo := append([]byte("WebPush: info\x00"), uaPriv.PublicKey().Bytes()...)
	keyInfo = append(keyInfo, asPubBytes...)
	ikm := hkdfExpandSHA256(prkKey, keyInfo, 32)
	prk := hkdfExtractSHA256(salt, ikm)
	cek := hkdfExpandSHA256(prk, []byte("Content-Encoding: aes128gcm\x00"), 16)
	nonce := hkdfExpandSHA256(prk, []byte("Content-Encoding: nonce\x00"), 12)

	block, err := aes.NewCipher(cek)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	decrypted, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		t.Fatalf("aes128gcm decryption failed: %v", err)
	}
	if len(decrypted) == 0 || decrypted[len(decrypted)-1] != 0x02 {
		t.Fatalf("missing RFC 8188 0x02 delimiter: %x", decrypted)
	}
	got := string(decrypted[:len(decrypted)-1])
	if got != wantPayload {
		t.Fatalf("decrypted payload = %q, want %q", got, wantPayload)
	}
}

func TestWebPush_SubscriptionLifecycleAndExpiredCleanup(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "airhelm-server.db")
	st, err := openBrokerSQLiteStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	mgr := newWebPushManager(st)

	uaPriv, _ := ecdh.P256().GenerateKey(rand.Reader)
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)

	// Mock HTTPS push endpoint returning 410 Gone
	var gotEncoding, gotAuth string
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEncoding = r.Header.Get("Content-Encoding")
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusGone)
	}))
	defer ts.Close()
	mgr.httpClient = ts.Client()

	sub := webPushSubscription{
		Endpoint:  ts.URL + "/push/sub-1",
		SessionID: "sess-1",
		P256dh:    base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
		Auth:      base64.RawURLEncoding.EncodeToString(authSecret),
	}
	if err := mgr.UpsertSubscription(sub); err != nil {
		t.Fatalf("UpsertSubscription failed: %v", err)
	}
	if subs := mgr.ListSubscriptions("sess-1"); len(subs) != 1 {
		t.Fatalf("expected 1 subscription, got %d", len(subs))
	}

	expired, err := mgr.Send(t.Context(), sub, webPushPayload{Title: "Test", Body: "Hello"}, "high")
	if !expired || err == nil {
		t.Fatalf("expected expired=true and non-nil err on HTTP 410, got expired=%v err=%v", expired, err)
	}
	if gotEncoding != "aes128gcm" || !strings.HasPrefix(gotAuth, "vapid t=") {
		t.Fatalf("unexpected headers: encoding=%q auth=%q", gotEncoding, gotAuth)
	}

	if err := mgr.DeleteSubscription("sess-1", sub.Endpoint); err != nil {
		t.Fatal(err)
	}
	if subs := mgr.ListSubscriptions("sess-1"); len(subs) != 0 {
		t.Fatalf("expected 0 subscriptions after delete, got %d", len(subs))
	}
}

func TestBuildTaskWebPushEvent(t *testing.T) {
	prev := &proto.Task{ID: "t-1", RepoName: "airhelm", Title: "Fix bug", Status: proto.StatusRunning}
	next := &proto.Task{ID: "t-1", RepoName: "airhelm", Title: "Fix bug", Status: proto.StatusWaitingApproval}

	ev, ok := buildTaskWebPushEvent("dev-1", prev, next, true)
	if !ok {
		t.Fatal("expected push event for WAITING_APPROVAL transition")
	}
	if ev.Urgency != "high" || ev.Payload.Kind != "waiting_approval" || !ev.Payload.RequireInteraction {
		raw, _ := json.Marshal(ev)
		t.Fatalf("unexpected event: %s", string(raw))
	}

	// Same status should not emit duplicate push
	if _, dup := buildTaskWebPushEvent("dev-1", next, next, true); dup {
		t.Fatal("expected no duplicate push for unchanged status")
	}

	// COMPLETED transition should also emit completed push
	completed := &proto.Task{ID: "t-1", RepoName: "airhelm", Title: "Fix bug", Status: "COMPLETED"}
	evDone, okDone := buildTaskWebPushEvent("dev-1", prev, completed, true)
	if !okDone || evDone.Payload.Kind != "completed" {
		t.Fatalf("expected completed push event for COMPLETED status, got ok=%v ev=%+v", okDone, evDone)
	}
}

func TestWebPush_MigratesLocalhostVAPIDSubject(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "airhelm-server.db")
	st, err := openBrokerSQLiteStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	mgr1 := newWebPushManager(st)
	pub1 := mgr1.PublicKey()

	// Simulate an older v1.1.6 DB row persisted with mailto:airhelm@localhost
	var raw string
	if err := st.db.QueryRow(`SELECT value FROM webpush_meta WHERE key = 'vapid_keys'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var kp vapidKeyPair
	if err := json.Unmarshal([]byte(raw), &kp); err != nil {
		t.Fatal(err)
	}
	kp.Subject = "mailto:airhelm@localhost"
	legacyJSON, _ := json.Marshal(kp)
	if _, err := st.db.Exec(`UPDATE webpush_meta SET value = ? WHERE key = 'vapid_keys'`, string(legacyJSON)); err != nil {
		t.Fatal(err)
	}

	mgr2 := newWebPushManager(st)
	if mgr2.PublicKey() != pub1 {
		t.Fatalf("expected preserved public key %q, got %q", pub1, mgr2.PublicKey())
	}
	if mgr2.subject != defaultVAPIDSubject || strings.HasSuffix(mgr2.subject, "@localhost") {
		t.Fatalf("expected @localhost VAPID subject to be migrated, got %q", mgr2.subject)
	}
}

func TestWebPush_ConcurrentDispatchNotBlockedBySlowSubscription(t *testing.T) {
	dataDir := t.TempDir()
	const devID = "push-concurrent-dev"
	const secret = "secret-push-concurrent-0123456789"

	srv := New(Config{
		DataDir:        dataDir,
		BinDir:         t.TempDir(),
		AdminDeviceIDs: []string{devID},
	})
	defer srv.Close()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	token := pairTestDeviceAndSession(t, mux, devID, "Mac", secret, "测试端")
	sessID, _, _ := strings.Cut(token, ".")

	uaPriv, _ := ecdh.P256().GenerateKey(rand.Reader)
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)
	p256dh := base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes())
	auth := base64.RawURLEncoding.EncodeToString(authSecret)

	slowRelease := make(chan struct{})
	slowSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-slowRelease:
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer slowSrv.Close()
	defer close(slowRelease)

	fastDelivered := make(chan struct{}, 1)
	fastSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case fastDelivered <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer fastSrv.Close()

	srv.webpush.httpClient = fastSrv.Client()
	// Allow both test servers to share TLS trust by reusing slowSrv/fastSrv? Each httptest TLS server has its own cert,
	// so wrap Transport TLSClientConfig InsecureSkipVerify only for this test.
	if tr, ok := srv.webpush.httpClient.Transport.(*http.Transport); ok {
		cloned := tr.Clone()
		cloned.TLSClientConfig.InsecureSkipVerify = true
		srv.webpush.httpClient.Transport = cloned
	}

	if err := srv.webpush.UpsertSubscription(webPushSubscription{
		Endpoint:  slowSrv.URL + "/push/slow",
		SessionID: sessID,
		P256dh:    p256dh,
		Auth:      auth,
	}); err != nil {
		t.Fatal(err)
	}
	if err := srv.webpush.UpsertSubscription(webPushSubscription{
		Endpoint:  fastSrv.URL + "/push/fast",
		SessionID: sessID,
		P256dh:    p256dh,
		Auth:      auth,
	}); err != nil {
		t.Fatal(err)
	}
	// Add an orphaned subscription whose session does not exist; should be cleaned up.
	if err := srv.webpush.UpsertSubscription(webPushSubscription{
		Endpoint:  fastSrv.URL + "/push/orphan",
		SessionID: "missing-session",
		P256dh:    p256dh,
		Auth:      auth,
	}); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	srv.dispatchWebPushEvents([]webPushEvent{{
		DeviceID: devID,
		RepoName: "airhelm",
		Urgency:  "high",
		Payload: webPushPayload{
			Title:  "Task Completed",
			Body:   "airhelm · Fast push",
			TaskID: "task-fast-1",
			Kind:   "completed",
		},
	}})

	select {
	case <-fastDelivered:
		if elapsed := time.Since(start); elapsed >= 2*time.Second {
			t.Fatalf("fast subscription delivery was delayed too long (%v)", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("fast subscription was blocked by slow subscription")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if subs := srv.webpush.ListSubscriptions("missing-session"); len(subs) == 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if subs := srv.webpush.ListSubscriptions("missing-session"); len(subs) != 0 {
		t.Fatalf("expected orphaned subscription to be deleted, still have %+v", subs)
	}
}
