package main

// What the editor's tests share: a test editor with its own database, a browser
// that keeps cookies, and shortcuts for adding a person, enrolling and signing in.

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

// invite adds a person and returns their sign-up link's path.
func (e *editor) invite(email string, role Role) string {
	e.t.Helper()
	link, err := Invite(context.Background(), e.st, 0, email, "Sam Example", role, false, e.url, e.now)
	if err != nil {
		e.t.Fatalf("Invite() error = %v", err)
	}
	return strings.TrimPrefix(link, e.url)
}

var (
	secretOnPage = regexp.MustCompile(`<code class="key">([A-Z2-7]{32})</code>`)
	codeOnPage   = regexp.MustCompile(`<li><code>([a-z2-7]{4}(?:-[a-z2-7]{4}){3})</code></li>`)
)

// enroll invites a person and goes through their enrollment.
func (e *editor) enroll(email string, role Role) account {
	e.t.Helper()
	return e.enrollAt(e.invite(email, role), email)
}

// enrollAt goes through the enrollment at a link's path.
func (e *editor) enrollAt(path, email string) account {
	e.t.Helper()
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
	res, _ := e.post("/sign-in", url.Values{"email": {a.email}, "password": {password}, "code": {code}})
	return res
}

func wantStatus(t *testing.T, what string, res *http.Response, want int) {
	t.Helper()
	if res.StatusCode != want {
		t.Errorf("%s: status %d, want %d", what, res.StatusCode, want)
	}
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
