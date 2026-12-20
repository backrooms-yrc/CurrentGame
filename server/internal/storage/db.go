package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations.sql
var migrationsSQL string

var (
	ErrNotFound          = errors.New("record not found")
	ErrAlreadyExists     = errors.New("record already exists")
	ErrTokenReused       = errors.New("refresh token reused")
	ErrTokenInvalid      = errors.New("refresh token invalid or expired")
	ErrInvalidBanTarget  = errors.New("at least one of uid, device_id, or ip is required")
)

// DB wraps a SQLite WAL connection pool with domain queries.
type DB struct {
	sql *sql.DB
}

// Open initializes the SQLite database in WAL mode and runs schema migrations.
func Open(path string) (*DB, error) {
	if path == "" {
		path = "./data/currentgame.db"
	}
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	dsn := path
	if !strings.Contains(dsn, "?") {
		dsn += "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)"
	}
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Single connection prevents SQLITE_BUSY under concurrent Go goroutines with WAL.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	if _, err := sqlDB.Exec(migrationsSQL); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}
	return &DB{sql: sqlDB}, nil
}

// Close closes the underlying SQLite handle.
func (d *DB) Close() error {
	return d.sql.Close()
}

// Ping verifies database availability.
func (d *DB) Ping(ctx context.Context) error {
	return d.sql.PingContext(ctx)
}

