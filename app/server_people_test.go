package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var linkOnPage = regexp.MustCompile(`https://[^<\s]+(/enroll/[A-Za-z0-9_-]{43})`)

// personPath returns the People page of the person with that email address.
func (e *editor) personPath(email string) string {
	e.t.Helper()
	u, err := e.st.UserByEmail(context.Background(), email)
	if err != nil {
		e.t.Fatal(err)
	}
	return "/people/" + strconv.FormatInt(u.ID, 10)
}

// signedInAs returns an editor with one enrolled, signed-in person.
func signedInAs(t *testing.T, role Role) (*editor, account) {
	t.Helper()
	e := newEditor(t)
	sam := e.enroll("sam@example.org", role)
	wantStatus(t, "signing in", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)
	return e, sam
}

// TestInvite follows an invitation from the admin's form to the new person
// signing in, and checks what the form refuses.
func TestInvite(t *testing.T) {
	e, _ := signedInAs(t, RoleAdmin)
	if res, page := e.get("/people"); res.StatusCode != http.StatusOK || !strings.Contains(page, "sam@example.org") {
		t.Fatalf("People page: status %d, want 200 with the admin on it", res.StatusCode)
	}
	for name, form := range map[string]url.Values{
		"no name":         {"name": {" "}, "email": {"kim@example.org"}, "role": {"editor"}},
		"bad address":     {"name": {"Kim"}, "email": {"kim"}, "role": {"editor"}},
		"unknown role":    {"name": {"Kim"}, "email": {"kim@example.org"}, "role": {"owner"}},
		"no role":         {"name": {"Kim"}, "email": {"kim@example.org"}},
		"already here":    {"name": {"Sam"}, "email": {"SAM@example.org"}, "role": {"editor"}},
		"name with break": {"name": {"Kim\r\nBcc: x@example.org"}, "email": {"kim@example.org"}, "role": {"editor"}},
	} {
		res, page := e.post("/people/new", form)
		if res.StatusCode != http.StatusBadRequest || !strings.Contains(page, `role="alert"`) {
			t.Errorf("inviting with %s: status %d, want 400 with a message", name, res.StatusCode)
		}
	}
	if users, err := e.st.Users(context.Background()); err != nil || len(users) != 1 {
		t.Errorf("%d people after refused invitations (%v), want only the admin", len(users), err)
	}

	res, page := e.post("/people/new", url.Values{"name": {"Kim Example"}, "email": {"Kim@Example.org"}, "role": {"editor"}})
	m := linkOnPage.FindStringSubmatch(page)
	if res.StatusCode != http.StatusOK || m == nil {
		t.Fatalf("inviting: status %d, link on the page: %v", res.StatusCode, m != nil)
	}
	if !strings.HasPrefix(m[0], e.url+"/enroll/") {
		t.Errorf("the link %q isn't at the editor's own address %q", m[0], e.url)
	}
	if _, page := e.get(e.personPath("kim@example.org")); !strings.Contains(page, "Invited, not set up yet") {
		t.Error("the new person's page doesn't say they haven't enrolled yet")
	}

	// A new link replaces the first one.
	res, page = e.post(e.personPath("kim@example.org"), url.Values{"action": {"link"}})
	second := linkOnPage.FindStringSubmatch(page)
	if res.StatusCode != http.StatusOK || second == nil {
		t.Fatalf("a new link: status %d", res.StatusCode)
	}
	e.newBrowser()
	if res, _ := e.get(m[1]); res.StatusCode != http.StatusNotFound {
		t.Errorf("the replaced link: status %d, want 404", res.StatusCode)
	}
	kim := e.enrollAt(second[1], "kim@example.org")
	wantStatus(t, "the invited person signing in", e.signIn(kim, testPassword, e.code(kim)), http.StatusSeeOther)
	if _, page := e.get("/"); strings.Contains(page, `href="/people"`) {
		t.Error("an editor's start page links to People")
	}
}

