package main

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestConfirm checks that account pages ask for the password and a code again
// once the last check is more than ten minutes old.
func TestConfirm(t *testing.T) {
	e, sam := signedInAs(t, RoleAdmin)
	e.now = e.now.Add(9 * time.Minute)
	res, _ := e.get("/people")
	wantStatus(t, "People nine minutes after signing in", res, http.StatusOK)

	e.now = e.now.Add(2 * time.Minute)
	res, _ = e.get("/people")
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/confirm?next=%2Fpeople" {
		t.Errorf("People after eleven minutes: status %d to %q, want the confirm page", res.StatusCode, res.Header.Get("Location"))
	}
	res, _ = e.post("/people/new", url.Values{"name": {"Kim"}, "email": {"kim@example.org"}, "role": {"admin"}})
	wantStatus(t, "inviting after eleven minutes", res, http.StatusForbidden)
	if _, err := e.st.UserByEmail(context.Background(), "kim@example.org"); err == nil {
		t.Error("the invitation went through without confirming")
	}
	res, _ = e.post("/account/password", url.Values{"password": {testPassword + "2"}, "confirm": {testPassword + "2"}})
	wantStatus(t, "changing the password after eleven minutes", res, http.StatusForbidden)
	res, _ = e.post("/account/codes", nil)
	wantStatus(t, "new recovery codes after eleven minutes", res, http.StatusForbidden)
	pat := e.invite("pat@example.org", RoleEditor)
	res, _ = e.post(e.personPath("pat@example.org"), url.Values{"action": {"deactivate"}})
	wantStatus(t, "turning an account off after eleven minutes", res, http.StatusForbidden)
	if res, _ := e.get(pat); res.StatusCode != http.StatusOK {
		t.Error("the account was deactivated without confirming")
	}
	if _, page := e.get("/confirm?next=https://example.org/"); !strings.Contains(page, `name="next" value="/"`) {
		t.Error("the confirm page kept an address outside the editor to go on to")
	}
	res, _ = e.get("/")
	wantStatus(t, "the Site content page needs no confirming", res, http.StatusOK)

	for name, form := range map[string]url.Values{
		"wrong password":  {"password": {"not the password"}, "code": {e.code(sam)}},
		"wrong code":      {"password": {testPassword}, "code": {"000000"}},
		"a recovery code": {"password": {testPassword}, "code": {sam.codes[0]}},
	} {
		res, _ = e.post("/confirm", form)
		wantStatus(t, "confirming with "+name, res, http.StatusUnauthorized)
	}
	for next, want := range map[string]string{
		"/people/new":          "/people/new",
		"/account/codes":       "/account/codes",
		"https://example.org/": "/",
		"//example.org":        "/",
		"/people/../sign-out":  "/",
		"":                     "/",
	} {
		e.now = e.now.Add(11 * time.Minute)
		res, _ = e.post("/confirm", url.Values{"password": {testPassword}, "code": {e.code(sam)}, "next": {next}})
		if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != want {
			t.Errorf("confirming on the way to %q: status %d to %q, want %q", next, res.StatusCode, res.Header.Get("Location"), want)
		}
	}
	res, _ = e.get("/people")
	wantStatus(t, "People after confirming", res, http.StatusOK)

	// Confirming counts for that session only.
	confirmedBrowser := e.client.Jar
	e.newBrowser()
	e.now = e.now.Add(time.Minute)
	wantStatus(t, "signing in elsewhere", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)
	e.now = e.now.Add(11 * time.Minute)
	e.client.Jar = confirmedBrowser
	res, _ = e.post("/confirm", url.Values{"password": {testPassword}, "code": {e.code(sam)}})
	wantStatus(t, "confirming in the first browser", res, http.StatusSeeOther)
	e.newBrowser()
	wantStatus(t, "signing in a third time", e.signIn(sam, testPassword, sam.codes[1]), http.StatusSeeOther)
	e.now = e.now.Add(9 * time.Minute)
	e.client.Jar = confirmedBrowser
	res, _ = e.get("/people")
	wantStatus(t, "People in the browser that confirmed", res, http.StatusOK)

	// Wrong tries slow down, as at sign-in.
	e.now = e.now.Add(11 * time.Minute)
	for range freeFailures + 1 {
		e.post("/confirm", url.Values{"password": {"not the password"}, "code": {"000000"}})
	}
	res, _ = e.post("/confirm", url.Values{"password": {testPassword}, "code": {e.code(sam)}})
	wantStatus(t, "confirming right after many wrong tries", res, http.StatusTooManyRequests)

	// A stranger can't run up that count from the sign-in form by typing the
	// count's name where the email address goes.
	e, sam = signedInAs(t, RoleAdmin)
	own := e.client.Jar
	e.newBrowser()
	for range freeFailures + 2 {
		e.post("/sign-in", url.Values{"email": {"confirm 1"}, "password": {"x"}, "code": {"000000"}})
	}
	e.client.Jar = own
	e.now = e.now.Add(11 * time.Minute)
	res, _ = e.post("/confirm", url.Values{"password": {testPassword}, "code": {e.code(sam)}})
	wantStatus(t, "confirming after a stranger's tries at the sign-in form", res, http.StatusSeeOther)

	e.newBrowser()
	res, _ = e.get("/confirm")
	wantStatus(t, "the confirm page when signed out", res, http.StatusSeeOther)
}

