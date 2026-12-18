package main

// Authenticator codes (TOTP): the six-digit codes an authenticator app shows,
// which change every 30 seconds. The app and the server share a secret; the
// server keeps its copy encrypted with a key that isn't in the database, so a
// stolen database or backup alone can't produce codes.

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

// totpPeriod is how long one code is shown, the usual 30 seconds.
const totpPeriod = 30

// totpOptions are the settings every authenticator app supports.
var totpOptions = totp.ValidateOpts{Period: totpPeriod, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1}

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

var secretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newTOTPSecret makes a new authenticator secret (160 random bits), as the text
// an authenticator app accepts.
func newTOTPSecret() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b) // never fails
	return secretEncoding.EncodeToString(b)
}

// totpQR returns a QR code that sets the secret up in an authenticator app, as
// an image for a web page ("data:image/png;base64,…"). The app will list it
// under the site's name and the person's email address.
func totpQR(siteName, email, secret string) (string, error) {
	raw, err := secretEncoding.DecodeString(secret)
	if err != nil {
		return "", fmt.Errorf("authenticator secret: %w", err)
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: siteName, AccountName: email, Secret: raw})
	if err != nil {
		return "", fmt.Errorf("authenticator QR code: %w", err)
	}
	return qrImage(key)
}

func qrImage(key *otp.Key) (string, error) {
	img, err := key.Image(240, 240)
	if err != nil {
		return "", fmt.Errorf("authenticator QR code: %w", err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", fmt.Errorf("authenticator QR code: %w", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// totpStep returns the time step that a correct code belongs to: the current
// 30 seconds or the 30 seconds before (for a code typed just as it changed).
// ok is false if the code is wrong.
func totpStep(secret, code string, now time.Time) (step int64, ok bool) {
	for _, t := range []time.Time{now, now.Add(-totpPeriod * time.Second)} {
		if valid, err := totp.ValidateCustom(code, secret, t, totpOptions); err == nil && valid {
			return t.Unix() / totpPeriod, true
		}
	}
	return 0, false
}