type User struct {
	UID          string `json:"uid"`
	Username     string `json:"username,omitempty"`
	PasswordHash string `json:"-"`
	Nickname     string `json:"nickname"`
	Level        int    `json:"level"`
	Exp          int64  `json:"exp"`
	AvatarURL    string `json:"avatar_url"`
	MetadataJSON string `json:"metadata_json"`
	Status       string `json:"status"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

type Game struct {
	GameID          string `json:"game_id"`
	Name            string `json:"name"`
	AppSecret       string `json:"app_secret,omitempty"`
	EntitlementMode string `json:"entitlement_mode"`
	Status          string `json:"status"`
	CreatedAt       int64  `json:"created_at"`
}

type Entitlement struct {
	UID         string `json:"uid"`
	GameID      string `json:"game_id"`
	Status      string `json:"status"`
	LicenseType string `json:"license_type"`
	ExpiresAt   *int64 `json:"expires_at,omitempty"`
	GrantedAt   int64  `json:"granted_at"`
}

type Ban struct {
	ID        int64  `json:"id"`
	UID       string `json:"uid,omitempty"`
	DeviceID  string `json:"device_id,omitempty"`
	IP        string `json:"ip,omitempty"`
	GameID    string `json:"game_id,omitempty"`
	Reason    string `json:"reason"`
	ExpiresAt *int64 `json:"expires_at,omitempty"`
	CreatedAt int64  `json:"created_at"`
	RevokedAt *int64 `json:"revoked_at,omitempty"`
}

type RefreshTokenRecord struct {
	JTI        string
	FamilyID   string
	UID        string
	GameID     string
	TokenHash  string
	DeviceID   string
	ExpiresAt  int64
	RevokedAt  *int64
	ReplacedBy string
	CreatedAt  int64
}

type PhotonConfig struct {
	ID              int64  `json:"id"`
	GameID          string `json:"game_id"`
	Channel         string `json:"channel"`
	MinVersion      string `json:"min_version"`
	MaxVersion      string `json:"max_version"`
	RolloutPercent  int    `json:"rollout_percent"`
	ProviderDefault string `json:"provider_default"`
	AppID           string `json:"app_id"`
	AppVersion      string `json:"app_version"`
	Region          string `json:"region"`
	AuthType        string `json:"auth_type"`
	WebhookSecret   string `json:"webhook_secret,omitempty"`
	Enabled         bool   `json:"enabled"`
	Priority        int    `json:"priority"`
	UpdatedAt       int64  `json:"updated_at"`
}

type Stats struct {
	Users         int64 `json:"users"`
	Games         int64 `json:"games"`
	ActiveBans    int64 `json:"active_bans"`
	MatchResults  int64 `json:"match_results"`
	PhotonConfigs int64 `json:"photon_configs"`
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func isUniqueErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") || strings.Contains(msg, "constraint failed")
}

// --- Users ---

func (d *DB) CreateUserWithPassword(ctx context.Context, u *User) error {
	now := time.Now().Unix()
	if u.CreatedAt == 0 {
		u.CreatedAt = now
	}
	u.UpdatedAt = now
	if u.Level <= 0 {
		u.Level = 1
	}
	if u.MetadataJSON == "" {
		u.MetadataJSON = "{}"
	}
	if u.Status == "" {
		u.Status = "active"
	}
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO users (uid, username, password_hash, nickname, level, exp, avatar_url, metadata_json, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, u.UID, nullableStr(u.Username), nullableStr(u.PasswordHash), u.Nickname, u.Level, u.Exp, u.AvatarURL, u.MetadataJSON, u.Status, u.CreatedAt, u.UpdatedAt)
	if isUniqueErr(err) {
		return ErrAlreadyExists
	}
	return err
}

func (d *DB) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	return d.scanUser(d.sql.QueryRowContext(ctx, `
		SELECT uid, username, password_hash, nickname, level, exp, avatar_url, metadata_json, status, created_at, updated_at
		FROM users WHERE username = ?
	`, username))
}

func (d *DB) GetUserByUID(ctx context.Context, uid string) (*User, error) {
	return d.scanUser(d.sql.QueryRowContext(ctx, `
		SELECT uid, username, password_hash, nickname, level, exp, avatar_url, metadata_json, status, created_at, updated_at
		FROM users WHERE uid = ?
	`, uid))
}

func (d *DB) scanUser(row *sql.Row) (*User, error) {
	var u User
	var username, pw sql.NullString
	err := row.Scan(&u.UID, &username, &pw, &u.Nickname, &u.Level, &u.Exp, &u.AvatarURL, &u.MetadataJSON, &u.Status, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Username = username.String
	u.PasswordHash = pw.String
	return &u, nil
}

func (d *DB) UpdateUserProfile(ctx context.Context, uid string, nickname *string, avatarURL *string, metadataJSON *string) (*User, error) {
	u, err := d.GetUserByUID(ctx, uid)
	if err != nil {
		return nil, err
	}
	if nickname != nil {
		u.Nickname = *nickname
	}
	if avatarURL != nil {
		u.AvatarURL = *avatarURL
	}
	if metadataJSON != nil {
		u.MetadataJSON = *metadataJSON
	}
	u.UpdatedAt = time.Now().Unix()
	_, err = d.sql.ExecContext(ctx, `
		UPDATE users SET nickname = ?, avatar_url = ?, metadata_json = ?, updated_at = ? WHERE uid = ?
	`, u.Nickname, u.AvatarURL, u.MetadataJSON, u.UpdatedAt, uid)
	if err != nil {
		return nil, err
	}
	return u, nil
}

func (d *DB) FindOrCreateDeviceUser(ctx context.Context, deviceID, platform, uid, nickname string) (*User, bool, error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var existingUID string
	err = tx.QueryRowContext(ctx, `SELECT uid FROM device_identities WHERE device_id = ?`, deviceID).Scan(&existingUID)
	if err == nil {
		if err := tx.Commit(); err != nil {
			return nil, false, err
		}
		u, err := d.GetUserByUID(ctx, existingUID)
		return u, false, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}

	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO users (uid, nickname, level, exp, avatar_url, metadata_json, status, created_at, updated_at)
		VALUES (?, ?, 1, 0, '', '{}', 'active', ?, ?)
	`, uid, nickname, now, now); err != nil {
		return nil, false, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO device_identities (device_id, uid, platform, created_at)
		VALUES (?, ?, ?, ?)
	`, deviceID, uid, platform, now); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	u, err := d.GetUserByUID(ctx, uid)
	return u, true, err
}

func (d *DB) FindOrCreateOAuthUser(ctx context.Context, provider, providerUID, newUID, nickname string) (*User, bool, error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var existingUID string
	err = tx.QueryRowContext(ctx, `SELECT uid FROM oauth_identities WHERE provider = ? AND provider_uid = ?`, provider, providerUID).Scan(&existingUID)
	if err == nil {
		if err := tx.Commit(); err != nil {
			return nil, false, err
		}
		u, err := d.GetUserByUID(ctx, existingUID)
		return u, false, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}

	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO users (uid, nickname, level, exp, avatar_url, metadata_json, status, created_at, updated_at)
		VALUES (?, ?, 1, 0, '', '{}', 'active', ?, ?)
	`, newUID, nickname, now, now); err != nil {
		return nil, false, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO oauth_identities (provider, provider_uid, uid, linked_at)
		VALUES (?, ?, ?, ?)
	`, provider, providerUID, newUID, now); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	u, err := d.GetUserByUID(ctx, newUID)
	return u, true, err
}

// --- Games & Entitlements ---

func (d *DB) UpsertGame(ctx context.Context, g *Game) error {
	if g.CreatedAt == 0 {
		g.CreatedAt = time.Now().Unix()
	}
	if g.EntitlementMode == "" {
		g.EntitlementMode = "open"
	}
	if g.Status == "" {
		g.Status = "active"
	}
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO games (game_id, name, app_secret, entitlement_mode, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(game_id) DO UPDATE SET
			name = excluded.name,
			app_secret = excluded.app_secret,
			entitlement_mode = excluded.entitlement_mode,
			status = excluded.status
	`, g.GameID, g.Name, g.AppSecret, g.EntitlementMode, g.Status, g.CreatedAt)
	return err
}

