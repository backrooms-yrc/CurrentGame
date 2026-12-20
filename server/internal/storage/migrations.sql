CREATE TABLE IF NOT EXISTS users (
    uid TEXT PRIMARY KEY,
    username TEXT UNIQUE,
    password_hash TEXT,
    nickname TEXT NOT NULL DEFAULT '',
    level INTEGER NOT NULL DEFAULT 1,
    exp INTEGER NOT NULL DEFAULT 0,
    avatar_url TEXT NOT NULL DEFAULT '',
    metadata_json TEXT NOT NULL DEFAULT '{}',
    status TEXT NOT NULL DEFAULT 'active',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS device_identities (
    device_id TEXT PRIMARY KEY,
    uid TEXT NOT NULL,
    platform TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    FOREIGN KEY (uid) REFERENCES users(uid) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS oauth_identities (
    provider TEXT NOT NULL,
    provider_uid TEXT NOT NULL,
    uid TEXT NOT NULL,
    linked_at INTEGER NOT NULL,
    PRIMARY KEY (provider, provider_uid),
    FOREIGN KEY (uid) REFERENCES users(uid) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS games (
    game_id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    app_secret TEXT NOT NULL,
    entitlement_mode TEXT NOT NULL DEFAULT 'open', -- open | license_required
    status TEXT NOT NULL DEFAULT 'active',
    created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS game_entitlements (
    uid TEXT NOT NULL,
    game_id TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active', -- active | revoked
    license_type TEXT NOT NULL DEFAULT 'standard',
    expires_at INTEGER, -- NULL = permanent
    granted_at INTEGER NOT NULL,
    PRIMARY KEY (uid, game_id),
    FOREIGN KEY (uid) REFERENCES users(uid) ON DELETE CASCADE,
    FOREIGN KEY (game_id) REFERENCES games(game_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS bans (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    uid TEXT,
    device_id TEXT,
    ip TEXT,
    game_id TEXT, -- NULL = global platform ban
    reason TEXT NOT NULL DEFAULT '',
    expires_at INTEGER, -- NULL = permanent
    created_at INTEGER NOT NULL,
    revoked_at INTEGER
);
CREATE INDEX IF NOT EXISTS idx_bans_uid ON bans(uid);
CREATE INDEX IF NOT EXISTS idx_bans_device ON bans(device_id);
CREATE INDEX IF NOT EXISTS idx_bans_ip ON bans(ip);

CREATE TABLE IF NOT EXISTS refresh_tokens (
    jti TEXT PRIMARY KEY,
    family_id TEXT NOT NULL,
    uid TEXT NOT NULL,
    game_id TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    device_id TEXT NOT NULL DEFAULT '',
    expires_at INTEGER NOT NULL,
    revoked_at INTEGER,
    replaced_by TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (uid) REFERENCES users(uid) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_refresh_family ON refresh_tokens(family_id);
CREATE INDEX IF NOT EXISTS idx_refresh_uid ON refresh_tokens(uid);

CREATE TABLE IF NOT EXISTS revoked_access_tokens (
    jti TEXT PRIMARY KEY,
    expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_revoked_atk_exp ON revoked_access_tokens(expires_at);

CREATE TABLE IF NOT EXISTS photon_configs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    game_id TEXT NOT NULL,
    channel TEXT NOT NULL DEFAULT 'default',
    min_version TEXT NOT NULL DEFAULT '',
    max_version TEXT NOT NULL DEFAULT '',
    rollout_percent INTEGER NOT NULL DEFAULT 100,
    provider_default TEXT NOT NULL DEFAULT 'currentgame', -- currentgame | photon
    app_id TEXT NOT NULL DEFAULT '',
    app_version TEXT NOT NULL DEFAULT '1.0',
    region TEXT NOT NULL DEFAULT 'asia',
    auth_type TEXT NOT NULL DEFAULT 'custom', -- none | custom
    webhook_secret TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 1,
    priority INTEGER NOT NULL DEFAULT 0,
    updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_photon_cfg_game ON photon_configs(game_id, channel, enabled, priority);

CREATE TABLE IF NOT EXISTS match_results (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    game_id TEXT NOT NULL,
    room_id TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL DEFAULT 'selfhosted', -- selfhosted | photon | client_rpc
    winner_uid TEXT NOT NULL DEFAULT '',
    payload_json TEXT NOT NULL DEFAULT '{}',
    created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    category TEXT NOT NULL,
    game_id TEXT NOT NULL DEFAULT '',
    uid TEXT NOT NULL DEFAULT '',
    ip TEXT NOT NULL DEFAULT '',
    detail_json TEXT NOT NULL DEFAULT '{}',
    created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_logs(created_at);
