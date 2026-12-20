package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/backrooms-yrc/CurrentGame/server/internal/storage"
)

// RPCHandler validates a server-side anti-cheat RPC action.
type RPCHandler func(ctx context.Context, uid, gameID string, payload json.RawMessage) (map[string]any, error)

// ValidateRegistry stores extensible server-side authoritative validation RPC handlers.
type ValidateRegistry struct {
	mu       sync.RWMutex
	handlers map[string]RPCHandler
}

// NewValidateRegistry initializes the registry with built-in sample anti-cheat validators.
func NewValidateRegistry(db *storage.DB) *ValidateRegistry {
	r := &ValidateRegistry{
		handlers: make(map[string]RPCHandler),
	}

	// Built-in example: validate damage calculation bounds server-side.
	r.Register("damage_check", func(ctx context.Context, uid, gameID string, payload json.RawMessage) (map[string]any, error) {
		var p struct {
			BaseDamage float64 `json:"base_damage"`
			Multiplier float64 `json:"multiplier"`
			Claimed    float64 `json:"claimed"`
			TargetUID  string  `json:"target_uid"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, fmt.Errorf("invalid payload: %w", err)
		}
		if p.BaseDamage < 0 || p.BaseDamage > 10000 || p.Multiplier < 0 || p.Multiplier > 10 {
			_ = db.WriteAuditLog(ctx, "anticheat_reject", gameID, uid, "", string(payload))
			return map[string]any{"valid": false, "reason": "damage_out_of_bounds"}, nil
		}
		expected := p.BaseDamage * p.Multiplier
		if p.Multiplier == 0 {
			expected = p.BaseDamage
		}
		valid := p.Claimed >= 0 && p.Claimed <= expected*1.05+1.0
		if !valid {
			_ = db.WriteAuditLog(ctx, "anticheat_reject", gameID, uid, "", string(payload))
		}
		return map[string]any{
			"valid":           valid,
			"expected_damage": expected,
			"claimed_damage":  p.Claimed,
			"target_uid":      p.TargetUID,
		}, nil
	})

	// Built-in example: validate resource/currency deduction request.
	r.Register("currency_deduct", func(ctx context.Context, uid, gameID string, payload json.RawMessage) (map[string]any, error) {
		var p struct {
			Currency string `json:"currency"`
			Amount   int64  `json:"amount"`
			Balance  int64  `json:"balance"`
			ItemID   string `json:"item_id"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, fmt.Errorf("invalid payload: %w", err)
		}
		if p.Amount <= 0 || p.Amount > 10000000 {
			return map[string]any{"valid": false, "reason": "invalid_amount"}, nil
		}
		if p.Balance < p.Amount {
			return map[string]any{"valid": false, "reason": "insufficient_balance"}, nil
		}
		_ = db.WriteAuditLog(ctx, "currency_deduct", gameID, uid, "", string(payload))
		return map[string]any{
			"valid":       true,
			"currency":    p.Currency,
			"deducted":    p.Amount,
			"new_balance": p.Balance - p.Amount,
			"item_id":     p.ItemID,
		}, nil
	})

	// Built-in example: persist match result summary.
	r.Register("match_report", func(ctx context.Context, uid, gameID string, payload json.RawMessage) (map[string]any, error) {
		var p struct {
			RoomID    string `json:"room_id"`
			WinnerUID string `json:"winner_uid"`
		}
		_ = json.Unmarshal(payload, &p)
		if err := db.SaveMatchResult(ctx, gameID, p.RoomID, "client_rpc", p.WinnerUID, string(payload)); err != nil {
			return nil, err
		}
		return map[string]any{"valid": true, "recorded": true, "room_id": p.RoomID}, nil
	})

	return r
}

func (r *ValidateRegistry) Register(action string, handler RPCHandler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[action] = handler
}

func (r *ValidateRegistry) Execute(ctx context.Context, action, uid, gameID string, payload json.RawMessage) (map[string]any, bool, error) {
	r.mu.RLock()
	h, ok := r.handlers[action]
	r.mu.RUnlock()
	if !ok {
		return nil, false, nil
	}
	res, err := h(ctx, uid, gameID, payload)
	return res, true, err
}
