package multiplayer

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/backrooms-yrc/CurrentGame/server/internal/auth"
	"github.com/backrooms-yrc/CurrentGame/server/internal/config"
	"github.com/backrooms-yrc/CurrentGame/server/internal/security"
)

// Session represents one authenticated WebSocket client connection.
type Session struct {
	ID       string
	UID      string
	GameID   string
	Nickname string
	Level    int
	RoomID   string
	IP       string

	sendCh    chan []byte
	closeOnce sync.Once
	onClose   func()
	lastSeen  atomic.Int64
}

func (s *Session) SendRaw(data []byte) bool {
	select {
	case s.sendCh <- data:
		return true
	default:
		return false
	}
}

func (s *Session) Close() {
	s.closeOnce.Do(func() {
		if s.onClose != nil {
			s.onClose()
		}
	})
}

// GracefulClose enqueues a nil sentinel so the writer goroutine flushes queued
// frames (e.g. OP_FORCE_KICK) before closing the underlying socket.
func (s *Session) GracefulClose() {
	select {
	case s.sendCh <- nil:
	default:
		s.Close()
	}
}

// Hub coordinates sessions, rooms, matchmaking, relaying, and force kicks.
type Hub struct {
	cfg      *config.Config
	codec    Codec
	verifier TokenVerifier
	rpc      *auth.ValidateRegistry
	mm       *Matchmaker

	mu       sync.RWMutex
	sessions map[string]*Session // uid -> active session
	rooms    map[string]*Room    // roomID -> room
	totalCon atomic.Int64
}

func NewHub(cfg *config.Config, verifier TokenVerifier, rpc *auth.ValidateRegistry) *Hub {
	return &Hub{
		cfg:      cfg,
		codec:    JSONCodec{},
		verifier: verifier,
		rpc:      rpc,
		mm:       NewMatchmaker(),
		sessions: make(map[string]*Session),
		rooms:    make(map[string]*Room),
	}
}

func (h *Hub) Codec() Codec { return h.codec }

func (h *Hub) OnlineCount() int64 { return h.totalCon.Load() }

func (h *Hub) RoomCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.rooms)
}

func (h *Hub) RegisterSession(s *Session) (allowed bool) {
	if h.cfg.MaxWSConnections > 0 && h.totalCon.Load() >= int64(h.cfg.MaxWSConnections) {
		return false
	}
	h.mu.Lock()
	old := h.sessions[s.UID]
	h.sessions[s.UID] = s
	h.mu.Unlock()
	h.totalCon.Add(1)

	if old != nil && old != s {
		h.sendEnv(old, OpForceKick, 0, ErrCodeDuplicateLogin, "logged in from another location", map[string]string{
			"reason": "duplicate_login",
		})
		old.GracefulClose()
	}
	return true
}

func (h *Hub) UnregisterSession(s *Session) {
	h.mm.Cancel(s.UID)

	var leftRoomID string
	h.mu.Lock()
	if cur, ok := h.sessions[s.UID]; ok && cur == s {
		delete(h.sessions, s.UID)
	}
	leftRoomID = s.RoomID
	s.RoomID = ""
	h.mu.Unlock()
	h.totalCon.Add(-1)

	if leftRoomID != "" {
		h.leaveRoomByID(s, leftRoomID)
	}
}

// ForceKickByUID disconnects an active session (e.g., when banned by admin).
func (h *Hub) ForceKickByUID(uid, gameID, reason string) int {
	h.mu.RLock()
	s := h.sessions[uid]
	h.mu.RUnlock()
	if s == nil {
		return 0
	}
	if gameID != "" && s.GameID != gameID {
		return 0
	}
	h.sendEnv(s, OpForceKick, 0, ErrCodeBanned, reason, map[string]string{
		"reason": reason,
	})
	s.GracefulClose()
	return 1
}

