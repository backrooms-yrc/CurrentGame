package multiplayer

import "encoding/json"

// OpCode defines the wire message operations for CurrentGame self-hosted multiplayer.
const (
	// Session & Heartbeat
	OpAuth      = 1
	OpPing      = 2
	OpPong      = 3
	OpForceKick = 4

	// Lobby & Room management
	OpListRooms      = 10
	OpRoomList       = 11
	OpCreateRoom     = 12
	OpJoinRoom       = 13
	OpLeaveRoom      = 14
	OpSetReady       = 15
	OpSetRoomProps   = 16
	OpSetPlayerProps = 17
	OpStartGame      = 18
	OpKickPlayer     = 19
	OpTransferHost   = 20

	// Matchmaking & KCP real-time channel
	OpMatchmakeJoin   = 21
	OpMatchmakeCancel = 22
	OpMatchmakeFound  = 23
	OpKCPTicket       = 24

	// Data relay
	OpRelayData = 30

	// Optional server validation RPC over WS
	OpServerRPC     = 40
	OpServerRPCResp = 41

	// Server push events
	OpRoomSnapshot       = 50
	OpPlayerJoined       = 51
	OpPlayerLeft         = 52
	OpPlayerReadyChanged = 53
	OpHostMigrated       = 54
	OpRoomClosed         = 55
	OpGameStarted        = 56

	OpError = 99
)

// Protocol error codes.
const (
	ErrCodeOK            = 0
	ErrCodeUnauthorized  = 2001
	ErrCodeBadRequest    = 2002
	ErrCodeRoomNotFound  = 2003
	ErrCodeRoomFull      = 2004
	ErrCodeWrongPassword = 2005
	ErrCodeNotHost       = 2006
	ErrCodeAlreadyInRoom = 2007
	ErrCodeNotInRoom     = 2008
	ErrCodePayloadTooBig = 2009
	ErrCodeRateLimited   = 2010
	ErrCodeGameStarted   = 2011
	ErrCodeDuplicateLogin = 2012
	ErrCodeBanned        = 2013
	ErrCodeServerFull    = 2014
)

// Envelope is the unified transport frame across WebSocket and KCP.
type Envelope struct {
	Op   int             `json:"op"`
	Seq  uint64          `json:"seq,omitempty"`
	Ts   int64           `json:"ts,omitempty"`
	Code int             `json:"code,omitempty"`
	Msg  string          `json:"msg,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

// Relay target modes.
const (
	RelayTargetAll     = "all"
	RelayTargetTargets = "targets"
	RelayTargetHost    = "host"
)

type AuthPayload struct {
	Token  string `json:"token"`
	GameID string `json:"game_id"`
}

type ListRoomsPayload struct {
	GameID string `json:"game_id,omitempty"`
	Mode   string `json:"mode,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type CreateRoomPayload struct {
	Name       string            `json:"name"`
	Mode       string            `json:"mode,omitempty"`
	MaxPlayers int               `json:"max_players,omitempty"`
	IsPublic   *bool             `json:"is_public,omitempty"`
	Password   string            `json:"password,omitempty"`
	Properties map[string]string `json:"properties,omitempty"`
}

type JoinRoomPayload struct {
	RoomID   string `json:"room_id"`
	Password string `json:"password,omitempty"`
}

type SetReadyPayload struct {
	Ready bool `json:"ready"`
}

type SetPropsPayload struct {
	Properties map[string]string `json:"properties"`
}

type TargetUIDPayload struct {
	TargetUID string `json:"target_uid"`
}

type MatchmakeJoinPayload struct {
	Mode       string `json:"mode,omitempty"`
	MaxPlayers int    `json:"max_players,omitempty"`
}

type RelayPayload struct {
	Target    string          `json:"target,omitempty"` // all | targets | host
	TargetUID []string        `json:"target_uids,omitempty"`
	Channel   string          `json:"channel,omitempty"`
	Reliable  bool            `json:"reliable,omitempty"`
	FromUID   string          `json:"from_uid,omitempty"`
	Body      json.RawMessage `json:"body"`
}

type PlayerSnapshot struct {
	UID        string            `json:"uid"`
	Nickname   string            `json:"nickname"`
	Level      int               `json:"level"`
	Ready      bool              `json:"ready"`
	IsHost     bool              `json:"is_host"`
	JoinedAt   int64             `json:"joined_at"`
	Properties map[string]string `json:"properties,omitempty"`
}

type RoomSummary struct {
	RoomID      string            `json:"room_id"`
	GameID      string            `json:"game_id"`
	Name        string            `json:"name"`
	Mode        string            `json:"mode"`
	HostUID     string            `json:"host_uid"`
	PlayerCount int               `json:"player_count"`
	MaxPlayers  int               `json:"max_players"`
	HasPassword bool              `json:"has_password"`
	IsPublic    bool              `json:"is_public"`
	State       string            `json:"state"` // waiting | playing
	Properties  map[string]string `json:"properties,omitempty"`
}

type RoomSnapshot struct {
	RoomSummary
	Players []PlayerSnapshot `json:"players"`
}
