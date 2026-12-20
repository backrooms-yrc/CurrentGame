package multiplayer

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/backrooms-yrc/CurrentGame/server/internal/security"
	kcp "github.com/xtaci/kcp-go/v5"
)

// KCPServer provides an optional UDP/KCP low-latency relay channel bound via WS OP_KCP_TICKET.
type KCPServer struct {
	hub  *Hub
	addr string
}

func NewKCPServer(hub *Hub, addr string) *KCPServer {
	return &KCPServer{hub: hub, addr: addr}
}

func (s *KCPServer) ListenAndServe(ctx context.Context) error {
	if s.addr == "" {
		return nil
	}
	ln, err := kcp.ListenWithOptions(s.addr, nil, 0, 0)
	if err != nil {
		return err
	}
	defer ln.Close()
	slog.Info("kcp relay listening", "addr", s.addr)

	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	for {
		conn, err := ln.AcceptKCP()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			continue
		}
		conn.SetNoDelay(1, 10, 2, 1)
		conn.SetWindowSize(128, 128)
		go s.handleConn(ctx, conn)
	}
}

func (s *KCPServer) handleConn(ctx context.Context, conn *kcp.UDPSession) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	first, err := readLengthPrefixed(conn, 8192)
	if err != nil {
		return
	}
	var authFrame struct {
		Ticket string `json:"ticket"`
	}
	if err := json.Unmarshal(first, &authFrame); err != nil {
		return
	}
	uid, roomID, ok := verifyKCPTicket(s.hub.cfg.KCPTicketSecret, authFrame.Ticket, time.Now().Unix())
	if !ok {
		return
	}

	maxFrame := s.hub.cfg.MaxRelayPayloadBytes + 4096
	for {
		if ctx.Err() != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		frame, err := readLengthPrefixed(conn, maxFrame)
		if err != nil {
			return
		}
		env, err := s.hub.codec.Decode(frame)
		if err != nil || env.Op != OpRelayData {
			continue
		}
		s.hub.RelayFromKCP(uid, roomID, env)
	}
}

func verifyKCPTicket(secret, ticket string, now int64) (uid, roomID string, ok bool) {
	parts := strings.Split(ticket, ":")
	if len(parts) != 5 {
		return "", "", false
	}
	payload := strings.Join(parts[:4], ":")
	if !security.VerifyTicket(secret, payload, parts[4]) {
		return "", "", false
	}
	exp, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil || exp < now {
		return "", "", false
	}
	return parts[0], parts[2], true
}

func readLengthPrefixed(r io.Reader, maxLen int) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint32(hdr[:]))
	if n <= 0 || n > maxLen {
		return nil, io.ErrShortBuffer
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}
