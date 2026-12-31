package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/proto"
)

const maxAgentHandoffDepth = 4

var (
	validMentionNameRe = regexp.MustCompile(`^[\p{L}\p{N}_\-]{1,32}$`)
	fencedCodeBlockRe  = regexp.MustCompile("(?s)```.*?```")
	inlineCodeSpanRe   = regexp.MustCompile("`[^`\n]*`")
)

func randomRoomToken(prefix string, byteLen int) string {
	b := make([]byte, byteLen)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func randomInviteCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	var out strings.Builder
	for i, v := range b {
		if i == 4 {
			out.WriteByte('-')
		}
		out.WriteByte(alphabet[int(v)%len(alphabet)])
	}
	return out.String()
}

func normalizeRoomApprovalMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ask":
		return "ask"
	case "auto":
		return "auto"
	default:
		return "read-only"
	}
}

func normalizeRoomEffort(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "low", "medium", "high", "xhigh", "max":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

// normalizeRoomRepos 去重并规整单/多仓库配置，返回 (primaryRepo, allRepos)。
// 兼容旧客户端仅传 repoName 与新客户端传 repoNames 的双向场景。
func normalizeRoomRepos(repoName string, repoNames []string) (string, []string) {
	seen := make(map[string]bool, len(repoNames)+1)
	var list []string
	add := func(raw string) {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		list = append(list, name)
	}
	for _, r := range repoNames {
		add(r)
	}
	add(repoName)
	if len(list) == 0 {
		return "", nil
	}
	return list[0], list
}

func roomApprovalModeLabel(mode string) string {
	switch normalizeRoomApprovalMode(mode) {
	case "ask":
		return "写入需审批"
	case "auto":
		return "自动执行"
	default:
		return "安全只读"
	}
}

func normalizeMentionName(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "@")
	return s
}

func sessionDeviceDisplayName(ps *PairingStore, sessionID, deviceID string) string {
	if ps == nil || sessionID == "" || deviceID == "" {
		return ""
	}
	snap := ps.GetSessionSnapshot(sessionID)
	if snap == nil || snap.DeviceNames == nil {
		return ""
	}
	return strings.TrimSpace(snap.DeviceNames[deviceID])
}

func defaultSessionDisplayName(sess *SessionRecord, ps *PairingStore) string {
	if sess == nil {
		return "成员"
	}
	if strings.TrimSpace(sess.Label) != "" {
		return strings.TrimSpace(sess.Label)
	}
	if ps != nil && len(sess.DeviceIDs) > 0 {
		if name := sessionDeviceDisplayName(ps, sess.SessionID, sess.DeviceIDs[0]); name != "" {
			return name
		}
	}
	if len(sess.SessionID) > 6 {
		return "成员-" + sess.SessionID[len(sess.SessionID)-4:]
	}
	return "成员"
}

func (b *Broker) SubscribeRoom(roomID, sessionID string) (<-chan roomEvent, <-chan struct{}, func()) {
	ch := make(chan roomEvent, 24)
	sub := &roomSubscription{
		roomID:    roomID,
		sessionID: sessionID,
		createdAt: time.Now(),
		ch:        ch,
		revoked:   make(chan struct{}),
	}
	b.subscribersMu.Lock()
	b.enforceSessionSSELimitLocked(sessionID)
	if b.roomSubscribers[roomID] == nil {
		b.roomSubscribers[roomID] = make(map[*roomSubscription]bool)
	}
	b.roomSubscribers[roomID][sub] = true
	b.subscribersMu.Unlock()

	unsubscribe := func() {
		b.subscribersMu.Lock()
		if subs := b.roomSubscribers[roomID]; subs != nil {
			delete(subs, sub)
			if len(subs) == 0 {
				delete(b.roomSubscribers, roomID)
			}
		}
		b.subscribersMu.Unlock()
		sub.revoke()
	}
	return ch, sub.revoked, unsubscribe
}

func (b *Broker) NotifyRoomEvent(roomID, reason string) {
	if b == nil || roomID == "" {
		return
	}
	ev := roomEvent{Reason: reason, RoomID: roomID}
	b.subscribersMu.RLock()
	subs := b.roomSubscribers[roomID]
	targets := make([]*roomSubscription, 0, len(subs))
	for sub := range subs {
		targets = append(targets, sub)
	}
	b.subscribersMu.RUnlock()

	for _, sub := range targets {
		select {
		case sub.ch <- ev:
		default:
			select {
			case <-sub.ch:
			default:
			}
			select {
			case sub.ch <- ev:
			default:
			}
		}
	}
}

func (s *Server) roomPeerSessionIDs(sess *SessionRecord) []string {
	if sess == nil || sess.SessionID == "" {
		return nil
	}
	if s.pairing == nil {
		return []string{sess.SessionID}
	}
	return s.pairing.OwnerPeerSessionIDs(sess)
}

func roomPeerSessionSet(peerIDs []string) map[string]bool {
	set := make(map[string]bool, len(peerIDs))
	for _, id := range peerIDs {
		if id != "" {
			set[id] = true
		}
	}
	return set
}

// findRoomMemberForSessions 在房间成员列表中查找当前会话或其同设备 owner peer 会话对应的成员记录；
// 优先匹配精确的 currentSessionID，其次优先匹配 role=="owner" 的 peer 记录。
func findRoomMemberForSessions(members []proto.RoomMember, currentSessionID string, peerSet map[string]bool) *proto.RoomMember {
	var fallback *proto.RoomMember
	for i := range members {
		if members[i].SessionID == currentSessionID {
			return &members[i]
		}
		if peerSet[members[i].SessionID] {
			if fallback == nil || (fallback.Role != "owner" && members[i].Role == "owner") {
				fallback = &members[i]
			}
		}
	}
	return fallback
}

