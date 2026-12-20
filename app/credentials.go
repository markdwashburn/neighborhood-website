package main

// Passwords, tokens and recovery codes: how they're made, checked and stored.
// Nothing here keeps a secret as it is. Passwords are stored as Argon2id hashes
// (slow on purpose, so a stolen database can't be guessed through quickly);
// tokens (256 random bits) and recovery codes (80) are random, so a plain
// SHA-256 hash is enough for them: there's no likely value to guess first.

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Password length limits, in characters. The upper limit only stops someone from
// making the server hash megabytes of text.
const (
	minPasswordLength = 12
	maxPasswordLength = 128
)

// Argon2id settings for new passwords: 46 MiB of memory, one pass, one thread,
// one of the equally strong minimum settings in OWASP's Password Storage cheat
// sheet. Each hash records the settings it was made with, so these can be raised
// later without breaking older passwords.
const (
	argonMemoryKiB = 46 * 1024
	argonPasses    = 1
	argonThreads   = 1
	argonSaltSize  = 16
	argonKeySize   = 32
)

// hashSlots lets only two passwords be hashed at once, so that many sign-in
// attempts at the same moment can't use up the server's memory.
var hashSlots = make(chan struct{}, 2)

var b64 = base64.RawStdEncoding

// checkNewPassword says what's wrong with a password someone wants to set, or nil.
func checkNewPassword(password string) error {
	switch n := utf8.RuneCountInString(password); {
	case !utf8.ValidString(password):
		return errors.New("the password has characters that can't be used")
	case n < minPasswordLength:
		return fmt.Errorf("the password needs at least %d characters", minPasswordLength)
	case n > maxPasswordLength:
		return fmt.Errorf("the password can have at most %d characters", maxPasswordLength)
	}
	return nil
}

// passwordProblem says, for the person typing, what's wrong with a new password
// and its second typing, or "" if nothing is.
func passwordProblem(password, again string) string {
	if err := checkNewPassword(password); err != nil {
		return "Choose another password: " + err.Error() + "."
	}
	if password != again {
		return "The two passwords aren't the same. Type them again."
	}
	return ""
}

// hashPassword returns the text to store for a password, in the usual format for
// Argon2 hashes: $argon2id$v=19$m=47104,t=1,p=1$<salt>$<hash>.
func hashPassword(password string) string {
	salt := make([]byte, argonSaltSize)
	_, _ = rand.Read(salt) // never fails (it stops the program if the system has no randomness)
	key := argonKey(password, salt, argonPasses, argonMemoryKiB, argonThreads, argonKeySize)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemoryKiB, argonPasses, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

// dummyHash is checked when nobody has the email address that was typed, so that
// the answer takes as long as it does for a real account.
//
// Made when it's first asked for (serve asks as it starts), not when the
// program starts: a hash takes
// 46 MiB of memory, which the short commands (such as the health check that
// Docker runs every few seconds) have no use for.
var dummyHash = sync.OnceValue(func() string { return hashPassword("no account has this password") })

// verifyPassword reports whether the password matches the stored hash. An empty
// or damaged hash matches nothing.
func verifyPassword(password, stored string) bool {
	if len(password) > 4*maxPasswordLength { // 4 bytes is the longest character
		return false
	}
	var version int
	var memory, passes uint32
	var threads uint8
	parts := strings.Split(stored, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &passes, &threads); err != nil {
		return false
	}
	salt, err1 := b64.DecodeString(parts[4])
	want, err2 := b64.DecodeString(parts[5])
	// The limits keep a tampered hash from asking for huge amounts of memory.
	if err1 != nil || err2 != nil || len(want) == 0 || len(want) > 64 ||
		memory > 4*argonMemoryKiB || passes == 0 || passes > 10 || threads == 0 || threads > 4 {
		return false
	}
	got := argonKey(password, salt, passes, memory, threads, uint32(len(want))) //nolint:gosec // len(want) is at most 64
	return subtle.ConstantTimeCompare(got, want) == 1
}

func argonKey(password string, salt []byte, passes, memory uint32, threads uint8, size uint32) []byte {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return argon2.IDKey([]byte(password), salt, passes, memory, threads, size)
}

// newToken returns a new random token (256 bits) for a session cookie or a
// one-time link, as text that's safe in a URL.
func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// hashSecret returns what the database keeps in place of a token or a recovery
// code.
func hashSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// tryKey returns the key that failed tries are counted under: a hash of what
// was tried, with its kind ("email", "device" or "confirm") in front, so that a
// key of one kind can never be made to match a key of another.
func tryKey(kind, what string) []byte {
	return hashSecret(kind + " " + what)
}

// recoveryCodeCount is how many recovery codes a person gets when they enroll.
const recoveryCodeCount = 10

// newRecoveryCodes returns fresh recovery codes, such as "k7wq-2m4x-p9ab-c3de"
// (80 random bits each), to show the person once.
func newRecoveryCodes() []string {
	enc := base32.StdEncoding.WithPadding(base32.NoPadding)
	codes := make([]string, recoveryCodeCount)
	for i := range codes {
		b := make([]byte, 10)
		_, _ = rand.Read(b) // never fails
		s := strings.ToLower(enc.EncodeToString(b))
		codes[i] = s[:4] + "-" + s[4:8] + "-" + s[8:12] + "-" + s[12:]
	}
	return codes
}

// recoveryHashes returns what the database keeps for those recovery codes.
func recoveryHashes(codes []string) [][]byte {
	hashes := make([][]byte, len(codes))
	for i, c := range codes {
		hashes[i] = hashSecret(normalizeCode(c))
	}
	return hashes
}

// normalizeCode tidies a typed authenticator or recovery code: no spaces or
// hyphens, lower case. Recovery codes are stored (as hashes) in this form, so
// "K7WQ 2M4X P9AB C3DE" matches the code shown as "k7wq-2m4x-p9ab-c3de".
func normalizeCode(code string) string {
	return strings.ToLower(strings.ReplaceAll(strings.Join(strings.Fields(code), ""), "-", ""))
}

// normalizeEmail tidies a typed email address into the form accounts are stored
// under.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// Failed sign-ins slow the next attempt down: the first few are free, then the
// wait doubles each time, up to a quarter of an hour. Nobody is ever locked out
// for good. Someone who knows a person's email address can still keep them
// waiting, in browsers they haven't signed in from before, by failing on purpose
// again and again; the wait is capped to limit that.
const (
	freeFailures  = 3
	maxSignInWait = 15 * time.Minute
)

// signInWait returns how long to refuse sign-ins after that many failures in a row.
func signInWait(failures int) time.Duration {
	if failures <= freeFailures {
		return 0
	}
	if failures-freeFailures > 10 {
		return maxSignInWait
	}
	return min(time.Second<<(failures-freeFailures), maxSignInWait)
}
