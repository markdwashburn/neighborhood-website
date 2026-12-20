package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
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
	if verifyPassword("anything at all", dummyHash()) {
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
		if len(c) != 19 || c[4] != '-' || normalizeCode(c) != normalizeCode(" "+strings.ToUpper(c[:4])+" "+c[5:]) || len(normalizeCode(c)) != 16 {
			t.Errorf("recovery code %q: want the form xxxx-xxxx-xxxx-xxxx, and typing it loosely should still match", c)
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

func TestSignInWait(t *testing.T) {
	for failures, want := range map[int]time.Duration{
		0: 0, 3: 0, 4: 2 * time.Second, 5: 4 * time.Second, 12: 512 * time.Second,
		13: 15 * time.Minute, 14: 15 * time.Minute, 1000000: 15 * time.Minute,
	} {
		if got := signInWait(failures); got != want {
			t.Errorf("signInWait(%d) = %v, want %v", failures, got, want)
		}
	}
}
