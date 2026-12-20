package auth

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/backrooms-yrc/CurrentGame/server/internal/security"
	"github.com/backrooms-yrc/CurrentGame/server/internal/storage"
)

const maxJSONBody = 1 << 20 // 1 MiB

// APIErrorCode maps domain errors to numeric API codes.
const (
	CodeOK              = 0
	CodeBadRequest      = 1001
	CodeUnauthorized    = 1002
	CodeForbidden       = 1003
	CodeNotFound        = 1004
	CodeUserExists      = 1005
	CodeBanned          = 1006
	CodeNoEntitlement   = 1007
	CodeReplayDetected  = 1008
	CodeInvalidHMAC     = 1009
	CodeInvalidTimestamp = 1010
	CodeInternalError   = 1500
)

// Handler exposes HTTP endpoints for auth, player, admin, internal introspection, and docs.
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", h.handleHealth)
	mux.HandleFunc("GET /v1/meta/time", h.handleTime)
	mux.HandleFunc("GET /openapi.yaml", h.handleOpenAPI)
	mux.HandleFunc("GET /docs", h.handleDocs)

	mux.HandleFunc("POST /v1/auth/register", h.withHMAC(h.handleRegister))
	mux.HandleFunc("POST /v1/auth/login/password", h.withHMAC(h.handleLoginPassword))
	mux.HandleFunc("POST /v1/auth/login/guest", h.withHMAC(h.handleLoginGuest))
	mux.HandleFunc("POST /v1/auth/login/oauth", h.withHMAC(h.handleLoginOAuth))
	mux.HandleFunc("POST /v1/auth/token/refresh", h.withHMAC(h.handleRefresh))
	mux.HandleFunc("POST /v1/auth/token/revoke", h.handleRevoke)

	mux.HandleFunc("GET /v1/player/profile", h.withAuth(h.handleGetProfile))
	mux.HandleFunc("PATCH /v1/player/profile", h.withHMAC(h.withAuth(h.handleUpdateProfile)))
	mux.HandleFunc("GET /v1/player/entitlement", h.withAuth(h.handleGetEntitlement))

	mux.HandleFunc("POST /v1/rpc/validate", h.withHMAC(h.withAuth(h.handleValidateRPC)))

	mux.HandleFunc("POST /v1/internal/tokens/introspect", h.withInternalKey(h.handleIntrospect))

	mux.HandleFunc("GET /v1/admin/games", h.withAdminKey(h.handleAdminListGames))
	mux.HandleFunc("POST /v1/admin/games", h.withAdminKey(h.handleAdminUpsertGame))
	mux.HandleFunc("POST /v1/admin/entitlements", h.withAdminKey(h.handleAdminUpsertEntitlement))
	mux.HandleFunc("GET /v1/admin/bans", h.withAdminKey(h.handleAdminListBans))
	mux.HandleFunc("POST /v1/admin/bans", h.withAdminKey(h.handleAdminCreateBan))
	mux.HandleFunc("DELETE /v1/admin/bans/{id}", h.withAdminKey(h.handleAdminRevokeBan))
	mux.HandleFunc("GET /v1/admin/photon-configs", h.withAdminKey(h.handleAdminListPhotonConfigs))
	mux.HandleFunc("POST /v1/admin/photon-configs", h.withAdminKey(h.handleAdminUpsertPhotonConfig))
	mux.HandleFunc("GET /v1/admin/stats", h.withAdminKey(h.handleAdminStats))
}

func (h *Handler) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.db.Ping(r.Context()); err != nil {
		WriteJSON(w, http.StatusServiceUnavailable, CodeInternalError, "database unavailable", nil)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", map[string]any{
		"service": "currentgame",
		"ts":      time.Now().Unix(),
	})
}

func (h *Handler) handleTime(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	WriteJSON(w, http.StatusOK, CodeOK, "ok", map[string]any{
		"unix":    now.Unix(),
		"unix_ms": now.UnixMilli(),
	})
}

