package main

import (
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

// TestTOTP checks codes against the time they're for: now and the 30 seconds
// before are accepted, anything else isn't.
func TestTOTP(t *testing.T) {
	secret := newTOTPSecret()
	if len(secret) != 32 || secret == newTOTPSecret() {
		t.Fatalf("newTOTPSecret() = %q, want a fresh 32-character secret each time", secret)
	}
	now := time.Date(2026, 12, 18, 12, 0, 10, 0, time.UTC)
	codeAt := func(at time.Time) string {
		t.Helper()
		code, err := totp.GenerateCodeCustom(secret, at, totpOptions)
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	thisStep := now.Unix() / 30
	if step, ok := totpStep(secret, codeAt(now), now); !ok || step != thisStep {
		t.Errorf("current code: step = %d, ok = %v, want %d", step, ok, thisStep)
	}
	if step, ok := totpStep(secret, codeAt(now.Add(-30*time.Second)), now); !ok || step != thisStep-1 {
		t.Errorf("previous code: step = %d, ok = %v, want %d", step, ok, thisStep-1)
	}
	for name, code := range map[string]string{
		"two steps old": codeAt(now.Add(-60 * time.Second)),
		"next step":     codeAt(now.Add(30 * time.Second)),
		"empty":         "",
		"letters":       "abcdef",
		"too long":      codeAt(now) + "0",
	} {
		// A code from another step can match by chance (1 in a million); these don't.
		if _, ok := totpStep(secret, code, now); ok && code != codeAt(now) && code != codeAt(now.Add(-30*time.Second)) {
			t.Errorf("totpStep() accepted a code that is %s", name)
		}
	}

	qr, err := totpQR("Maple Hill", "sam@example.org", secret)
	if err != nil || !strings.HasPrefix(qr, "data:image/png;base64,iVBOR") {
		t.Errorf("totpQR() = %.40q, %v, want a PNG image", qr, err)
	}
}
