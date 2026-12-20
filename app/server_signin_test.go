package main

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestSignInAndOut follows one person from their invitation to signing out.
func TestSignInAndOut(t *testing.T) {
	e := newEditor(t)
	res, _ := e.get("/")
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/sign-in" {
		t.Errorf("Site content page when signed out: status %d to %q, want a redirect to /sign-in", res.StatusCode, res.Header.Get("Location"))
	}
	sam := e.enroll("sam@example.org", RoleAdmin)
	if res, _ := e.get("/"); res.StatusCode != http.StatusSeeOther {
		t.Error("enrolling signed the person in; they should sign in themselves")
	}

	res = e.signIn(sam, testPassword, e.code(sam))
	wantStatus(t, "signing in", res, http.StatusSeeOther)
	var cookie *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == "__Host-session" {
			cookie = c
		}
	}
	if cookie == nil || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Domain != "" {
		t.Errorf("session cookie = %+v, want Secure, HttpOnly, SameSite=Strict, Path=/ and no Domain", cookie)
	}
	res, page := e.get("/")
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "Sam Example") || !strings.Contains(page, `<a href="/" aria-current="true">Site content</a>`) {
		t.Errorf("Site content page when signed in: status %d, want 200 with the person's name and Site content marked as the current page", res.StatusCode)
	}
	res, page = e.get("/account")
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "sam@example.org") || !strings.Contains(page, "<dd>Admin</dd>") ||
		!strings.Contains(page, `<a href="/account" aria-current="true">Your account</a>`) {
		t.Errorf("Your account: status %d, want 200 with the person's email address and role, marked as the current page", res.StatusCode)
	}
	if res, _ := e.get("/sign-in"); res.StatusCode != http.StatusSeeOther {
		t.Errorf("sign-in page when signed in: status %d, want a redirect", res.StatusCode)
	}

	res, _ = e.post("/sign-out", nil)
	wantStatus(t, "signing out", res, http.StatusSeeOther)
	if res, _ := e.get("/"); res.StatusCode != http.StatusSeeOther {
		t.Error("still signed in after signing out")
	}
	// The old cookie, replayed, doesn't work either: the session is gone.
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, e.url+"/", nil)
	req.AddCookie(cookie)
	e.newBrowser()
	if res, _ := e.do(req); res.StatusCode != http.StatusSeeOther {
		t.Error("a signed-out session's cookie still works")
	}
}

// TestSignInRefused checks everything that must not sign a person in. Each gets
// the same answer.
func TestSignInRefused(t *testing.T) {
	e := newEditor(t)
	sam := e.enroll("sam@example.org", RoleEditor)
	pat := e.enroll("pat@example.org", RoleEditor)
	notEnrolled := account{email: "new@example.org"}
	e.invite(notEnrolled.email, RoleEditor)

	tests := []struct {
		name           string
		who            account
		password, code string
	}{
		{"wrong password", sam, "correct horse batterz", e.code(sam)},
		{"wrong code", sam, testPassword, "000000"},
		{"no code", sam, testPassword, ""},
		{"another person's code", sam, testPassword, e.code(pat)},
		{"another person's recovery code", sam, testPassword, pat.codes[0]},
		{"unknown email", account{email: "nobody@example.org"}, testPassword, e.code(sam)},
		{"not enrolled yet", notEnrolled, "", ""},
	}
	var first string
	for _, tt := range tests {
		// Start each try without earlier failures, so that the slow-down (which has
		// its own test) doesn't kick in.
		if err := e.st.ClearSignInFailures(context.Background(), tryKey("email", tt.who.email)); err != nil {
			t.Fatal(err)
		}
		res, page := e.post("/sign-in", url.Values{"email": {tt.who.email}, "password": {tt.password}, "code": {tt.code}})
		wantStatus(t, tt.name, res, http.StatusUnauthorized)
		if len(res.Cookies()) != 0 {
			t.Errorf("%s: got a cookie", tt.name)
		}
		if first == "" {
			first = page
		} else if page != first {
			t.Errorf("%s: the answer differs from the one for a wrong password", tt.name)
		}
	}
}

// TestCodesWorkOnceAtSignIn checks that neither an authenticator code nor a
// recovery code signs anyone in twice.
func TestCodesWorkOnceAtSignIn(t *testing.T) {
	e := newEditor(t)
	sam := e.enroll("sam@example.org", RoleEditor)

	code := e.code(sam)
	wantStatus(t, "first use of a code", e.signIn(sam, testPassword, code), http.StatusSeeOther)
	e.newBrowser()
	wantStatus(t, "second use of the same code", e.signIn(sam, testPassword, code), http.StatusUnauthorized)

	wantStatus(t, "recovery code", e.signIn(sam, testPassword, strings.ToUpper(sam.codes[0])), http.StatusSeeOther)
	e.newBrowser()
	wantStatus(t, "the same recovery code again", e.signIn(sam, testPassword, sam.codes[0]), http.StatusUnauthorized)
	wantStatus(t, "another recovery code", e.signIn(sam, testPassword, sam.codes[1]), http.StatusSeeOther)
}