func (h *Handler) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	p := h.svc.cfg.OpenAPIPath
	data, err := os.ReadFile(p)
	if err != nil {
		WriteJSON(w, http.StatusNotFound, CodeNotFound, "openapi.yaml not found", nil)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h *Handler) handleDocs(w http.ResponseWriter, r *http.Request) {
	const html = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width,initial-scale=1" />
  <title>CurrentGame API Docs</title>
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css" />
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.ui = SwaggerUIBundle({ url: '/openapi.yaml', dom_id: '#swagger-ui' });
  </script>
</body>
</html>`
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(html))
}

func (h *Handler) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		GameID   string `json:"game_id"`
		Username string `json:"username"`
		Password string `json:"password"`
		Nickname string `json:"nickname"`
		DeviceID string `json:"device_id"`
	}
	if err := readJSON(r, &req); err != nil {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "invalid json body", nil)
		return
	}
	if req.GameID == "" {
		req.GameID = r.Header.Get(security.HeaderGameID)
	}
	pair, err := h.svc.Register(r.Context(), req.GameID, req.Username, req.Password, req.Nickname, req.DeviceID, ClientIP(r))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, CodeOK, "ok", pair)
}

func (h *Handler) handleLoginPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		GameID   string `json:"game_id"`
		Username string `json:"username"`
		Password string `json:"password"`
		DeviceID string `json:"device_id"`
	}
	if err := readJSON(r, &req); err != nil {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "invalid json body", nil)
		return
	}
	if req.GameID == "" {
		req.GameID = r.Header.Get(security.HeaderGameID)
	}
	pair, err := h.svc.LoginPassword(r.Context(), req.GameID, req.Username, req.Password, req.DeviceID, ClientIP(r))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", pair)
}

func (h *Handler) handleLoginGuest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		GameID   string `json:"game_id"`
		DeviceID string `json:"device_id"`
		Platform string `json:"platform"`
		Nickname string `json:"nickname"`
	}
	if err := readJSON(r, &req); err != nil {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "invalid json body", nil)
		return
	}
	if req.GameID == "" {
		req.GameID = r.Header.Get(security.HeaderGameID)
	}
	pair, err := h.svc.LoginGuest(r.Context(), req.GameID, req.DeviceID, req.Platform, req.Nickname, ClientIP(r))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", pair)
}

func (h *Handler) handleLoginOAuth(w http.ResponseWriter, r *http.Request) {
	var req struct {
		GameID   string `json:"game_id"`
		Provider string `json:"provider"`
		Token    string `json:"token"`
		DeviceID string `json:"device_id"`
	}
	if err := readJSON(r, &req); err != nil {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "invalid json body", nil)
		return
	}
	if req.GameID == "" {
		req.GameID = r.Header.Get(security.HeaderGameID)
	}
	pair, err := h.svc.LoginOAuth(r.Context(), req.GameID, req.Provider, req.Token, req.DeviceID, ClientIP(r))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", pair)
}

func (h *Handler) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
		DeviceID     string `json:"device_id"`
	}
	if err := readJSON(r, &req); err != nil {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "invalid json body", nil)
		return
	}
	pair, err := h.svc.Refresh(r.Context(), req.RefreshToken, req.DeviceID, ClientIP(r))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", pair)
}

func (h *Handler) handleRevoke(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
		AccessToken  string `json:"access_token"`
	}
	_ = readJSON(r, &req)
	if req.AccessToken == "" {
		req.AccessToken = BearerToken(r)
	}
	_ = h.svc.Revoke(r.Context(), req.RefreshToken, req.AccessToken)
	WriteJSON(w, http.StatusOK, CodeOK, "ok", map[string]any{"revoked": true})
}

func (h *Handler) handleGetProfile(w http.ResponseWriter, r *http.Request, info *IntrospectResult) {
	u, err := h.svc.db.GetUserByUID(r.Context(), info.UID)
	if err != nil {
		writeDomainError(w, ErrUnauthorized)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", u)
}

func (h *Handler) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	info := h.svc.IntrospectToken(r.Context(), BearerToken(r), "", ClientIP(r))
	if !info.Active {
		WriteJSON(w, http.StatusUnauthorized, CodeUnauthorized, info.Reason, nil)
		return
	}
	var req struct {
		Nickname     *string `json:"nickname"`
		AvatarURL    *string `json:"avatar_url"`
		MetadataJSON *string `json:"metadata_json"`
	}
	if err := readJSON(r, &req); err != nil {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "invalid json body", nil)
		return
	}
	if req.Nickname != nil {
		n := strings.TrimSpace(*req.Nickname)
		if len(n) == 0 || len(n) > 48 {
			WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "nickname must be 1-48 chars", nil)
			return
		}
		req.Nickname = &n
	}
	u, err := h.svc.db.UpdateUserProfile(r.Context(), info.UID, req.Nickname, req.AvatarURL, req.MetadataJSON)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", u)
}

func (h *Handler) handleGetEntitlement(w http.ResponseWriter, r *http.Request, info *IntrospectResult) {
	gameID := r.URL.Query().Get("game_id")
	if gameID == "" {
		gameID = info.GameID
	}
	owned, licType, err := h.svc.db.CheckEntitlement(r.Context(), info.UID, gameID, time.Now().Unix())
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			WriteJSON(w, http.StatusNotFound, CodeNotFound, "game not found", nil)
			return
		}
		WriteJSON(w, http.StatusInternalServerError, CodeInternalError, err.Error(), nil)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", map[string]any{
		"uid":          info.UID,
		"game_id":      gameID,
		"owned":        owned,
		"license_type": licType,
	})
}

func (h *Handler) handleValidateRPC(w http.ResponseWriter, r *http.Request) {
	info := h.svc.IntrospectToken(r.Context(), BearerToken(r), "", ClientIP(r))
	if !info.Active {
		WriteJSON(w, http.StatusUnauthorized, CodeUnauthorized, info.Reason, nil)
		return
	}
	var req struct {
		Action  string          `json:"action"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := readJSON(r, &req); err != nil || req.Action == "" {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "action and payload required", nil)
		return
	}
	res, found, err := h.svc.rpc.Execute(r.Context(), req.Action, info.UID, info.GameID, req.Payload)
	if !found {
		WriteJSON(w, http.StatusNotFound, CodeNotFound, "unknown validation action", nil)
		return
	}
	if err != nil {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, err.Error(), nil)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", res)
}