func (s *Server) buildRoomSnapshot(roomID string, sess *SessionRecord) (*proto.RoomSnapshot, error) {
	if s.broker == nil || s.broker.sqlite == nil {
		return nil, errors.New("room store unavailable")
	}
	room, err := s.broker.sqlite.getRoomByID(roomID)
	if err != nil {
		return nil, err
	}
	members, err := s.broker.sqlite.listRoomMembers(roomID)
	if err != nil {
		return nil, err
	}
	peerSet := roomPeerSessionSet(s.roomPeerSessionIDs(sess))
	myMember := findRoomMemberForSessions(members, sess.SessionID, peerSet)
	if myMember == nil {
		return nil, errors.New("forbidden: not a member of this room")
	}

	agents, err := s.broker.sqlite.listRoomAgents(roomID)
	if err != nil {
		return nil, err
	}
	for i := range agents {
		agents[i].ApprovalMode = normalizeRoomApprovalMode(agents[i].ApprovalMode)
		online, _, hostname := s.broker.DeviceStatus(agents[i].DeviceID)
		agents[i].Online = online
		if devName := sessionDeviceDisplayName(s.pairing, agents[i].OwnerSessionID, agents[i].DeviceID); devName != "" {
			agents[i].DeviceName = devName
		} else if agents[i].DeviceName == "" && hostname != "" {
			agents[i].DeviceName = hostname
		}
		if peerSet[agents[i].OwnerSessionID] {
			agents[i].OwnerSessionID = myMember.SessionID
		} else {
			agents[i].MaxReplies = 0
			agents[i].ReplyCount = 0
		}
	}

	messages, err := s.broker.sqlite.listRoomMessages(roomID, 200)
	if err != nil {
		return nil, err
	}
	if members == nil {
		members = []proto.RoomMember{}
	}
	if agents == nil {
		agents = []proto.RoomAgent{}
	}
	if messages == nil {
		messages = []proto.RoomMessage{}
	}

	return &proto.RoomSnapshot{
		Room:          *room,
		Members:       members,
		Agents:        agents,
		Messages:      messages,
		MySessionID:   myMember.SessionID,
		MyRole:        myMember.Role,
		MyDisplayName: myMember.DisplayName,
	}, nil
}

