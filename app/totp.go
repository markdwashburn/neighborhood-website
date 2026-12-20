package main

// Authenticator codes (TOTP): the six-digit codes an authenticator app shows,
// which change every 30 seconds. The app and the server share a secret; the
// server keeps its copy encrypted with a key that isn't in the database, so a
// stolen database or backup alone can't produce codes.

import (
	"bytes"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"fmt"
	"image/png"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

// totpPeriod is how long one code is shown, the usual 30 seconds.
const totpPeriod = 30

// totpOptions are the settings every authenticator app supports.
var totpOptions = totp.ValidateOpts{Period: totpPeriod, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1}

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