func (h *Handler) handleIntrospect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token  string `json:"token"`
		GameID string `json:"game_id"`
		IP     string `json:"ip"`
	}
	if err := readJSON(r, &req); err != nil {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "invalid json body", nil)
		return
	}
	res := h.svc.IntrospectToken(r.Context(), req.Token, req.GameID, req.IP)
	WriteJSON(w, http.StatusOK, CodeOK, "ok", res)
}

// --- Admin Endpoints ---

func (h *Handler) handleAdminListGames(w http.ResponseWriter, r *http.Request) {
	games, err := h.svc.db.ListGames(r.Context())
	if err != nil {
		WriteJSON(w, http.StatusInternalServerError, CodeInternalError, err.Error(), nil)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", games)
}

func (h *Handler) handleAdminUpsertGame(w http.ResponseWriter, r *http.Request) {
	var g storage.Game
	if err := readJSON(r, &g); err != nil || g.GameID == "" || g.Name == "" || g.AppSecret == "" {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "game_id, name, app_secret required", nil)
		return
	}
	if err := h.svc.db.UpsertGame(r.Context(), &g); err != nil {
		WriteJSON(w, http.StatusInternalServerError, CodeInternalError, err.Error(), nil)
		return
	}
	g.AppSecret = ""
	WriteJSON(w, http.StatusOK, CodeOK, "ok", g)
}

func (h *Handler) handleAdminUpsertEntitlement(w http.ResponseWriter, r *http.Request) {
	var e storage.Entitlement
	if err := readJSON(r, &e); err != nil || e.UID == "" || e.GameID == "" {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "uid and game_id required", nil)
		return
	}
	if err := h.svc.db.UpsertEntitlement(r.Context(), &e); err != nil {
		WriteJSON(w, http.StatusInternalServerError, CodeInternalError, err.Error(), nil)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", e)
}

