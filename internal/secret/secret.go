// Package secret encrypts values that must be recovered later, so that a copy
// of the database alone does not reveal them.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"errors"
)

const KeySize = 32

var ErrNoKey = errors.New("no secret key is configured")

// Box encrypts with AES-256-GCM. The zero value has no key and refuses to work.
type Box struct{ aead cipher.AEAD }

// NewBox returns a box for a key of KeySize bytes. An empty key gives the zero box.
func NewBox(key []byte) (Box, error) {
	if len(key) == 0 {
		return Box{}, nil
	}
	if len(key) != KeySize {
		return Box{}, errors.New("the secret key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return Box{}, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	return Box{aead}, err
}

// Seal encrypts value. The same context, which names what the value belongs
// to, is needed to open it, so a value cannot be moved to another record.
func (b Box) Seal(value []byte, context string) ([]byte, error) {
	if b.aead == nil {
		return nil, ErrNoKey
	}
	return b.aead.Seal(nil, nil, value, []byte(context)), nil
}

func (b Box) Open(sealed []byte, context string) ([]byte, error) {
	if b.aead == nil {
		return nil, ErrNoKey
	}
	value, err := b.aead.Open(nil, nil, sealed, []byte(context))
	if err != nil {
		return nil, errors.New("cannot decrypt a stored secret; was SIMPLEPANEL_SECRET_KEY changed?")
	}
	return value, nil
}