// TestPeopleNeedPermission checks that only admins reach the People pages, and
// that a refusal is recorded.
func TestPeopleNeedPermission(t *testing.T) {
	e, _ := signedInAs(t, RoleEditor)
	for _, path := range []string{"/people", "/people/new", "/people/1"} {
		res, _ := e.get(path)
		wantStatus(t, "an editor opening "+path, res, http.StatusForbidden)
	}
	for path, form := range map[string]url.Values{
		"/people/new": {"name": {"Kim"}, "email": {"kim@example.org"}, "role": {"admin"}},
		"/people/1":   {"action": {"role"}, "role": {"admin"}},
	} {
		res, _ := e.post(path, form)
		wantStatus(t, "an editor posting to "+path, res, http.StatusForbidden)
	}
	if u, _ := e.st.UserByEmail(context.Background(), "sam@example.org"); u.Role != RoleEditor {
		t.Errorf("the editor's role is now %q", u.Role)
	}
	var refused int
	if err := e.st.db.QueryRowContext(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'refused'`).Scan(&refused); err != nil || refused != 5 {
		t.Errorf("%d refusals in the audit log (%v), want 5", refused, err)
	}
	e.newBrowser()
	res, _ := e.get("/people")
	wantStatus(t, "People when signed out", res, http.StatusSeeOther)
	res, _ = e.post("/people/new", url.Values{"name": {"Kim"}, "email": {"kim@example.org"}, "role": {"admin"}})
	wantStatus(t, "inviting when signed out", res, http.StatusUnauthorized)
}

// TestChangePerson checks the buttons on a person's page: off and on, role,
// starting their sign-in over, and what's refused.
func TestChangePerson(t *testing.T) {
	e, sam := signedInAs(t, RoleAdmin)
	admin := e.client.Jar
	e.newBrowser()
	pat := e.enroll("pat@example.org", RoleEditor)
	wantStatus(t, "pat signing in", e.signIn(pat, testPassword, e.code(pat)), http.StatusSeeOther)
	patBrowser := e.client.Jar
	patPage := e.personPath(pat.email)
	as := func(jar http.CookieJar) { e.client.Jar = jar }

	as(admin)
	for name, form := range map[string]url.Values{
		"no action":            {},
		"unknown role":         {"action": {"role"}, "role": {"owner"}},
		"on when already on":   {"action": {"on"}},
		"off twice (below)":    nil,
		"new link if enrolled": {"action": {"link"}},
	} {
		if form == nil {
			continue
		}
		res, _ := e.post(patPage, form)
		wantStatus(t, name, res, http.StatusBadRequest)
	}
	for _, action := range []string{"off", "role", "reset"} {
		res, _ := e.post(e.personPath(sam.email), url.Values{"action": {action}, "role": {"editor"}})
		wantStatus(t, "an admin doing "+action+" to their own account", res, http.StatusBadRequest)
	}
	res, _ := e.get("/people/999")
	wantStatus(t, "a person who doesn't exist", res, http.StatusNotFound)
	res, _ = e.get("/people/x")
	wantStatus(t, "a person page without a number", res, http.StatusNotFound)

	// Off: signed out at once, and no way in. A sign-up link that was waiting is
	// cancelled, and their browsers are forgotten.
	waiting := e.invite("kim@example.org", RoleEditor)
	res, _ = e.post(e.personPath("kim@example.org"), url.Values{"action": {"off"}})
	wantStatus(t, "turning off someone who hasn't enrolled", res, http.StatusOK)
	res, _ = e.get(waiting)
	wantStatus(t, "the sign-up link of an account that's off", res, http.StatusNotFound)
	res, page := e.post(patPage, url.Values{"action": {"off"}})
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "Deactivated") {
		t.Errorf("turning off: status %d", res.StatusCode)
	}
	res, _ = e.post(patPage, url.Values{"action": {"off"}})
	wantStatus(t, "turning off twice", res, http.StatusBadRequest)
	var devices int
	if err := e.st.db.QueryRowContext(context.Background(),
		`SELECT count(*) FROM devices d JOIN users u ON u.id = d.user_id WHERE u.email = ?`, pat.email).Scan(&devices); err != nil || devices != 0 {
		t.Errorf("%d known browsers for an account that's off (%v), want 0", devices, err)
	}
	as(patBrowser)
	if res, _ := e.get("/"); res.StatusCode != http.StatusSeeOther {
		t.Error("a person whose account was turned off is still signed in")
	}
	e.now = e.now.Add(time.Minute)
	wantStatus(t, "signing in to an account that's off", e.signIn(pat, testPassword, e.code(pat)), http.StatusUnauthorized)
	as(admin)
	res, _ = e.post(patPage, url.Values{"action": {"reset"}})
	wantStatus(t, "starting over an account that's off", res, http.StatusBadRequest)
	res, _ = e.post(patPage, url.Values{"action": {"on"}})
	wantStatus(t, "turning on", res, http.StatusOK)
	as(patBrowser)
	e.now = e.now.Add(time.Minute)
	wantStatus(t, "signing in after it's on again", e.signIn(pat, testPassword, e.code(pat)), http.StatusSeeOther)

	// Role: works at once, both ways.
	as(admin)
	res, _ = e.post(patPage, url.Values{"action": {"role"}, "role": {"admin"}})
	wantStatus(t, "making pat an admin", res, http.StatusOK)
	as(patBrowser)
	res, _ = e.get("/people")
	wantStatus(t, "People as a new admin", res, http.StatusOK)
	as(admin)
	res, _ = e.post(patPage, url.Values{"action": {"role"}, "role": {"editor"}})
	wantStatus(t, "making pat an editor again", res, http.StatusOK)
	as(patBrowser)
	res, _ = e.get("/people")
	wantStatus(t, "People as an editor again", res, http.StatusForbidden)

	// Starting over: the old password and session stop working; the link sets up new ones.
	as(admin)
	res, page = e.post(patPage, url.Values{"action": {"reset"}})
	m := linkOnPage.FindStringSubmatch(page)
	if res.StatusCode != http.StatusOK || m == nil {
		t.Fatalf("starting pat's sign-in over: status %d", res.StatusCode)
	}
	as(patBrowser)
	if res, _ := e.get("/"); res.StatusCode != http.StatusSeeOther {
		t.Error("still signed in after their sign-in was started over")
	}
	e.now = e.now.Add(time.Minute)
	wantStatus(t, "the old password", e.signIn(pat, testPassword, e.code(pat)), http.StatusUnauthorized)
	pat2 := e.enrollAt(m[1], pat.email)
	wantStatus(t, "signing in after enrolling again", e.signIn(pat2, testPassword, e.code(pat2)), http.StatusSeeOther)

	// The audit log names who did it, and the person by number only: kim turned
	// off; pat turned off and on, made admin and editor, and their sign-in reset
	// (which also counts as invited again).
	var lines int
	err := e.st.db.QueryRowContext(context.Background(),
		`SELECT count(*) FROM audit_log a JOIN users u ON u.id = a.user_id
		 WHERE u.email = ? AND a.action IN ('account turned off', 'account turned on', 'role changed', 'sign-in reset', 'invited')
		   AND a.detail LIKE 'person %' AND a.detail NOT LIKE '%@%'`, sam.email).Scan(&lines)
	if err != nil || lines != 7 {
		t.Errorf("%d audit lines by the admin (%v), want 7", lines, err)
	}
}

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
	res, _ = e.post(e.personPath("pat@example.org"), url.Values{"action": {"off"}})
	wantStatus(t, "turning an account off after eleven minutes", res, http.StatusForbidden)
	if res, _ := e.get(pat); res.StatusCode != http.StatusOK {
		t.Error("the account was turned off without confirming")
	}
	if _, page := e.get("/confirm?next=https://example.org/"); !strings.Contains(page, `name="next" value="/"`) {
		t.Error("the confirm page kept an address outside the editor to go on to")
	}
	res, _ = e.get("/")
	wantStatus(t, "the start page needs no confirming", res, http.StatusOK)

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
		"/people/../logout":    "/",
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
		e.post("/login", url.Values{"email": {"confirm 1"}, "password": {"x"}, "code": {"000000"}})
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
		wantStatus(t, "a new password that's "+name, res, http.StatusBadRequest)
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

func deviceCookieIn(cookies []*http.Cookie) *http.Cookie {
	for _, c := range cookies {
		if c.Name == deviceCookie {
			return c
		}
	}
	return nil
}

func mustURL(t *testing.T, address string) *url.URL {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// TestDeviceCookie checks that a stranger's failed tries slow down only
// browsers the person hasn't signed in from.
func TestDeviceCookie(t *testing.T) {
	e, sam := signedInAs(t, RoleEditor)
	own := e.client.Jar
	first := deviceCookieIn(own.Cookies(mustURL(t, e.url)))
	if first == nil {
		t.Fatal("signing in set no device cookie")
	}
	res, _ := e.post("/logout", nil)
	wantStatus(t, "signing out", res, http.StatusSeeOther)

	// A stranger fails until the address has to wait.
	e.newBrowser()
	for range freeFailures + 1 {
		wantStatus(t, "a stranger's wrong try", e.signIn(sam, "not the password", "000000"), http.StatusUnauthorized)
	}
	e.now = e.now.Add(time.Minute) // the person's next code; the first wait is over
	e.signIn(sam, "not the password", "000000")
	wantStatus(t, "an unknown browser with the right password, during the wait", e.signIn(sam, testPassword, e.code(sam)), http.StatusTooManyRequests)

	// The person's own browser isn't held up.
	e.client.Jar = own
	res = e.signIn(sam, testPassword, e.code(sam))
	wantStatus(t, "the person's own browser, during the wait", res, http.StatusSeeOther)
	second := deviceCookieIn(res.Cookies())
	if second == nil {
		t.Fatal("signing in again set no device cookie")
	}
	if second.Value == first.Value || !second.Secure || !second.HttpOnly ||
		second.SameSite != http.SameSiteStrictMode || second.MaxAge <= 0 {
		t.Errorf("the device cookie after signing in again = %+v, want a new value, Secure, HttpOnly, SameSite=Strict, kept", second)
	}
	ctx := context.Background()
	if known, _ := e.st.KnownDevice(ctx, hashSecret(first.Value), sam.email, e.now, deviceFor); known {
		t.Error("the replaced device cookie is still known")
	}
	if known, _ := e.st.KnownDevice(ctx, hashSecret(second.Value), "pat@example.org", e.now, deviceFor); known {
		t.Error("the device cookie counts for another person's address")
	}
	if known, _ := e.st.KnownDevice(ctx, hashSecret(second.Value), sam.email, e.now.Add(deviceFor), deviceFor); known {
		t.Error("the device cookie is still known a year later")
	}

	// A known browser has its own count, so it can't be used to guess without limit.
	e.post("/logout", nil)
	for range freeFailures + 2 {
		e.signIn(sam, "not the password", "000000")
	}
	e.now = e.now.Add(time.Second)
	wantStatus(t, "the person's own browser after its own wrong tries", e.signIn(sam, testPassword, e.code(sam)), http.StatusTooManyRequests)
}

// TestAdminAlwaysRemains checks that a change to someone's account is refused
// when the admin making it has, a moment before, stopped being one: two admins
// who turn each other off at the same moment can't both succeed.
func TestAdminAlwaysRemains(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sam, err1 := st.CreateUser(ctx, "sam@example.org", "Sam Example", RoleAdmin, testNow)
	pat, err2 := st.CreateUser(ctx, "pat@example.org", "Pat Example", RoleAdmin, testNow)
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	for _, id := range []int64{sam, pat} { // both have set up their sign-in
		if err := st.SetPassword(ctx, id, "hash", nil, testNow); err != nil {
			t.Fatal(err)
		}
	}
	link, expires := []byte("link"), testNow.Add(time.Hour)
	if err := st.SetDisabled(ctx, sam, pat, true, testNow); err != nil {
		t.Fatalf("SetDisabled() error = %v", err)
	}
	if err := st.SetDisabled(ctx, pat, sam, true, testNow); !errors.Is(err, errNotAllowed) {
		t.Errorf("SetDisabled() by an admin whose account is off: error = %v, want errNotAllowed", err)
	}
	if err := st.SetRole(ctx, pat, sam, RoleEditor, testNow); !errors.Is(err, errNotAllowed) {
		t.Errorf("SetRole() by an admin whose account is off: error = %v, want errNotAllowed", err)
	}
	if err := st.AddEnrollment(ctx, pat, sam, true, link, expires, testNow); !errors.Is(err, errNotAllowed) {
		t.Errorf("AddEnrollment() with reset, by an admin whose account is off: error = %v, want errNotAllowed", err)
	}
	if u, err := st.UserByID(ctx, sam); err != nil || !u.Enrolled() {
		t.Errorf("after the refused reset, the other admin = %+v (%v), want their sign-in kept", u, err)
	}
	if _, err := st.EnrollmentUser(ctx, link, testNow); !errors.Is(err, errNotFound) {
		t.Errorf("after the refused reset, the link works: error = %v, want errNotFound", err)
	}
	if err := st.SetDisabled(ctx, sam, pat, false, testNow); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRole(ctx, sam, pat, RoleEditor, testNow); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRole(ctx, pat, sam, RoleEditor, testNow); !errors.Is(err, errNotAllowed) {
		t.Errorf("SetRole() by someone who is no longer an admin: error = %v, want errNotAllowed", err)
	}
	if u, err := st.UserByID(ctx, sam); err != nil || u.Disabled || u.Role != RoleAdmin {
		t.Errorf("the remaining admin = %+v (%v), want an admin whose account is on", u, err)
	}
}
