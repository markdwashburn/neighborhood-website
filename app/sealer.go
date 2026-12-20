package main

// Encrypting the authenticator secrets kept in the database, with a key that
// lives outside it.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// keyFileName is the encryption key's file name in the keys folder.
const keyFileName = "totp.key"

// Sealer encrypts and decrypts authenticator secrets (AES-256-GCM).
type Sealer struct {
	aead cipher.AEAD
}

// OpenSealer reads the encryption key from the keys folder, making a new random
// key the first time.
func OpenSealer(keysDir string) (*Sealer, error) {
	file := filepath.Join(keysDir, keyFileName)
	key, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		_, _ = rand.Read(key) // never fails
		// O_EXCL: never overwrite a key, which would make every stored secret unreadable.
		var f *os.File
		if f, err = os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); err == nil {
			_, err = f.Write(key)
			err = errors.Join(err, f.Close())
		}
	}
	if err != nil {
		return nil, fmt.Errorf("encryption key: %w", err)
	}
	return newSealer(key)
}

func newSealer(key []byte) (*Sealer, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("encryption key: %d bytes long, want 32", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("encryption key: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("encryption key: %w", err)
	}
	return &Sealer{aead: aead}, nil
}

// owner ties an encrypted secret to one person, so it can't be copied onto
// another account.
func owner(userID int64) []byte {
	return binary.BigEndian.AppendUint64([]byte("totp secret of user "), uint64(userID)) //nolint:gosec // IDs are never negative
}

// Seal encrypts a person's authenticator secret.
func (s *Sealer) Seal(userID int64, secret string) []byte {
	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce) // never fails
	return s.aead.Seal(nonce, nonce, []byte(secret), owner(userID))
}

// Open decrypts a person's authenticator secret. It fails if the data was
// changed, belongs to someone else, or was encrypted with another key.
func (s *Sealer) Open(userID int64, sealed []byte) (string, error) {
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return "", errors.New("authenticator secret: too short")
	}
	secret, err := s.aead.Open(nil, sealed[:n], sealed[n:], owner(userID))
	if err != nil {
		return "", fmt.Errorf("authenticator secret: %w", err)
	}
	return string(secret), nil
}
