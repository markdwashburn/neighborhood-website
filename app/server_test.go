package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

// editor is a running editor for tests, with a browser-like client: it keeps
// cookies and doesn't follow redirects, so tests can see them.
type editor struct {
	t      *testing.T
	st     *Store
	srv    *Server
	url    string
	client *http.Client
	now    time.Time
	outDir string // where the editor writes the site's pages
}

func newEditor(t *testing.T) *editor {
	t.Helper()
	st := openTestStore(t)
	sealer, err := OpenSealer(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outDir := t.TempDir()
	out, err := os.OpenRoot(outDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = data.Close(); _ = out.Close() })
	e := &editor{t: t, st: st, now: testNow, outDir: outDir}
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.srv.Handler().ServeHTTP(w, r)
	}))
	ts.StartTLS() // browsers send the session cookie only over a secure connection
	t.Cleanup(ts.Close)
	e.url = ts.URL
	e.srv, err = NewServer(st, sealer, ts.URL, data, out, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	e.srv.now = func() time.Time { return e.now }
	e.client = ts.Client()
	e.newBrowser()
	e.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return e
}

// newBrowser forgets all cookies, like a different browser would.
func (e *editor) newBrowser() {
	jar, err := cookiejar.New(nil)
	if err != nil {
		e.t.Fatal(err)
	}
	e.client.Jar = jar
}

func (e *editor) do(req *http.Request) (*http.Response, string) {
	e.t.Helper()
	res, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return res, string(body)
}

func (e *editor) get(path string) (*http.Response, string) {
	e.t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, e.url+path, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.do(req)
}

// post submits a form the way the editor's own pages do.
func (e *editor) post(path string, form url.Values) (*http.Response, string) {
	e.t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, e.url+path, strings.NewReader(form.Encode()))
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	return e.do(req)
}

const testPassword = "correct horse battery"

// account is a person who has enrolled, with what they need to sign in.
type account struct {
	email  string
	secret string
	codes  []string
}

func (e *editor) code(a account) string {
	e.t.Helper()
	code, err := totp.GenerateCodeCustom(a.secret, e.now, totpOptions)
	if err != nil {
		e.t.Fatal(err)
	}
	return code
}

// invite adds a person and returns their enrollment link's path.
func (e *editor) invite(email string, role Role) string {
	e.t.Helper()
	link, err := Invite(context.Background(), e.st, email, "Sam Example", role, false, e.url, e.now)
	if err != nil {
		e.t.Fatalf("Invite() error = %v", err)
	}
	return strings.TrimPrefix(link, e.url)
}

var (
	secretOnPage = regexp.MustCompile(`<code class="key">([A-Z2-7]{32})</code>`)
	codeOnPage   = regexp.MustCompile(`<li><code>([a-z2-7]{5}-[a-z2-7]{5})</code></li>`)
)

// enroll invites a person and goes through their enrollment.
func (e *editor) enroll(email string, role Role) account {
	e.t.Helper()
	path := e.invite(email, role)
	res, page := e.get(path)
	m := secretOnPage.FindStringSubmatch(page)
	if res.StatusCode != http.StatusOK || m == nil {
		e.t.Fatalf("enrollment page: status %d, no authenticator key on it", res.StatusCode)
	}
	a := account{email: email, secret: m[1]}
	res, page = e.post(path, url.Values{"password": {testPassword}, "confirm": {testPassword}, "code": {e.code(a)}})
	for _, m := range codeOnPage.FindAllStringSubmatch(page, -1) {
		a.codes = append(a.codes, m[1])
	}
	if res.StatusCode != http.StatusOK || len(a.codes) != recoveryCodeCount {
		e.t.Fatalf("enrolling: status %d with %d recovery codes, want 200 with %d", res.StatusCode, len(a.codes), recoveryCodeCount)
	}
	return a
}

func (e *editor) signIn(a account, password, code string) *http.Response {
	e.t.Helper()
	res, _ := e.post("/login", url.Values{"email": {a.email}, "password": {password}, "code": {code}})
	return res
}

func wantStatus(t *testing.T, what string, res *http.Response, want int) {
	t.Helper()
	if res.StatusCode != want {
		t.Errorf("%s: status %d, want %d", what, res.StatusCode, want)
	}
}