func (h *Handler) handleAdminListBans(w http.ResponseWriter, r *http.Request) {
	bans, err := h.svc.db.ListBans(r.Context(), 100)
	if err != nil {
		WriteJSON(w, http.StatusInternalServerError, CodeInternalError, err.Error(), nil)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", bans)
}

func (h *Handler) handleAdminCreateBan(w http.ResponseWriter, r *http.Request) {
	var b storage.Ban
	if err := readJSON(r, &b); err != nil {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "invalid json body", nil)
		return
	}
	created, err := h.svc.db.CreateBan(r.Context(), &b)
	if err != nil {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, err.Error(), nil)
		return
	}
	kicked := 0
	if created.UID != "" {
		kicked = h.svc.NotifyBanKick(created.UID, created.GameID, created.Reason)
	}
	WriteJSON(w, http.StatusCreated, CodeOK, "ok", map[string]any{
		"ban":             created,
		"kicked_sessions": kicked,
	})
}

func (h *Handler) handleAdminRevokeBan(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "invalid ban id", nil)
		return
	}
	if err := h.svc.db.RevokeBan(r.Context(), id); err != nil {
		WriteJSON(w, http.StatusNotFound, CodeNotFound, "ban not found", nil)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", map[string]any{"revoked": true})
}

func (h *Handler) handleAdminListPhotonConfigs(w http.ResponseWriter, r *http.Request) {
	cfgs, err := h.svc.db.ListPhotonConfigs(r.Context(), r.URL.Query().Get("game_id"))
	if err != nil {
		WriteJSON(w, http.StatusInternalServerError, CodeInternalError, err.Error(), nil)
		return
	}
	for i := range cfgs {
		if cfgs[i].WebhookSecret != "" {
			cfgs[i].WebhookSecret = "***"
		}
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", cfgs)
}

func (h *Handler) handleAdminUpsertPhotonConfig(w http.ResponseWriter, r *http.Request) {
	var c storage.PhotonConfig
	if err := readJSON(r, &c); err != nil || c.GameID == "" {
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "game_id required", nil)
		return
	}
	if c.RolloutPercent < 0 {
		c.RolloutPercent = 0
	}
	if c.RolloutPercent > 100 {
		c.RolloutPercent = 100
	}
	saved, err := h.svc.db.UpsertPhotonConfig(r.Context(), &c)
	if err != nil {
		WriteJSON(w, http.StatusInternalServerError, CodeInternalError, err.Error(), nil)
		return
	}
	if saved.WebhookSecret != "" {
		saved.WebhookSecret = "***"
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", saved)
}

func (h *Handler) handleAdminStats(w http.ResponseWriter, r *http.Request) {
	stats, err := h.svc.db.GetStats(r.Context())
	if err != nil {
		WriteJSON(w, http.StatusInternalServerError, CodeInternalError, err.Error(), nil)
		return
	}
	WriteJSON(w, http.StatusOK, CodeOK, "ok", stats)
}

// --- Middlewares ---

func (h *Handler) withHMAC(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxJSONBody))
		if err != nil {
			WriteJSON(w, http.StatusBadRequest, CodeBadRequest, "failed to read body", nil)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))

		gameID := strings.TrimSpace(r.Header.Get(security.HeaderGameID))
		ts := strings.TrimSpace(r.Header.Get(security.HeaderTimestamp))
		nonce := strings.TrimSpace(r.Header.Get(security.HeaderNonce))
		sig := strings.TrimSpace(r.Header.Get(security.HeaderSignature))

		if h.svc.cfg.HMACMode == "optional" && ts == "" && nonce == "" && sig == "" {
			next(w, r)
			return
		}

		if gameID == "" || ts == "" || nonce == "" || sig == "" {
			WriteJSON(w, http.StatusUnauthorized, CodeInvalidHMAC, "missing HMAC signature headers", nil)
			return
		}
		game, err := h.svc.db.GetGame(r.Context(), gameID)
		if err != nil || game.Status != "active" {
			WriteJSON(w, http.StatusUnauthorized, CodeInvalidHMAC, "unknown or inactive game_id", nil)
			return
		}
		err = security.VerifyRequest(
			h.svc.nonces,
			game.AppSecret,
			gameID,
			r.Method,
			r.URL.RequestURI(),
			ts,
			nonce,
			sig,
			body,
			h.svc.nowFn(),
			security.DefaultMaxClockSkew,
		)
		if err != nil {
			switch {
			case errors.Is(err, security.ErrInvalidTimestamp):
				WriteJSON(w, http.StatusUnauthorized, CodeInvalidTimestamp, err.Error(), nil)
			case errors.Is(err, security.ErrReplayDetected):
				WriteJSON(w, http.StatusUnauthorized, CodeReplayDetected, err.Error(), nil)
			default:
				WriteJSON(w, http.StatusUnauthorized, CodeInvalidHMAC, err.Error(), nil)
			}
			return
		}
		next(w, r)
	}
}

