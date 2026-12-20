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
	if u.Role != RoleAdmin || u.PasswordHash != "" || u.Deactivated {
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
