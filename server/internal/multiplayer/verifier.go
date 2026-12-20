package multiplayer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/backrooms-yrc/CurrentGame/server/internal/auth"
)

// TokenVerifier validates a client token with the authoritative Auth service.
// Multiplayer servers MUST never accept unverified or locally forged tokens.
type TokenVerifier interface {
	Verify(ctx context.Context, token, gameID, ip string) (*auth.IntrospectResult, error)
}

// DirectIntrospectVerifier calls the in-process Auth service (single-binary mode).
type DirectIntrospectVerifier struct {
	Svc *auth.Service
}

func (v *DirectIntrospectVerifier) Verify(ctx context.Context, token, gameID, ip string) (*auth.IntrospectResult, error) {
	return v.Svc.IntrospectToken(ctx, token, gameID, ip), nil
}

// HTTPIntrospectVerifier calls a remote Auth server over HTTP (split microservice mode).
type HTTPIntrospectVerifier struct {
	AuthBaseURL string
	InternalKey string
	Client      *http.Client
}

func NewHTTPIntrospectVerifier(baseURL, internalKey string) *HTTPIntrospectVerifier {
	return &HTTPIntrospectVerifier{
		AuthBaseURL: strings.TrimRight(baseURL, "/"),
		InternalKey: internalKey,
		Client: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

func (v *HTTPIntrospectVerifier) Verify(ctx context.Context, token, gameID, ip string) (*auth.IntrospectResult, error) {
	body, _ := json.Marshal(map[string]string{
		"token":   token,
		"game_id": gameID,
		"ip":      ip,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.AuthBaseURL+"/v1/internal/tokens/introspect", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CG-Internal-Key", v.InternalKey)

	resp, err := v.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("auth service unreachable: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth introspect HTTP %d", resp.StatusCode)
	}
	var env struct {
		Code int                    `json:"code"`
		Data *auth.IntrospectResult `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || env.Data == nil {
		return nil, fmt.Errorf("invalid introspect payload")
	}
	return env.Data, nil
}
