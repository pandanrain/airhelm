package server

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/proto"
)

const (
	defaultVAPIDSubject   = "mailto:push@airhelm.dev"
	webPushRecordSize     = 4096
	webPushHTTPTimeout    = 6 * time.Second
	webPushMaxConcurrency = 8
)

type webPushSubscription struct {
	Endpoint  string `json:"endpoint"`
	SessionID string `json:"sessionId,omitempty"`
	P256dh    string `json:"p256dh"`
	Auth      string `json:"auth"`
	UserAgent string `json:"userAgent,omitempty"`
	CreatedAt int64  `json:"createdAt,omitempty"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
}

type webPushSubscribeReq struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

type webPushUnsubscribeReq struct {
	Endpoint string `json:"endpoint"`
}

type webPushPayload struct {
	Title              string `json:"title"`
	Body               string `json:"body"`
	Tag                string `json:"tag,omitempty"`
	URL                string `json:"url,omitempty"`
	TaskID             string `json:"taskId,omitempty"`
	Kind               string `json:"kind,omitempty"`
	RequireInteraction bool   `json:"requireInteraction,omitempty"`
}

type webPushEvent struct {
	DeviceID string
	RepoName string
	Payload  webPushPayload
	Urgency  string
}

type vapidKeyPair struct {
	PrivateKey string `json:"privateKey"` // base64url raw 32-byte P-256 scalar
	PublicKey  string `json:"publicKey"`  // base64url uncompressed 65-byte P-256 point
	Subject    string `json:"subject"`
}

type webPushManager struct {
	mu               sync.RWMutex
	db               *sql.DB
	privKey          *ecdsa.PrivateKey
	pubKeyRaw        []byte
	pubKeyB64        string
	subject          string
	hasCustomSubject bool
	httpClient       *http.Client
	// fallback in-memory map if sqlite is unavailable
	memSubs map[string]webPushSubscription
}

func newWebPushManager(sqliteStore *brokerSQLiteStore, vapidSubject ...string) *webPushManager {
	var db *sql.DB
	if sqliteStore != nil {
		db = sqliteStore.db
	}
	configured := ""
	if len(vapidSubject) > 0 {
		configured = vapidSubject[0]
	}
	subject, custom := resolveVAPIDSubject(configured)
	m := &webPushManager{
		db:               db,
		subject:          subject,
		hasCustomSubject: custom,
		httpClient:       newSafeWebPushHTTPClient(),
		memSubs:          make(map[string]webPushSubscription),
	}
	if err := m.loadOrCreateVAPIDKeys(); err != nil {
		log.Printf("[WebPush] 初始化 VAPID 密钥失败: %v", err)
	}
	return m
}

func resolveVAPIDSubject(configured string) (string, bool) {
	if s := strings.TrimSpace(configured); s != "" {
		if strings.HasPrefix(s, "mailto:") || strings.HasPrefix(s, "https://") {
			return s, true
		}
	}
	return defaultVAPIDSubject, false
}

func (m *webPushManager) loadOrCreateVAPIDKeys() error {
	if m.db != nil {
		var raw string
		err := m.db.QueryRow(`SELECT value FROM webpush_meta WHERE key = 'vapid_keys'`).Scan(&raw)
		if err == nil && strings.TrimSpace(raw) != "" {
			var kp vapidKeyPair
			if json.Unmarshal([]byte(raw), &kp) == nil {
				if priv, pub, err := parseVAPIDKeyPair(kp); err == nil {
					m.privKey = priv
					m.pubKeyRaw = pub
					m.pubKeyB64 = base64.RawURLEncoding.EncodeToString(pub)
					if isUsableVAPIDSubject(kp.Subject) {
						if !m.hasCustomSubject {
							m.subject = kp.Subject
						}
					} else if !m.hasCustomSubject {
						kp.Subject = m.subject
						if encoded, mErr := json.Marshal(kp); mErr == nil {
							_, _ = m.db.Exec(`UPDATE webpush_meta SET value = ?, updated_at = ? WHERE key = 'vapid_keys'`, string(encoded), time.Now().Unix())
						}
					}
					return nil
				}
			}
		}
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	ecdhPriv, err := priv.ECDH()
	if err != nil {
		return err
	}
	pubRaw := ecdhPriv.PublicKey().Bytes()
	privRaw := ecdhPriv.Bytes()

	kp := vapidKeyPair{
		PrivateKey: base64.RawURLEncoding.EncodeToString(privRaw),
		PublicKey:  base64.RawURLEncoding.EncodeToString(pubRaw),
		Subject:    m.subject,
	}
	if m.db != nil {
		encoded, _ := json.Marshal(kp)
		_, err = m.db.Exec(`
			INSERT INTO webpush_meta (key, value, updated_at)
			VALUES ('vapid_keys', ?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
		`, string(encoded), time.Now().Unix())
		if err != nil {
			log.Printf("[WebPush] 持久化 VAPID 密钥失败: %v", err)
		}
	}

	m.privKey = priv
	m.pubKeyRaw = pubRaw
	m.pubKeyB64 = kp.PublicKey
	return nil
}

func parseVAPIDKeyPair(kp vapidKeyPair) (*ecdsa.PrivateKey, []byte, error) {
	privBytes, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(kp.PrivateKey))
	if err != nil || len(privBytes) != 32 {
		return nil, nil, errors.New("invalid VAPID private key")
	}
	priv, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), privBytes)
	if err != nil {
		return nil, nil, err
	}
	ecdhPriv, err := priv.ECDH()
	if err != nil {
		return nil, nil, err
	}
	pubRaw := ecdhPriv.PublicKey().Bytes()
	if len(pubRaw) != 65 || pubRaw[0] != 0x04 {
		return nil, nil, errors.New("invalid VAPID public key")
	}
	return priv, pubRaw, nil
}

func isDisallowedPushIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// Carrier-grade NAT 100.64.0.0/10
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		// Benchmark / documentation / broadcast ranges
		if ip4[0] == 0 || ip4[0] >= 240 {
			return true
		}
	}
	return false
}

func isConfiguredEnvProxyAddr(addr string) bool {
	dummyReq := &http.Request{URL: &url.URL{Scheme: "https", Host: "example.com"}}
	proxyURL, err := http.ProxyFromEnvironment(dummyReq)
	if err != nil || proxyURL == nil || proxyURL.Host == "" {
		return false
	}
	proxyHost := proxyURL.Host
	if _, _, err := net.SplitHostPort(proxyHost); err != nil {
		port := "80"
		if strings.EqualFold(proxyURL.Scheme, "https") {
			port = "443"
		}
		proxyHost = net.JoinHostPort(proxyHost, port)
	}
	return strings.EqualFold(addr, proxyHost)
}

func validatePushEndpointHost(ctx context.Context, rawEndpoint string) error {
	u, err := url.Parse(rawEndpoint)
	if err != nil || u.Hostname() == "" {
		return errors.New("invalid push endpoint URL")
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		if isDisallowedPushIP(ip) {
			return errors.New("push endpoint resolves to disallowed address")
		}
		return nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return err
	}
	if len(ips) == 0 {
		return fmt.Errorf("push host %q resolved to no addresses", host)
	}
	for _, ipAddr := range ips {
		if isDisallowedPushIP(ipAddr.IP) {
			return errors.New("push endpoint resolves to disallowed address")
		}
	}
	return nil
}

func newSafeWebPushHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	transport := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        32,
		IdleConnTimeout:     60 * time.Second,
		TLSHandshakeTimeout: 5 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if isConfiguredEnvProxyAddr(addr) {
				return dialer.DialContext(ctx, network, addr)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("invalid push host %q: %w", addr, err)
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("push host %q resolved to no addresses", host)
			}
			var allowed []net.IP
			for _, ipAddr := range ips {
				if isDisallowedPushIP(ipAddr.IP) {
					return nil, fmt.Errorf("push endpoint resolves to disallowed address")
				}
				allowed = append(allowed, ipAddr.IP)
			}
			var lastErr error
			for _, ip := range allowed {
				conn, dErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if dErr == nil {
					return conn, nil
				}
				lastErr = dErr
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, errors.New("failed to connect to push endpoint")
		},
	}
	return &http.Client{
		Timeout:   webPushHTTPTimeout,
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (m *webPushManager) PublicKey() string {
	if m == nil {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.pubKeyB64
}

func (m *webPushManager) UpsertSubscription(sub webPushSubscription) error {
	if m == nil {
		return errors.New("web push manager unavailable")
	}
	sub.Endpoint = strings.TrimSpace(sub.Endpoint)
	sub.P256dh = strings.TrimSpace(sub.P256dh)
	sub.Auth = strings.TrimSpace(sub.Auth)
	if err := validatePushSubscription(sub); err != nil {
		return err
	}

	now := time.Now().Unix()
	if sub.CreatedAt == 0 {
		sub.CreatedAt = now
	}
	sub.UpdatedAt = now

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.db != nil {
		_, err := m.db.Exec(`
			INSERT INTO webpush_subscriptions (endpoint, session_id, p256dh, auth, user_agent, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(endpoint) DO UPDATE SET
				session_id = excluded.session_id,
				p256dh = excluded.p256dh,
				auth = excluded.auth,
				user_agent = excluded.user_agent,
				updated_at = excluded.updated_at
		`, sub.Endpoint, sub.SessionID, sub.P256dh, sub.Auth, sub.UserAgent, sub.CreatedAt, sub.UpdatedAt)
		return err
	}
	m.memSubs[sub.Endpoint] = sub
	return nil
}

func (m *webPushManager) DeleteSubscription(sessionID, endpoint string) error {
	if m == nil {
		return nil
	}
	endpoint = strings.TrimSpace(endpoint)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.db != nil {
		if endpoint != "" {
			if sessionID != "" {
				_, err := m.db.Exec(`DELETE FROM webpush_subscriptions WHERE endpoint = ? AND session_id = ?`, endpoint, sessionID)
				return err
			}
			_, err := m.db.Exec(`DELETE FROM webpush_subscriptions WHERE endpoint = ?`, endpoint)
			return err
		}
		if sessionID != "" {
			_, err := m.db.Exec(`DELETE FROM webpush_subscriptions WHERE session_id = ?`, sessionID)
			return err
		}
		return nil
	}
	if endpoint != "" {
		if existing, ok := m.memSubs[endpoint]; ok && (sessionID == "" || existing.SessionID == sessionID) {
			delete(m.memSubs, endpoint)
		}
		return nil
	}
	if sessionID != "" {
		for ep, sub := range m.memSubs {
			if sub.SessionID == sessionID {
				delete(m.memSubs, ep)
			}
		}
	}
	return nil
}

func (m *webPushManager) ListSubscriptions(sessionID string) []webPushSubscription {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []webPushSubscription
	if m.db != nil {
		var rows *sql.Rows
		var err error
		if sessionID != "" {
			rows, err = m.db.Query(`
				SELECT endpoint, session_id, p256dh, auth, user_agent, created_at, updated_at
				FROM webpush_subscriptions WHERE session_id = ?
			`, sessionID)
		} else {
			rows, err = m.db.Query(`
				SELECT endpoint, session_id, p256dh, auth, user_agent, created_at, updated_at
				FROM webpush_subscriptions
			`)
		}
		if err != nil {
			return nil
		}
		defer rows.Close()
		for rows.Next() {
			var sub webPushSubscription
			if rows.Scan(&sub.Endpoint, &sub.SessionID, &sub.P256dh, &sub.Auth, &sub.UserAgent, &sub.CreatedAt, &sub.UpdatedAt) == nil {
				out = append(out, sub)
			}
		}
		return out
	}
	for _, sub := range m.memSubs {
		if sessionID == "" || sub.SessionID == sessionID {
			out = append(out, sub)
		}
	}
	return out
}

func validatePushSubscription(sub webPushSubscription) error {
	if sub.Endpoint == "" {
		return errors.New("missing push subscription endpoint")
	}
	u, err := url.Parse(sub.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New("push subscription endpoint must be a valid https URL")
	}
	pub, err := decodeBase64URL(sub.P256dh)
	if err != nil || len(pub) != 65 || pub[0] != 0x04 {
		return errors.New("invalid p256dh public key")
	}
	if _, err := ecdh.P256().NewPublicKey(pub); err != nil {
		return errors.New("invalid p256dh curve point")
	}
	auth, err := decodeBase64URL(sub.Auth)
	if err != nil || len(auth) != 16 {
		return errors.New("invalid auth secret")
	}
	return nil
}

func decodeBase64URL(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, "=")
	s = strings.ReplaceAll(s, "+", "-")
	s = strings.ReplaceAll(s, "/", "_")
	return base64.RawURLEncoding.DecodeString(s)
}

// buildVAPIDAuthHeader constructs an RFC 8292 VAPID Authorization header for endpoint.
func (m *webPushManager) buildVAPIDAuthHeader(endpoint string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("invalid endpoint URL")
	}
	aud := u.Scheme + "://" + u.Host

	m.mu.RLock()
	priv := m.privKey
	pubB64 := m.pubKeyB64
	sub := m.subject
	m.mu.RUnlock()
	if priv == nil || pubB64 == "" {
		return "", errors.New("VAPID keys not initialized")
	}

	headerJSON := `{"typ":"JWT","alg":"ES256"}`
	claimsJSON, err := json.Marshal(map[string]any{
		"aud": aud,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": sub,
	})
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString([]byte(headerJSON)) + "." +
		base64.RawURLEncoding.EncodeToString(claimsJSON)

	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[0:32])
	s.FillBytes(sig[32:64])

	jwtToken := signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
	return fmt.Sprintf("vapid t=%s, k=%s", jwtToken, pubB64), nil
}

// encryptWebPushPayload encrypts plaintext per RFC 8291 (aes128gcm) and RFC 8188.
func encryptWebPushPayload(plaintext []byte, uaPubB64, authB64 string) ([]byte, error) {
	uaPubBytes, err := decodeBase64URL(uaPubB64)
	if err != nil || len(uaPubBytes) != 65 {
		return nil, errors.New("invalid subscriber p256dh key")
	}
	uaPub, err := ecdh.P256().NewPublicKey(uaPubBytes)
	if err != nil {
		return nil, err
	}
	authSecret, err := decodeBase64URL(authB64)
	if err != nil || len(authSecret) != 16 {
		return nil, errors.New("invalid subscriber auth secret")
	}

	asPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	asPubBytes := asPriv.PublicKey().Bytes()

	ecdhSecret, err := asPriv.ECDH(uaPub)
	if err != nil {
		return nil, err
	}

	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}

	return encryptWebPushWithMaterial(plaintext, uaPubBytes, asPubBytes, ecdhSecret, authSecret, salt)
}

func encryptWebPushWithMaterial(plaintext, uaPubBytes, asPubBytes, ecdhSecret, authSecret, salt []byte) ([]byte, error) {
	prkKey := hkdfExtractSHA256(authSecret, ecdhSecret)
	keyInfo := make([]byte, 0, len("WebPush: info\x00")+len(uaPubBytes)+len(asPubBytes))
	keyInfo = append(keyInfo, []byte("WebPush: info\x00")...)
	keyInfo = append(keyInfo, uaPubBytes...)
	keyInfo = append(keyInfo, asPubBytes...)
	ikm := hkdfExpandSHA256(prkKey, keyInfo, 32)

	prk := hkdfExtractSHA256(salt, ikm)
	cek := hkdfExpandSHA256(prk, []byte("Content-Encoding: aes128gcm\x00"), 16)
	nonce := hkdfExpandSHA256(prk, []byte("Content-Encoding: nonce\x00"), 12)

	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	// RFC 8188 last-record delimiter 0x02.
	record := make([]byte, len(plaintext)+1)
	copy(record, plaintext)
	record[len(plaintext)] = 0x02

	ciphertext := gcm.Seal(nil, nonce, record, nil)

	// Header: salt (16) || rs (4, big-endian) || idlen (1) || keyid (65)
	var out bytes.Buffer
	out.Grow(16 + 4 + 1 + len(asPubBytes) + len(ciphertext))
	out.Write(salt)
	var rsBuf [4]byte
	binary.BigEndian.PutUint32(rsBuf[:], webPushRecordSize)
	out.Write(rsBuf[:])
	out.WriteByte(byte(len(asPubBytes)))
	out.Write(asPubBytes)
	out.Write(ciphertext)
	return out.Bytes(), nil
}

func hkdfExtractSHA256(salt, ikm []byte) []byte {
	mac := hmac.New(sha256.New, salt)
	mac.Write(ikm)
	return mac.Sum(nil)
}

func hkdfExpandSHA256(prk, info []byte, length int) []byte {
	var out []byte
	var prev []byte
	for counter := byte(1); len(out) < length; counter++ {
		mac := hmac.New(sha256.New, prk)
		mac.Write(prev)
		mac.Write(info)
		mac.Write([]byte{counter})
		prev = mac.Sum(nil)
		out = append(out, prev...)
	}
	return out[:length]
}

// Send delivers a single encrypted Web Push message. Returns (expired=true) on 404/410.
func (m *webPushManager) Send(ctx context.Context, sub webPushSubscription, payload webPushPayload, urgency string) (bool, error) {
	rawJSON, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	body, err := encryptWebPushPayload(rawJSON, sub.P256dh, sub.Auth)
	if err != nil {
		return false, err
	}
	authHeader, err := m.buildVAPIDAuthHeader(sub.Endpoint, time.Now().UTC())
	if err != nil {
		return false, err
	}

	if m.httpClient != nil && m.httpClient.CheckRedirect != nil {
		if err := validatePushEndpointHost(ctx, sub.Endpoint); err != nil {
			return false, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Authorization", authHeader)
	if urgency != "" {
		req.Header.Set("Urgency", urgency)
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	errBodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512))

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return true, fmt.Errorf("push subscription expired (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if detail := strings.TrimSpace(string(errBodyBytes)); detail != "" {
			log.Printf("[WebPush] upstream HTTP %d from %s: %s", resp.StatusCode, req.URL.Host, detail)
		}
		return false, fmt.Errorf("push service returned HTTP %d", resp.StatusCode)
	}
	return false, nil
}

func isUsableVAPIDSubject(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasSuffix(lower, "@localhost") || strings.HasPrefix(lower, "https://localhost") || strings.HasPrefix(lower, "http://localhost") {
		return false
	}
	return strings.HasPrefix(lower, "mailto:") || strings.HasPrefix(lower, "https://")
}

// ============================================================================
// HTTP Handlers & Server-Side Event Dispatch
// ============================================================================

func (s *Server) HandleGetPushVapidPublicKey(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if _, ok := s.requireSession(w, r); !ok {
		return
	}
	pub := ""
	if s.webpush != nil {
		pub = s.webpush.PublicKey()
	}
	writeSuccess(w, map[string]any{
		"enabled":   pub != "",
		"publicKey": pub,
	})
}

func (s *Server) HandlePostPushSubscribe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	if s.webpush == nil {
		writeError(w, http.StatusServiceUnavailable, "web push unavailable")
		return
	}
	var req webPushSubscribeReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid push subscription payload")
		return
	}
	sub := webPushSubscription{
		Endpoint:  req.Endpoint,
		SessionID: sess.SessionID,
		P256dh:    req.Keys.P256dh,
		Auth:      req.Keys.Auth,
		UserAgent: strings.TrimSpace(r.UserAgent()),
	}
	if err := s.webpush.UpsertSubscription(sub); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeSuccess(w, map[string]any{"subscribed": true})
}

func (s *Server) HandlePostPushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	if s.webpush == nil {
		writeSuccess(w, map[string]any{"unsubscribed": true})
		return
	}
	var req webPushUnsubscribeReq
	_ = json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req)
	if err := s.webpush.DeleteSubscription(sess.SessionID, req.Endpoint); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeSuccess(w, map[string]any{"unsubscribed": true})
}

func (s *Server) HandlePostPushTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	if s.webpush == nil {
		writeError(w, http.StatusServiceUnavailable, "web push unavailable")
		return
	}
	subs := s.webpush.ListSubscriptions(sess.SessionID)
	if len(subs) == 0 {
		writeError(w, http.StatusBadRequest, "no active push subscriptions for current session")
		return
	}
	payload := webPushPayload{
		Title: "Airhelm",
		Body:  "Web Push is connected and ready for task alerts.",
		Tag:   "airhelm-push-test",
		URL:   "/",
		Kind:  "test",
	}
	sent := 0
	var lastErr string
	for _, sub := range subs {
		expired, err := s.webpush.Send(r.Context(), sub, payload, "normal")
		if expired {
			_ = s.webpush.DeleteSubscription("", sub.Endpoint)
		}
		if err != nil {
			lastErr = err.Error()
			continue
		}
		sent++
	}
	if sent == 0 {
		writeError(w, http.StatusBadGateway, "failed to deliver test push: "+lastErr)
		return
	}
	writeSuccess(w, map[string]any{"sent": sent, "total": len(subs)})
}

func buildTaskWebPushEvent(deviceID string, prev, next *proto.Task, wasOnline bool) (webPushEvent, bool) {
	if next == nil || next.ID == "" {
		return webPushEvent{}, false
	}
	if prev != nil && prev.Status == next.Status {
		return webPushEvent{}, false
	}
	// On initial device reconnect/boot, skip historical non-approval tasks to avoid spam.
	if prev == nil && !wasOnline && next.Status != proto.StatusWaitingApproval {
		return webPushEvent{}, false
	}
	if prev == nil && next.IsExternalMirror && next.Status != proto.StatusWaitingApproval {
		return webPushEvent{}, false
	}

	titleLabel := strings.TrimSpace(next.Title)
	if titleLabel == "" {
		titleLabel = strings.TrimSpace(next.CurrentPrompt)
	}
	if titleLabel == "" {
		titleLabel = strings.TrimSpace(next.RawContent)
	}
	if titleLabel == "" {
		titleLabel = next.RepoName
	}
	if titleLabel == "" {
		titleLabel = "Agent task"
	}
	if r := []rune(titleLabel); len(r) > 80 {
		titleLabel = string(r[:80]) + "..."
	}
	body := titleLabel
	if repo := strings.TrimSpace(next.RepoName); repo != "" && !strings.HasPrefix(titleLabel, repo) {
		body = repo + " · " + titleLabel
	}
	taskURL := "/tasks/" + url.PathEscape(next.ID)

	isActivePrev := prev != nil && (prev.Status == proto.StatusRunning ||
		prev.Status == proto.StatusWaitingApproval ||
		prev.Status == proto.StatusQueued ||
		prev.Status == proto.StatusClaimed ||
		prev.Status == proto.StatusTesting ||
		prev.Status == proto.StatusWaitingDisk)

	switch next.Status {
	case proto.StatusWaitingApproval:
		return webPushEvent{
			DeviceID: deviceID,
			RepoName: next.RepoName,
			Urgency:  "high",
			Payload: webPushPayload{
				Title:              "Approval Required",
				Body:               body,
				Tag:                "airhelm-approval-" + next.ID,
				URL:                taskURL,
				TaskID:             next.ID,
				Kind:               "waiting_approval",
				RequireInteraction: true,
			},
		}, true
	case proto.StatusFinished, proto.StatusResolved, "COMPLETED":
		if !isActivePrev {
			return webPushEvent{}, false
		}
		return webPushEvent{
			DeviceID: deviceID,
			RepoName: next.RepoName,
			Urgency:  "normal",
			Payload: webPushPayload{
				Title:  "Task Completed",
				Body:   body,
				Tag:    "airhelm-task-" + next.ID,
				URL:    taskURL,
				TaskID: next.ID,
				Kind:   "completed",
			},
		}, true
	case proto.StatusFailed:
		if !isActivePrev {
			return webPushEvent{}, false
		}
		return webPushEvent{
			DeviceID: deviceID,
			RepoName: next.RepoName,
			Urgency:  "high",
			Payload: webPushPayload{
				Title:  "Task Failed",
				Body:   body,
				Tag:    "airhelm-task-" + next.ID,
				URL:    taskURL,
				TaskID: next.ID,
				Kind:   "failed",
			},
		}, true
	default:
		return webPushEvent{}, false
	}
}

func (s *Server) dispatchWebPushEvents(events []webPushEvent) {
	if s == nil || s.webpush == nil || len(events) == 0 {
		return
	}
	subs := s.webpush.ListSubscriptions("")
	if len(subs) == 0 {
		return
	}

	type pushJob struct {
		sub webPushSubscription
		ev  webPushEvent
	}
	var jobs []pushJob
	sessions := make(map[string]*SessionRecord)
	orphaned := make(map[string]webPushSubscription)
	prefsCache := make(map[string]bool)

	for _, sub := range subs {
		sess, ok := sessions[sub.SessionID]
		if !ok {
			sess = s.pairing.GetSessionSnapshot(sub.SessionID)
			sessions[sub.SessionID] = sess
			if sess != nil {
				enabled := true
				if prefs := s.broker.GetSessionPrefs(sub.SessionID); prefs != nil {
					if v, exists := prefs["notifyOnComplete"].(bool); exists {
						enabled = v
					}
				}
				prefsCache[sub.SessionID] = enabled
			}
		}
		if sess == nil {
			orphaned[sub.Endpoint] = sub
			continue
		}
		if !prefsCache[sub.SessionID] {
			continue
		}
		for _, ev := range events {
			if !sess.OwnsDevice(ev.DeviceID) || !sess.RepoAllowed(ev.DeviceID, ev.RepoName) {
				continue
			}
			jobs = append(jobs, pushJob{sub: sub, ev: ev})
		}
	}

	if len(orphaned) == 0 && len(jobs) == 0 {
		return
	}

	safego.Go(func() {
		for _, sub := range orphaned {
			_ = s.webpush.DeleteSubscription(sub.SessionID, sub.Endpoint)
		}
		if len(jobs) == 0 {
			return
		}

		var mu sync.Mutex
		matchedByTask := make(map[string]int)
		deliveredByTask := make(map[string]int)
		kindByTask := make(map[string]string)

		sem := make(chan struct{}, webPushMaxConcurrency)
		var wg sync.WaitGroup
		for _, job := range jobs {
			sem <- struct{}{}
			wg.Add(1)
			j := job
			safego.Go(func() {
				defer wg.Done()
				defer func() { <-sem }()

				ctx, cancel := context.WithTimeout(context.Background(), webPushHTTPTimeout)
				expired, err := s.webpush.Send(ctx, j.sub, j.ev.Payload, j.ev.Urgency)
				cancel()

				mu.Lock()
				key := j.ev.Payload.Kind + ":" + j.ev.Payload.TaskID
				kindByTask[key] = j.ev.Payload.Kind + " (" + j.ev.Payload.TaskID + ")"
				matchedByTask[key]++
				if !expired && err == nil {
					deliveredByTask[key]++
				}
				mu.Unlock()

				if expired {
					_ = s.webpush.DeleteSubscription("", j.sub.Endpoint)
				} else if err != nil {
					log.Printf("[WebPush] 推送失败 (session=%s, task=%s): %v", j.sub.SessionID, j.ev.Payload.TaskID, err)
				}
			})
		}
		wg.Wait()

		for key, matched := range matchedByTask {
			if matched > 0 {
				log.Printf("🔔 [WebPush] 已向 %d/%d 个订阅端推送: %s", deliveredByTask[key], matched, kindByTask[key])
			}
		}
	})
}
