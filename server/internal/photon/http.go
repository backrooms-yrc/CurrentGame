package photon

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/backrooms-yrc/CurrentGame/server/internal/auth"
	"github.com/backrooms-yrc/CurrentGame/server/internal/config"
	"github.com/backrooms-yrc/CurrentGame/server/internal/storage"
)

// Handler provides multiplayer config rollout, Photon Custom Auth, and Photon Webhooks.
type Handler struct {
	cfg *config.Config
	svc *auth.Service
}

func NewHandler(cfg *config.Config, svc *auth.Service) *Handler {
	return &Handler{cfg: cfg, svc: svc}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/multiplayer/config", h.handleGetConfig)
	mux.HandleFunc("GET /v1/photon/custom-auth", h.handleCustomAuth)
	mux.HandleFunc("POST /v1/photon/custom-auth", h.handleCustomAuth)
	mux.HandleFunc("POST /v1/photon/webhook/{event}", h.handleWebhook)
}

func (h *Handler) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	token := auth.BearerToken(r)
	if token == "" {
		auth.WriteJSON(w, http.StatusUnauthorized, auth.CodeUnauthorized, "missing bearer token", nil)
		return
	}
	info := h.svc.IntrospectToken(r.Context(), token, "", auth.ClientIP(r))
	if !info.Active {
		auth.WriteJSON(w, http.StatusUnauthorized, auth.CodeUnauthorized, info.Reason, nil)
		return
	}

	gameID := r.URL.Query().Get("game_id")
	if gameID == "" {
		gameID = info.GameID
	}
	channel := strings.TrimSpace(r.URL.Query().Get("channel"))
	if channel == "" {
		channel = "default"
	}
	version := strings.TrimSpace(r.URL.Query().Get("version"))

	configs, err := h.svc.DB().ListPhotonConfigs(r.Context(), gameID)
	if err != nil {
		auth.WriteJSON(w, http.StatusInternalServerError, auth.CodeInternalError, err.Error(), nil)
		return
	}

	selected := selectPhotonConfig(configs, channel, version, info.UID, gameID)
	resp := map[string]any{
		"game_id":          gameID,
		"uid":              info.UID,
		"provider_default": "currentgame",
		"selfhosted": map[string]any{
			"ws_url":             h.cfg.PublicWSURL,
			"kcp_addr":           h.cfg.PublicKCPAddr,
			"heartbeat_interval": 10,
			"protocol":           "json",
		},
		"photon": map[string]any{
			"enabled": false,
		},
		"available_providers": []string{"currentgame", "photon"},
	}

	if selected != nil {
		resp["provider_default"] = selected.ProviderDefault
		resp["photon"] = map[string]any{
			"enabled":     selected.AppID != "",
			"app_id":      selected.AppID,
			"app_version": selected.AppVersion,
			"region":      selected.Region,
			"auth_type":   selected.AuthType,
			"auth_values": map[string]string{
				"user_id": info.UID,
				"token":   token,
				"game_id": gameID,
			},
			"config_id": selected.ID,
			"channel":   selected.Channel,
			"rollout":   selected.RolloutPercent,
		}
	}

	auth.WriteJSON(w, http.StatusOK, auth.CodeOK, "ok", resp)
}

// handleCustomAuth implements Photon's Custom Authentication HTTP contract:
// Success: {"ResultCode": 1, "UserId": "<uid>", "Nickname": "<nick>", "Data": {...}}
// Auth failed: {"ResultCode": 2, "Message": "..."}
// Invalid params: {"ResultCode": 3, "Message": "..."}
func (h *Handler) handleCustomAuth(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	gameID := strings.TrimSpace(r.URL.Query().Get("game_id"))

	if r.Method == http.MethodPost {
		var body map[string]any
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err == nil {
			if token == "" {
				token = pickString(body, "token", "Token", "access_token")
			}
			if gameID == "" {
				gameID = pickString(body, "game_id", "GameId", "gameId")
			}
		}
	}

	if token == "" {
		writeRawJSON(w, http.StatusOK, map[string]any{
			"ResultCode": 3,
			"Message":    "missing token parameter",
		})
		return
	}

	info := h.svc.IntrospectToken(r.Context(), token, gameID, "")
	if !info.Active {
		writeRawJSON(w, http.StatusOK, map[string]any{
			"ResultCode": 2,
			"Message":    info.Reason,
		})
		return
	}

	writeRawJSON(w, http.StatusOK, map[string]any{
		"ResultCode": 1,
		"UserId":     info.UID,
		"Nickname":   info.Nickname,
		"Data": map[string]any{
			"game_id":     info.GameID,
			"level":       info.Level,
			"entitlement": info.Entitlement,
		},
	})
}

