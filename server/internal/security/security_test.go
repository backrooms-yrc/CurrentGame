package security

import (
	"testing"
	"time"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("s3cr3tPass!")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !VerifyPassword("s3cr3tPass!", hash) {
		t.Fatal("expected password to verify")
	}
	if VerifyPassword("wrongPass", hash) {
		t.Fatal("expected wrong password to fail")
	}
}

func TestJWTIssueVerifyAndExpiry(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	mgr := NewJWTManager("unit-test-secret-key", 2*time.Hour)
	mgr.SetClock(func() time.Time { return now })

	tok, jti, nonce, exp, err := mgr.IssueAccessToken("u_123", "demo_game")
	if err != nil {
		t.Fatalf("issue failed: %v", err)
	}
	if jti == "" || nonce == "" || exp.Sub(now) != 2*time.Hour {
		t.Fatalf("unexpected token metadata: jti=%s nonce=%s exp=%v", jti, nonce, exp)
	}

	claims, err := mgr.VerifyAccessToken(tok)
	if err != nil {
		t.Fatalf("verify failed: %v", err)
	}
	if claims.UID != "u_123" || claims.GameID != "demo_game" || claims.Nonce != nonce || claims.ID != jti {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	// Expire token
	mgr.SetClock(func() time.Time { return now.Add(2*time.Hour + time.Minute) })
	if _, err := mgr.VerifyAccessToken(tok); err == nil {
		t.Fatal("expected expired token error")
	}
}

func TestHMACAntiReplay(t *testing.T) {
	store := NewNonceStore(10 * time.Minute)
	now := time.Unix(1700000000, 0)
	ts := "1700000000"
	nonce := "nonce12345678"
	body := []byte(`{"hello":"world"}`)
	sig := ComputeSignature("app-secret", "POST", "/v1/auth/login/guest?a=1", ts, nonce, body)

	if err := VerifyRequest(store, "app-secret", "g1", "POST", "/v1/auth/login/guest?a=1", ts, nonce, sig, body, now, 300*time.Second); err != nil {
		t.Fatalf("expected valid HMAC, got %v", err)
	}
	// Replay must be rejected
	if err := VerifyRequest(store, "app-secret", "g1", "POST", "/v1/auth/login/guest?a=1", ts, nonce, sig, body, now, 300*time.Second); err != ErrReplayDetected {
		t.Fatalf("expected ErrReplayDetected, got %v", err)
	}
	// Clock skew exceeded
	if err := VerifyRequest(store, "app-secret", "g1", "POST", "/v1/auth/login/guest?a=1", "1699990000", "nonce87654321", sig, body, now, 300*time.Second); err != ErrInvalidTimestamp {
		t.Fatalf("expected ErrInvalidTimestamp, got %v", err)
	}
	// Wrong secret
	if err := VerifyRequest(store, "wrong-secret", "g1", "POST", "/v1/auth/login/guest?a=1", ts, "nonceABCDEFGH", sig, body, now, 300*time.Second); err != ErrInvalidSignature {
		t.Fatalf("expected ErrInvalidSignature, got %v", err)
	}
}
