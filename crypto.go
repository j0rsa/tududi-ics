package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
)

// The feed token is the user's tududi API key sealed with AES-256-GCM:
//
//	base64url( version(1) | nonce(12) | ciphertext+tag )
//
// A leaked feed URL therefore exposes only this read-only feed, not the API key.
// Revoking the API key in tududi kills every feed URL made from it.

const tokenVersion byte = 1

var (
	tokenAAD      = []byte("tududi-ics/v1")
	errBadToken   = errors.New("invalid feed token")
	tokenOverhead = 1 + 12 + 16
)

type Sealer struct {
	aead cipher.AEAD
}

// NewSealer derives the AES key from ENCRYPTION_KEY with SHA-256, so any long random string works.
func NewSealer(secret string) (*Sealer, error) {
	if len(secret) < 32 {
		return nil, errors.New("encryption key must be at least 32 characters")
	}
	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: aead}, nil
}

func (s *Sealer) Seal(plaintext string) (string, error) {
	out := make([]byte, 1+s.aead.NonceSize(), tokenOverhead+len(plaintext))
	out[0] = tokenVersion
	nonce := out[1:]
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out = s.aead.Seal(out, nonce, []byte(plaintext), tokenAAD)
	return base64.RawURLEncoding.EncodeToString(out), nil
}

func (s *Sealer) Open(token string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) < tokenOverhead || raw[0] != tokenVersion {
		return "", errBadToken
	}
	ns := s.aead.NonceSize()
	plain, err := s.aead.Open(nil, raw[1:1+ns], raw[1+ns:], tokenAAD)
	if err != nil {
		return "", errBadToken
	}
	return string(plain), nil
}