func (d *DB) GetGame(ctx context.Context, gameID string) (*Game, error) {
	var g Game
	err := d.sql.QueryRowContext(ctx, `
		SELECT game_id, name, app_secret, entitlement_mode, status, created_at
		FROM games WHERE game_id = ?
	`, gameID).Scan(&g.GameID, &g.Name, &g.AppSecret, &g.EntitlementMode, &g.Status, &g.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &g, err
}

func (d *DB) ListGames(ctx context.Context) ([]Game, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT game_id, name, entitlement_mode, status, created_at FROM games ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Game
	for rows.Next() {
		var g Game
		if err := rows.Scan(&g.GameID, &g.Name, &g.EntitlementMode, &g.Status, &g.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (d *DB) UpsertEntitlement(ctx context.Context, e *Entitlement) error {
	if e.GrantedAt == 0 {
		e.GrantedAt = time.Now().Unix()
	}
	if e.Status == "" {
		e.Status = "active"
	}
	if e.LicenseType == "" {
		e.LicenseType = "standard"
	}
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO game_entitlements (uid, game_id, status, license_type, expires_at, granted_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(uid, game_id) DO UPDATE SET
			status = excluded.status,
			license_type = excluded.license_type,
			expires_at = excluded.expires_at,
			granted_at = excluded.granted_at
	`, e.UID, e.GameID, e.Status, e.LicenseType, e.ExpiresAt, e.GrantedAt)
	return err
}

// CheckEntitlement returns (owned, licenseType, err).
// For games with entitlement_mode == "open", any active user without a revoked license owns it.
func (d *DB) CheckEntitlement(ctx context.Context, uid, gameID string, now int64) (bool, string, error) {
	g, err := d.GetGame(ctx, gameID)
	if err != nil {
		return false, "", err
	}
	if g.Status != "active" {
		return false, "game_disabled", nil
	}

	var status, licType string
	var expires sql.NullInt64
	err = d.sql.QueryRowContext(ctx, `
		SELECT status, license_type, expires_at FROM game_entitlements WHERE uid = ? AND game_id = ?
	`, uid, gameID).Scan(&status, &licType, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		if g.EntitlementMode == "open" {
			return true, "open_access", nil
		}
		return false, "missing", nil
	}
	if err != nil {
		return false, "", err
	}
	if status != "active" {
		return false, "revoked", nil
	}
	if expires.Valid && expires.Int64 <= now {
		return false, "expired", nil
	}
	return true, licType, nil
}

// --- Bans ---

func (d *DB) CreateBan(ctx context.Context, b *Ban) (*Ban, error) {
	if b.UID == "" && b.DeviceID == "" && b.IP == "" {
		return nil, ErrInvalidBanTarget
	}
	if b.CreatedAt == 0 {
		b.CreatedAt = time.Now().Unix()
	}
	res, err := d.sql.ExecContext(ctx, `
		INSERT INTO bans (uid, device_id, ip, game_id, reason, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, nullableStr(b.UID), nullableStr(b.DeviceID), nullableStr(b.IP), nullableStr(b.GameID), b.Reason, b.ExpiresAt, b.CreatedAt)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	b.ID = id
	return b, nil
}

func (d *DB) RevokeBan(ctx context.Context, id int64) error {
	now := time.Now().Unix()
	res, err := d.sql.ExecContext(ctx, `UPDATE bans SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) ListBans(ctx context.Context, limit int) ([]Ban, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := d.sql.QueryContext(ctx, `
		SELECT id, uid, device_id, ip, game_id, reason, expires_at, created_at, revoked_at
		FROM bans ORDER BY created_at DESC LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Ban
	for rows.Next() {
		var b Ban
		var uid, dev, ip, gid sql.NullString
		var exp, rev sql.NullInt64
		if err := rows.Scan(&b.ID, &uid, &dev, &ip, &gid, &b.Reason, &exp, &b.CreatedAt, &rev); err != nil {
			return nil, err
		}
		b.UID, b.DeviceID, b.IP, b.GameID = uid.String, dev.String, ip.String, gid.String
		if exp.Valid {
			v := exp.Int64
			b.ExpiresAt = &v
		}
		if rev.Valid {
			v := rev.Int64
			b.RevokedAt = &v
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// FindActiveBan returns the first active ban matching any supplied identifier and gameID (or global).
func (d *DB) FindActiveBan(ctx context.Context, uid, deviceID, ip, gameID string, now int64) (*Ban, error) {
	var clauses []string
	var args []any
	if uid != "" {
		clauses = append(clauses, "uid = ?")
		args = append(args, uid)
	}
	if deviceID != "" {
		clauses = append(clauses, "device_id = ?")
		args = append(args, deviceID)
	}
	if ip != "" {
		clauses = append(clauses, "ip = ?")
		args = append(args, ip)
	}
	if len(clauses) == 0 {
		return nil, nil
	}
	args = append(args, gameID, now)
	query := fmt.Sprintf(`
		SELECT id, uid, device_id, ip, game_id, reason, expires_at, created_at
		FROM bans
		WHERE revoked_at IS NULL
		  AND (%s)
		  AND (game_id IS NULL OR game_id = ?)
		  AND (expires_at IS NULL OR expires_at > ?)
		ORDER BY created_at DESC LIMIT 1
	`, strings.Join(clauses, " OR "))
	var b Ban
	var bUID, bDev, bIP, bGID sql.NullString
	var exp sql.NullInt64
	err := d.sql.QueryRowContext(ctx, query, args...).Scan(&b.ID, &bUID, &bDev, &bIP, &bGID, &b.Reason, &exp, &b.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b.UID, b.DeviceID, b.IP, b.GameID = bUID.String, bDev.String, bIP.String, bGID.String
	if exp.Valid {
		v := exp.Int64
		b.ExpiresAt = &v
	}
	return &b, nil
}

// --- Tokens ---

func (d *DB) SaveRefreshToken(ctx context.Context, rec *RefreshTokenRecord) error {
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO refresh_tokens (jti, family_id, uid, game_id, token_hash, device_id, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, rec.JTI, rec.FamilyID, rec.UID, rec.GameID, rec.TokenHash, rec.DeviceID, rec.ExpiresAt, rec.CreatedAt)
	return err
}

// RotateRefreshToken atomically validates an old refresh token, revokes it, and inserts its replacement.
// If an already-replaced token is presented, the entire family is revoked (reuse detection).
func (d *DB) RotateRefreshToken(ctx context.Context, rawOldToken string, newRec *RefreshTokenRecord, now int64) (*RefreshTokenRecord, error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	oldHash := HashToken(rawOldToken)
	var old RefreshTokenRecord
	var rev sql.NullInt64
	var replaced sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT jti, family_id, uid, game_id, token_hash, device_id, expires_at, revoked_at, replaced_by, created_at
		FROM refresh_tokens WHERE token_hash = ?
	`, oldHash).Scan(&old.JTI, &old.FamilyID, &old.UID, &old.GameID, &old.TokenHash, &old.DeviceID, &old.ExpiresAt, &rev, &replaced, &old.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTokenInvalid
	}
	if err != nil {
		return nil, err
	}
	if rev.Valid {
		if replaced.Valid && replaced.String != "" {
			_, _ = tx.ExecContext(ctx, `UPDATE refresh_tokens SET revoked_at = ? WHERE family_id = ? AND revoked_at IS NULL`, now, old.FamilyID)
			_ = tx.Commit()
			return nil, ErrTokenReused
		}
		return nil, ErrTokenInvalid
	}
	if old.ExpiresAt <= now {
		return nil, ErrTokenInvalid
	}

	newRec.FamilyID = old.FamilyID
	newRec.UID = old.UID
	newRec.GameID = old.GameID
	newRec.DeviceID = old.DeviceID
	if _, err := tx.ExecContext(ctx, `
		UPDATE refresh_tokens SET revoked_at = ?, replaced_by = ? WHERE jti = ?
	`, now, newRec.JTI, old.JTI); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO refresh_tokens (jti, family_id, uid, game_id, token_hash, device_id, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, newRec.JTI, newRec.FamilyID, newRec.UID, newRec.GameID, newRec.TokenHash, newRec.DeviceID, newRec.ExpiresAt, newRec.CreatedAt); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &old, nil
}

func (d *DB) RevokeRefreshToken(ctx context.Context, rawToken string, now int64) error {
	_, err := d.sql.ExecContext(ctx, `UPDATE refresh_tokens SET revoked_at = ? WHERE token_hash = ? AND revoked_at IS NULL`, now, HashToken(rawToken))
	return err
}

func (d *DB) RevokeAccessToken(ctx context.Context, jti string, expiresAt int64) error {
	if jti == "" {
		return nil
	}
	_, err := d.sql.ExecContext(ctx, `
		INSERT OR REPLACE INTO revoked_access_tokens (jti, expires_at) VALUES (?, ?)
	`, jti, expiresAt)
	return err
}

func (d *DB) IsAccessTokenRevoked(ctx context.Context, jti string) (bool, error) {
	var found string
	err := d.sql.QueryRowContext(ctx, `SELECT jti FROM revoked_access_tokens WHERE jti = ?`, jti).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (d *DB) PruneExpiredRevocations(ctx context.Context, now int64) error {
	_, err := d.sql.ExecContext(ctx, `DELETE FROM revoked_access_tokens WHERE expires_at <= ?`, now)
	return err
}

// --- Photon Configs ---

func (d *DB) UpsertPhotonConfig(ctx context.Context, c *PhotonConfig) (*PhotonConfig, error) {
	now := time.Now().Unix()
	c.UpdatedAt = now
	if c.Channel == "" {
		c.Channel = "default"
	}
	if c.ProviderDefault == "" {
		c.ProviderDefault = "currentgame"
	}
	if c.AppVersion == "" {
		c.AppVersion = "1.0"
	}
	if c.Region == "" {
		c.Region = "asia"
	}
	if c.AuthType == "" {
		c.AuthType = "custom"
	}
	enabled := 0
	if c.Enabled {
		enabled = 1
	}
	if c.ID > 0 {
		_, err := d.sql.ExecContext(ctx, `
			UPDATE photon_configs SET
				game_id=?, channel=?, min_version=?, max_version=?, rollout_percent=?,
				provider_default=?, app_id=?, app_version=?, region=?, auth_type=?,
				webhook_secret=?, enabled=?, priority=?, updated_at=?
			WHERE id=?
		`, c.GameID, c.Channel, c.MinVersion, c.MaxVersion, c.RolloutPercent,
			c.ProviderDefault, c.AppID, c.AppVersion, c.Region, c.AuthType,
			c.WebhookSecret, enabled, c.Priority, c.UpdatedAt, c.ID)
		return c, err
	}
	res, err := d.sql.ExecContext(ctx, `
		INSERT INTO photon_configs (
			game_id, channel, min_version, max_version, rollout_percent,
			provider_default, app_id, app_version, region, auth_type,
			webhook_secret, enabled, priority, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, c.GameID, c.Channel, c.MinVersion, c.MaxVersion, c.RolloutPercent,
		c.ProviderDefault, c.AppID, c.AppVersion, c.Region, c.AuthType,
		c.WebhookSecret, enabled, c.Priority, c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	c.ID, _ = res.LastInsertId()
	return c, nil
}

func (d *DB) ListPhotonConfigs(ctx context.Context, gameID string) ([]PhotonConfig, error) {
	query := `
		SELECT id, game_id, channel, min_version, max_version, rollout_percent,
		       provider_default, app_id, app_version, region, auth_type,
		       webhook_secret, enabled, priority, updated_at
		FROM photon_configs`
	var args []any
	if gameID != "" {
		query += ` WHERE game_id = ?`
		args = append(args, gameID)
	}
	query += ` ORDER BY priority DESC, id DESC`
	rows, err := d.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PhotonConfig
	for rows.Next() {
		var c PhotonConfig
		var enabled int
		if err := rows.Scan(&c.ID, &c.GameID, &c.Channel, &c.MinVersion, &c.MaxVersion, &c.RolloutPercent,
			&c.ProviderDefault, &c.AppID, &c.AppVersion, &c.Region, &c.AuthType,
			&c.WebhookSecret, &enabled, &c.Priority, &c.UpdatedAt); err != nil {
			return nil, err
		}
		c.Enabled = enabled != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// --- Match Results & Audit Logs ---

func (d *DB) SaveMatchResult(ctx context.Context, gameID, roomID, source, winnerUID, payloadJSON string) error {
	if payloadJSON == "" {
		payloadJSON = "{}"
	}
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO match_results (game_id, room_id, source, winner_uid, payload_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, gameID, roomID, source, winnerUID, payloadJSON, time.Now().Unix())
	return err
}

func (d *DB) WriteAuditLog(ctx context.Context, category, gameID, uid, ip, detailJSON string) error {
	if detailJSON == "" {
		detailJSON = "{}"
	}
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO audit_logs (category, game_id, uid, ip, detail_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, category, gameID, uid, ip, detailJSON, time.Now().Unix())
	return err
}

func (d *DB) GetStats(ctx context.Context) (*Stats, error) {
	now := time.Now().Unix()
	s := &Stats{}
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&s.Users)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM games`).Scan(&s.Games)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM bans WHERE revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)`, now).Scan(&s.ActiveBans)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM match_results`).Scan(&s.MatchResults)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM photon_configs WHERE enabled = 1`).Scan(&s.PhotonConfigs)
	return s, nil
}

func nullableStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}
