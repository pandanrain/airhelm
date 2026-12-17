package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

var (
	errRoomNotFound       = errors.New("room not found")
	errRoomAgentNotFound  = errors.New("room agent not found")
	errMentionNameConflict = errors.New("mention name already taken in this room")
)

func (s *brokerSQLiteStore) createRoom(room proto.Room, owner proto.RoomMember) error {
	if s == nil || s.db == nil {
		return errors.New("sqlite store unavailable")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`
		INSERT INTO rooms (id, name, invite_code, created_by_session_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, room.ID, room.Name, room.InviteCode, room.CreatedBySessionID, room.CreatedAt.UnixNano(), room.UpdatedAt.UnixNano()); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO room_members (room_id, session_id, display_name, role, joined_at)
		VALUES (?, ?, ?, ?, ?)
	`, owner.RoomID, owner.SessionID, owner.DisplayName, owner.Role, owner.JoinedAt.UnixNano()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *brokerSQLiteStore) getRoomByID(roomID string) (*proto.Room, error) {
	if s == nil || s.db == nil {
		return nil, errRoomNotFound
	}
	var (
		r                    proto.Room
		createdNs, updatedNs int64
	)
	err := s.db.QueryRow(`
		SELECT id, name, invite_code, created_by_session_id, created_at, updated_at
		FROM rooms WHERE id = ?
	`, roomID).Scan(&r.ID, &r.Name, &r.InviteCode, &r.CreatedBySessionID, &createdNs, &updatedNs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errRoomNotFound
	}
	if err != nil {
		return nil, err
	}
	r.CreatedAt = time.Unix(0, createdNs)
	r.UpdatedAt = time.Unix(0, updatedNs)
	return &r, nil
}

func (s *brokerSQLiteStore) getRoomByInviteCode(code string) (*proto.Room, error) {
	if s == nil || s.db == nil {
		return nil, errRoomNotFound
	}
	var (
		r                    proto.Room
		createdNs, updatedNs int64
	)
	err := s.db.QueryRow(`
		SELECT id, name, invite_code, created_by_session_id, created_at, updated_at
		FROM rooms WHERE UPPER(invite_code) = UPPER(?)
	`, strings.TrimSpace(code)).Scan(&r.ID, &r.Name, &r.InviteCode, &r.CreatedBySessionID, &createdNs, &updatedNs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errRoomNotFound
	}
	if err != nil {
		return nil, err
	}
	r.CreatedAt = time.Unix(0, createdNs)
	r.UpdatedAt = time.Unix(0, updatedNs)
	return &r, nil
}

func (s *brokerSQLiteStore) listRoomsForSession(sessionID string) ([]proto.Room, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	rows, err := s.db.Query(`
		SELECT r.id, r.name, r.invite_code, r.created_by_session_id, r.created_at, r.updated_at
		FROM rooms r
		INNER JOIN room_members m ON m.room_id = r.id
		WHERE m.session_id = ?
		ORDER BY r.updated_at DESC
	`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []proto.Room
	for rows.Next() {
		var (
			r                    proto.Room
			createdNs, updatedNs int64
		)
		if err := rows.Scan(&r.ID, &r.Name, &r.InviteCode, &r.CreatedBySessionID, &createdNs, &updatedNs); err != nil {
			return nil, err
		}
		r.CreatedAt = time.Unix(0, createdNs)
		r.UpdatedAt = time.Unix(0, updatedNs)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *brokerSQLiteStore) upsertRoomMember(m proto.RoomMember) error {
	if s == nil || s.db == nil {
		return errors.New("sqlite store unavailable")
	}
	_, err := s.db.Exec(`
		INSERT INTO room_members (room_id, session_id, display_name, role, joined_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(room_id, session_id) DO UPDATE SET
			display_name = excluded.display_name
	`, m.RoomID, m.SessionID, m.DisplayName, m.Role, m.JoinedAt.UnixNano())
	return err
}

func (s *brokerSQLiteStore) getRoomMember(roomID, sessionID string) (*proto.RoomMember, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	var (
		m        proto.RoomMember
		joinedNs int64
	)
	err := s.db.QueryRow(`
		SELECT room_id, session_id, display_name, role, joined_at
		FROM room_members WHERE room_id = ? AND session_id = ?
	`, roomID, sessionID).Scan(&m.RoomID, &m.SessionID, &m.DisplayName, &m.Role, &joinedNs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m.JoinedAt = time.Unix(0, joinedNs)
	return &m, nil
}

func (s *brokerSQLiteStore) listRoomMembers(roomID string) ([]proto.RoomMember, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	rows, err := s.db.Query(`
		SELECT room_id, session_id, display_name, role, joined_at
		FROM room_members WHERE room_id = ?
		ORDER BY joined_at ASC
	`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []proto.RoomMember
	for rows.Next() {
		var (
			m        proto.RoomMember
			joinedNs int64
		)
		if err := rows.Scan(&m.RoomID, &m.SessionID, &m.DisplayName, &m.Role, &joinedNs); err != nil {
			return nil, err
		}
		m.JoinedAt = time.Unix(0, joinedNs)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *brokerSQLiteStore) createRoomAgent(a proto.RoomAgent) error {
	if s == nil || s.db == nil {
		return errors.New("sqlite store unavailable")
	}
	_, err := s.db.Exec(`
		INSERT INTO room_agents (
			id, room_id, owner_session_id, owner_name, device_id, device_name,
			mention_name, engine, model, repo_name, approval_mode,
			last_seen_message_id, local_task_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, a.ID, a.RoomID, a.OwnerSessionID, a.OwnerName, a.DeviceID, a.DeviceName,
		a.MentionName, a.Engine, a.Model, a.RepoName, a.ApprovalMode,
		a.LastSeenMessageID, a.LocalTaskID, a.CreatedAt.UnixNano(), a.UpdatedAt.UnixNano())
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "unique") {
		return errMentionNameConflict
	}
	return err
}

func (s *brokerSQLiteStore) updateRoomAgent(a proto.RoomAgent) error {
	if s == nil || s.db == nil {
		return errors.New("sqlite store unavailable")
	}
	res, err := s.db.Exec(`
		UPDATE room_agents SET
			mention_name = ?, engine = ?, model = ?, repo_name = ?, approval_mode = ?,
			device_name = ?, owner_name = ?, updated_at = ?
		WHERE id = ? AND room_id = ?
	`, a.MentionName, a.Engine, a.Model, a.RepoName, a.ApprovalMode,
		a.DeviceName, a.OwnerName, a.UpdatedAt.UnixNano(), a.ID, a.RoomID)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return errMentionNameConflict
		}
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errRoomAgentNotFound
	}
	return nil
}

func (s *brokerSQLiteStore) deleteRoomAgent(roomID, agentID string) error {
	if s == nil || s.db == nil {
		return errors.New("sqlite store unavailable")
	}
	res, err := s.db.Exec(`DELETE FROM room_agents WHERE id = ? AND room_id = ?`, agentID, roomID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errRoomAgentNotFound
	}
	return nil
}

func (s *brokerSQLiteStore) getRoomAgent(roomID, agentID string) (*proto.RoomAgent, error) {
	if s == nil || s.db == nil {
		return nil, errRoomAgentNotFound
	}
	var (
		a                    proto.RoomAgent
		createdNs, updatedNs int64
	)
	err := s.db.QueryRow(`
		SELECT id, room_id, owner_session_id, owner_name, device_id, device_name,
		       mention_name, engine, model, repo_name, approval_mode,
		       last_seen_message_id, local_task_id, created_at, updated_at
		FROM room_agents WHERE id = ? AND room_id = ?
	`, agentID, roomID).Scan(
		&a.ID, &a.RoomID, &a.OwnerSessionID, &a.OwnerName, &a.DeviceID, &a.DeviceName,
		&a.MentionName, &a.Engine, &a.Model, &a.RepoName, &a.ApprovalMode,
		&a.LastSeenMessageID, &a.LocalTaskID, &createdNs, &updatedNs,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errRoomAgentNotFound
	}
	if err != nil {
		return nil, err
	}
	a.CreatedAt = time.Unix(0, createdNs)
	a.UpdatedAt = time.Unix(0, updatedNs)
	return &a, nil
}

func (s *brokerSQLiteStore) listRoomAgents(roomID string) ([]proto.RoomAgent, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	rows, err := s.db.Query(`
		SELECT id, room_id, owner_session_id, owner_name, device_id, device_name,
		       mention_name, engine, model, repo_name, approval_mode,
		       last_seen_message_id, local_task_id, created_at, updated_at
		FROM room_agents WHERE room_id = ?
		ORDER BY created_at ASC
	`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []proto.RoomAgent
	for rows.Next() {
		var (
			a                    proto.RoomAgent
			createdNs, updatedNs int64
		)
		if err := rows.Scan(
			&a.ID, &a.RoomID, &a.OwnerSessionID, &a.OwnerName, &a.DeviceID, &a.DeviceName,
			&a.MentionName, &a.Engine, &a.Model, &a.RepoName, &a.ApprovalMode,
			&a.LastSeenMessageID, &a.LocalTaskID, &createdNs, &updatedNs,
		); err != nil {
			return nil, err
		}
		a.CreatedAt = time.Unix(0, createdNs)
		a.UpdatedAt = time.Unix(0, updatedNs)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *brokerSQLiteStore) updateRoomAgentDispatchState(roomID, agentID, lastSeenMsgID, localTaskID string) error {
	if s == nil || s.db == nil {
		return nil
	}
	nowNs := time.Now().UnixNano()
	if lastSeenMsgID != "" && localTaskID != "" {
		_, err := s.db.Exec(`
			UPDATE room_agents SET last_seen_message_id = ?, local_task_id = ?, updated_at = ?
			WHERE id = ? AND room_id = ?
		`, lastSeenMsgID, localTaskID, nowNs, agentID, roomID)
		return err
	}
	if lastSeenMsgID != "" {
		_, err := s.db.Exec(`
			UPDATE room_agents SET last_seen_message_id = ?, updated_at = ?
			WHERE id = ? AND room_id = ?
		`, lastSeenMsgID, nowNs, agentID, roomID)
		return err
	}
	if localTaskID != "" {
		_, err := s.db.Exec(`
			UPDATE room_agents SET local_task_id = ?, updated_at = ?
			WHERE id = ? AND room_id = ?
		`, localTaskID, nowNs, agentID, roomID)
		return err
	}
	return nil
}

func (s *brokerSQLiteStore) insertRoomMessage(msg proto.RoomMessage) error {
	if s == nil || s.db == nil {
		return errors.New("sqlite store unavailable")
	}
	mentionsJSON, err := json.Marshal(msg.MentionAgentIDs)
	if err != nil {
		mentionsJSON = []byte("[]")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`
		INSERT INTO room_messages (
			id, room_id, kind, sender_type, sender_session_id, sender_agent_id,
			sender_name, sender_engine, mention_agent_ids_json, reply_to_message_id,
			target_agent_id, status, content, error, created_at_ns, updated_at_ns
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, msg.ID, msg.RoomID, msg.Kind, msg.SenderType, msg.SenderSessionID, msg.SenderAgentID,
		msg.SenderName, msg.SenderEngine, string(mentionsJSON), msg.ReplyToMessageID,
		msg.TargetAgentID, msg.Status, msg.Content, msg.Error, msg.CreatedAt.UnixNano(), msg.UpdatedAt.UnixNano()); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE rooms SET updated_at = ? WHERE id = ?`, msg.UpdatedAt.UnixNano(), msg.RoomID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *brokerSQLiteStore) updateRoomMessageCallback(roomID, messageID, status, content, errMsg string, updatedAt time.Time) (*proto.RoomMessage, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("sqlite store unavailable")
	}
	res, err := s.db.Exec(`
		UPDATE room_messages SET
			status = ?,
			content = CASE WHEN ? != '' THEN ? ELSE content END,
			error = ?,
			updated_at_ns = ?
		WHERE id = ? AND room_id = ?
	`, status, content, content, errMsg, updatedAt.UnixNano(), messageID, roomID)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, errors.New("room message not found")
	}
	_, _ = s.db.Exec(`UPDATE rooms SET updated_at = ? WHERE id = ?`, updatedAt.UnixNano(), roomID)
	return s.getRoomMessage(roomID, messageID)
}

func (s *brokerSQLiteStore) getRoomMessage(roomID, messageID string) (*proto.RoomMessage, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	var (
		m                    proto.RoomMessage
		mentionsRaw          string
		createdNs, updatedNs int64
	)
	err := s.db.QueryRow(`
		SELECT id, room_id, kind, sender_type, sender_session_id, sender_agent_id,
		       sender_name, sender_engine, mention_agent_ids_json, reply_to_message_id,
		       target_agent_id, status, content, error, created_at_ns, updated_at_ns
		FROM room_messages WHERE id = ? AND room_id = ?
	`, messageID, roomID).Scan(
		&m.ID, &m.RoomID, &m.Kind, &m.SenderType, &m.SenderSessionID, &m.SenderAgentID,
		&m.SenderName, &m.SenderEngine, &mentionsRaw, &m.ReplyToMessageID,
		&m.TargetAgentID, &m.Status, &m.Content, &m.Error, &createdNs, &updatedNs,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if mentionsRaw != "" {
		_ = json.Unmarshal([]byte(mentionsRaw), &m.MentionAgentIDs)
	}
	m.CreatedAt = time.Unix(0, createdNs)
	m.UpdatedAt = time.Unix(0, updatedNs)
	return &m, nil
}

func (s *brokerSQLiteStore) listRoomMessages(roomID string, limit int) ([]proto.RoomMessage, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(`
		SELECT id, room_id, kind, sender_type, sender_session_id, sender_agent_id,
		       sender_name, sender_engine, mention_agent_ids_json, reply_to_message_id,
		       target_agent_id, status, content, error, created_at_ns, updated_at_ns
		FROM (
			SELECT id, room_id, kind, sender_type, sender_session_id, sender_agent_id,
			       sender_name, sender_engine, mention_agent_ids_json, reply_to_message_id,
			       target_agent_id, status, content, error, created_at_ns, updated_at_ns
			FROM room_messages
			WHERE room_id = ?
			ORDER BY created_at_ns DESC
			LIMIT ?
		) sub
		ORDER BY created_at_ns ASC
	`, roomID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []proto.RoomMessage
	for rows.Next() {
		var (
			m                    proto.RoomMessage
			mentionsRaw          string
			createdNs, updatedNs int64
		)
		if err := rows.Scan(
			&m.ID, &m.RoomID, &m.Kind, &m.SenderType, &m.SenderSessionID, &m.SenderAgentID,
			&m.SenderName, &m.SenderEngine, &mentionsRaw, &m.ReplyToMessageID,
			&m.TargetAgentID, &m.Status, &m.Content, &m.Error, &createdNs, &updatedNs,
		); err != nil {
			return nil, err
		}
		if mentionsRaw != "" {
			_ = json.Unmarshal([]byte(mentionsRaw), &m.MentionAgentIDs)
		}
		m.CreatedAt = time.Unix(0, createdNs)
		m.UpdatedAt = time.Unix(0, updatedNs)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *brokerSQLiteStore) leaveOrDeleteRoom(roomID, sessionID string) error {
	if s == nil || s.db == nil {
		return errors.New("sqlite store unavailable")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM room_agents WHERE room_id = ? AND owner_session_id = ?`, roomID, sessionID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM room_members WHERE room_id = ? AND session_id = ?`, roomID, sessionID); err != nil {
		return err
	}
	var remaining int
	if err := tx.QueryRow(`SELECT COUNT(1) FROM room_members WHERE room_id = ?`, roomID).Scan(&remaining); err != nil {
		return err
	}
	if remaining == 0 {
		_, _ = tx.Exec(`DELETE FROM room_messages WHERE room_id = ?`, roomID)
		_, _ = tx.Exec(`DELETE FROM room_agents WHERE room_id = ?`, roomID)
		_, _ = tx.Exec(`DELETE FROM rooms WHERE id = ?`, roomID)
	}
	return tx.Commit()
}
