package auth

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/backrooms-yrc/CurrentGame/server/internal/config"
	"github.com/backrooms-yrc/CurrentGame/server/internal/security"
	"github.com/backrooms-yrc/CurrentGame/server/internal/storage"
)

var (
	ErrBadRequest    = errors.New("bad request")
	ErrUnauthorized  = errors.New("unauthorized")
	ErrForbidden     = errors.New("forbidden")
	ErrBanned        = errors.New("account or device banned")
	ErrNoEntitlement = errors.New("game entitlement required")
	ErrUserExists    = errors.New("username already exists")
	ErrGameNotFound  = errors.New("game not found")
	ErrReplay        = errors.New("replay detected")
	ErrInvalidHMAC   = errors.New("invalid hmac signature")
)

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,32}$`)

// KickFunc is called when an administrator bans a user so active multiplayer sessions are dropped immediately.
type KickFunc func(uid, gameID, reason string) int

// IntrospectResult is the canonical answer returned by Auth to multiplayer/Photon.
type IntrospectResult struct {
	Active      bool   `json:"active"`
	UID         string `json:"uid,omitempty"`
	GameID      string `json:"game_id,omitempty"`
	Nickname    string `json:"nickname,omitempty"`
	Level       int    `json:"level,omitempty"`
	Entitlement string `json:"entitlement,omitempty"`
	JTI         string `json:"jti,omitempty"`
	Nonce       string `json:"nonce,omitempty"`
	ExpiresAt   int64  `json:"expires_at,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// TokenPair represents an issued access + refresh token bundle.
type TokenPair struct {
	AccessToken      string        `json:"access_token"`
	RefreshToken     string        `json:"refresh_token"`
	TokenType        string        `json:"token_type"`
	ExpiresIn        int64         `json:"expires_in"`
	ExpiresAt        int64         `json:"expires_at"`
	RefreshExpiresAt int64         `json:"refresh_expires_at"`
	UID              string        `json:"uid"`
	GameID           string        `json:"game_id"`
	Nonce            string        `json:"nonce"`
	User             *storage.User `json:"user,omitempty"`
}

// Service implements account auth, JWT/Refresh rotation, bans, entitlements, and anti-cheat RPC.
type Service struct {
	cfg      *config.Config
	db       *storage.DB
	jwt      *security.JWTManager
	nonces   *security.NonceStore
	rpc      *ValidateRegistry
	mu       sync.RWMutex
	oauth    map[string]OAuthVerifier
	kickFunc KickFunc
	nowFn    func() time.Time
}

func NewService(cfg *config.Config, db *storage.DB) *Service {
	s := &Service{
		cfg:    cfg,
		db:     db,
		jwt:    security.NewJWTManager(cfg.JWTSecret, cfg.AccessTTL),
		nonces: security.NewNonceStore(security.DefaultNonceTTL),
		rpc:    NewValidateRegistry(db),
		oauth:  make(map[string]OAuthVerifier),
		nowFn:  time.Now,
	}
	if cfg.CurrentStationBase != "" && cfg.CurrentStationClient != "" {
		s.RegisterOAuthProvider("currentstation", NewCurrentStationVerifier(cfg.CurrentStationBase, cfg.CurrentStationClient))
	}
	return s
}

func (s *Service) DB() *storage.DB                { return s.db }
func (s *Service) Config() *config.Config         { return s.cfg }
func (s *Service) RPC() *ValidateRegistry         { return s.rpc }
func (s *Service) JWT() *security.JWTManager      { return s.jwt }
func (s *Service) NonceStore() *security.NonceStore { return s.nonces }

func (s *Service) SetKickFunc(fn KickFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kickFunc = fn
}

func (s *Service) RegisterOAuthProvider(name string, verifier OAuthVerifier) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.oauth[strings.ToLower(strings.TrimSpace(name))] = verifier
}

func (s *Service) getOAuthProvider(name string) (OAuthVerifier, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.oauth[strings.ToLower(strings.TrimSpace(name))]
	return v, ok
}

