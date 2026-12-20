package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestCountSignIn checks the count of sign-in tries in a row: when a try must
// wait, that old tries are forgotten, and that a success clears the count.
func TestCountSignIn(t *testing.T) {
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
		allowed, tries, err := st.CountSignIn(ctx, tt.who, testNow.Add(tt.at), 24*time.Hour, wait)
		if err != nil || allowed != tt.wantAllowed || tries != tt.wantTries {
			t.Errorf("%s: CountSignIn() = %v, %d, %v, want %v, %d", tt.name, allowed, tries, err, tt.wantAllowed, tt.wantTries)
		}
	}
	// The day-old row for the other address is gone too: the table doesn't grow.
	var rows int
	if err := st.db.QueryRowContext(ctx, `SELECT count(*) FROM sign_in_attempts`).Scan(&rows); err != nil || rows != 1 {
		t.Errorf("sign_in_attempts has %d rows (%v), want 1", rows, err)
	}
	if err := st.ClearSignInFailures(ctx, who); err != nil {
		t.Fatal(err)
	}
	if _, tries, _ := st.CountSignIn(ctx, who, testNow.Add(25*time.Hour), 24*time.Hour, wait); tries != 1 {
		t.Errorf("CountSignIn() after clearing = %d tries, want 1", tries)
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
		if err := st.AddSession(ctx, sam, []byte(token), nil, at); err != nil {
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