// TestChangePassword checks that a new password replaces the old one and signs
// the person out in their other browsers.
func TestChangePassword(t *testing.T) {
	e, sam := signedInAs(t, RoleEditor)
	first := e.client.Jar
	e.newBrowser()
	e.now = e.now.Add(time.Minute)
	wantStatus(t, "signing in elsewhere", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)

	const newPassword = "another long password"
	for name, form := range map[string]url.Values{
		"too short": {"password": {"short"}, "confirm": {"short"}},
		"differ":    {"password": {newPassword}, "confirm": {newPassword + "!"}},
	} {
		res, _ := e.post("/account/password", form)
		wantStatus(t, "a new password that's "+name, res, http.StatusUnprocessableEntity)
	}
	res, _ := e.post("/account/password", url.Values{"password": {newPassword}, "confirm": {newPassword}})
	wantStatus(t, "changing the password", res, http.StatusOK)
	if res, _ := e.get("/"); res.StatusCode != http.StatusOK {
		t.Error("changing the password signed out the browser it was changed in")
	}
	e.client.Jar = first
	if res, _ := e.get("/"); res.StatusCode != http.StatusSeeOther {
		t.Error("the other browser is still signed in after the password changed")
	}
	e.now = e.now.Add(time.Minute)
	wantStatus(t, "the old password", e.signIn(sam, testPassword, e.code(sam)), http.StatusUnauthorized)
	e.now = e.now.Add(time.Minute)
	wantStatus(t, "the new password", e.signIn(sam, newPassword, e.code(sam)), http.StatusSeeOther)
}

// TestNewRecoveryCodes checks that new recovery codes work and the old ones
// don't.
func TestNewRecoveryCodes(t *testing.T) {
	e, sam := signedInAs(t, RoleEditor)
	res, _ := e.get("/account/codes")
	wantStatus(t, "the page that offers new codes", res, http.StatusOK)
	res, page := e.post("/account/codes", nil)
	fresh := codeOnPage.FindAllStringSubmatch(page, -1)
	if res.StatusCode != http.StatusOK || len(fresh) != recoveryCodeCount {
		t.Fatalf("new codes: status %d with %d codes, want 200 with %d", res.StatusCode, len(fresh), recoveryCodeCount)
	}
	e.newBrowser()
	wantStatus(t, "an old recovery code", e.signIn(sam, testPassword, sam.codes[0]), http.StatusUnauthorized)
	wantStatus(t, "a new recovery code", e.signIn(sam, testPassword, fresh[0][1]), http.StatusSeeOther)
}
