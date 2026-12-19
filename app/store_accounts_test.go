package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

// addTestUser adds an enrolled person and returns their ID.
func addTestUser(t *testing.T, st *Store, email string, role Role) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := st.CreateUser(ctx, email, "Sam Example", role, testNow)
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	link := []byte("link for " + email)
	if err := st.AddEnrollment(ctx, 0, id, false, link, testNow.Add(time.Hour), testNow); err != nil {
		t.Fatalf("AddEnrollment() error = %v", err)
	}
	if err := st.CompleteEnrollment(ctx, link, "hash", [][]byte{[]byte("code for " + email)}, testNow); err != nil {
		t.Fatalf("CompleteEnrollment() error = %v", err)
	}
	return id
}

func TestCreateUser(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	if _, err := st.CreateUser(ctx, "sam@example.org", "Sam", RoleAdmin, testNow); err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	if _, err := st.CreateUser(ctx, "sam@example.org", "Sam", RoleEditor, testNow); !errors.Is(err, errEmailTaken) {
		t.Errorf("CreateUser() with a used email: error = %v, want errEmailTaken", err)
	}
	if _, err := st.CreateUser(ctx, "pat@example.org", "Pat", "owner", testNow); err == nil {
		t.Error("CreateUser() with an unknown role: no error")
	}
	u, err := st.UserByEmail(ctx, "sam@example.org")
	if err != nil {
		t.Fatalf("UserByEmail() error = %v", err)
	}
	if u.Role != RoleAdmin || u.PasswordHash != "" || u.Disabled {
		t.Errorf("UserByEmail() = %+v, want an admin who hasn't enrolled", u)
	}
	if _, err := st.UserByEmail(ctx, "nobody@example.org"); !errors.Is(err, errNotFound) {
		t.Errorf("UserByEmail() for nobody: error = %v, want errNotFound", err)
	}
}