func (s *Service) SeedDemoGameIfConfigured(ctx context.Context) error {
	if s.cfg.SeedDemoGame == "" || s.cfg.SeedDemoSecret == "" {
		return nil
	}
	mode := s.cfg.SeedDemoEntitlement
	if mode != "license_required" {
		mode = "open"
	}
	return s.db.UpsertGame(ctx, &storage.Game{
		GameID:          s.cfg.SeedDemoGame,
		Name:            "CurrentGame Demo",
		AppSecret:       s.cfg.SeedDemoSecret,
		EntitlementMode: mode,
		Status:          "active",
	})
}

func (s *Service) EnsureGame(ctx context.Context, gameID string) (*storage.Game, error) {
	g, err := s.db.GetGame(ctx, gameID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, ErrGameNotFound
	}
	return g, err
}

func (s *Service) Register(ctx context.Context, gameID, username, password, nickname, deviceID, ip string) (*TokenPair, error) {
	username = strings.TrimSpace(username)
	if !usernameRe.MatchString(username) {
		return nil, fmt.Errorf("%w: username must be 3-32 chars [A-Za-z0-9_.-]", ErrBadRequest)
	}
	if len(password) < 6 || len(password) > 128 {
		return nil, fmt.Errorf("%w: password must be 6-128 chars", ErrBadRequest)
	}
	if _, err := s.EnsureGame(ctx, gameID); err != nil {
		return nil, err
	}
	if err := s.checkBan(ctx, "", deviceID, ip, gameID); err != nil {
		return nil, err
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return nil, err
	}
	nick := strings.TrimSpace(nickname)
	if nick == "" {
		nick = username
	}
	if len(nick) > 48 {
		nick = nick[:48]
	}
	u := &storage.User{
		UID:          "u_" + security.RandomHex(10),
		Username:     username,
		PasswordHash: hash,
		Nickname:     nick,
		Level:        1,
		Status:       "active",
	}
	if err := s.db.CreateUserWithPassword(ctx, u); err != nil {
		if errors.Is(err, storage.ErrAlreadyExists) {
			return nil, ErrUserExists
		}
		return nil, err
	}
	_ = s.db.WriteAuditLog(ctx, "register", gameID, u.UID, ip, `{"method":"password"}`)
	return s.issueTokenPair(ctx, u, gameID, deviceID, "")
}

func (s *Service) LoginPassword(ctx context.Context, gameID, username, password, deviceID, ip string) (*TokenPair, error) {
	if _, err := s.EnsureGame(ctx, gameID); err != nil {
		return nil, err
	}
	u, err := s.db.GetUserByUsername(ctx, strings.TrimSpace(username))
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, fmt.Errorf("%w: invalid username or password", ErrUnauthorized)
		}
		return nil, err
	}
	if !security.VerifyPassword(password, u.PasswordHash) {
		return nil, fmt.Errorf("%w: invalid username or password", ErrUnauthorized)
	}
	if u.Status != "active" {
		return nil, ErrBanned
	}
	if err := s.checkBan(ctx, u.UID, deviceID, ip, gameID); err != nil {
		return nil, err
	}
	_ = s.db.WriteAuditLog(ctx, "login", gameID, u.UID, ip, `{"method":"password"}`)
	return s.issueTokenPair(ctx, u, gameID, deviceID, "")
}

func (s *Service) LoginGuest(ctx context.Context, gameID, deviceID, platform, nickname, ip string) (*TokenPair, error) {
	deviceID = strings.TrimSpace(deviceID)
	if len(deviceID) < 6 || len(deviceID) > 128 {
		return nil, fmt.Errorf("%w: device_id must be 6-128 chars", ErrBadRequest)
	}
	if _, err := s.EnsureGame(ctx, gameID); err != nil {
		return nil, err
	}
	if err := s.checkBan(ctx, "", deviceID, ip, gameID); err != nil {
		return nil, err
	}
	newUID := "g_" + security.RandomHex(10)
	nick := strings.TrimSpace(nickname)
	if nick == "" {
		suffix := deviceID
		if len(suffix) > 6 {
			suffix = suffix[len(suffix)-6:]
		}
		nick = "Guest_" + suffix
	}
	u, created, err := s.db.FindOrCreateDeviceUser(ctx, deviceID, strings.TrimSpace(platform), newUID, nick)
	if err != nil {
		return nil, err
	}
	if u.Status != "active" {
		return nil, ErrBanned
	}
	if err := s.checkBan(ctx, u.UID, deviceID, ip, gameID); err != nil {
		return nil, err
	}
	action := "login"
	if created {
		action = "register"
	}
	_ = s.db.WriteAuditLog(ctx, action, gameID, u.UID, ip, `{"method":"guest"}`)
	return s.issueTokenPair(ctx, u, gameID, deviceID, "")
}

