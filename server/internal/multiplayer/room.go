package multiplayer

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"time"
)

type RoomPlayer struct {
	Session    *Session
	Ready      bool
	JoinedAt   int64
	Properties map[string]string
}

type Room struct {
	ID           string
	GameID       string
	Name         string
	Mode         string
	HostUID      string
	MaxPlayers   int
	IsPublic     bool
	PasswordHash string
	State        string // waiting | playing
	Properties   map[string]string
	CreatedAt    int64

	// Ordered player list preserves deterministic host migration order.
	Order   []string
	Players map[string]*RoomPlayer
}

func hashRoomPassword(password string) string {
	if password == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("cg-room-pw:" + password))
	return hex.EncodeToString(sum[:])
}

func (r *Room) CheckPassword(password string) bool {
	if r.PasswordHash == "" {
		return true
	}
	actual := hashRoomPassword(password)
	return subtle.ConstantTimeCompare([]byte(actual), []byte(r.PasswordHash)) == 1
}

func (r *Room) AddPlayer(s *Session) {
	if r.Players == nil {
		r.Players = make(map[string]*RoomPlayer)
	}
	if _, exists := r.Players[s.UID]; exists {
		return
	}
	r.Players[s.UID] = &RoomPlayer{
		Session:    s,
		Ready:      false,
		JoinedAt:   time.Now().Unix(),
		Properties: make(map[string]string),
	}
	r.Order = append(r.Order, s.UID)
	if r.HostUID == "" {
		r.HostUID = s.UID
	}
}

// RemovePlayer removes uid from the room and migrates host if needed.
// Returns (removed, newHostUID, roomEmpty).
func (r *Room) RemovePlayer(uid string) (bool, string, bool) {
	if _, exists := r.Players[uid]; !exists {
		return false, "", len(r.Players) == 0
	}
	delete(r.Players, uid)
	newOrder := make([]string, 0, len(r.Order))
	for _, id := range r.Order {
		if id != uid {
			newOrder = append(newOrder, id)
		}
	}
	r.Order = newOrder
	if len(r.Players) == 0 {
		r.HostUID = ""
		return true, "", true
	}
	if r.HostUID == uid {
		r.HostUID = r.Order[0]
		return true, r.HostUID, false
	}
	return true, "", false
}

func (r *Room) Summary() RoomSummary {
	props := make(map[string]string, len(r.Properties))
	for k, v := range r.Properties {
		props[k] = v
	}
	return RoomSummary{
		RoomID:      r.ID,
		GameID:      r.GameID,
		Name:        r.Name,
		Mode:        r.Mode,
		HostUID:     r.HostUID,
		PlayerCount: len(r.Players),
		MaxPlayers:  r.MaxPlayers,
		HasPassword: r.PasswordHash != "",
		IsPublic:    r.IsPublic,
		State:       r.State,
		Properties:  props,
	}
}

func (r *Room) Snapshot() RoomSnapshot {
	players := make([]PlayerSnapshot, 0, len(r.Order))
	for _, uid := range r.Order {
		p := r.Players[uid]
		if p == nil {
			continue
		}
		pProps := make(map[string]string, len(p.Properties))
		for k, v := range p.Properties {
			pProps[k] = v
		}
		players = append(players, PlayerSnapshot{
			UID:        p.Session.UID,
			Nickname:   p.Session.Nickname,
			Level:      p.Session.Level,
			Ready:      p.Ready,
			IsHost:     p.Session.UID == r.HostUID,
			JoinedAt:   p.JoinedAt,
			Properties: pProps,
		})
	}
	return RoomSnapshot{
		RoomSummary: r.Summary(),
		Players:     players,
	}
}
