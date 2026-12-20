package config

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime configuration for CurrentGame services.
type Config struct {
	HTTPAddr              string
	KCPAddr               string
	DBPath                string
	JWTSecret             string
	InternalKey           string
	AdminKey              string
	HMACMode              string // "strict" or "optional"
	AccessTTL             time.Duration
	RefreshTTL            time.Duration
	PublicBaseURL         string
	PublicWSURL           string
	PublicKCPAddr         string
	CurrentStationBase    string
	CurrentStationClient  string
	SeedDemoGame          string
	SeedDemoSecret        string
	SeedDemoEntitlement   string // "open" or "license_required"
	AuthServiceURL        string // Used by standalone cg-multiplayer
	OpenAPIPath           string
	MaxWSConnections      int
	MaxRoomPlayers        int
	MaxRelayPayloadBytes  int
	HeartbeatTimeout      time.Duration
	AuthHandshakeTimeout  time.Duration
	KCPTicketSecret       string
	AllowedOrigins        []string
}

// Load reads configuration from environment variables with safe defaults.
func Load() *Config {
	httpAddr := envStr("CG_HTTP_ADDR", "127.0.0.1:3080")
	publicBase := strings.TrimRight(envStr("CG_PUBLIC_BASE_URL", "http://"+httpAddr), "/")
	publicWS := envStr("CG_PUBLIC_WS_URL", deriveWSURL(publicBase))
	kcpAddr := strings.TrimSpace(os.Getenv("CG_KCP_ADDR"))
	publicKCP := envStr("CG_PUBLIC_KCP_ADDR", kcpAddr)

	jwtSecret := os.Getenv("CG_JWT_SECRET")
	internalKey := os.Getenv("CG_INTERNAL_KEY")
	adminKey := os.Getenv("CG_ADMIN_KEY")
	kcpSecret := os.Getenv("CG_KCP_TICKET_SECRET")
	if kcpSecret == "" {
		kcpSecret = internalKey
	}

	hmacMode := strings.ToLower(envStr("CG_HMAC_MODE", "strict"))
	if hmacMode != "optional" {
		hmacMode = "strict"
	}

	originsRaw := envStr("CG_ALLOWED_ORIGINS", "*")
	var origins []string
	for _, o := range strings.Split(originsRaw, ",") {
		o = strings.TrimSpace(o)
		if o != "" {
			origins = append(origins, o)
		}
	}

	return &Config{
		HTTPAddr:             httpAddr,
		KCPAddr:              kcpAddr,
		DBPath:               envStr("CG_DB_PATH", "./data/currentgame.db"),
		JWTSecret:            jwtSecret,
		InternalKey:          internalKey,
		AdminKey:             adminKey,
		HMACMode:             hmacMode,
		AccessTTL:            envDuration("CG_ACCESS_TTL", 2*time.Hour),
		RefreshTTL:           envDuration("CG_REFRESH_TTL", 720*time.Hour),
		PublicBaseURL:        publicBase,
		PublicWSURL:          publicWS,
		PublicKCPAddr:        publicKCP,
		CurrentStationBase:   strings.TrimRight(os.Getenv("CG_CURRENTSTATION_BASE"), "/"),
		CurrentStationClient: strings.TrimSpace(os.Getenv("CG_CURRENTSTATION_CLIENT_ID")),
		SeedDemoGame:         strings.TrimSpace(os.Getenv("CG_SEED_DEMO_GAME")),
		SeedDemoSecret:       strings.TrimSpace(os.Getenv("CG_SEED_DEMO_SECRET")),
		SeedDemoEntitlement:  envStr("CG_SEED_DEMO_ENTITLEMENT", "open"),
		AuthServiceURL:       strings.TrimRight(envStr("CG_AUTH_SERVICE_URL", "http://127.0.0.1:3080"), "/"),
		OpenAPIPath:          envStr("CG_OPENAPI_PATH", "../docs/openapi.yaml"),
		MaxWSConnections:     envInt("CG_MAX_WS_CONNECTIONS", 2000),
		MaxRoomPlayers:       envInt("CG_MAX_ROOM_PLAYERS", 32),
		MaxRelayPayloadBytes: envInt("CG_MAX_RELAY_PAYLOAD_BYTES", 64*1024),
		HeartbeatTimeout:     envDuration("CG_HEARTBEAT_TIMEOUT", 30*time.Second),
		AuthHandshakeTimeout: envDuration("CG_AUTH_HANDSHAKE_TIMEOUT", 5*time.Second),
		KCPTicketSecret:      kcpSecret,
		AllowedOrigins:       origins,
	}
}

// EnsureEphemeralSecrets fills missing secrets for local dev only; callers should
// log a warning when secrets were not explicitly provided.
func (c *Config) EnsureEphemeralSecrets() (generated []string) {
	if c.JWTSecret == "" {
		c.JWTSecret = randomHex(32)
		generated = append(generated, "CG_JWT_SECRET")
	}
	if c.InternalKey == "" {
		c.InternalKey = randomHex(24)
		generated = append(generated, "CG_INTERNAL_KEY")
	}
	if c.AdminKey == "" {
		c.AdminKey = randomHex(24)
		generated = append(generated, "CG_ADMIN_KEY")
	}
	if c.KCPTicketSecret == "" {
		c.KCPTicketSecret = randomHex(24)
		generated = append(generated, "CG_KCP_TICKET_SECRET")
	}
	return generated
}

func envStr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
		if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
	}
	return fallback
}

func deriveWSURL(httpBase string) string {
	if strings.HasPrefix(httpBase, "https://") {
		return "wss://" + strings.TrimPrefix(httpBase, "https://") + "/v1/ws"
	}
	if strings.HasPrefix(httpBase, "http://") {
		return "ws://" + strings.TrimPrefix(httpBase, "http://") + "/v1/ws"
	}
	return "ws://127.0.0.1:3080/v1/ws"
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