func (s *Service) LoginOAuth(ctx context.Context, gameID, provider, token, deviceID, ip string) (*TokenPair, error) {
	if _, err := s.EnsureGame(ctx, gameID); err != nil {
		return nil, err
	}
	verifier, ok := s.getOAuthProvider(provider)
	if !ok {
		return nil, fmt.Errorf("%w: oauth provider %q not configured", ErrBadRequest, provider)
	}
	identity, err := verifier.Verify(ctx, token)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnauthorized, err)
	}
	newUID := "o_" + security.RandomHex(10)
	u, created, err := s.db.FindOrCreateOAuthUser(ctx, identity.Provider, identity.ProviderUID, newUID, identity.Nickname)
	if err != nil {
		return nil, err
	}
	if u.Status != "active" {
		return nil, ErrBanned
	}
	if err := s.checkBan(ctx, u.UID, deviceID, ip, gameID); err != nil {
		return nil, err
	}
	action := "login"
	if created {
		action = "register"
	}
	_ = s.db.WriteAuditLog(ctx, action, gameID, u.UID, ip, fmt.Sprintf(`{"method":"oauth","provider":%q}`, identity.Provider))
	return s.issueTokenPair(ctx, u, gameID, deviceID, "")
}

func (s *Service) Refresh(ctx context.Context, rawRefreshToken, deviceID, ip string) (*TokenPair, error) {
	rawRefreshToken = strings.TrimSpace(rawRefreshToken)
	if rawRefreshToken == "" {
		return nil, fmt.Errorf("%w: refresh_token required", ErrBadRequest)
	}
	now := s.nowFn().Unix()
	newRaw := "rft_" + security.RandomHex(24)
	newJTI := "rtj_" + security.RandomHex(12)
	refreshExp := s.nowFn().Add(s.cfg.RefreshTTL).Unix()

	newRec := &storage.RefreshTokenRecord{
		JTI:       newJTI,
		TokenHash: storage.HashToken(newRaw),
		ExpiresAt: refreshExp,
		CreatedAt: now,
	}
	old, err := s.db.RotateRefreshToken(ctx, rawRefreshToken, newRec, now)
	if err != nil {
		if errors.Is(err, storage.ErrTokenReused) {
			_ = s.db.WriteAuditLog(ctx, "refresh_token_reuse", "", "", ip, `{}`)
		}
		return nil, fmt.Errorf("%w: %v", ErrUnauthorized, err)
	}
	dev := deviceID
	if dev == "" {
		dev = old.DeviceID
	}
	if err := s.checkBan(ctx, old.UID, dev, ip, old.GameID); err != nil {
		return nil, err
	}
	u, err := s.db.GetUserByUID(ctx, old.UID)
	if err != nil {
		return nil, ErrUnauthorized
	}
	access, _, nonce, accessExp, err := s.jwt.IssueAccessToken(u.UID, old.GameID)
	if err != nil {
		return nil, err
	}
	return &TokenPair{
		AccessToken:      access,
		RefreshToken:     newRaw,
		TokenType:        "Bearer",
		ExpiresIn:        int64(s.cfg.AccessTTL.Seconds()),
		ExpiresAt:        accessExp.Unix(),
		RefreshExpiresAt: refreshExp,
		UID:              u.UID,
		GameID:           old.GameID,
		Nonce:            nonce,
		User:             u,
	}, nil
}

func (s *Service) Revoke(ctx context.Context, rawRefreshToken, accessToken string) error {
	now := s.nowFn().Unix()
	if strings.TrimSpace(rawRefreshToken) != "" {
		_ = s.db.RevokeRefreshToken(ctx, strings.TrimSpace(rawRefreshToken), now)
	}
	if strings.TrimSpace(accessToken) != "" {
		if claims, err := s.jwt.VerifyAccessToken(strings.TrimSpace(accessToken)); err == nil {
			exp := now + int64(s.cfg.AccessTTL.Seconds())
			if claims.ExpiresAt != nil {
				exp = claims.ExpiresAt.Unix()
			}
			_ = s.db.RevokeAccessToken(ctx, claims.ID, exp)
		}
	}
	_ = s.db.PruneExpiredRevocations(ctx, now)
	return nil
}

