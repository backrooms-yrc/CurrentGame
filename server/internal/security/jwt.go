package security

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// AccessClaims carries CurrentGame JWT claims required by auth & multiplayer.
type AccessClaims struct {
	UID    string `json:"uid"`
	GameID string `json:"game_id"`
	Nonce  string `json:"nonce"`
	Typ    string `json:"typ"`
	jwt.RegisteredClaims
}

// JWTManager signs and verifies HS256 access tokens.
type JWTManager struct {
	secret    []byte
	accessTTL time.Duration
	issuer    string
	nowFn     func() time.Time
}

// NewJWTManager builds a JWTManager with the given secret and TTL.
func NewJWTManager(secret string, accessTTL time.Duration) *JWTManager {
	if accessTTL <= 0 {
		accessTTL = 2 * time.Hour
	}
	return &JWTManager{
		secret:    []byte(secret),
		accessTTL: accessTTL,
		issuer:    "currentgame",
		nowFn:     time.Now,
	}
}

// SetClock overrides time source (for unit tests).
func (m *JWTManager) SetClock(fn func() time.Time) {
	if fn != nil {
		m.nowFn = fn
	}
}

// AccessTTL returns the configured access token lifetime.
func (m *JWTManager) AccessTTL() time.Duration {
	return m.accessTTL
}

// IssueAccessToken creates a signed JWT containing uid, game_id, exp, nonce, jti.
func (m *JWTManager) IssueAccessToken(uid, gameID string) (token string, jti string, nonce string, expiresAt time.Time, err error) {
	now := m.nowFn().UTC()
	expiresAt = now.Add(m.accessTTL)
	jti = "atk_" + RandomHex(16)
	nonce = RandomHex(12)

	claims := AccessClaims{
		UID:    uid,
		GameID: gameID,
		Nonce:  nonce,
		Typ:    "access",
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        jti,
			Subject:   uid,
			Issuer:    m.issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now.Add(-30 * time.Second)),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}

	t := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := t.SignedString(m.secret)
	if err != nil {
		return "", "", "", time.Time{}, err
	}
	return signed, jti, nonce, expiresAt, nil
}

// VerifyAccessToken validates signature, algorithm, type, and expiration.
func (m *JWTManager) VerifyAccessToken(tokenStr string) (*AccessClaims, error) {
	if tokenStr == "" {
		return nil, errors.New("empty token")
	}
	claims := &AccessClaims{}
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithTimeFunc(m.nowFn),
		jwt.WithIssuer(m.issuer),
	)
	tok, err := parser.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return m.secret, nil
	})
	if err != nil || !tok.Valid {
		return nil, fmt.Errorf("invalid token: %w", err)
	}
	if claims.Typ != "access" || claims.UID == "" || claims.GameID == "" || claims.ID == "" || claims.Nonce == "" {
		return nil, errors.New("token claims incomplete")
	}
	return claims, nil
}

// RandomHex generates n random bytes encoded as lowercase hex.
func RandomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// SHA256Hex returns the lowercase SHA-256 hex digest of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