// HandleEnvelope dispatches an authenticated client message.
func (h *Hub) HandleEnvelope(ctx context.Context, s *Session, env *Envelope) {
	s.lastSeen.Store(time.Now().Unix())
	switch env.Op {
	case OpPing:
		h.sendEnv(s, OpPong, env.Seq, ErrCodeOK, "pong", map[string]int64{"server_ts": time.Now().UnixMilli()})
	case OpListRooms:
		h.handleListRooms(s, env)
	case OpCreateRoom:
		h.handleCreateRoom(s, env)
	case OpJoinRoom:
		h.handleJoinRoom(s, env)
	case OpLeaveRoom:
		h.handleLeaveRoom(s, env)
	case OpSetReady:
		h.handleSetReady(s, env)
	case OpSetRoomProps:
		h.handleSetRoomProps(s, env)
	case OpSetPlayerProps:
		h.handleSetPlayerProps(s, env)
	case OpStartGame:
		h.handleStartGame(s, env)
	case OpKickPlayer:
		h.handleKickPlayer(s, env)
	case OpTransferHost:
		h.handleTransferHost(s, env)
	case OpMatchmakeJoin:
		h.handleMatchmakeJoin(s, env)
	case OpMatchmakeCancel:
		h.mm.Cancel(s.UID)
		h.sendEnv(s, OpMatchmakeCancel, env.Seq, ErrCodeOK, "cancelled", nil)
	case OpRelayData:
		h.handleRelay(s, env)
	case OpKCPTicket:
		h.handleKCPTicket(s, env)
	case OpServerRPC:
		h.handleServerRPC(ctx, s, env)
	default:
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, fmt.Sprintf("unknown op %d", env.Op), nil)
	}
}

func (h *Hub) handleListRooms(s *Session, env *Envelope) {
	var p ListRoomsPayload
	_ = json.Unmarshal(env.Data, &p)
	gameID := p.GameID
	if gameID == "" {
		gameID = s.GameID
	}
	limit := p.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	h.mu.RLock()
	list := make([]RoomSummary, 0)
	for _, r := range h.rooms {
		if r.GameID != gameID || !r.IsPublic {
			continue
		}
		if p.Mode != "" && r.Mode != p.Mode {
			continue
		}
		list = append(list, r.Summary())
		if len(list) >= limit {
			break
		}
	}
	h.mu.RUnlock()
	h.sendEnv(s, OpRoomList, env.Seq, ErrCodeOK, "ok", list)
}

func (h *Hub) handleCreateRoom(s *Session, env *Envelope) {
	var p CreateRoomPayload
	if err := json.Unmarshal(env.Data, &p); err != nil {
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "invalid create_room payload", nil)
		return
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = s.Nickname + "'s Room"
	}
	maxP := p.MaxPlayers
	if maxP <= 0 {
		maxP = 4
	}
	if maxP > h.cfg.MaxRoomPlayers {
		maxP = h.cfg.MaxRoomPlayers
	}
	isPublic := true
	if p.IsPublic != nil {
		isPublic = *p.IsPublic
	}

	h.mu.Lock()
	if s.RoomID != "" {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeAlreadyInRoom, "already in a room", nil)
		return
	}
	roomID := "rm_" + security.RandomHex(6)
	props := p.Properties
	if props == nil {
		props = make(map[string]string)
	}
	r := &Room{
		ID:           roomID,
		GameID:       s.GameID,
		Name:         name,
		Mode:         defaultStr(p.Mode, "default"),
		HostUID:      s.UID,
		MaxPlayers:   maxP,
		IsPublic:     isPublic,
		PasswordHash: hashRoomPassword(p.Password),
		State:        "waiting",
		Properties:   props,
		CreatedAt:    time.Now().Unix(),
		Players:      make(map[string]*RoomPlayer),
	}
	r.AddPlayer(s)
	s.RoomID = roomID
	h.rooms[roomID] = r
	snap := r.Snapshot()
	h.mu.Unlock()

	h.sendEnv(s, OpRoomSnapshot, env.Seq, ErrCodeOK, "created", snap)
}

func (h *Hub) handleJoinRoom(s *Session, env *Envelope) {
	var p JoinRoomPayload
	if err := json.Unmarshal(env.Data, &p); err != nil || p.RoomID == "" {
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "room_id required", nil)
		return
	}

	h.mu.Lock()
	if s.RoomID != "" {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeAlreadyInRoom, "already in a room", nil)
		return
	}
	r, ok := h.rooms[p.RoomID]
	if !ok || r.GameID != s.GameID {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeRoomNotFound, "room not found", nil)
		return
	}
	if r.State == "playing" {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeGameStarted, "game already started", nil)
		return
	}
	if len(r.Players) >= r.MaxPlayers {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeRoomFull, "room is full", nil)
		return
	}
	if !r.CheckPassword(p.Password) {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeWrongPassword, "wrong room password", nil)
		return
	}
	r.AddPlayer(s)
	s.RoomID = r.ID
	snap := r.Snapshot()
	peers := h.roomSessionsLocked(r, s.UID)
	h.mu.Unlock()

	h.sendEnv(s, OpRoomSnapshot, env.Seq, ErrCodeOK, "joined", snap)
	h.broadcastEnv(peers, OpPlayerJoined, 0, ErrCodeOK, "player_joined", map[string]any{
		"room_id": r.ID,
		"player": PlayerSnapshot{
			UID:      s.UID,
			Nickname: s.Nickname,
			Level:    s.Level,
			Ready:    false,
			IsHost:   false,
			JoinedAt: time.Now().Unix(),
		},
	})
}

