package main

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEnrollmentRefused(t *testing.T) {
	e := newEditor(t)
	path := e.invite("sam@example.org", RoleEditor)
	_, page := e.get(path)
	m := secretOnPage.FindStringSubmatch(page)
	if m == nil {
		t.Fatal("no authenticator key on the enrollment page")
	}
	sam := account{email: "sam@example.org", secret: m[1]}
	if _, again := e.get(path); !strings.Contains(again, sam.secret) {
		t.Error("opening the link again showed a different authenticator key")
	}

	for name, form := range map[string]url.Values{
		"short password":        {"password": {"too short"}, "confirm": {"too short"}, "code": {e.code(sam)}},
		"passwords differ":      {"password": {testPassword}, "confirm": {testPassword + "!"}, "code": {e.code(sam)}},
		"wrong code":            {"password": {testPassword}, "confirm": {testPassword}, "code": {"000000"}},
		"nothing filled in":     {},
		"password far too long": {"password": {strings.Repeat("a", 200)}, "confirm": {strings.Repeat("a", 200)}, "code": {e.code(sam)}},
	} {
		res, page := e.post(path, form)
		if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(page, `role="alert"`) {
			t.Errorf("%s: status %d, want 422 with a message", name, res.StatusCode)
		}
	}
	wantStatus(t, "not enrolled yet", e.signIn(sam, testPassword, e.code(sam)), http.StatusUnauthorized)

	res, _ := e.get("/enroll/not-a-real-link")
	wantStatus(t, "made-up link", res, http.StatusNotFound)
	e.now = e.now.Add(61 * time.Minute)
	res, _ = e.get(path)
	wantStatus(t, "link older than an hour", res, http.StatusNotFound)

	// A used link doesn't work again.
	used := e.invite("pat@example.org", RoleEditor)
	_, page = e.get(used)
	pat := account{secret: secretOnPage.FindStringSubmatch(page)[1]}
	form := url.Values{"password": {testPassword}, "confirm": {testPassword}, "code": {e.code(pat)}}
	res, _ = e.post(used, form)
	wantStatus(t, "enrolling", res, http.StatusOK)
	res, _ = e.post(used, form)
	wantStatus(t, "the same link again", res, http.StatusNotFound)
}

// TestResetSignIn checks the way back in for a person who lost their password or
// authenticator: nothing old works afterward, and they enroll again.
func TestResetSignIn(t *testing.T) {
	ctx := context.Background()
	e := newEditor(t)
	sam := e.enroll("sam@example.org", RoleAdmin)
	wantStatus(t, "signing in", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)

	if _, err := Invite(ctx, e.st, 0, sam.email, "", RoleAdmin, false, e.url, e.now); err == nil {
		t.Error("Invite() without reset gave an enrolled person a new link")
	}
	if _, err := Invite(ctx, e.st, 0, sam.email, "", RoleEditor, true, e.url, e.now); err == nil {
		t.Error("Invite() with reset changed a person's role")
	}
	if _, err := Invite(ctx, e.st, 0, "nobody@example.org", "", RoleAdmin, true, e.url, e.now); err == nil {
		t.Error("Invite() with reset accepted an unknown email address")
	}
	link, err := Invite(ctx, e.st, 0, sam.email, "", RoleAdmin, true, e.url, e.now)
	if err != nil {
		t.Fatalf("Invite() with reset: error = %v", err)
	}

	if res, _ := e.get("/"); res.StatusCode != http.StatusSeeOther {
		t.Error("still signed in after the reset")
	}
	e.now = e.now.Add(time.Minute)
	wantStatus(t, "old password and code", e.signIn(sam, testPassword, e.code(sam)), http.StatusUnauthorized)
	wantStatus(t, "old recovery code", e.signIn(sam, testPassword, sam.codes[0]), http.StatusUnauthorized)

	_, page := e.get(strings.TrimPrefix(link, e.url))
	m := secretOnPage.FindStringSubmatch(page)
	if m == nil || m[1] == sam.secret {
		t.Fatal("enrolling again should show a new authenticator key")
	}
}

// TestSignInRightAfterEnrolling: the code typed to enroll still works for the
// first sign-in, and a recovery code works however it's typed.
func TestSignInRightAfterEnrolling(t *testing.T) {
	e := newEditor(t)
	sam := e.enroll("sam@example.org", RoleEditor)
	wantStatus(t, "same code as at enrollment", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)

	for i, typed := range []func(string) string{
		func(c string) string { return strings.ReplaceAll(c, "-", "") },
		func(c string) string { return strings.ReplaceAll(c, "-", " ") },
		func(c string) string { return " " + strings.ToUpper(c) },
	} {
		e.newBrowser()
		wantStatus(t, "recovery code typed as "+typed(sam.codes[i]), e.signIn(sam, testPassword, typed(sam.codes[i])), http.StatusSeeOther)
	}
}

// TestEnrollmentAtOnce: opening a new link several times at once shows one
// authenticator key, and submitting the form twice at once gives the recovery
// codes once and a clear answer the other time.
func TestEnrollmentAtOnce(t *testing.T) {
	e := newEditor(t)
	path := e.invite("sam@example.org", RoleEditor)
	statuses, pages := e.together(4, func() *http.Request {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, e.url+path, nil)
		return req
	})
	keys := map[string]bool{}
	for i, page := range pages {
		if m := secretOnPage.FindStringSubmatch(page); statuses[i] == http.StatusOK && m != nil {
			keys[m[1]] = true
		} else {
			t.Errorf("opening the link: status %d, or no key on the page", statuses[i])
		}
	}
	if len(keys) != 1 {
		t.Fatalf("opening the link 4 times at once showed %d different keys, want 1", len(keys))
	}
	var sam account
	for k := range keys {
		sam = account{email: "sam@example.org", secret: k}
	}

	form := url.Values{"password": {testPassword}, "confirm": {testPassword}, "code": {e.code(sam)}}
	statuses, _ = e.together(2, e.formRequest(path, form))
	if !slices.Equal(slices.Sorted(slices.Values(statuses)), []int{http.StatusOK, http.StatusNotFound}) {
		t.Errorf("submitting the form twice at once got statuses %v, want one 200 and one 404", statuses)
	}
}

// TestNewLinkNewKey: a new link for someone who opened the old one but didn't
// finish shows a new authenticator key, so the old page is worth nothing.
func TestNewLinkNewKey(t *testing.T) {
	e := newEditor(t)
	_, first := e.get(e.invite("sam@example.org", RoleEditor))
	_, second := e.get(e.invite("sam@example.org", RoleEditor))
	a, b := secretOnPage.FindStringSubmatch(first), secretOnPage.FindStringSubmatch(second)
	if a == nil || b == nil || a[1] == b[1] {
		t.Error("the new link showed the same authenticator key as the link it replaced")
	}
}
