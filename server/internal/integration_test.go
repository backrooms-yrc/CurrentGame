package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/backrooms-yrc/CurrentGame/server/internal/auth"
	"github.com/backrooms-yrc/CurrentGame/server/internal/config"
	"github.com/backrooms-yrc/CurrentGame/server/internal/multiplayer"
	"github.com/backrooms-yrc/CurrentGame/server/internal/photon"
	"github.com/backrooms-yrc/CurrentGame/server/internal/security"
	"github.com/backrooms-yrc/CurrentGame/server/internal/storage"
	"github.com/gorilla/websocket"
)

type testEnv struct {
	srv     *httptest.Server
	cfg     *config.Config
	db      *storage.DB
	authSvc *auth.Service
	hub     *multiplayer.Hub
}

func newTestEnv(t *testing.T, entitlementMode string) *testEnv {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	cfg := &config.Config{
		JWTSecret:            "test-jwt-secret-0123456789abcdef",
		InternalKey:          "test-internal-key",
		AdminKey:             "test-admin-key",
		HMACMode:             "strict",
		AccessTTL:            2 * time.Hour,
		RefreshTTL:           24 * time.Hour,
		PublicWSURL:          "ws://127.0.0.1/v1/ws",
		MaxWSConnections:     100,
		MaxRoomPlayers:       8,
		MaxRelayPayloadBytes: 64 * 1024,
		HeartbeatTimeout:     10 * time.Second,
		AuthHandshakeTimeout: 3 * time.Second,
		KCPTicketSecret:      "test-kcp-secret",
	}

	if err := db.UpsertGame(context.Background(), &storage.Game{
		GameID:          "demo_game",
		Name:            "Demo Game",
		AppSecret:       "demo_secret_key",
		EntitlementMode: entitlementMode,
		Status:          "active",
	}); err != nil {
		t.Fatalf("seed game: %v", err)
	}

	authSvc := auth.NewService(cfg, db)
	verifier := &multiplayer.DirectIntrospectVerifier{Svc: authSvc}
	hub := multiplayer.NewHub(cfg, verifier, authSvc.RPC())
	authSvc.SetKickFunc(hub.ForceKickByUID)

	mux := http.NewServeMux()
	auth.NewHandler(authSvc).RegisterRoutes(mux)
	photon.NewHandler(cfg, authSvc).RegisterRoutes(mux)
	multiplayer.NewWSServer(hub).RegisterRoutes(mux)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &testEnv{srv: srv, cfg: cfg, db: db, authSvc: authSvc, hub: hub}
}

func (e *testEnv) signedPost(t *testing.T, path string, payload any, bearer, nonceOverride string) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := nonceOverride
	if nonce == "" {
		nonce = "n_" + security.RandomHex(8)
	}
	sig := security.ComputeSignature("demo_secret_key", http.MethodPost, path, ts, nonce, raw)
	req.Header.Set(security.HeaderGameID, "demo_game")
	req.Header.Set(security.HeaderTimestamp, ts)
	req.Header.Set(security.HeaderNonce, nonce)
	req.Header.Set(security.HeaderSignature, sig)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("http post %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	return resp.StatusCode, out
}

func (e *testEnv) registerUser(t *testing.T, username string) (uid, access, refresh string) {
	t.Helper()
	code, resp := e.signedPost(t, "/v1/auth/register", map[string]string{
		"game_id":  "demo_game",
		"username": username,
		"password": "Password123!",
		"nickname": "Nick_" + username,
	}, "", "")
	if code != http.StatusCreated {
		t.Fatalf("register failed: %d %+v", code, resp)
	}
	data := resp["data"].(map[string]any)
	return data["uid"].(string), data["access_token"].(string), data["refresh_token"].(string)
}

func (e *testEnv) dialWS(t *testing.T) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(e.srv.URL, "http") + "/v1/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func sendWS(t *testing.T, conn *websocket.Conn, op int, seq uint64, data any) {
	t.Helper()
	rawData, _ := json.Marshal(data)
	env := multiplayer.Envelope{Op: op, Seq: seq, Data: rawData}
	b, _ := json.Marshal(env)
	if err := conn.WriteMessage(websocket.TextMessage, b); err != nil {
		t.Fatalf("ws write: %v", err)
	}
}

func readWS(t *testing.T, conn *websocket.Conn) multiplayer.Envelope {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, b, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ws read: %v", err)
	}
	var env multiplayer.Envelope
	if err := json.Unmarshal(b, &env); err != nil {
		t.Fatalf("ws unmarshal: %v", err)
	}
	return env
}