func (h *Hub) handleLeaveRoom(s *Session, env *Envelope) {
	h.mu.Lock()
	roomID := s.RoomID
	h.mu.Unlock()
	if roomID == "" {
		h.sendEnv(s, OpError, env.Seq, ErrCodeNotInRoom, "not in a room", nil)
		return
	}
	h.leaveRoomByID(s, roomID)
	h.sendEnv(s, OpLeaveRoom, env.Seq, ErrCodeOK, "left", map[string]string{"room_id": roomID})
}

func (h *Hub) leaveRoomByID(s *Session, roomID string) {
	h.mu.Lock()
	r, ok := h.rooms[roomID]
	if !ok {
		if s.RoomID == roomID {
			s.RoomID = ""
		}
		h.mu.Unlock()
		return
	}
	removed, newHost, empty := r.RemovePlayer(s.UID)
	if s.RoomID == roomID {
		s.RoomID = ""
	}
	if empty {
		delete(h.rooms, roomID)
		h.mu.Unlock()
		return
	}
	peers := h.roomSessionsLocked(r, "")
	h.mu.Unlock()

	if removed {
		h.broadcastEnv(peers, OpPlayerLeft, 0, ErrCodeOK, "player_left", map[string]string{
			"room_id": roomID,
			"uid":     s.UID,
		})
	}
	if newHost != "" {
		h.broadcastEnv(peers, OpHostMigrated, 0, ErrCodeOK, "host_migrated", map[string]string{
			"room_id":      roomID,
			"new_host_uid": newHost,
		})
	}
}

func (h *Hub) handleSetReady(s *Session, env *Envelope) {
	var p SetReadyPayload
	if err := json.Unmarshal(env.Data, &p); err != nil {
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "invalid ready payload", nil)
		return
	}
	h.mu.Lock()
	r := h.rooms[s.RoomID]
	if r == nil || r.Players[s.UID] == nil {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeNotInRoom, "not in a room", nil)
		return
	}
	r.Players[s.UID].Ready = p.Ready
	peers := h.roomSessionsLocked(r, "")
	h.mu.Unlock()

	h.broadcastEnv(peers, OpPlayerReadyChanged, env.Seq, ErrCodeOK, "ready_changed", map[string]any{
		"room_id": r.ID,
		"uid":     s.UID,
		"ready":   p.Ready,
	})
}

func (h *Hub) handleSetRoomProps(s *Session, env *Envelope) {
	var p SetPropsPayload
	if err := json.Unmarshal(env.Data, &p); err != nil {
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "invalid props payload", nil)
		return
	}
	h.mu.Lock()
	r := h.rooms[s.RoomID]
	if r == nil {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeNotInRoom, "not in a room", nil)
		return
	}
	if r.HostUID != s.UID {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeNotHost, "only host can modify room properties", nil)
		return
	}
	for k, v := range p.Properties {
		if v == "" {
			delete(r.Properties, k)
		} else {
			r.Properties[k] = v
		}
	}
	snap := r.Snapshot()
	peers := h.roomSessionsLocked(r, "")
	h.mu.Unlock()
	h.broadcastEnv(peers, OpRoomSnapshot, env.Seq, ErrCodeOK, "room_updated", snap)
}

func (h *Hub) handleSetPlayerProps(s *Session, env *Envelope) {
	var p SetPropsPayload
	if err := json.Unmarshal(env.Data, &p); err != nil {
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "invalid props payload", nil)
		return
	}
	h.mu.Lock()
	r := h.rooms[s.RoomID]
	if r == nil || r.Players[s.UID] == nil {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeNotInRoom, "not in a room", nil)
		return
	}
	for k, v := range p.Properties {
		if v == "" {
			delete(r.Players[s.UID].Properties, k)
		} else {
			r.Players[s.UID].Properties[k] = v
		}
	}
	snap := r.Snapshot()
	peers := h.roomSessionsLocked(r, "")
	h.mu.Unlock()
	h.broadcastEnv(peers, OpRoomSnapshot, env.Seq, ErrCodeOK, "player_updated", snap)
}

