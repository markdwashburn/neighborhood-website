package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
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
		if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(page, `role="alert"`) {
			t.Errorf("inviting with %s: status %d, want 422 with a message", name, res.StatusCode)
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
		t.Error("an editor's Site content page links to People")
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
		"no action":              {},
		"unknown role":           {"action": {"role"}, "role": {"owner"}},
		"reactivate when active": {"action": {"reactivate"}},
		"new link if enrolled":   {"action": {"link"}},
	} {
		res, _ := e.post(patPage, form)
		wantStatus(t, name, res, http.StatusBadRequest)
	}
	for _, action := range []string{"deactivate", "role", "reset"} {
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
	res, _ = e.post(e.personPath("kim@example.org"), url.Values{"action": {"deactivate"}})
	wantStatus(t, "turning off someone who hasn't enrolled", res, http.StatusOK)
	res, _ = e.get(waiting)
	wantStatus(t, "the sign-up link of an account that's off", res, http.StatusNotFound)
	res, page := e.post(patPage, url.Values{"action": {"deactivate"}})
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "Deactivated") {
		t.Errorf("turning off: status %d", res.StatusCode)
	}
	res, _ = e.post(patPage, url.Values{"action": {"deactivate"}})
	wantStatus(t, "turning off twice", res, http.StatusBadRequest)
	var devices int
	if err := e.st.db.QueryRowContext(context.Background(),
		`SELECT count(*) FROM devices d JOIN users u ON u.id = d.user_id WHERE u.email = ?`, pat.email).Scan(&devices); err != nil || devices != 0 {
		t.Errorf("%d known browsers for an account that's off (%v), want 0", devices, err)
	}
	as(patBrowser)
	if res, _ := e.get("/"); res.StatusCode != http.StatusSeeOther {
		t.Error("a person whose account was deactivated is still signed in")
	}
	e.now = e.now.Add(time.Minute)
	wantStatus(t, "signing in to an account that's off", e.signIn(pat, testPassword, e.code(pat)), http.StatusUnauthorized)
	as(admin)
	res, _ = e.post(patPage, url.Values{"action": {"reset"}})
	wantStatus(t, "starting over an account that's off", res, http.StatusBadRequest)
	res, _ = e.post(patPage, url.Values{"action": {"reactivate"}})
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

	// The audit log names who did it, and the person by number only: kim
	// deactivated; pat deactivated and reactivated, made admin and editor, and
	// their sign-in reset (which also makes a new sign-up link).
	type count struct {
		action string
		n      int
	}
	got, err := queryAll(context.Background(), e.st.db, func(r row) (count, error) {
		var c count
		return c, r.Scan(&c.action, &c.n)
	}, `SELECT a.action, count(*) FROM audit_log a JOIN users u ON u.id = a.user_id
	     WHERE u.email = ? AND a.detail LIKE 'person %' AND a.detail NOT LIKE '%@%'
	     GROUP BY a.action ORDER BY a.action`, sam.email)
	want := []count{{"account deactivated", 2}, {"account reactivated", 1}, {"role changed", 2}, {"sign-in reset", 1}, {"sign-up link made", 1}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("audit lines by the admin: %v (%v), want %v", got, err, want)
	}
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
	if err := st.SetDeactivated(ctx, sam, pat, true, testNow); err != nil {
		t.Fatalf("SetDeactivated() error = %v", err)
	}
	if err := st.SetDeactivated(ctx, pat, sam, true, testNow); !errors.Is(err, errNotAllowed) {
		t.Errorf("SetDeactivated() by an admin whose account is off: error = %v, want errNotAllowed", err)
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
	if err := st.SetDeactivated(ctx, sam, pat, false, testNow); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRole(ctx, sam, pat, RoleEditor, testNow); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRole(ctx, pat, sam, RoleEditor, testNow); !errors.Is(err, errNotAllowed) {
		t.Errorf("SetRole() by someone who is no longer an admin: error = %v, want errNotAllowed", err)
	}
	if u, err := st.UserByID(ctx, sam); err != nil || u.Deactivated || u.Role != RoleAdmin {
		t.Errorf("the remaining admin = %+v (%v), want an admin whose account is on", u, err)
	}
}
