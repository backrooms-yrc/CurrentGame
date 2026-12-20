package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OAuthIdentity is the verified external identity returned by an OAuthVerifier.
type OAuthIdentity struct {
	Provider    string
	ProviderUID string
	Nickname    string
}

// OAuthVerifier validates an external OAuth access token server-to-server.
type OAuthVerifier interface {
	Verify(ctx context.Context, token string) (*OAuthIdentity, error)
}

// CurrentStationVerifier verifies CurrentStation passport tokens via RFC 7662 introspection.
type CurrentStationVerifier struct {
	BaseURL    string
	ClientID   string
	HTTPClient *http.Client
}

// NewCurrentStationVerifier creates a verifier targeting CurrentStation (e.g. https://music.20110208.xyz/cm).
func NewCurrentStationVerifier(baseURL, clientID string) *CurrentStationVerifier {
	return &CurrentStationVerifier{
		BaseURL:  strings.TrimRight(baseURL, "/"),
		ClientID: strings.TrimSpace(clientID),
		HTTPClient: &http.Client{
			Timeout: 8 * time.Second,
		},
	}
}

func (v *CurrentStationVerifier) Verify(ctx context.Context, token string) (*OAuthIdentity, error) {
	if v.BaseURL == "" || v.ClientID == "" {
		return nil, errors.New("currentstation oauth is not configured")
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("empty oauth token")
	}
	payload, _ := json.Marshal(map[string]string{
		"client_id": v.ClientID,
		"token":     token,
	})
	endpoint := v.BaseURL + "/oauth/introspect"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := v.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("passport unreachable: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("passport returned HTTP %d", resp.StatusCode)
	}
	var res struct {
		Active   bool   `json:"active"`
		Sub      string `json:"sub"`
		Username string `json:"username"`
		Nickname string `json:"nickname"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("invalid passport response: %w", err)
	}
	if !res.Active || res.Sub == "" {
		return nil, errors.New("oauth token inactive")
	}
	nick := res.Nickname
	if nick == "" {
		nick = res.Username
	}
	if nick == "" {
		nick = "Player_" + res.Sub
	}
	return &OAuthIdentity{
		Provider:    "currentstation",
		ProviderUID: res.Sub,
		Nickname:    nick,
	}, nil
}