func TestAuthHMACRefreshRevokeAndRPC(t *testing.T) {
	env := newTestEnv(t, "open")

	// Replay detection
	nonce := "fixed_nonce_123456"
	code, _ := env.signedPost(t, "/v1/auth/login/guest", map[string]string{
		"game_id": "demo_game", "device_id": "dev_replay_01",
	}, "", nonce)
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d", code)
	}
	code, resp := env.signedPost(t, "/v1/auth/login/guest", map[string]string{
		"game_id": "demo_game", "device_id": "dev_replay_01",
	}, "", nonce)
	if code != http.StatusUnauthorized || int(resp["code"].(float64)) != auth.CodeReplayDetected {
		t.Fatalf("expected replay rejection, got %d %+v", code, resp)
	}

	// Register + refresh rotation + reuse detection
	uid, atk, rft := env.registerUser(t, "alice")
	if uid == "" || atk == "" || rft == "" {
		t.Fatal("empty tokens")
	}
	code, refResp := env.signedPost(t, "/v1/auth/token/refresh", map[string]string{
		"refresh_token": rft,
	}, "", "")
	if code != http.StatusOK {
		t.Fatalf("refresh failed: %d %+v", code, refResp)
	}
	newRft := refResp["data"].(map[string]any)["refresh_token"].(string)
	// Reuse old refresh token must fail
	if code, _ := env.signedPost(t, "/v1/auth/token/refresh", map[string]string{
		"refresh_token": rft,
	}, "", ""); code != http.StatusUnauthorized {
		t.Fatalf("expected reuse rejection 401, got %d", code)
	}
	// Family revoked: newRft must also fail
	if code, _ := env.signedPost(t, "/v1/auth/token/refresh", map[string]string{
		"refresh_token": newRft,
	}, "", ""); code != http.StatusUnauthorized {
		t.Fatalf("expected revoked family 401, got %d", code)
	}

	// Anti-cheat RPC
	code, rpcResp := env.signedPost(t, "/v1/rpc/validate", map[string]any{
		"action": "damage_check",
		"payload": map[string]any{
			"base_damage": 50,
			"multiplier":  2,
			"claimed":     999,
		},
	}, atk, "")
	if code != http.StatusOK {
		t.Fatalf("rpc failed: %d %+v", code, rpcResp)
	}
	if valid := rpcResp["data"].(map[string]any)["valid"].(bool); valid {
		t.Fatal("expected exaggerated damage to be rejected")
	}

	// Revoke access token immediately
	env.signedPost(t, "/v1/auth/token/revoke", map[string]string{"access_token": atk}, atk, "")
	if res := env.authSvc.IntrospectToken(context.Background(), atk, "demo_game", ""); res.Active {
		t.Fatal("expected revoked access token to be inactive")
	}
}

func TestEntitlementAndPhotonFlow(t *testing.T) {
	env := newTestEnv(t, "license_required")
	uid, atk, _ := env.registerUser(t, "bob")

	// Before granting entitlement, introspect and Custom Auth must fail.
	if res := env.authSvc.IntrospectToken(context.Background(), atk, "demo_game", ""); res.Active {
		t.Fatal("expected unlicensed user to be denied")
	}
	// Grant entitlement
	if err := env.db.UpsertEntitlement(context.Background(), &storage.Entitlement{
		UID: uid, GameID: "demo_game", Status: "active", LicenseType: "steam_like",
	}); err != nil {
		t.Fatalf("grant entitlement: %v", err)
	}

	// Upsert Photon config
	if _, err := env.db.UpsertPhotonConfig(context.Background(), &storage.PhotonConfig{
		GameID: "demo_game", Channel: "default", RolloutPercent: 100,
		ProviderDefault: "photon", AppID: "photon-test-app-id",
		AppVersion: "1.0", Region: "asia", AuthType: "custom",
		WebhookSecret: "wh-secret-1", Enabled: true, Priority: 10,
	}); err != nil {
		t.Fatalf("upsert photon config: %v", err)
	}

	// Fetch multiplayer config
	req, _ := http.NewRequest(http.MethodGet, env.srv.URL+"/v1/multiplayer/config?game_id=demo_game&version=1.0", nil)
	req.Header.Set("Authorization", "Bearer "+atk)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("get config: %v", err)
	}
	defer resp.Body.Close()
	var cfgBody map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&cfgBody)
	data := cfgBody["data"].(map[string]any)
	if data["provider_default"].(string) != "photon" {
		t.Fatalf("expected photon default, got %+v", data)
	}

	// Photon Custom Auth success
	caResp, err := http.Get(env.srv.URL + "/v1/photon/custom-auth?game_id=demo_game&token=" + atk)
	if err != nil {
		t.Fatalf("custom auth: %v", err)
	}
	defer caResp.Body.Close()
	var caBody map[string]any
	_ = json.NewDecoder(caResp.Body).Decode(&caBody)
	if int(caBody["ResultCode"].(float64)) != 1 || caBody["UserId"].(string) != uid {
		t.Fatalf("unexpected custom auth result: %+v", caBody)
	}

	// Photon Webhook with secret
	whReq, _ := http.NewRequest(http.MethodPost, env.srv.URL+"/v1/photon/webhook/path-close",
		bytes.NewBufferString(`{"GameId":"demo_game","AppId":"photon-test-app-id","UserId":"`+uid+`"}`))
	whReq.Header.Set("Content-Type", "application/json")
	whReq.Header.Set("X-CG-Photon-Secret", "wh-secret-1")
	whResp, err := http.DefaultClient.Do(whReq)
	if err != nil {
		t.Fatalf("webhook: %v", err)
	}
	defer whResp.Body.Close()
	if whResp.StatusCode != http.StatusOK {
		t.Fatalf("expected webhook 200, got %d", whResp.StatusCode)
	}
}

