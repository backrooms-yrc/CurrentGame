package multiplayer

import "encoding/json"

// Codec abstracts wire serialization (JSON default, MessagePack drop-in later).
type Codec interface {
	Name() string
	Encode(env *Envelope) ([]byte, error)
	Decode(raw []byte) (*Envelope, error)
}

// JSONCodec implements Codec using standard encoding/json.
type JSONCodec struct{}

func (JSONCodec) Name() string { return "json" }

func (JSONCodec) Encode(env *Envelope) ([]byte, error) {
	return json.Marshal(env)
}

func (JSONCodec) Decode(raw []byte) (*Envelope, error) {
	var env Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	return &env, nil
}
