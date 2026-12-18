package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

func TestCheckNewPassword(t *testing.T) {
	tests := []struct {
		password string
		ok       bool
	}{
		{"correct horse", true},
		{"elevenchars", false},
		{"twelve chars", true},
		{"ünïcödé pass", true}, // 12 characters, more bytes
		{strings.Repeat("a", 128), true},
		{strings.Repeat("a", 129), false},
		{"bad \xff bytes in it", false},
		{"", false},
	}
	for _, tt := range tests {
		if err := checkNewPassword(tt.password); (err == nil) != tt.ok {
			t.Errorf("checkNewPassword(%q) error = %v, want ok = %v", tt.password, err, tt.ok)
		}
	}
}

func TestPasswordHash(t *testing.T) {
	hash := hashPassword("correct horse battery")
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=47104,t=1,p=1$") {
		t.Errorf("hashPassword() = %q, want the Argon2id settings up front", hash)
	}
	if hashPassword("correct horse battery") == hash {
		t.Error("hashPassword() gave the same hash twice: the salt isn't random")
	}
	if !verifyPassword("correct horse battery", hash) {
		t.Error("verifyPassword() refused the right password")
	}
	for name, tt := range map[string][2]string{
		"wrong password":    {"correct horse batterz", hash},
		"empty password":    {"", hash},
		"no hash":           {"correct horse battery", ""},
		"other algorithm":   {"correct horse battery", strings.Replace(hash, "argon2id", "argon2i", 1)},
		"huge memory":       {"correct horse battery", strings.Replace(hash, "m=47104", "m=4000000000", 1)},
		"no passes":         {"correct horse battery", strings.Replace(hash, "t=1", "t=0", 1)},
		"empty hash part":   {"correct horse battery", hash[:strings.LastIndex(hash, "$")+1]},
		"very long attempt": {strings.Repeat("a", 5000), hash},
	} {
		if verifyPassword(tt[0], tt[1]) {
			t.Errorf("verifyPassword() accepted: %s", name)
		}
	}
	if verifyPassword("anything at all", dummyHash) {
		t.Error("the stand-in hash for unknown accounts matched a password")
	}
}

func TestTokensAndCodes(t *testing.T) {
	a, b := newToken(), newToken()
	if a == b || len(a) != 43 {
		t.Errorf("newToken() = %q then %q, want two different 43-character tokens", a, b)
	}
	if bytes.Equal(hashSecret(a), hashSecret(b)) || len(hashSecret(a)) != 32 {
		t.Error("hashSecret() should give different 32-byte hashes for different tokens")
	}
	codes := newRecoveryCodes()
	seen := map[string]bool{}
	for _, c := range codes {
		if len(c) != 11 || c[5] != '-' || normalizeCode(c) != normalizeCode(" "+strings.ToUpper(c[:5])+" "+c[6:]) || len(normalizeCode(c)) != 10 {
			t.Errorf("recovery code %q: want the form xxxxx-xxxxx, and typing it loosely should still match", c)
		}
		seen[c] = true
	}
	if len(seen) != recoveryCodeCount {
		t.Errorf("newRecoveryCodes() gave %d different codes, want %d", len(seen), recoveryCodeCount)
	}
	if got := normalizeEmail("  Sam@Example.ORG "); got != "sam@example.org" {
		t.Errorf("normalizeEmail() = %q", got)
	}
}

func TestLoginWait(t *testing.T) {
	for failures, want := range map[int]time.Duration{
		0: 0, 3: 0, 4: 2 * time.Second, 5: 4 * time.Second, 12: 512 * time.Second,
		13: 15 * time.Minute, 14: 15 * time.Minute, 1000000: 15 * time.Minute,
	} {
		if got := loginWait(failures); got != want {
			t.Errorf("loginWait(%d) = %v, want %v", failures, got, want)
		}
	}
}

func TestSealer(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenSealer(dir)
	if err != nil {
		t.Fatalf("OpenSealer() error = %v", err)
	}
	sealed := s.Seal(7, "JBSWY3DPEHPK3PXP")
	if bytes.Contains(sealed, []byte("JBSWY3DPEHPK3PXP")) {
		t.Fatal("Seal() left the secret readable")
	}
	if bytes.Equal(sealed, s.Seal(7, "JBSWY3DPEHPK3PXP")) {
		t.Error("Seal() gave the same bytes twice")
	}

	again, err := OpenSealer(dir) // reads the key the first call made
	if err != nil {
		t.Fatalf("OpenSealer() the second time: error = %v", err)
	}
	if got, err := again.Open(7, sealed); err != nil || got != "JBSWY3DPEHPK3PXP" {
		t.Errorf("Open() = %q, %v, want the secret back", got, err)
	}
	if _, err := again.Open(8, sealed); err == nil {
		t.Error("Open() decrypted one person's secret for another person")
	}
	tampered := bytes.Clone(sealed)
	tampered[len(tampered)-1] ^= 1
	if _, err := again.Open(7, tampered); err == nil {
		t.Error("Open() accepted changed data")
	}
	other, err := OpenSealer(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open(7, sealed); err == nil {
		t.Error("Open() decrypted with a different key")
	}
	if _, err := again.Open(7, nil); err == nil {
		t.Error("Open() accepted empty data")
	}
}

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