func (s *Server) HandleRooms(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	if s.broker == nil || s.broker.sqlite == nil {
		writeError(w, http.StatusServiceUnavailable, "SQLite 存储未就绪")
		return
	}

	switch r.Method {
	case http.MethodGet:
		peerIDs := s.roomPeerSessionIDs(sess)
		peerSet := roomPeerSessionSet(peerIDs)
		rooms, err := s.broker.sqlite.listRoomsForSessions(peerIDs)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		summaries := make([]proto.RoomSummary, 0, len(rooms))
		for _, rm := range rooms {
			members, _ := s.broker.sqlite.listRoomMembers(rm.ID)
			agents, _ := s.broker.sqlite.listRoomAgents(rm.ID)
			msgs, _ := s.broker.sqlite.listRoomMessages(rm.ID, 30)

			onlineAgents := 0
			for _, ag := range agents {
				if online, _, _ := s.broker.DeviceStatus(ag.DeviceID); online {
					onlineAgents++
				}
			}
			runningCount := 0
			var lastMsg *proto.RoomMessage
			if len(msgs) > 0 {
				last := msgs[len(msgs)-1]
				lastMsg = &last
				for _, m := range msgs {
					if m.Status == "pending" || m.Status == "running" || m.Status == "waiting_approval" {
						runningCount++
					}
				}
			}
			var myRole, myName string
			if mem := findRoomMemberForSessions(members, sess.SessionID, peerSet); mem != nil {
				myRole = mem.Role
				myName = mem.DisplayName
			}
			summaries = append(summaries, proto.RoomSummary{
				Room:             rm,
				MemberCount:      len(members),
				AgentCount:       len(agents),
				OnlineAgentCount: onlineAgents,
				RunningCount:     runningCount,
				LastMessage:      lastMsg,
				MyRole:           myRole,
				MyDisplayName:    myName,
			})
		}
		writeSuccess(w, map[string]any{"rooms": summaries})

	case http.MethodPost:
		var req proto.CreateRoomRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			writeError(w, http.StatusBadRequest, "群聊名称不能为空")
			return
		}
		if len([]rune(name)) > 60 {
			writeError(w, http.StatusBadRequest, "群聊名称不能超过 60 个字符")
			return
		}
		displayName := strings.TrimSpace(req.DisplayName)
		if displayName == "" {
			displayName = defaultSessionDisplayName(sess, s.pairing)
		}
		now := time.Now()
		room := proto.Room{
			ID:                 randomRoomToken("room-", 8),
			Name:               name,
			InviteCode:         randomInviteCode(),
			CreatedBySessionID: sess.SessionID,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		owner := proto.RoomMember{
			RoomID:      room.ID,
			SessionID:   sess.SessionID,
			DisplayName: displayName,
			Role:        "owner",
			JoinedAt:    now,
		}
		if err := s.broker.sqlite.createRoom(room, owner); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_ = s.broker.sqlite.insertRoomMessage(proto.RoomMessage{
			ID:         randomRoomToken("rmsg-", 8),
			RoomID:     room.ID,
			Kind:       "system",
			SenderType: "system",
			SenderName: "系统",
			Content:    fmt.Sprintf("%s 创建了群聊「%s」，可把邀请码 %s 发给协作成员加入并接入各自的 Agent。", displayName, room.Name, room.InviteCode),
			CreatedAt:  now,
			UpdatedAt:  now,
		})
		snap, err := s.buildRoomSnapshot(room.ID, sess)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeSuccess(w, snap)

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) HandleRoomJoin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	if s.broker == nil || s.broker.sqlite == nil {
		writeError(w, http.StatusServiceUnavailable, "SQLite 存储未就绪")
		return
	}
	var req proto.JoinRoomRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if allowed, retrySec := s.pairing.PairAttemptAllowed(r); !allowed {
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("尝试过于频繁，请 %d 秒后再试", retrySec))
		return
	}
	code := strings.TrimSpace(req.InviteCode)
	if code == "" {
		writeError(w, http.StatusBadRequest, "请输入邀请码")
		return
	}
	room, err := s.broker.sqlite.getRoomByInviteCode(code)
	if err != nil {
		s.pairing.RecordPairFailure(r)
		writeError(w, http.StatusNotFound, "邀请码无效或群聊已不存在")
		return
	}
	s.pairing.ClearPairFailures(r)

	members, _ := s.broker.sqlite.listRoomMembers(room.ID)
	peerSet := roomPeerSessionSet(s.roomPeerSessionIDs(sess))
	existing := findRoomMemberForSessions(members, sess.SessionID, peerSet)
	memberSessionID := sess.SessionID
	if existing != nil {
		memberSessionID = existing.SessionID
	}
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		if existing != nil && existing.DisplayName != "" {
			displayName = existing.DisplayName
		} else {
			displayName = defaultSessionDisplayName(sess, s.pairing)
		}
	}
	role := "member"
	if existing != nil && existing.Role != "" {
		role = existing.Role
	}
	now := time.Now()
	if err := s.broker.sqlite.upsertRoomMember(proto.RoomMember{
		RoomID:      room.ID,
		SessionID:   memberSessionID,
		DisplayName: displayName,
		Role:        role,
		JoinedAt:    now,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing == nil {
		_ = s.broker.sqlite.insertRoomMessage(proto.RoomMessage{
			ID:         randomRoomToken("rmsg-", 8),
			RoomID:     room.ID,
			Kind:       "system",
			SenderType: "system",
			SenderName: "系统",
			Content:    fmt.Sprintf("%s 加入了群聊。", displayName),
			CreatedAt:  now,
			UpdatedAt:  now,
		})
		s.broker.NotifyRoomEvent(room.ID, "member_joined")
	}
	snap, err := s.buildRoomSnapshot(room.ID, sess)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeSuccess(w, snap)
}

func (s *Server) HandleRoomDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	roomID := strings.TrimSpace(r.URL.Query().Get("id"))
	if roomID == "" {
		writeError(w, http.StatusBadRequest, "缺少房间 ID")
		return
	}
	snap, err := s.buildRoomSnapshot(roomID, sess)
	if err != nil {
		if errors.Is(err, errRoomNotFound) {
			writeError(w, http.StatusNotFound, "群聊不存在")
		} else if strings.Contains(err.Error(), "forbidden") {
			writeError(w, http.StatusForbidden, "你不是该群聊成员")
		} else {
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeSuccess(w, snap)
}

func (s *Server) HandleRoomSSE(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	roomID := strings.TrimSpace(r.URL.Query().Get("id"))
	if roomID == "" {
		writeError(w, http.StatusBadRequest, "缺少房间 ID")
		return
	}
	initSnap, err := s.buildRoomSnapshot(roomID, sess)
	if err != nil {
		writeError(w, http.StatusForbidden, "无权订阅该群聊")
		return
	}

	controller := startSSE(w)
	evCh, revokedCh, unsubscribe := s.broker.SubscribeRoom(roomID, sess.SessionID)
	defer unsubscribe()

	if data, err := json.Marshal(initSnap); err == nil {
		if !writeSSEFrame(w, controller, "event: snapshot\ndata: %s\n\n", data) {
			return
		}
	}

	pingTicker := time.NewTicker(15 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-revokedCh:
			return
		case <-pingTicker.C:
			if !writeSSEFrame(w, controller, ": keepalive\n\n") {
				return
			}
		case _, ok := <-evCh:
			if !ok {
				return
			}
			// 合并瞬间连续的事件
		drainLoop:
			for {
				select {
				case _, more := <-evCh:
					if !more {
						return
					}
				default:
					break drainLoop
				}
			}
			snap, err := s.buildRoomSnapshot(roomID, sess)
			if err != nil {
				return
			}
			if data, err := json.Marshal(snap); err == nil {
				if !writeSSEFrame(w, controller, "event: snapshot\ndata: %s\n\n", data) {
					return
				}
			}
		}
	}
}

func (s *Server) HandleRoomAgents(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	if s.broker == nil || s.broker.sqlite == nil {
		writeError(w, http.StatusServiceUnavailable, "SQLite 存储未就绪")
		return
	}
	roomID := strings.TrimSpace(r.URL.Query().Get("roomId"))

	switch r.Method {
	case http.MethodPost:
		if roomID == "" {
			writeError(w, http.StatusBadRequest, "缺少 roomId")
			return
		}
		members, err := s.broker.sqlite.listRoomMembers(roomID)
		peerSet := roomPeerSessionSet(s.roomPeerSessionIDs(sess))
		member := findRoomMemberForSessions(members, sess.SessionID, peerSet)
		if err != nil || member == nil {
			writeError(w, http.StatusForbidden, "你不是该群聊成员")
			return
		}
		var req proto.BindRoomAgentRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		deviceID := strings.TrimSpace(req.DeviceID)
		if !sess.OwnsDevice(deviceID) {
			writeError(w, http.StatusForbidden, "只能挂载自己已配对的设备")
			return
		}
		if !sess.IsDeviceOwner(deviceID) {
			writeError(w, http.StatusForbidden, "受限分享设备禁止接入群聊协同")
			return
		}
		mentionName := normalizeMentionName(req.MentionName)
		if !validMentionNameRe.MatchString(mentionName) || strings.EqualFold(mentionName, "all") {
			writeError(w, http.StatusBadRequest, "@名称仅支持 1-32 位字母、数字、汉字、下划线或短横线，且不能为 all")
			return
		}
		engine := proto.NormalizeEngine(req.Engine)
		if engine == "" {
			writeError(w, http.StatusBadRequest, "请选择 Agent 引擎")
			return
		}
		approvalMode := normalizeRoomApprovalMode(req.ApprovalMode)
		if req.MaxReplies < 0 {
			writeError(w, http.StatusBadRequest, "最多回复次数不能小于 0（0 表示不限）")
			return
		}
		devName := sessionDeviceDisplayName(s.pairing, sess.SessionID, deviceID)
		if devName == "" {
			_, _, hostname := s.broker.DeviceStatus(deviceID)
			devName = hostname
		}
		primaryRepo, allRepos := normalizeRoomRepos(req.RepoName, req.RepoNames)
		now := time.Now()
		agent := proto.RoomAgent{
			ID:             randomRoomToken("rag-", 8),
			RoomID:         roomID,
			OwnerSessionID: member.SessionID,
			OwnerName:      member.DisplayName,
			DeviceID:       deviceID,
			DeviceName:     devName,
			MentionName:    mentionName,
			Engine:         engine,
			Model:          strings.TrimSpace(req.Model),
			Effort:         normalizeRoomEffort(req.Effort),
			RepoName:       primaryRepo,
			RepoNames:      allRepos,
			ApprovalMode:   approvalMode,
			MaxReplies:     req.MaxReplies,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if err := s.broker.sqlite.createRoomAgent(agent); err != nil {
			if errors.Is(err, errMentionNameConflict) {
				writeError(w, http.StatusConflict, fmt.Sprintf("群里已存在 @%s，请换一个好区分的名字", mentionName))
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		engineDesc := agent.Engine
		if agent.Model != "" {
			engineDesc += " · " + agent.Model
		}
		_ = s.broker.sqlite.insertRoomMessage(proto.RoomMessage{
			ID:         randomRoomToken("rmsg-", 8),
			RoomID:     roomID,
			Kind:       "system",
			SenderType: "system",
			SenderName: "系统",
			Content:    fmt.Sprintf("%s 将 @%s（%s · %s）接入了群聊。", member.DisplayName, agent.MentionName, engineDesc, roomApprovalModeLabel(agent.ApprovalMode)),
			CreatedAt:  now,
			UpdatedAt:  now,
		})
		s.broker.NotifyRoomEvent(roomID, "agent_bound")
		snap, err := s.buildRoomSnapshot(roomID, sess)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeSuccess(w, snap)

	case http.MethodPatch, http.MethodPut:
		if roomID == "" {
			writeError(w, http.StatusBadRequest, "缺少 roomId")
			return
		}
		var req proto.UpdateRoomAgentRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		existing, err := s.broker.sqlite.getRoomAgent(roomID, strings.TrimSpace(req.AgentID))
		if err != nil {
			writeError(w, http.StatusNotFound, "未找到该群 Agent")
			return
		}
		peerSet := roomPeerSessionSet(s.roomPeerSessionIDs(sess))
		if !peerSet[existing.OwnerSessionID] {
			writeError(w, http.StatusForbidden, "仅设备主人本人可以修改自己在群内的 Agent 权限或配置")
			return
		}
		if req.MentionName != "" {
			mn := normalizeMentionName(req.MentionName)
			if !validMentionNameRe.MatchString(mn) || strings.EqualFold(mn, "all") {
				writeError(w, http.StatusBadRequest, "@名称格式无效")
				return
			}
			existing.MentionName = mn
		}
		if req.Engine != "" {
			existing.Engine = proto.NormalizeEngine(req.Engine)
		}
		if req.Model != nil {
			existing.Model = strings.TrimSpace(*req.Model)
		}
		if req.Effort != nil {
			existing.Effort = normalizeRoomEffort(*req.Effort)
		}
		if req.RepoNames != nil {
			primaryRepo, allRepos := normalizeRoomRepos("", *req.RepoNames)
			existing.RepoName = primaryRepo
			existing.RepoNames = allRepos
		} else if req.RepoName != nil {
			primaryRepo, allRepos := normalizeRoomRepos(*req.RepoName, nil)
			existing.RepoName = primaryRepo
			existing.RepoNames = allRepos
		}
		if strings.TrimSpace(req.ApprovalMode) != "" {
			existing.ApprovalMode = normalizeRoomApprovalMode(req.ApprovalMode)
		}
		if req.MaxReplies != nil {
			if *req.MaxReplies < 0 {
				writeError(w, http.StatusBadRequest, "最多回复次数不能小于 0（0 表示不限）")
				return
			}
			existing.MaxReplies = *req.MaxReplies
		}
		if req.ResetReplyCount {
			existing.ReplyCount = 0
		}
		existing.UpdatedAt = time.Now()
		if err := s.broker.sqlite.updateRoomAgent(*existing); err != nil {
			if errors.Is(err, errMentionNameConflict) {
				writeError(w, http.StatusConflict, "群内 @名称已被占用")
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.broker.NotifyRoomEvent(roomID, "agent_updated")
		snap, err := s.buildRoomSnapshot(roomID, sess)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeSuccess(w, snap)

	case http.MethodDelete:
		agentID := strings.TrimSpace(r.URL.Query().Get("agentId"))
		if roomID == "" || agentID == "" {
			writeError(w, http.StatusBadRequest, "缺少 roomId 或 agentId")
			return
		}
		members, err := s.broker.sqlite.listRoomMembers(roomID)
		peerSet := roomPeerSessionSet(s.roomPeerSessionIDs(sess))
		member := findRoomMemberForSessions(members, sess.SessionID, peerSet)
		if err != nil || member == nil {
			writeError(w, http.StatusForbidden, "你不是该群聊成员")
			return
		}
		existing, err := s.broker.sqlite.getRoomAgent(roomID, agentID)
		if err != nil {
			writeError(w, http.StatusNotFound, "未找到该群 Agent")
			return
		}
		if !peerSet[existing.OwnerSessionID] && member.Role != "owner" {
			writeError(w, http.StatusForbidden, "无权移除其他成员的 Agent")
			return
		}
		if err := s.broker.sqlite.deleteRoomAgent(roomID, agentID); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		now := time.Now()
		_ = s.broker.sqlite.insertRoomMessage(proto.RoomMessage{
			ID:         randomRoomToken("rmsg-", 8),
			RoomID:     roomID,
			Kind:       "system",
			SenderType: "system",
			SenderName: "系统",
			Content:    fmt.Sprintf("@%s 已从群聊中移除。", existing.MentionName),
			CreatedAt:  now,
			UpdatedAt:  now,
		})
		s.broker.NotifyRoomEvent(roomID, "agent_removed")
		snap, err := s.buildRoomSnapshot(roomID, sess)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeSuccess(w, snap)

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func extractMentionedAgents(content string, explicitIDs []string, agents []proto.RoomAgent) []proto.RoomAgent {
	byID := make(map[string]proto.RoomAgent, len(agents))
	byLowerName := make(map[string]proto.RoomAgent, len(agents))
	for _, ag := range agents {
		byID[ag.ID] = ag
		byLowerName[strings.ToLower(ag.MentionName)] = ag
	}

	seen := make(map[string]bool)
	var result []proto.RoomAgent
	add := func(ag proto.RoomAgent) {
		if !seen[ag.ID] {
			seen[ag.ID] = true
			result = append(result, ag)
		}
	}

	for _, id := range explicitIDs {
		if ag, ok := byID[strings.TrimSpace(id)]; ok {
			add(ag)
		}
	}

	runes := []rune(content)
	for i := 0; i < len(runes); i++ {
		if runes[i] != '@' {
			continue
		}
		// 避免把邮箱 foo@bar 当成 @mention
		if i > 0 && (unicode.IsLetter(runes[i-1]) || unicode.IsDigit(runes[i-1]) || runes[i-1] == '_' || runes[i-1] == '.') {
			continue
		}
		j := i + 1
		for j < len(runes) && (unicode.IsLetter(runes[j]) || unicode.IsDigit(runes[j]) || runes[j] == '_' || runes[j] == '-') {
			j++
		}
		if j == i+1 {
			continue
		}
		token := strings.ToLower(string(runes[i+1 : j]))
		if token == "all" {
			for _, ag := range agents {
				add(ag)
			}
			continue
		}
		if ag, ok := byLowerName[token]; ok {
			add(ag)
		}
	}
	return result
}

func stripCodeForMentionScan(content string) string {
	cleaned := fencedCodeBlockRe.ReplaceAllString(content, " ")
	cleaned = inlineCodeSpanRe.ReplaceAllString(cleaned, " ")
	return cleaned
}

func extractAgentHandoffTargets(content, senderAgentID string, agents []proto.RoomAgent) []proto.RoomAgent {
	cleaned := stripCodeForMentionScan(content)
	byLowerName := make(map[string]proto.RoomAgent, len(agents))
	for _, ag := range agents {
		byLowerName[strings.ToLower(ag.MentionName)] = ag
	}

	seen := make(map[string]bool)
	var result []proto.RoomAgent
	runes := []rune(cleaned)
	for i := 0; i < len(runes); i++ {
		if runes[i] != '@' {
			continue
		}
		if i > 0 && (unicode.IsLetter(runes[i-1]) || unicode.IsDigit(runes[i-1]) || runes[i-1] == '_' || runes[i-1] == '.') {
			continue
		}
		j := i + 1
		for j < len(runes) && (unicode.IsLetter(runes[j]) || unicode.IsDigit(runes[j]) || runes[j] == '_' || runes[j] == '-') {
			j++
		}
		if j == i+1 {
			continue
		}
		token := strings.ToLower(string(runes[i+1 : j]))
		if token == "all" {
			// Agent 回复中禁止展开 @all，避免扇出风暴
			continue
		}
		ag, ok := byLowerName[token]
		if !ok || ag.ID == senderAgentID || seen[ag.ID] {
			continue
		}
		seen[ag.ID] = true
		result = append(result, ag)
	}
	return result
}

// analyzeAgentHandoffChain 沿 ReplyToMessageID 回溯当前连续 Agent 接力链的跳数，
// 并收集同一条根用户消息子树下已参与过（含运行中/已完成）的 Agent ID，防止乒乓循环与同级重复唤醒。
func analyzeAgentHandoffChain(allMsgs []proto.RoomMessage, triggerMsg proto.RoomMessage) (int, map[string]bool) {
	byID := make(map[string]proto.RoomMessage, len(allMsgs))
	for _, m := range allMsgs {
		byID[m.ID] = m
	}

	depth := 0
	rootID := triggerMsg.ID
	cur := triggerMsg
	seenMsg := map[string]bool{cur.ID: true}
	for cur.Kind == "agent_reply" {
		depth++
		parentID := strings.TrimSpace(cur.ReplyToMessageID)
		if parentID == "" || seenMsg[parentID] {
			break
		}
		parent, ok := byID[parentID]
		if !ok {
			rootID = parentID
			break
		}
		seenMsg[parent.ID] = true
		rootID = parent.ID
		if parent.Kind != "agent_reply" {
			break
		}
		cur = parent
	}

	resolveRoot := func(m proto.RoomMessage) string {
		c := m
		seen := map[string]bool{c.ID: true}
		rID := c.ID
		for c.Kind == "agent_reply" {
			pid := strings.TrimSpace(c.ReplyToMessageID)
			if pid == "" || seen[pid] {
				break
			}
			p, ok := byID[pid]
			if !ok {
				return pid
			}
			seen[p.ID] = true
			rID = p.ID
			if p.Kind != "agent_reply" {
				break
			}
			c = p
		}
		return rID
	}

	visitedAgents := make(map[string]bool)
	if triggerMsg.SenderAgentID != "" {
		visitedAgents[triggerMsg.SenderAgentID] = true
	}
	if triggerMsg.TargetAgentID != "" {
		visitedAgents[triggerMsg.TargetAgentID] = true
	}
	for _, m := range allMsgs {
		if m.Kind != "agent_reply" {
			continue
		}
		if resolveRoot(m) != rootID {
			continue
		}
		if m.SenderAgentID != "" {
			visitedAgents[m.SenderAgentID] = true
		}
		if m.TargetAgentID != "" {
			visitedAgents[m.TargetAgentID] = true
		}
	}
	return depth, visitedAgents
}

func buildRoomAgentPrompt(room proto.Room, target proto.RoomAgent, senderName string, allAgents []proto.RoomAgent, allMsgs []proto.RoomMessage, triggerMsg proto.RoomMessage) string {
	var recent []proto.RoomMessage
	seenAnchor := target.LastSeenMessageID == ""
	for _, m := range allMsgs {
		if !seenAnchor {
			if m.ID == target.LastSeenMessageID {
				seenAnchor = true
			}
			continue
		}
		if m.Kind == "user" || (m.Kind == "agent_reply" && m.Status == "completed" && strings.TrimSpace(m.Content) != "") {
			recent = append(recent, m)
		}
	}
	if len(recent) == 0 {
		recent = append(recent, triggerMsg)
	}
	if len(recent) > 25 {
		recent = recent[len(recent)-25:]
	}

	var transcript strings.Builder
	totalRunes := 0
	for _, m := range recent {
		text := strings.TrimSpace(m.Content)
		if len(m.Attachments) > 0 {
			attNote := fmt.Sprintf("（附带 %d 张图片/附件）", len(m.Attachments))
			if text == "" {
				text = attNote
			} else {
				text += " " + attNote
			}
		}
		line := fmt.Sprintf("[%s]: %s\n", m.SenderName, text)
		rLen := len([]rune(line))
		if totalRunes+rLen > 12000 && transcript.Len() > 0 {
			break
		}
		totalRunes += rLen
		transcript.WriteString(line)
	}

	primaryRepo, allRepos := normalizeRoomRepos(target.RepoName, target.RepoNames)
	scopeNote := "未绑定特定仓库，可在纯问答/通用上下文模式回答。"
	if len(allRepos) == 1 {
		scopeNote = fmt.Sprintf("关联本地代码仓库 `%s`。", primaryRepo)
	} else if len(allRepos) > 1 {
		quoted := make([]string, 0, len(allRepos))
		for _, r := range allRepos {
			quoted = append(quoted, "`"+r+"`")
		}
		scopeNote = fmt.Sprintf("关联多个本地代码仓库：%s（主工作区为 `%s`，其余仓库本地路径已附在上下文中，可跨仓库联合检索分析）。", strings.Join(quoted, "、"), primaryRepo)
	}

	var peers []string
	for _, ag := range allAgents {
		if ag.ID == target.ID {
			continue
		}
		desc := "@" + ag.MentionName
		if ag.Engine != "" {
			desc += " (" + ag.Engine + ")"
		}
		peers = append(peers, desc)
	}
	peerNote := ""
	if len(peers) > 0 {
		peerNote = fmt.Sprintf("\n群内其他协作 Agent：%s。如需将下一步明确移交给其他 Agent，可在回复中使用 @名称 触发对方接力；若只是复述、引用或致谢，请勿加 @ 符号以免误触发。", strings.Join(peers, "、"))
	}

	questionText := strings.TrimSpace(triggerMsg.Content)
	if questionText == "" && len(triggerMsg.Attachments) > 0 {
		questionText = fmt.Sprintf("请查看附带的 %d 张图片/附件并给出分析回复。", len(triggerMsg.Attachments))
	}

	var modeInstruction string
	switch normalizeRoomApprovalMode(target.ApprovalMode) {
	case "ask":
		modeInstruction = "当前处于群聊「写入需审批模式」（可读代码文件与执行只读检查；如需修改/写入文件或执行变更命令，请按正常工具流程发起，系统会自动向设备主人请求审批）"
	case "auto":
		modeInstruction = "当前处于群聊「自动执行模式」（可按需读取、修改代码与执行验证命令，请保持改动最小化并在最终回复中清晰说明改动摘要）"
	default:
		modeInstruction = "当前处于群聊「安全只读模式」（可读代码文件，可执行 git show/diff/log、grep 等只读检查命令；严禁修改/写入任何文件或切换分支）"
	}

	triggerLine := fmt.Sprintf("现在由「%s」在群里直接 @%s 向你提问：", senderName, target.MentionName)
	if triggerMsg.Kind == "agent_reply" {
		triggerLine = fmt.Sprintf("现在由协作 Agent「%s」在群里 @%s 移交给你继续处理：", senderName, target.MentionName)
	}

	return fmt.Sprintf(`你正在参与 Airhelm 团队群聊「%s」，你作为成员 %s 设备上的协作 Agent（群内点名 ID: @%s）。
%s，%s%s

以下是你自上次发言以来群聊中新增的对话记录：
---
%s---

%s
%s

请直接给出面向群聊协作成员的最终回答（清晰、准确、简洁；群聊展示区会自动隐藏中间工具调用细节，因此请在最终回复中直接给出结论与关键依据）。`,
		room.Name,
		target.OwnerName,
		target.MentionName,
		modeInstruction,
		scopeNote,
		peerNote,
		transcript.String(),
		triggerLine,
		questionText,
	)
}

func (s *Server) dispatchRoomTargets(room *proto.Room, senderName string, allAgents []proto.RoomAgent, targets []proto.RoomAgent, allMsgs []proto.RoomMessage, triggerMsg proto.RoomMessage, attachments []proto.TaskAttachment) int {
	if room == nil || len(targets) == 0 {
		return 0
	}
	now := time.Now()
	dispatchedDevices := make(map[string]bool)
	dispatchedCount := 0

	for idx, tg := range targets {
		replyTime := now.Add(time.Duration(idx+1) * time.Microsecond)
		online, _, _ := s.broker.DeviceStatus(tg.DeviceID)
		if !online {
			_ = s.broker.sqlite.insertRoomMessage(proto.RoomMessage{
				ID:               randomRoomToken("rmsg-", 8),
				RoomID:           room.ID,
				Kind:             "agent_reply",
				SenderType:       "agent",
				SenderAgentID:    tg.ID,
				SenderName:       "@" + tg.MentionName,
				SenderEngine:     tg.Engine,
				ReplyToMessageID: triggerMsg.ID,
				TargetAgentID:    tg.ID,
				Status:           "failed",
				Content:          "",
				Error:            fmt.Sprintf("%s 的设备当前离线，无法响应", tg.OwnerName),
				CreatedAt:        replyTime,
				UpdatedAt:        replyTime,
			})
			continue
		}

		allowed, curCount, maxLim, reserveErr := s.broker.sqlite.tryReserveRoomAgentReply(room.ID, tg.ID, triggerMsg.ID)
		if reserveErr == nil && !allowed {
			_ = s.broker.sqlite.insertRoomMessage(proto.RoomMessage{
				ID:               randomRoomToken("rmsg-", 8),
				RoomID:           room.ID,
				Kind:             "agent_reply",
				SenderType:       "agent",
				SenderAgentID:    tg.ID,
				SenderName:       "@" + tg.MentionName,
				SenderEngine:     tg.Engine,
				ReplyToMessageID: triggerMsg.ID,
				TargetAgentID:    tg.ID,
				Status:           "failed",
				Content:          "",
				Error:            fmt.Sprintf("已达到主人设置的最多回复上限（%d/%d 次），请联系 @%s 主人调高上限或重置次数", curCount, maxLim, tg.MentionName),
				CreatedAt:        replyTime,
				UpdatedAt:        replyTime,
			})
			continue
		}

		replyMsg := proto.RoomMessage{
			ID:               randomRoomToken("rmsg-", 8),
			RoomID:           room.ID,
			Kind:             "agent_reply",
			SenderType:       "agent",
			SenderAgentID:    tg.ID,
			SenderName:       "@" + tg.MentionName,
			SenderEngine:     tg.Engine,
			ReplyToMessageID: triggerMsg.ID,
			TargetAgentID:    tg.ID,
			Status:           "pending",
			Content:          "",
			CreatedAt:        replyTime,
			UpdatedAt:        replyTime,
		}
		if err := s.broker.sqlite.insertRoomMessage(replyMsg); err != nil {
			continue
		}

		prompt := buildRoomAgentPrompt(*room, tg, senderName, allAgents, allMsgs, triggerMsg)
		localTaskID := tg.LocalTaskID
		s.broker.mu.Lock()
		if localTaskID != "" && s.broker.isTaskDeletedLocked(tg.DeviceID, &proto.Task{ID: localTaskID}) {
			localTaskID = ""
		}

		pRepo, pRepos := normalizeRoomRepos(tg.RepoName, tg.RepoNames)
		// 注意：repo/repos 与 approvalMode 必须强制取自设备主人在 RoomAgent 中的配置，严禁由提问者覆盖
		cmd := &proto.ActionCommand{
			ID:        randomRoomToken("act-room-", 6),
			TaskID:    localTaskID,
			Action:    "room_prompt",
			Status:    "pending",
			CreatedAt: time.Now(),
			Payload: map[string]any{
				"roomId":         room.ID,
				"roomName":       room.Name,
				"replyMessageId": replyMsg.ID,
				"agentId":        tg.ID,
				"mentionName":    tg.MentionName,
				"senderName":     senderName,
				"prompt":         prompt,
				"engine":         tg.Engine,
				"model":          tg.Model,
				"effort":         normalizeRoomEffort(tg.Effort),
				"repo":           pRepo,
				"repos":          pRepos,
				"approvalMode":   normalizeRoomApprovalMode(tg.ApprovalMode),
				"localTaskId":    localTaskID,
				"attachments":    attachments,
			},
		}
		s.broker.pendingActions[tg.DeviceID] = append(s.broker.pendingActions[tg.DeviceID], cmd)
		s.broker.actionHistory[cmd.ID] = cmd
		s.broker.persistDeviceLocked(tg.DeviceID, true)
		s.broker.mu.Unlock()
		dispatchedDevices[tg.DeviceID] = true
		dispatchedCount++
	}

	for devID := range dispatchedDevices {
		s.broker.NotifyDeviceAction(devID)
	}
	return dispatchedCount
}

func (s *Server) triggerAgentHandoffMentions(roomID string, senderAgent *proto.RoomAgent, completedMsg proto.RoomMessage) {
	if s == nil || s.broker == nil || s.broker.sqlite == nil || senderAgent == nil {
		return
	}
	room, err := s.broker.sqlite.getRoomByID(roomID)
	if err != nil || room == nil {
		return
	}
	agents, err := s.broker.sqlite.listRoomAgents(roomID)
	if err != nil || len(agents) <= 1 {
		return
	}
	candidates := extractAgentHandoffTargets(completedMsg.Content, senderAgent.ID, agents)
	if len(candidates) == 0 {
		return
	}

	allMsgs, _ := s.broker.sqlite.listRoomMessages(roomID, 200)
	depth, visitedAgents := analyzeAgentHandoffChain(allMsgs, completedMsg)

	var nextTargets []proto.RoomAgent
	for _, cand := range candidates {
		if visitedAgents[cand.ID] {
			continue
		}
		nextTargets = append(nextTargets, cand)
	}
	if len(nextTargets) == 0 {
		return
	}
	if depth >= maxAgentHandoffDepth {
		now := time.Now()
		_ = s.broker.sqlite.insertRoomMessage(proto.RoomMessage{
			ID:               randomRoomToken("rmsg-", 8),
			RoomID:           roomID,
			Kind:             "system",
			SenderType:       "system",
			SenderName:       "系统",
			ReplyToMessageID: completedMsg.ID,
			Content:          fmt.Sprintf("已达到 Agent 自动接力上限（%d 轮），如需继续请由成员手动 @ 对应 Agent。", maxAgentHandoffDepth),
			CreatedAt:        now,
			UpdatedAt:        now,
		})
		return
	}

	senderLabel := "@" + senderAgent.MentionName
	s.dispatchRoomTargets(room, senderLabel, agents, nextTargets, allMsgs, completedMsg, nil)
}

func (s *Server) HandleRoomMessages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	if s.broker == nil || s.broker.sqlite == nil {
		writeError(w, http.StatusServiceUnavailable, "SQLite 存储未就绪")
		return
	}
	roomID := strings.TrimSpace(r.URL.Query().Get("roomId"))
	if roomID == "" {
		writeError(w, http.StatusBadRequest, "缺少 roomId")
		return
	}
	room, err := s.broker.sqlite.getRoomByID(roomID)
	if err != nil {
		writeError(w, http.StatusNotFound, "群聊不存在")
		return
	}
	members, err := s.broker.sqlite.listRoomMembers(roomID)
	peerSet := roomPeerSessionSet(s.roomPeerSessionIDs(sess))
	member := findRoomMemberForSessions(members, sess.SessionID, peerSet)
	if err != nil || member == nil {
		writeError(w, http.StatusForbidden, "你不是该群聊成员")
		return
	}
	var req proto.SendRoomMessageRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	content := strings.TrimSpace(req.Content)
	s.broker.mu.RLock()
	attachments := s.enrichAttachmentDownloadURLsLocked(r.Context(), sess, req.Attachments)
	s.broker.mu.RUnlock()
	if content == "" && len(attachments) == 0 {
		writeError(w, http.StatusBadRequest, "消息内容或图片不能为空")
		return
	}
	if len(attachments) > 0 {
		assetKeys := make([]string, 0, len(attachments))
		for _, att := range attachments {
			if att.Key != "" {
				assetKeys = append(assetKeys, att.Key)
			}
		}
		_ = s.broker.sqlite.registerRoomAssets(roomID, assetKeys)
	}

	agents, err := s.broker.sqlite.listRoomAgents(roomID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	targets := extractMentionedAgents(content, req.TargetAgentIDs, agents)
	mentionIDs := make([]string, 0, len(targets))
	for _, tg := range targets {
		mentionIDs = append(mentionIDs, tg.ID)
	}

	now := time.Now()
	userMsg := proto.RoomMessage{
		ID:              randomRoomToken("rmsg-", 8),
		RoomID:          roomID,
		Kind:            "user",
		SenderType:      "user",
		SenderSessionID: sess.SessionID,
		SenderName:      member.DisplayName,
		MentionAgentIDs: mentionIDs,
		Content:         content,
		Attachments:     attachments,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.broker.sqlite.insertRoomMessage(userMsg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	allMsgs, _ := s.broker.sqlite.listRoomMessages(roomID, 200)
	s.dispatchRoomTargets(room, member.DisplayName, agents, targets, allMsgs, userMsg, attachments)
	s.broker.NotifyRoomEvent(roomID, "message")

	snap, err := s.buildRoomSnapshot(roomID, sess)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeSuccess(w, snap)
}

type assetKeyDeleter interface {
	DeleteAssetKey(ctx context.Context, key string) error
}

func (s *Server) deleteAssetTargetsAsync(taskIDs, assetKeys []string) {
	if s == nil || s.cfg.AssetStore == nil || !s.cfg.AssetStore.IsAvailable() {
		return
	}
	if len(taskIDs) == 0 && len(assetKeys) == 0 {
		return
	}
	safego.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		for _, tid := range taskIDs {
			if tid != "" {
				_ = s.cfg.AssetStore.DeleteTaskAssets(ctx, tid)
			}
		}
		if kd, ok := s.cfg.AssetStore.(assetKeyDeleter); ok {
			for _, k := range assetKeys {
				if k != "" {
					_ = kd.DeleteAssetKey(ctx, k)
				}
			}
		}
	})
}

func (s *Server) cleanupRoomLeaveResult(roomID string, dissolved bool, assetKeys []string) {
	if s == nil || s.broker == nil {
		return
	}
	if dissolved {
		s.broker.RevokeRoomSubscriptions(roomID)
		s.broker.DeleteAssetKeys(assetKeys)
		s.deleteAssetTargetsAsync([]string{"room_" + roomID}, assetKeys)
		return
	}
	s.broker.NotifyRoomEvent(roomID, "member_left")
}

func (s *Server) leaveAllRoomsForSession(sessionID string) {
	if s == nil || s.broker == nil || s.broker.sqlite == nil || sessionID == "" {
		return
	}
	roomIDs, err := s.broker.sqlite.listSessionRoomIDs(sessionID)
	if err != nil {
		return
	}
	for _, rid := range roomIDs {
		dissolved, assetKeys, lErr := s.broker.sqlite.leaveOrDeleteRoom(rid, sessionID)
		if lErr == nil {
			s.cleanupRoomLeaveResult(rid, dissolved, assetKeys)
		}
	}
}

func (s *Server) HandleRoomLeave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	if s.broker == nil || s.broker.sqlite == nil {
		writeError(w, http.StatusServiceUnavailable, "SQLite 存储未就绪")
		return
	}
	roomID := strings.TrimSpace(r.URL.Query().Get("roomId"))
	if roomID == "" {
		writeError(w, http.StatusBadRequest, "缺少 roomId")
		return
	}
	peerIDs := s.roomPeerSessionIDs(sess)
	peerSet := roomPeerSessionSet(peerIDs)
	members, err := s.broker.sqlite.listRoomMembers(roomID)
	member := findRoomMemberForSessions(members, sess.SessionID, peerSet)
	if err != nil || member == nil {
		writeError(w, http.StatusForbidden, "你不是该群聊成员")
		return
	}
	now := time.Now()
	_ = s.broker.sqlite.insertRoomMessage(proto.RoomMessage{
		ID:         randomRoomToken("rmsg-", 8),
		RoomID:     roomID,
		Kind:       "system",
		SenderType: "system",
		SenderName: "系统",
		Content:    fmt.Sprintf("%s 退出了群聊。", member.DisplayName),
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	dissolved, assetKeys, err := s.broker.sqlite.leaveOrDeleteRoomForSessions(roomID, peerIDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.cleanupRoomLeaveResult(roomID, dissolved, assetKeys)
	writeSuccess(w, map[string]any{"left": true, "dissolved": dissolved})
}

// HandleRoomDissolve 解散整个群聊并清理关联消息、Agent、资产文件与订阅（仅群主或系统管理员可调用）
func (s *Server) HandleRoomDissolve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	if s.broker == nil || s.broker.sqlite == nil {
		writeError(w, http.StatusServiceUnavailable, "SQLite 存储未就绪")
		return
	}
	roomID := strings.TrimSpace(r.URL.Query().Get("roomId"))
	if roomID == "" {
		roomID = strings.TrimSpace(r.URL.Query().Get("id"))
	}
	if roomID == "" {
		writeError(w, http.StatusBadRequest, "缺少 roomId")
		return
	}
	room, err := s.broker.sqlite.getRoomByID(roomID)
	if err != nil || room == nil {
		if errors.Is(err, errRoomNotFound) || room == nil {
			writeError(w, http.StatusNotFound, "群聊不存在")
		} else {
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	isAdmin := s.pairing != nil && s.pairing.IsAdminSession(sess.SessionID)
	peerSet := roomPeerSessionSet(s.roomPeerSessionIDs(sess))
	members, _ := s.broker.sqlite.listRoomMembers(roomID)
	member := findRoomMemberForSessions(members, sess.SessionID, peerSet)
	isOwner := peerSet[room.CreatedBySessionID] || (member != nil && member.Role == "owner")
	if !isOwner && !isAdmin {
		writeError(w, http.StatusForbidden, "仅群主或管理员可解散群聊")
		return
	}

	assetKeys, err := s.broker.sqlite.deleteRoomByID(roomID)
	if err != nil {
		if errors.Is(err, errRoomNotFound) {
			writeError(w, http.StatusNotFound, "群聊不存在")
		} else {
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.cleanupRoomLeaveResult(roomID, true, assetKeys)
	writeSuccess(w, map[string]any{"dissolved": true})
}

// HandleRoomCallback 接收设备端完成（或等待审批/失败）后的最终结果回调，仅写入群聊最终结论
func (s *Server) HandleRoomCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	deviceID, ok := s.pairing.AuthenticateDevice(r, r.Header.Get("X-Agent-Device-ID"), "")
	if !ok || deviceID == "" {
		writeError(w, http.StatusUnauthorized, "未授权的设备回调请求")
		return
	}
	if s.broker == nil || s.broker.sqlite == nil {
		writeError(w, http.StatusServiceUnavailable, "SQLite 存储未就绪")
		return
	}
	var req proto.RoomAgentCallbackRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid callback payload")
		return
	}
	if strings.TrimSpace(req.RoomID) == "" || strings.TrimSpace(req.MessageID) == "" || strings.TrimSpace(req.AgentID) == "" {
		writeError(w, http.StatusBadRequest, "missing roomId, messageId, or agentId")
		return
	}

	ag, err := s.broker.sqlite.getRoomAgent(req.RoomID, req.AgentID)
	if err != nil {
		writeError(w, http.StatusNotFound, "room agent not found")
		return
	}
	if ag.DeviceID != deviceID {
		writeError(w, http.StatusForbidden, "device mismatch for room agent callback")
		return
	}

	if strings.TrimSpace(req.LocalTaskID) != "" {
		_ = s.broker.sqlite.updateRoomAgentDispatchState(req.RoomID, req.AgentID, "", strings.TrimSpace(req.LocalTaskID))
	}

	status := strings.ToLower(strings.TrimSpace(req.Status))
	switch status {
	case "running", "waiting_approval", "completed", "failed":
	default:
		writeError(w, http.StatusBadRequest, "invalid callback status")
		return
	}

	content := ""
	errMsg := strings.TrimSpace(req.Error)
	switch status {
	case "completed":
		content = strings.TrimSpace(req.Content)
		if content == "" {
			content = "（已完成处理，未返回正文内容）"
		}
		errMsg = ""
	case "running", "waiting_approval":
		if trimmed := strings.TrimSpace(req.Content); trimmed != "" {
			runes := []rune(trimmed)
			if len(runes) > 300 {
				trimmed = "…" + string(runes[len(runes)-299:])
			}
			content = trimmed
		}
		errMsg = ""
	}

	updatedMsg, justCompleted, err := s.broker.sqlite.updateRoomMessageCallback(req.RoomID, req.MessageID, req.AgentID, status, content, errMsg, time.Now())
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if justCompleted && updatedMsg != nil {
		s.triggerAgentHandoffMentions(req.RoomID, ag, *updatedMsg)
	}
	s.broker.NotifyRoomEvent(req.RoomID, "callback_"+status)
	writeSuccess(w, map[string]any{"ok": true})
}
