// Package keys separates signing, challenge and storage keys by purpose.
package keys

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

type Ring struct {
	current string
	keys    map[string][]byte
}

func Parse(value string) (*Ring, error) {
	r := &Ring{keys: make(map[string][]byte)}
	for _, s := range strings.Split(value, ",") {
		b, err := hex.DecodeString(strings.TrimSpace(s))
		if err != nil || len(b) != 32 {
			return nil, errors.New("DTROS_AUTH_KEYS requires 32-byte hex keys")
		}
		hash := sha256.Sum256(b)
		id := hex.EncodeToString(hash[:8])
		if r.current == "" {
			r.current = id
		}
		r.keys[id] = b
	}
	return r, nil
}

func (r *Ring) Current() string { return r.current }

func (r *Ring) Derive(id, purpose string) ([]byte, error) {
	key, ok := r.keys[id]
	if !ok {
		return nil, errors.New("unknown key")
	}
	return hkdf.Key(sha256.New, key, nil, "dtros/"+purpose, 32)
}

func (r *Ring) MAC(purpose, value string) []byte {
	key, _ := r.Derive(r.current, purpose)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(value))
	return mac.Sum(nil)
}

func (r *Ring) box(id string) (cipher.AEAD, error) {
	key, err := r.Derive(id, "sealed")
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (r *Ring) Seal(label string, plain []byte) ([]byte, error) {
	box, err := r.box(r.current)
	if err != nil {
		return nil, err
	}
	return box.Seal([]byte(r.current), nil, plain, []byte(label)), nil
}

func (r *Ring) Open(label string, data []byte) ([]byte, error) {
	if len(data) < 16 {
		return nil, errors.New("invalid sealed value")
	}
	box, err := r.box(string(data[:16]))
	if err != nil {
		return nil, err
	}
	return box.Open(nil, nil, data[16:], []byte(label))
}