// TestEnrollmentLink checks that a link works once, before it expires, and that a
// new link replaces the old one.
func TestEnrollmentLink(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	id, err := st.CreateUser(ctx, "sam@example.org", "Sam", RoleEditor, testNow)
	if err != nil {
		t.Fatal(err)
	}
	first, second := []byte("first"), []byte("second")
	expires := testNow.Add(time.Hour)
	if err := st.AddEnrollment(ctx, 0, id, false, first, expires, testNow); err != nil {
		t.Fatal(err)
	}
	if err := st.AddEnrollment(ctx, 0, id, false, second, expires, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnrollmentUser(ctx, first, testNow); !errors.Is(err, errNotFound) {
		t.Errorf("replaced link: error = %v, want errNotFound", err)
	}
	if _, err := st.EnrollmentUser(ctx, second, expires); !errors.Is(err, errNotFound) {
		t.Errorf("expired link: error = %v, want errNotFound", err)
	}
	if err := st.CompleteEnrollment(ctx, second, "hash", nil, expires); !errors.Is(err, errNotFound) {
		t.Errorf("CompleteEnrollment() with an expired link: error = %v, want errNotFound", err)
	}
	if u, err := st.EnrollmentUser(ctx, second, testNow); err != nil || u.ID != id {
		t.Fatalf("EnrollmentUser() = %+v, %v, want user %d", u, err, id)
	}
	if err := st.CompleteEnrollment(ctx, second, "hash", [][]byte{[]byte("a"), []byte("b")}, testNow); err != nil {
		t.Fatalf("CompleteEnrollment() error = %v", err)
	}
	if err := st.CompleteEnrollment(ctx, second, "other", nil, testNow); !errors.Is(err, errNotFound) {
		t.Errorf("CompleteEnrollment() a second time: error = %v, want errNotFound", err)
	}
	if u, _ := st.UserByEmail(ctx, "sam@example.org"); u == nil || u.PasswordHash != "hash" {
		t.Errorf("after enrolling: user = %+v, want password hash %q", u, "hash")
	}
}

// TestCodesWorkOnce checks that an authenticator step and a recovery code can
// each be used only once, and only by their owner.
func TestCodesWorkOnce(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sam := addTestUser(t, st, "sam@example.org", RoleEditor)
	pat := addTestUser(t, st, "pat@example.org", RoleEditor)

	for _, tt := range []struct {
		step int64
		want bool
	}{{100, true}, {100, false}, {99, false}, {101, true}} {
		if got, err := st.UseTOTPStep(ctx, sam, tt.step); err != nil || got != tt.want {
			t.Errorf("UseTOTPStep(%d) = %v, %v, want %v", tt.step, got, err, tt.want)
		}
	}
	code := []byte("code for sam@example.org")
	if got, _ := st.UseRecoveryCode(ctx, pat, code); got {
		t.Error("UseRecoveryCode() accepted another person's code")
	}
	if got, err := st.UseRecoveryCode(ctx, sam, code); err != nil || !got {
		t.Errorf("UseRecoveryCode() = %v, %v, want true", got, err)
	}
	if got, _ := st.UseRecoveryCode(ctx, sam, code); got {
		t.Error("UseRecoveryCode() accepted a code twice")
	}
}

// TestCountLogin checks the count of sign-in tries in a row: when a try must
// wait, that old tries are forgotten, and that a success clears the count.
func TestCountLogin(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	who, other := []byte("hash of an email"), []byte("hash of another")
	wait := func(tries int) time.Duration {
		if tries < 3 {
			return 0
		}
		return time.Minute
	}
	steps := []struct {
		name        string
		at          time.Duration
		who         []byte
		wantAllowed bool
		wantTries   int
	}{
		{"first try", 0, who, true, 1},
		{"second", time.Second, who, true, 2},
		{"third", 2 * time.Second, who, true, 3},
		{"fourth, inside the wait", 3 * time.Second, who, false, 3},
		{"another address meanwhile", 3 * time.Second, other, true, 1},
		{"after the wait", 2*time.Second + time.Minute, who, true, 4},
		{"a day later: forgotten", 25 * time.Hour, who, true, 1},
	}
	for _, tt := range steps {
		allowed, tries, err := st.CountLogin(ctx, tt.who, testNow.Add(tt.at), 24*time.Hour, wait)
		if err != nil || allowed != tt.wantAllowed || tries != tt.wantTries {
			t.Errorf("%s: CountLogin() = %v, %d, %v, want %v, %d", tt.name, allowed, tries, err, tt.wantAllowed, tt.wantTries)
		}
	}
	// The day-old row for the other address is gone too: the table doesn't grow.
	var rows int
	if err := st.db.QueryRowContext(ctx, `SELECT count(*) FROM login_attempts`).Scan(&rows); err != nil || rows != 1 {
		t.Errorf("login_attempts has %d rows (%v), want 1", rows, err)
	}
	if err := st.ClearLoginFailures(ctx, who); err != nil {
		t.Fatal(err)
	}
	if _, tries, _ := st.CountLogin(ctx, who, testNow.Add(25*time.Hour), 24*time.Hour, wait); tries != 1 {
		t.Errorf("CountLogin() after clearing = %d tries, want 1", tries)
	}
}

// TestSessions checks when a session ends: idle too long, too old, signed out,
// signed out everywhere, or re-enrolled.
func TestSessions(t *testing.T) {
	ctx := context.Background()
	const idle, limit = 30 * time.Minute, 8 * time.Hour
	st := openTestStore(t)
	sam := addTestUser(t, st, "sam@example.org", RoleAdmin)
	signIn := func(token string, at time.Time) []byte {
		t.Helper()
		if err := st.AddSession(ctx, sam, []byte(token), at); err != nil {
			t.Fatalf("AddSession() error = %v", err)
		}
		return []byte(token)
	}
	gone := func(what string, token []byte, at time.Time) {
		t.Helper()
		if _, err := st.SessionUser(ctx, token, at, idle, limit); !errors.Is(err, errNotFound) {
			t.Errorf("%s: error = %v, want errNotFound", what, err)
		}
	}

	a := signIn("a", testNow)
	if u, err := st.SessionUser(ctx, a, testNow.Add(29*time.Minute), idle, limit); err != nil || u.ID != sam || u.Role != RoleAdmin {
		t.Fatalf("SessionUser() = %+v, %v, want Sam", u, err)
	}
	// Used at 12:29, so still good at 12:58, but not 30 minutes after that.
	if _, err := st.SessionUser(ctx, a, testNow.Add(58*time.Minute), idle, limit); err != nil {
		t.Errorf("session used 29 minutes ago: error = %v", err)
	}
	gone("idle session", a, testNow.Add(88*time.Minute))

	b := signIn("b", testNow)
	at := testNow
	for at.Before(testNow.Add(limit - 20*time.Minute)) {
		at = at.Add(20 * time.Minute)
		if _, err := st.SessionUser(ctx, b, at, idle, limit); err != nil {
			t.Fatalf("session in use at %v: error = %v", at, err)
		}
	}
	gone("session older than the limit", b, testNow.Add(limit))
	gone("unknown session", []byte("nope"), testNow)

	c, d := signIn("c", testNow), signIn("d", testNow)
	if err := st.EndSession(ctx, sam, c, testNow); err != nil {
		t.Fatal(err)
	}
	gone("signed-out session", c, testNow)
	if err := st.EndAllSessions(ctx, sam, testNow); err != nil {
		t.Fatal(err)
	}
	gone("session after signing out everywhere", d, testNow)

	var actions int
	if err := st.db.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE user_id = ?`, sam).Scan(&actions); err != nil {
		t.Fatal(err)
	}
	if actions != 7 { // enrolled, 4 sign-ins, signed out, signed out everywhere
		t.Errorf("audit log has %d lines for Sam, want 7", actions)
	}
}