// TestSignInAndOut follows one person from their invitation to signing out.
func TestSignInAndOut(t *testing.T) {
	e := newEditor(t)
	res, _ := e.get("/")
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
		t.Errorf("start page when signed out: status %d to %q, want a redirect to /login", res.StatusCode, res.Header.Get("Location"))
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
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "Sam Example") || !strings.Contains(page, `role "admin"`) {
		t.Errorf("start page when signed in: status %d, want 200 with the person's name and role", res.StatusCode)
	}
	if res, _ := e.get("/login"); res.StatusCode != http.StatusSeeOther {
		t.Errorf("sign-in page when signed in: status %d, want a redirect", res.StatusCode)
	}

	res, _ = e.post("/logout", nil)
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
		if err := e.st.ClearLoginFailures(context.Background(), hashSecret(tt.who.email)); err != nil {
			t.Fatal(err)
		}
		res, page := e.post("/login", url.Values{"email": {tt.who.email}, "password": {tt.password}, "code": {tt.code}})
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
	res, _ := e.post("/logout-everywhere", nil)
	wantStatus(t, "signing out everywhere", res, http.StatusSeeOther)
	e.client.Jar = other
	if res, _ := e.get("/"); res.StatusCode != http.StatusSeeOther {
		t.Error("the other browser is still signed in")
	}
}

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
		if res.StatusCode != http.StatusBadRequest || !strings.Contains(page, `role="alert"`) {
			t.Errorf("%s: status %d, want 400 with a message", name, res.StatusCode)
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

// TestRequestChecks covers the checks every request gets.
func TestRequestChecks(t *testing.T) {
	e := newEditor(t)
	sam := e.enroll("sam@example.org", RoleEditor)
	form := url.Values{"email": {sam.email}, "password": {testPassword}, "code": {e.code(sam)}}
	newPost := func(path, body string) *http.Request {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, e.url+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return req
	}

	// A form on another website, submitted by the person's browser.
	req := newPost("/login", form.Encode())
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, _ := e.do(req)
	wantStatus(t, "sign-in from another site", res, http.StatusForbidden)
	req = newPost("/login", form.Encode())
	req.Header.Set("Origin", "https://attacker.example")
	res, _ = e.do(req)
	wantStatus(t, "sign-in with another site's origin", res, http.StatusForbidden)

	// Another name that reaches this server.
	req = newPost("/login", form.Encode())
	req.Host = "attacker.example"
	res, _ = e.do(req)
	wantStatus(t, "another host name", res, http.StatusMisdirectedRequest)

	req = newPost("/login", "email="+strings.Repeat("a", maxFormBytes+1))
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, _ = e.do(req)
	wantStatus(t, "oversized form", res, http.StatusRequestEntityTooLarge)

	res, _ = e.post("/logout", nil)
	wantStatus(t, "signing out when signed out", res, http.StatusUnauthorized)
	res, _ = e.get("/no-such-page")
	wantStatus(t, "unknown page", res, http.StatusNotFound)
	res, body := e.get("/health")
	if res.StatusCode != http.StatusOK || body != "ok\n" {
		t.Errorf("health check: status %d, body %q", res.StatusCode, body)
	}

	res, _ = e.get("/login")
	for name, want := range map[string]string{
		"Content-Security-Policy": "default-src 'none'",
		"Cache-Control":           "no-store",
		"Referrer-Policy":         "no-referrer",
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "DENY",
	} {
		if got := res.Header.Get(name); !strings.HasPrefix(got, want) {
			t.Errorf("header %s = %q, want it to start with %q", name, got, want)
		}
	}
	for _, path := range []string{"/static/style.css", "/static/editor.css"} {
		if res, _ := e.get(path); res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/css") {
			t.Errorf("%s: status %d, type %q", path, res.StatusCode, res.Header.Get("Content-Type"))
		}
	}
	res, _ = e.get("/static/layout.html")
	wantStatus(t, "a template through /static/", res, http.StatusNotFound)
}

