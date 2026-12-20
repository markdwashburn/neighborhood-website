package main

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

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
	req := newPost("/sign-in", form.Encode())
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, _ := e.do(req)
	wantStatus(t, "sign-in from another site", res, http.StatusForbidden)
	req = newPost("/sign-in", form.Encode())
	req.Header.Set("Origin", "https://attacker.example")
	res, _ = e.do(req)
	wantStatus(t, "sign-in with another site's origin", res, http.StatusForbidden)

	// Another name that reaches this server.
	req = newPost("/sign-in", form.Encode())
	req.Host = "attacker.example"
	res, _ = e.do(req)
	wantStatus(t, "another host name", res, http.StatusMisdirectedRequest)

	req = newPost("/sign-in", "email="+strings.Repeat("a", maxFormBytes+1))
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, _ = e.do(req)
	wantStatus(t, "oversized form", res, http.StatusRequestEntityTooLarge)

	res, _ = e.post("/sign-out", nil)
	wantStatus(t, "signing out when signed out", res, http.StatusUnauthorized)
	res, _ = e.get("/no-such-page")
	wantStatus(t, "unknown page", res, http.StatusNotFound)
	res, body := e.get("/health")
	if res.StatusCode != http.StatusOK || body != "ok\n" {
		t.Errorf("health check: status %d, body %q", res.StatusCode, body)
	}

	res, _ = e.get("/sign-in")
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

// openRoutes are the addresses that someone who isn't signed in may use.
var openRoutes = map[string]bool{
	"GET /sign-in": true, "POST /sign-in": true,
	"GET /enroll/{token}": true, "POST /enroll/{token}": true,
	"GET /health": true, "GET /static/": true,
}

// TestEveryRouteIsGuarded goes through every address the editor answers, so that
// a new one can't be added without its checks: signed out, a page sends the
// browser to the sign-in page and a form is refused; a form sent from another
// website is refused even when signed in; and an editor gets none of the People
// pages.
func TestEveryRouteIsGuarded(t *testing.T) {
	e, _ := signedInAs(t, RoleEditor)
	request := func(pattern string) *http.Request {
		method, path, _ := strings.Cut(pattern, " ")
		path = strings.NewReplacer("{$}", "", "{id}", "1", "{kind}", kindNews, "{token}", "none").Replace(path)
		req, err := http.NewRequestWithContext(context.Background(), method, e.url+path, strings.NewReader("action=save"))
		if err != nil {
			t.Fatal(err)
		}
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Sec-Fetch-Site", "same-origin")
		}
		return req
	}
	var guarded []string
	for _, r := range e.srv.routes() {
		if !openRoutes[r.pattern] {
			guarded = append(guarded, r.pattern)
		}
	}
	if len(guarded)+len(openRoutes) != len(e.srv.routes()) {
		t.Fatalf("openRoutes names an address the editor doesn't have")
	}

	for _, pattern := range guarded {
		isForm := strings.HasPrefix(pattern, "POST ")
		if isForm {
			req := request(pattern)
			req.Header.Set("Sec-Fetch-Site", "cross-site")
			res, _ := e.do(req)
			wantStatus(t, pattern+" from another website, signed in", res, http.StatusForbidden)
		}
		if strings.Contains(pattern, " /people") {
			res, _ := e.do(request(pattern))
			wantStatus(t, pattern+" as an editor", res, http.StatusForbidden)
		}
	}

	e.newBrowser() // signed out
	for _, pattern := range guarded {
		res, _ := e.do(request(pattern))
		if strings.HasPrefix(pattern, "POST ") {
			wantStatus(t, pattern+" when signed out", res, http.StatusUnauthorized)
		} else if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/sign-in" {
			t.Errorf("%s when signed out: status %d to %q, want a redirect to /sign-in", pattern, res.StatusCode, res.Header.Get("Location"))
		}
	}
}