func TestMultiplayerRoomsRelayHostMigrationAndForceKick(t *testing.T) {
	env := newTestEnv(t, "open")
	uidA, atkA, _ := env.registerUser(t, "hostA")
	uidB, atkB, _ := env.registerUser(t, "peerB")

	// Reject forged token
	badConn := env.dialWS(t)
	sendWS(t, badConn, multiplayer.OpAuth, 1, multiplayer.AuthPayload{Token: "forged.jwt.token", GameID: "demo_game"})
	errEnv := readWS(t, badConn)
	if errEnv.Op != multiplayer.OpError || errEnv.Code != multiplayer.ErrCodeUnauthorized {
		t.Fatalf("expected forged token error, got %+v", errEnv)
	}

	// Auth A & B
	cA := env.dialWS(t)
	sendWS(t, cA, multiplayer.OpAuth, 1, multiplayer.AuthPayload{Token: atkA, GameID: "demo_game"})
	if ack := readWS(t, cA); ack.Op != multiplayer.OpAuth || ack.Code != 0 {
		t.Fatalf("A auth failed: %+v", ack)
	}
	cB := env.dialWS(t)
	sendWS(t, cB, multiplayer.OpAuth, 1, multiplayer.AuthPayload{Token: atkB, GameID: "demo_game"})
	if ack := readWS(t, cB); ack.Op != multiplayer.OpAuth || ack.Code != 0 {
		t.Fatalf("B auth failed: %+v", ack)
	}

	// A creates password room
	sendWS(t, cA, multiplayer.OpCreateRoom, 2, map[string]any{
		"name": "Alpha", "max_players": 4, "password": "pw99",
	})
	snapEnv := readWS(t, cA)
	var snap multiplayer.RoomSnapshot
	_ = json.Unmarshal(snapEnv.Data, &snap)
	if snap.RoomID == "" || snap.HostUID != uidA || !snap.HasPassword {
		t.Fatalf("bad room snap: %+v", snap)
	}

	// B fails wrong password
	sendWS(t, cB, multiplayer.OpJoinRoom, 2, map[string]any{"room_id": snap.RoomID, "password": "nope"})
	if e := readWS(t, cB); e.Op != multiplayer.OpError || e.Code != multiplayer.ErrCodeWrongPassword {
		t.Fatalf("expected wrong password, got %+v", e)
	}

	// B joins with right password
	sendWS(t, cB, multiplayer.OpJoinRoom, 3, map[string]any{"room_id": snap.RoomID, "password": "pw99"})
	if e := readWS(t, cB); e.Op != multiplayer.OpRoomSnapshot || e.Code != 0 {
		t.Fatalf("B join failed: %+v", e)
	}
	if e := readWS(t, cA); e.Op != multiplayer.OpPlayerJoined {
		t.Fatalf("expected PLAYER_JOINED on A, got %+v", e)
	}

	// A relays data to B
	sendWS(t, cA, multiplayer.OpRelayData, 4, map[string]any{
		"target": "all",
		"body":   map[string]any{"x": 10, "y": 20},
	})
	rel := readWS(t, cB)
	if rel.Op != multiplayer.OpRelayData {
		t.Fatalf("expected RELAY_DATA on B, got %+v", rel)
	}

	// Admin bans A -> real-time force kick & automatic host migration to B
	if kicked := env.hub.ForceKickByUID(uidA, "demo_game", "cheating"); kicked != 1 {
		t.Fatalf("expected 1 kicked session, got %d", kicked)
	}
	if kickMsg := readWS(t, cA); kickMsg.Op != multiplayer.OpForceKick {
		t.Fatalf("expected OP_FORCE_KICK on A, got %+v", kickMsg)
	}

	gotMigrated := false
	for i := 0; i < 3; i++ {
		ev := readWS(t, cB)
		if ev.Op == multiplayer.OpHostMigrated {
			var m map[string]string
			_ = json.Unmarshal(ev.Data, &m)
			if m["new_host_uid"] == uidB {
				gotMigrated = true
				break
			}
		}
	}
	if !gotMigrated {
		t.Fatal("expected host migration to B after A was force-kicked")
	}
}
