package multiplayer

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/backrooms-yrc/CurrentGame/server/internal/auth"
	"github.com/backrooms-yrc/CurrentGame/server/internal/security"
	"github.com/gorilla/websocket"
)

// WSServer handles WebSocket upgrades, auth handshakes, heartbeats, and message dispatch.
type WSServer struct {
	hub      *Hub
	upgrader websocket.Upgrader
}

func NewWSServer(hub *Hub) *WSServer {
	return &WSServer{
		hub: hub,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin: func(r *http.Request) bool {
				return true // Origin validated by game token + HMAC/TLS
			},
		},
	}
}

func (ws *WSServer) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/ws", ws.handleWS)
}

func (ws *WSServer) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := ws.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	maxMsg := int64(ws.hub.cfg.MaxRelayPayloadBytes + 8192)
	conn.SetReadLimit(maxMsg)

	// Mandatory handshake: client must send OP_AUTH within AuthHandshakeTimeout.
	_ = conn.SetReadDeadline(time.Now().Add(ws.hub.cfg.AuthHandshakeTimeout))
	_, firstRaw, err := conn.ReadMessage()
	if err != nil {
		ws.writeImmediateError(conn, 0, ErrCodeUnauthorized, "auth handshake timeout")
		return
	}
	authEnv, err := ws.hub.codec.Decode(firstRaw)
	if err != nil || authEnv.Op != OpAuth {
		ws.writeImmediateError(conn, 0, ErrCodeUnauthorized, "first frame must be OP_AUTH")
		return
	}
	var ap AuthPayload
	if err := json.Unmarshal(authEnv.Data, &ap); err != nil || ap.Token == "" {
		ws.writeImmediateError(conn, authEnv.Seq, ErrCodeUnauthorized, "token required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	ip := auth.ClientIP(r)
	info, err := ws.hub.verifier.Verify(ctx, ap.Token, ap.GameID, ip)
	cancel()
	if err != nil {
		slog.Warn("ws auth introspect error", "err", err)
		ws.writeImmediateError(conn, authEnv.Seq, ErrCodeUnauthorized, "auth service unavailable")
		return
	}
	if !info.Active {
		code := ErrCodeUnauthorized
		if strings.HasPrefix(info.Reason, "banned") {
			code = ErrCodeBanned
		}
		ws.writeImmediateError(conn, authEnv.Seq, code, info.Reason)
		return
	}

	sess := &Session{
		ID:       "ses_" + security.RandomHex(8),
		UID:      info.UID,
		GameID:   info.GameID,
		Nickname: info.Nickname,
		Level:    info.Level,
		IP:       ip,
		sendCh:   make(chan []byte, 128),
	}
	sess.onClose = func() {
		_ = conn.Close()
	}
	sess.lastSeen.Store(time.Now().Unix())

	if !ws.hub.RegisterSession(sess) {
		ws.writeImmediateError(conn, authEnv.Seq, ErrCodeServerFull, "server connection limit reached")
		return
	}
	defer ws.hub.UnregisterSession(sess)

	// Send OP_AUTH success ack.
	ws.hub.sendEnv(sess, OpAuth, authEnv.Seq, ErrCodeOK, "authenticated", map[string]any{
		"uid":                sess.UID,
		"game_id":            sess.GameID,
		"nickname":           sess.Nickname,
		"heartbeat_interval": 10,
	})

	// Dedicated writer goroutine ensures serialized writes and bounded backpressure.
	done := make(chan struct{})
	quitCh := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case data := <-sess.sendCh:
				if data == nil {
					_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
					_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "kicked"))
					sess.Close()
					return
				}
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
					sess.Close()
					return
				}
			case <-quitCh:
				return
			case <-r.Context().Done():
				return
			}
		}
	}()

	// Reader loop enforcing heartbeat timeout.
	hbTimeout := ws.hub.cfg.HeartbeatTimeout
	if hbTimeout <= 0 {
		hbTimeout = 30 * time.Second
	}
	for {
		_ = conn.SetReadDeadline(time.Now().Add(hbTimeout))
		_, raw, err := conn.ReadMessage()
		if err != nil {
			break
		}
		env, err := ws.hub.codec.Decode(raw)
		if err != nil {
			ws.hub.sendEnv(sess, OpError, 0, ErrCodeBadRequest, "invalid frame", nil)
			continue
		}
		ws.hub.HandleEnvelope(r.Context(), sess, env)
	}
	close(quitCh)
	sess.Close()
	<-done
}

func (ws *WSServer) writeImmediateError(conn *websocket.Conn, seq uint64, code int, msg string) {
	raw, err := ws.hub.codec.Encode(&Envelope{
		Op:   OpError,
		Seq:  seq,
		Ts:   time.Now().UnixMilli(),
		Code: code,
		Msg:  msg,
	})
	if err == nil {
		_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
		_ = conn.WriteMessage(websocket.TextMessage, raw)
	}
}