func (h *Handler) withAuth(next func(http.ResponseWriter, *http.Request, *IntrospectResult)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := BearerToken(r)
		if token == "" {
			WriteJSON(w, http.StatusUnauthorized, CodeUnauthorized, "missing bearer token", nil)
			return
		}
		info := h.svc.IntrospectToken(r.Context(), token, "", ClientIP(r))
		if !info.Active {
			code := CodeUnauthorized
			status := http.StatusUnauthorized
			if strings.HasPrefix(info.Reason, "banned") {
				code = CodeBanned
				status = http.StatusForbidden
			} else if strings.HasPrefix(info.Reason, "entitlement_") {
				code = CodeNoEntitlement
				status = http.StatusForbidden
			}
			WriteJSON(w, status, code, info.Reason, nil)
			return
		}
		next(w, r, info)
	}
}

func (h *Handler) withInternalKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-CG-Internal-Key")
		if h.svc.cfg.InternalKey == "" || subtle.ConstantTimeCompare([]byte(key), []byte(h.svc.cfg.InternalKey)) != 1 {
			WriteJSON(w, http.StatusUnauthorized, CodeUnauthorized, "invalid internal key", nil)
			return
		}
		next(w, r)
	}
}

func (h *Handler) withAdminKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-CG-Admin-Key")
		if h.svc.cfg.AdminKey == "" || subtle.ConstantTimeCompare([]byte(key), []byte(h.svc.cfg.AdminKey)) != 1 {
			WriteJSON(w, http.StatusUnauthorized, CodeUnauthorized, "invalid admin key", nil)
			return
		}
		next(w, r)
	}
}

// --- Helpers ---

func BearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if ip := strings.TrimSpace(parts[0]); ip != "" {
			return ip
		}
	}
	if xrip := strings.TrimSpace(r.Header.Get("X-Real-IP")); xrip != "" {
		return xrip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func readJSON(r *http.Request, out any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxJSONBody))
	return dec.Decode(out)
}

func WriteJSON(w http.ResponseWriter, status int, code int, msg string, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code": code,
		"msg":  msg,
		"data": data,
	})
}

func writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrBadRequest):
		WriteJSON(w, http.StatusBadRequest, CodeBadRequest, err.Error(), nil)
	case errors.Is(err, ErrUnauthorized):
		WriteJSON(w, http.StatusUnauthorized, CodeUnauthorized, err.Error(), nil)
	case errors.Is(err, ErrBanned):
		WriteJSON(w, http.StatusForbidden, CodeBanned, err.Error(), nil)
	case errors.Is(err, ErrNoEntitlement):
		WriteJSON(w, http.StatusForbidden, CodeNoEntitlement, err.Error(), nil)
	case errors.Is(err, ErrForbidden):
		WriteJSON(w, http.StatusForbidden, CodeForbidden, err.Error(), nil)
	case errors.Is(err, ErrUserExists):
		WriteJSON(w, http.StatusConflict, CodeUserExists, err.Error(), nil)
	case errors.Is(err, ErrGameNotFound):
		WriteJSON(w, http.StatusNotFound, CodeNotFound, err.Error(), nil)
	default:
		WriteJSON(w, http.StatusInternalServerError, CodeInternalError, err.Error(), nil)
	}
}