func (h *Handler) handleWebhook(w http.ResponseWriter, r *http.Request) {
	event := r.PathValue("event")
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeRawJSON(w, http.StatusBadRequest, map[string]any{"ResultCode": 1, "Message": "bad body"})
		return
	}
	var payload map[string]any
	_ = json.Unmarshal(raw, &payload)

	gameID := pickString(payload, "GameId", "game_id")
	if gameID == "" {
		gameID = r.URL.Query().Get("game_id")
	}
	roomID := pickString(payload, "GameId", "room_id")
	uid := pickString(payload, "UserId", "uid")
	appID := pickString(payload, "AppId", "app_id")

	// Validate webhook secret if configured on the matching Photon config.
	if cfgs, err := h.svc.DB().ListPhotonConfigs(r.Context(), gameID); err == nil {
		secret := findWebhookSecret(cfgs, appID)
		if secret != "" {
			provided := r.Header.Get("X-CG-Photon-Secret")
			if subtle.ConstantTimeCompare([]byte(provided), []byte(secret)) != 1 {
				writeRawJSON(w, http.StatusUnauthorized, map[string]any{"ResultCode": 2, "Message": "invalid webhook secret"})
				return
			}
		}
	}

	_ = h.svc.DB().WriteAuditLog(r.Context(), "photon_webhook:"+event, gameID, uid, auth.ClientIP(r), string(raw))
	if event == "path-close" || event == "PathClose" {
		winner := pickString(payload, "WinnerUid", "winner_uid")
		_ = h.svc.DB().SaveMatchResult(r.Context(), gameID, roomID, "photon", winner, string(raw))
	}

	writeRawJSON(w, http.StatusOK, map[string]any{"ResultCode": 0, "Message": "OK"})
}

func selectPhotonConfig(configs []storage.PhotonConfig, channel, version, uid, gameID string) *storage.PhotonConfig {
	bucket := rolloutBucket(uid, gameID)
	for i := range configs {
		c := &configs[i]
		if !c.Enabled {
			continue
		}
		if c.Channel != "" && c.Channel != "default" && c.Channel != channel {
			continue
		}
		if c.MinVersion != "" && version != "" && compareVersion(version, c.MinVersion) < 0 {
			continue
		}
		if c.MaxVersion != "" && version != "" && compareVersion(version, c.MaxVersion) > 0 {
			continue
		}
		if c.RolloutPercent < 100 && bucket >= c.RolloutPercent {
			continue
		}
		return c
	}
	return nil
}

func rolloutBucket(uid, gameID string) int {
	sum := sha256.Sum256([]byte(uid + ":" + gameID))
	val := binary.BigEndian.Uint32(sum[:4])
	return int(val % 100)
}

func compareVersion(a, b string) int {
	ap := strings.Split(a, ".")
	bp := strings.Split(b, ".")
	n := len(ap)
	if len(bp) > n {
		n = len(bp)
	}
	for i := 0; i < n; i++ {
		var ai, bi int
		if i < len(ap) {
			ai, _ = strconv.Atoi(ap[i])
		}
		if i < len(bp) {
			bi, _ = strconv.Atoi(bp[i])
		}
		if ai < bi {
			return -1
		}
		if ai > bi {
			return 1
		}
	}
	return 0
}

func findWebhookSecret(cfgs []storage.PhotonConfig, appID string) string {
	for _, c := range cfgs {
		if !c.Enabled || c.WebhookSecret == "" {
			continue
		}
		if appID == "" || c.AppID == appID {
			return c.WebhookSecret
		}
	}
	return ""
}

func pickString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func writeRawJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