func (h *Hub) handleStartGame(s *Session, env *Envelope) {
	h.mu.Lock()
	r := h.rooms[s.RoomID]
	if r == nil {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeNotInRoom, "not in a room", nil)
		return
	}
	if r.HostUID != s.UID {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeNotHost, "only host can start game", nil)
		return
	}
	r.State = "playing"
	snap := r.Snapshot()
	peers := h.roomSessionsLocked(r, "")
	h.mu.Unlock()
	h.broadcastEnv(peers, OpGameStarted, env.Seq, ErrCodeOK, "game_started", snap)
}

func (h *Hub) handleKickPlayer(s *Session, env *Envelope) {
	var p TargetUIDPayload
	if err := json.Unmarshal(env.Data, &p); err != nil || p.TargetUID == "" {
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "target_uid required", nil)
		return
	}
	h.mu.Lock()
	r := h.rooms[s.RoomID]
	if r == nil {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeNotInRoom, "not in a room", nil)
		return
	}
	if r.HostUID != s.UID {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeNotHost, "only host can kick players", nil)
		return
	}
	tp := r.Players[p.TargetUID]
	if tp == nil {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "target player not in room", nil)
		return
	}
	targetSession := tp.Session
	roomID := r.ID
	h.mu.Unlock()

	h.leaveRoomByID(targetSession, roomID)
	h.sendEnv(targetSession, OpLeaveRoom, 0, ErrCodeOK, "kicked_by_host", map[string]string{"room_id": roomID})
}

func (h *Hub) handleTransferHost(s *Session, env *Envelope) {
	var p TargetUIDPayload
	if err := json.Unmarshal(env.Data, &p); err != nil || p.TargetUID == "" {
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "target_uid required", nil)
		return
	}
	h.mu.Lock()
	r := h.rooms[s.RoomID]
	if r == nil {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeNotInRoom, "not in a room", nil)
		return
	}
	if r.HostUID != s.UID {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeNotHost, "only host can transfer host", nil)
		return
	}
	if r.Players[p.TargetUID] == nil {
		h.mu.Unlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "target player not in room", nil)
		return
	}
	r.HostUID = p.TargetUID
	roomID := r.ID
	peers := h.roomSessionsLocked(r, "")
	h.mu.Unlock()

	h.broadcastEnv(peers, OpHostMigrated, env.Seq, ErrCodeOK, "host_migrated", map[string]string{
		"room_id":      roomID,
		"new_host_uid": p.TargetUID,
	})
}

func (h *Hub) handleMatchmakeJoin(s *Session, env *Envelope) {
	var p MatchmakeJoinPayload
	_ = json.Unmarshal(env.Data, &p)
	mode := defaultStr(p.Mode, "default")
	maxP := p.MaxPlayers
	if maxP < 2 {
		maxP = 2
	}
	group := h.mm.Enqueue(s, mode, maxP)
	if len(group) == 0 {
		h.sendEnv(s, OpMatchmakeJoin, env.Seq, ErrCodeOK, "queued", map[string]any{"mode": mode, "max_players": maxP})
		return
	}

	h.mu.Lock()
	roomID := "mm_" + security.RandomHex(6)
	r := &Room{
		ID:         roomID,
		GameID:     s.GameID,
		Name:       "Match " + mode,
		Mode:       mode,
		MaxPlayers: maxP,
		IsPublic:   false,
		State:      "waiting",
		Properties: map[string]string{"matchmade": "1"},
		CreatedAt:  time.Now().Unix(),
		Players:    make(map[string]*RoomPlayer),
	}
	for _, member := range group {
		if member.RoomID != "" {
			continue
		}
		r.AddPlayer(member)
		member.RoomID = roomID
	}
	h.rooms[roomID] = r
	snap := r.Snapshot()
	peers := h.roomSessionsLocked(r, "")
	h.mu.Unlock()

	h.broadcastEnv(peers, OpMatchmakeFound, 0, ErrCodeOK, "match_found", snap)
}

