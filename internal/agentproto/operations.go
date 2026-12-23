package agentproto

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type Validator interface{ Validate() error }

// Operation is one thing an agent can be asked to do. In and Out are its input
// and result schemas. There must never be an operation that takes a command.
type Operation[In, Out Validator] struct {
	Name string
	// Permission is what a user needs to trigger the operation.
	Permission string
	// Timeout applies on both sides.
	Timeout time.Duration
}

var (
	ListServices = Operation[Empty, ServiceList]{
		Name: "system.services.list", Permission: "servers.read", Timeout: 15 * time.Second,
	}
	// RotateCredentials makes the agent prepare a new key. The current one
	// stays valid until the agent has connected with the new one.
	RotateCredentials = Operation[Empty, NewKey]{
		Name: "agent.credentials.rotate", Permission: "servers.manage", Timeout: 15 * time.Second,
	}
)

type Empty struct{}

func (Empty) Validate() error { return nil }

type NewKey struct {
	PublicKey []byte `json:"public_key"`
}

func (k NewKey) Validate() error {
	if len(k.PublicKey) != ed25519.PublicKeySize {
		return errors.New("invalid public key")
	}
	return nil
}

type Service struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Active      string `json:"active"` // systemd's state, such as active or failed
	Sub         string `json:"sub"`    // systemd's detailed state, such as running
}

type ServiceList []Service

func (l ServiceList) Validate() error {
	if len(l) > 2000 {
		return errors.New("too many services")
	}
	for _, s := range l {
		if s.Name == "" || !short(s.Name, s.Description, s.Active, s.Sub) {
			return errors.New("invalid service")
		}
	}
	return nil
}

// Decode parses and validates what an agent reports. Unknown fields are ignored
// so that a newer agent can talk to an older control plane.
func Decode[T Validator](data []byte) (T, error) {
	return decode[T](json.NewDecoder(bytes.NewReader(data)))
}

func decode[T Validator](d *json.Decoder) (v T, err error) {
	if err := d.Decode(&v); err != nil {
		return v, fmt.Errorf("malformed payload: %w", err)
	}
	return v, v.Validate()
}

// Handler performs an operation on the agent.
type Handler func(ctx context.Context, input []byte) (any, error)

// Handle adds input validation and the timeout to an implementation.
func Handle[In, Out Validator](op Operation[In, Out], do func(context.Context, In) (Out, error)) (string, Handler) {
	return op.Name, func(ctx context.Context, input []byte) (any, error) {
		// Strict, because ignoring part of a request could change its meaning.
		d := json.NewDecoder(bytes.NewReader(input))
		d.DisallowUnknownFields()
		in, err := decode[In](d)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, op.Timeout)
		defer cancel()
		return do(ctx, in)
	}
}
