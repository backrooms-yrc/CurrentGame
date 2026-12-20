package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	HeaderGameID    = "X-CG-Game-Id"
	HeaderTimestamp = "X-CG-Timestamp"
	HeaderNonce     = "X-CG-Nonce"
	HeaderSignature = "X-CG-Signature"

	DefaultMaxClockSkew = 300 * time.Second
	DefaultNonceTTL     = 10 * time.Minute
)

var (
	ErrMissingHMACHeaders = errors.New("missing HMAC signature headers")
	ErrInvalidTimestamp   = errors.New("timestamp invalid or outside allowed clock skew")
	ErrReplayDetected     = errors.New("nonce replay detected")
	ErrInvalidSignature   = errors.New("HMAC signature mismatch")
)

// NonceStore tracks recently seen request nonces to prevent replay attacks.
type NonceStore struct {
	mu      sync.Mutex
	entries map[string]time.Time
	ttl     time.Duration
	lastGC  time.Time
}

// NewNonceStore creates an in-memory replay cache with the given TTL.
func NewNonceStore(ttl time.Duration) *NonceStore {
	if ttl <= 0 {
		ttl = DefaultNonceTTL
	}
	return &NonceStore{
		entries: make(map[string]time.Time),
		ttl:     ttl,
		lastGC:  time.Now(),
	}
}

// MarkIfNew returns true if key was not seen within TTL and records it atomically.
func (s *NonceStore) MarkIfNew(key string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if now.Sub(s.lastGC) > time.Minute || len(s.entries) > 50000 {
		for k, exp := range s.entries {
			if now.After(exp) {
				delete(s.entries, k)
			}
		}
		s.lastGC = now
	}
	if exp, exists := s.entries[key]; exists && now.Before(exp) {
		return false
	}
	s.entries[key] = now.Add(s.ttl)
	return true
}

// CanonicalString returns the signed canonical representation:
// METHOD\nPATH_WITH_QUERY\nTIMESTAMP\nNONCE\nSHA256_HEX(BODY)
func CanonicalString(method, pathWithQuery, timestamp, nonce string, body []byte) string {
	return strings.ToUpper(method) + "\n" +
		pathWithQuery + "\n" +
		timestamp + "\n" +
		nonce + "\n" +
		SHA256Hex(body)
}

// ComputeSignature calculates hex-encoded HMAC-SHA256 over the canonical string.
func ComputeSignature(secret, method, pathWithQuery, timestamp, nonce string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(CanonicalString(method, pathWithQuery, timestamp, nonce, body)))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyRequest validates timestamp window, nonce uniqueness, and HMAC-SHA256 signature.
func VerifyRequest(
	store *NonceStore,
	secret string,
	gameID string,
	method string,
	pathWithQuery string,
	timestamp string,
	nonce string,
	signature string,
	body []byte,
	now time.Time,
	maxSkew time.Duration,
) error {
	if gameID == "" || timestamp == "" || nonce == "" || signature == "" {
		return ErrMissingHMACHeaders
	}
	if len(nonce) < 8 || len(nonce) > 128 {
		return ErrInvalidSignature
	}
	if maxSkew <= 0 {
		maxSkew = DefaultMaxClockSkew
	}
	tsSec, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return ErrInvalidTimestamp
	}
	reqTime := time.Unix(tsSec, 0)
	diff := now.Sub(reqTime)
	if diff < 0 {
		diff = -diff
	}
	if diff > maxSkew {
		return ErrInvalidTimestamp
	}

	expected := ComputeSignature(secret, method, pathWithQuery, timestamp, nonce, body)
	sigLower := strings.ToLower(strings.TrimSpace(signature))
	if len(sigLower) != len(expected) || !hmac.Equal([]byte(sigLower), []byte(expected)) {
		return ErrInvalidSignature
	}

	if store != nil && !store.MarkIfNew(gameID+":"+nonce, now) {
		return ErrReplayDetected
	}
	return nil
}

// SignTicket creates a short HMAC-signed token (used for KCP UDP channel tickets).
func SignTicket(secret, payload string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyTicket checks a ticket signature using constant-time comparison.
func VerifyTicket(secret, payload, sig string) bool {
	expected := SignTicket(secret, payload)
	return hmac.Equal([]byte(strings.ToLower(sig)), []byte(expected))
}