// TestSlowDown checks that repeated failures make the next tries wait, even with
// the right password, and that waiting lets the person in again.
func TestSlowDown(t *testing.T) {
	e := newEditor(t)
	sam := e.enroll("sam@example.org", RoleEditor)
	for range 4 {
		wantStatus(t, "wrong password", e.signIn(sam, "not the password", "000000"), http.StatusUnauthorized)
	}
	wantStatus(t, "right after four failures", e.signIn(sam, testPassword, e.code(sam)), http.StatusTooManyRequests)
	e.now = e.now.Add(3 * time.Second)
	wantStatus(t, "after the wait", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)

	// Signing in cleared the count: one failure now doesn't mean a wait.
	e.newBrowser()
	e.now = e.now.Add(time.Minute)
	wantStatus(t, "one failure later", e.signIn(sam, "not the password", "000000"), http.StatusUnauthorized)
	wantStatus(t, "right after one failure", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)
}

func TestSessionEnds(t *testing.T) {
	e := newEditor(t)
	sam := e.enroll("sam@example.org", RoleEditor)
	wantStatus(t, "signing in", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)
	e.now = e.now.Add(119 * time.Minute)
	if res, _ := e.get("/"); res.StatusCode != http.StatusOK {
		t.Errorf("after 119 idle minutes: status %d, want 200", res.StatusCode)
	}
	e.now = e.now.Add(121 * time.Minute)
	if res, _ := e.get("/"); res.StatusCode != http.StatusSeeOther {
		t.Errorf("after 121 idle minutes: status %d, want a redirect to sign in", res.StatusCode)
	}
	// However busy, a session ends 8 hours after signing in.
	wantStatus(t, "signing in", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)
	for range 5 {
		e.now = e.now.Add(90 * time.Minute)
		if res, _ := e.get("/"); res.StatusCode != http.StatusOK {
			t.Errorf("an active session inside 8 hours: status %d, want 200", res.StatusCode)
		}
	}
	e.now = e.now.Add(90 * time.Minute)
	if res, _ := e.get("/"); res.StatusCode != http.StatusSeeOther {
		t.Errorf("an active session after 9 hours: status %d, want a redirect to sign in", res.StatusCode)
	}

	// "Sign out on every device" ends the other browser's session too.
	wantStatus(t, "signing in", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)
	other := e.client.Jar
	e.newBrowser()
	e.now = e.now.Add(time.Minute)
	wantStatus(t, "signing in elsewhere", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)
	res, _ := e.post("/sign-out-everywhere", nil)
	wantStatus(t, "signing out everywhere", res, http.StatusSeeOther)
	e.client.Jar = other
	if res, _ := e.get("/"); res.StatusCode != http.StatusSeeOther {
		t.Error("the other browser is still signed in")
	}
}

// TestOldFailuresFade: a run of failures long ago doesn't make one new mistake
// lock the person out.
func TestOldFailuresFade(t *testing.T) {
	e := newEditor(t)
	sam := e.enroll("sam@example.org", RoleEditor)
	for range 12 {
		e.signIn(sam, "not the password", "000000")
		e.now = e.now.Add(maxSignInWait)
	}
	e.now = e.now.Add(48 * time.Hour)
	wantStatus(t, "one mistake two days later", e.signIn(sam, "not the password", "000000"), http.StatusUnauthorized)
	e.now = e.now.Add(2 * time.Minute)
	wantStatus(t, "the right password after it", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)
}

// TestGuessesAtOnce: guesses sent at the same moment don't get around the
// slow-down. Only the free tries are checked; the rest are told to wait.
func TestGuessesAtOnce(t *testing.T) {
	e := newEditor(t)
	sam := e.enroll("sam@example.org", RoleEditor)
	e.client.Jar = nil
	statuses, _ := e.together(12, e.formRequest("/sign-in", url.Values{"email": {sam.email}, "password": {"not the password"}, "code": {"000000"}}))
	counts := map[int]int{}
	for _, s := range statuses {
		counts[s]++
	}
	if counts[http.StatusUnauthorized] > freeFailures+1 || counts[http.StatusUnauthorized]+counts[http.StatusTooManyRequests] != 12 {
		t.Errorf("12 guesses at once got statuses %v, want at most %d checked (401) and the rest refused (429)", counts, freeFailures+1)
	}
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
	res, _ := e.post("/sign-out", nil)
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
	e.post("/sign-out", nil)
	for range freeFailures + 2 {
		e.signIn(sam, "not the password", "000000")
	}
	e.now = e.now.Add(time.Second)
	wantStatus(t, "the person's own browser after its own wrong tries", e.signIn(sam, testPassword, e.code(sam)), http.StatusTooManyRequests)
}

// TestSignInEndsEarlierSession: signing in from a browser that's already signed
// in ends the earlier session, so a copy of its cookie stops working.
func TestSignInEndsEarlierSession(t *testing.T) {
	e := newEditor(t)
	sam := e.enroll("sam@example.org", RoleEditor)
	wantStatus(t, "signing in", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)
	var earlier *http.Cookie
	for _, c := range e.client.Jar.Cookies(mustURL(t, e.url)) {
		if c.Name == sessionCookie {
			earlier = c
		}
	}
	if earlier == nil {
		t.Fatal("no session cookie after signing in")
	}
	e.now = e.now.Add(time.Minute) // a new authenticator code
	wantStatus(t, "signing in again", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, e.url+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(earlier)
	res, err := e.client.Transport.RoundTrip(req) // without the browser's own cookies
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	wantStatus(t, "the earlier session's cookie", res, http.StatusSeeOther)
	res, _ = e.get("/")
	wantStatus(t, "the new session", res, http.StatusOK)
}