func (h *Hub) handleRelay(s *Session, env *Envelope) {
	if len(env.Data) > h.cfg.MaxRelayPayloadBytes {
		h.sendEnv(s, OpError, env.Seq, ErrCodePayloadTooBig, "relay payload too large", nil)
		return
	}
	var p RelayPayload
	if err := json.Unmarshal(env.Data, &p); err != nil {
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "invalid relay payload", nil)
		return
	}
	p.FromUID = s.UID
	target := defaultStr(p.Target, RelayTargetAll)

	h.mu.RLock()
	r := h.rooms[s.RoomID]
	if r == nil {
		h.mu.RUnlock()
		h.sendEnv(s, OpError, env.Seq, ErrCodeNotInRoom, "not in a room", nil)
		return
	}
	var dest []*Session
	switch target {
	case RelayTargetHost:
		if hp := r.Players[r.HostUID]; hp != nil {
			dest = append(dest, hp.Session)
		}
	case RelayTargetTargets:
		for _, tid := range p.TargetUID {
			if tp := r.Players[tid]; tp != nil {
				dest = append(dest, tp.Session)
			}
		}
	default:
		dest = h.roomSessionsLocked(r, s.UID)
	}
	h.mu.RUnlock()

	h.broadcastEnv(dest, OpRelayData, env.Seq, ErrCodeOK, "", p)
}

// RelayFromKCP forwards a raw relay envelope originating from an authenticated KCP stream.
func (h *Hub) RelayFromKCP(uid, roomID string, env *Envelope) {
	h.mu.RLock()
	s := h.sessions[uid]
	h.mu.RUnlock()
	if s == nil || s.RoomID != roomID {
		return
	}
	h.handleRelay(s, env)
}

func (h *Hub) handleKCPTicket(s *Session, env *Envelope) {
	if h.cfg.KCPAddr == "" {
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "KCP channel is not enabled on this server", nil)
		return
	}
	if s.RoomID == "" {
		h.sendEnv(s, OpError, env.Seq, ErrCodeNotInRoom, "join a room before requesting KCP ticket", nil)
		return
	}
	exp := time.Now().Add(5 * time.Minute).Unix()
	payload := fmt.Sprintf("%s:%s:%s:%d", s.UID, s.GameID, s.RoomID, exp)
	sig := security.SignTicket(h.cfg.KCPTicketSecret, payload)
	h.sendEnv(s, OpKCPTicket, env.Seq, ErrCodeOK, "ok", map[string]any{
		"addr":       h.cfg.PublicKCPAddr,
		"room_id":    s.RoomID,
		"uid":        s.UID,
		"expires_at": exp,
		"ticket":     payload + ":" + sig,
	})
}

func (h *Hub) handleServerRPC(ctx context.Context, s *Session, env *Envelope) {
	if h.rpc == nil {
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "server rpc unavailable", nil)
		return
	}
	var req struct {
		Action  string          `json:"action"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(env.Data, &req); err != nil || req.Action == "" {
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "action required", nil)
		return
	}
	res, found, err := h.rpc.Execute(ctx, req.Action, s.UID, s.GameID, req.Payload)
	if !found {
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, "unknown action", nil)
		return
	}
	if err != nil {
		h.sendEnv(s, OpError, env.Seq, ErrCodeBadRequest, err.Error(), nil)
		return
	}
	h.sendEnv(s, OpServerRPCResp, env.Seq, ErrCodeOK, "ok", res)
}

func (h *Hub) roomSessionsLocked(r *Room, excludeUID string) []*Session {
	out := make([]*Session, 0, len(r.Players))
	for _, p := range r.Players {
		if p.Session.UID == excludeUID {
			continue
		}
		out = append(out, p.Session)
	}
	return out
}

func (h *Hub) sendEnv(s *Session, op int, seq uint64, code int, msg string, data any) {
	var rawData json.RawMessage
	if data != nil {
		b, err := json.Marshal(data)
		if err == nil {
			rawData = b
		}
	}
	raw, err := h.codec.Encode(&Envelope{
		Op:   op,
		Seq:  seq,
		Ts:   time.Now().UnixMilli(),
		Code: code,
		Msg:  msg,
		Data: rawData,
	})
	if err == nil {
		s.SendRaw(raw)
	}
}

func (h *Hub) broadcastEnv(sessions []*Session, op int, seq uint64, code int, msg string, data any) {
	var rawData json.RawMessage
	if data != nil {
		b, err := json.Marshal(data)
		if err == nil {
			rawData = b
		}
	}
	raw, err := h.codec.Encode(&Envelope{
		Op:   op,
		Seq:  seq,
		Ts:   time.Now().UnixMilli(),
		Code: code,
		Msg:  msg,
		Data: rawData,
	})
	if err != nil {
		return
	}
	for _, s := range sessions {
		s.SendRaw(raw)
	}
}

func defaultStr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return strings.TrimSpace(s)
}