// IntrospectToken performs authoritative server-side verification of an access token,
// checking signature, expiry, revocation list, bans, and game ownership entitlement.
func (s *Service) IntrospectToken(ctx context.Context, token, expectedGameID, ip string) *IntrospectResult {
	claims, err := s.jwt.VerifyAccessToken(token)
	if err != nil {
		return &IntrospectResult{Active: false, Reason: "invalid_or_expired_token"}
	}
	if expectedGameID != "" && claims.GameID != expectedGameID {
		return &IntrospectResult{Active: false, Reason: "game_id_mismatch"}
	}
	revoked, err := s.db.IsAccessTokenRevoked(ctx, claims.ID)
	if err != nil || revoked {
		return &IntrospectResult{Active: false, Reason: "token_revoked"}
	}
	u, err := s.db.GetUserByUID(ctx, claims.UID)
	if err != nil || u.Status != "active" {
		return &IntrospectResult{Active: false, Reason: "user_unavailable"}
	}
	now := s.nowFn().Unix()
	ban, err := s.db.FindActiveBan(ctx, claims.UID, "", ip, claims.GameID, now)
	if err != nil || ban != nil {
		reason := "banned"
		if ban != nil && ban.Reason != "" {
			reason = "banned: " + ban.Reason
		}
		return &IntrospectResult{Active: false, Reason: reason}
	}
	owned, licType, err := s.db.CheckEntitlement(ctx, claims.UID, claims.GameID, now)
	if err != nil || !owned {
		return &IntrospectResult{Active: false, Reason: "entitlement_" + licType}
	}
	var exp int64
	if claims.ExpiresAt != nil {
		exp = claims.ExpiresAt.Unix()
	}
	return &IntrospectResult{
		Active:      true,
		UID:         claims.UID,
		GameID:      claims.GameID,
		Nickname:    u.Nickname,
		Level:       u.Level,
		Entitlement: licType,
		JTI:         claims.ID,
		Nonce:       claims.Nonce,
		ExpiresAt:   exp,
	}
}

func (s *Service) checkBan(ctx context.Context, uid, deviceID, ip, gameID string) error {
	ban, err := s.db.FindActiveBan(ctx, uid, deviceID, ip, gameID, s.nowFn().Unix())
	if err != nil {
		return err
	}
	if ban != nil {
		if ban.Reason != "" {
			return fmt.Errorf("%w: %s", ErrBanned, ban.Reason)
		}
		return ErrBanned
	}
	return nil
}

func (s *Service) issueTokenPair(ctx context.Context, u *storage.User, gameID, deviceID, familyID string) (*TokenPair, error) {
	access, _, nonce, accessExp, err := s.jwt.IssueAccessToken(u.UID, gameID)
	if err != nil {
		return nil, err
	}
	if familyID == "" {
		familyID = "fam_" + security.RandomHex(12)
	}
	rawRefresh := "rft_" + security.RandomHex(24)
	refreshExp := s.nowFn().Add(s.cfg.RefreshTTL).Unix()
	err = s.db.SaveRefreshToken(ctx, &storage.RefreshTokenRecord{
		JTI:       "rtj_" + security.RandomHex(12),
		FamilyID:  familyID,
		UID:       u.UID,
		GameID:    gameID,
		TokenHash: storage.HashToken(rawRefresh),
		DeviceID:  deviceID,
		ExpiresAt: refreshExp,
		CreatedAt: s.nowFn().Unix(),
	})
	if err != nil {
		return nil, err
	}
	return &TokenPair{
		AccessToken:      access,
		RefreshToken:     rawRefresh,
		TokenType:        "Bearer",
		ExpiresIn:        int64(s.cfg.AccessTTL.Seconds()),
		ExpiresAt:        accessExp.Unix(),
		RefreshExpiresAt: refreshExp,
		UID:              u.UID,
		GameID:           gameID,
		Nonce:            nonce,
		User:             u,
	}, nil
}

func (s *Service) NotifyBanKick(uid, gameID, reason string) int {
	s.mu.RLock()
	fn := s.kickFunc
	s.mu.RUnlock()
	if fn == nil || uid == "" {
		return 0
	}
	return fn(uid, gameID, reason)
}