// TestResetSignIn checks the way back in for a person who lost their password or
// authenticator: nothing old works afterward, and they enroll again.
func TestResetSignIn(t *testing.T) {
	ctx := context.Background()
	e := newEditor(t)
	sam := e.enroll("sam@example.org", RoleAdmin)
	wantStatus(t, "signing in", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)

	if _, err := Invite(ctx, e.st, sam.email, "", RoleAdmin, false, e.url, e.now); err == nil {
		t.Error("Invite() without reset gave an enrolled person a new link")
	}
	if _, err := Invite(ctx, e.st, sam.email, "", RoleEditor, true, e.url, e.now); err == nil {
		t.Error("Invite() with reset changed a person's role")
	}
	if _, err := Invite(ctx, e.st, "nobody@example.org", "", RoleAdmin, true, e.url, e.now); err == nil {
		t.Error("Invite() with reset accepted an unknown email address")
	}
	link, err := Invite(ctx, e.st, sam.email, "", RoleAdmin, true, e.url, e.now)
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

// TestOldFailuresFade: a run of failures long ago doesn't make one new mistake
// lock the person out.
func TestOldFailuresFade(t *testing.T) {
	e := newEditor(t)
	sam := e.enroll("sam@example.org", RoleEditor)
	for range 12 {
		e.signIn(sam, "not the password", "000000")
		e.now = e.now.Add(maxLoginWait)
	}
	e.now = e.now.Add(48 * time.Hour)
	wantStatus(t, "one mistake two days later", e.signIn(sam, "not the password", "000000"), http.StatusUnauthorized)
	e.now = e.now.Add(2 * time.Minute)
	wantStatus(t, "the right password after it", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)
}

// together sends n copies of a request at the same moment and returns their
// statuses and pages.
func (e *editor) together(n int, request func() *http.Request) ([]int, []string) {
	e.t.Helper()
	statuses, pages := make([]int, n), make([]string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			res, err := e.client.Do(request())
			if err != nil {
				return // status 0 fails the caller's check
			}
			defer func() { _ = res.Body.Close() }()
			body, _ := io.ReadAll(res.Body)
			statuses[i], pages[i] = res.StatusCode, string(body)
		})
	}
	wg.Wait()
	return statuses, pages
}

func (e *editor) formRequest(path string, form url.Values) func() *http.Request {
	return func() *http.Request {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, e.url+path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		return req
	}
}

// TestGuessesAtOnce: guesses sent at the same moment don't get around the
// slow-down. Only the free tries are checked; the rest are told to wait.
func TestGuessesAtOnce(t *testing.T) {
	e := newEditor(t)
	sam := e.enroll("sam@example.org", RoleEditor)
	e.client.Jar = nil
	statuses, _ := e.together(12, e.formRequest("/login", url.Values{"email": {sam.email}, "password": {"not the password"}, "code": {"000000"}}))
	counts := map[int]int{}
	for _, s := range statuses {
		counts[s]++
	}
	if counts[http.StatusUnauthorized] > freeFailures+1 || counts[http.StatusUnauthorized]+counts[http.StatusTooManyRequests] != 12 {
		t.Errorf("12 guesses at once got statuses %v, want at most %d checked (401) and the rest refused (429)", counts, freeFailures+1)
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

func TestEditorAddress(t *testing.T) {
	tests := []struct {
		give, wantBase, wantHost string
	}{
		{"https://edit.example.org", "https://edit.example.org", "edit.example.org"},
		{"https://Edit.Example.org/", "https://edit.example.org", "edit.example.org"},
		{"https://edit.example.org:443", "https://edit.example.org", "edit.example.org"},
		{"http://edit.localhost:8080", "http://edit.localhost:8080", "edit.localhost:8080"},
		{"http://edit.example.org:80", "http://edit.example.org", "edit.example.org"},
		{"https://edit.example.org:8443", "https://edit.example.org:8443", "edit.example.org:8443"},
	}
	for _, tt := range tests {
		base, host, err := editorAddress(tt.give)
		if err != nil || base != tt.wantBase || host != tt.wantHost {
			t.Errorf("editorAddress(%q) = %q, %q, %v, want %q, %q", tt.give, base, host, err, tt.wantBase, tt.wantHost)
		}
	}
	for _, bad := range []string{"", "edit.example.org", "ftp://edit.example.org", "https://edit.example.org/admin",
		"https://edit.example.org?x=1", "https://edit.example.org/#top", "https://sam@edit.example.org", "https://:8080"} {
		if _, _, err := editorAddress(bad); err == nil {
			t.Errorf("editorAddress(%q) accepted it", bad)
		}
	}
}
