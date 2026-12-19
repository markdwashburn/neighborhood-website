package main

// The editor: the web server behind the pages where people sign in and change the
// site's content. This file holds the server itself, its list of addresses, the
// parts every page shares and the checks that a request comes from a signed-in
// person with the right permission. The pages are in the other server_*.go files. The editor listens only on
// the internal network; the web server passes the editor's address on to it. The
// public site never comes through here.

import (
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// editorFiles holds the editor's page templates and stylesheet, built into the
// program.
//
//go:embed editor
var editorFiles embed.FS

// How long things last.
const (
	sessionIdle   = 2 * time.Hour        // a session ends when it isn't used for this long (time to write a long text)
	sessionLimit  = 8 * time.Hour        // and always this long after signing in
	enrollmentFor = time.Hour            // how long an enrollment link works
	failuresFade  = 24 * time.Hour       // failed sign-ins older than this no longer count
	confirmedFor  = 10 * time.Minute     // how long "confirm it's you" lasts
	deviceFor     = 365 * 24 * time.Hour // how long a browser stays known after a sign-in
)

// sessionCookie is the cookie that holds a signed-in person's session token. The
// "__Host-" prefix makes browsers accept it only over a secure connection, for
// this exact site, never for a neighboring one.
const sessionCookie = "__Host-session"

// deviceCookie marks a browser that a person has signed in from. It lets nobody
// in; it only gives that browser its own count of failed sign-ins (see login).
const deviceCookie = "__Host-device"

// maxFormBytes is the most a submitted form may hold. The largest real one is the
// site's general text: an introduction of up to 10,000 characters, which can take
// several bytes each on the way here.
const maxFormBytes = 128 << 10

// Server is the editor.
type Server struct {
	st     *Store
	sealer *Sealer
	base   string   // the editor's own address, as links are built on it: https://edit.example.org
	host   string   // the same without the https://, as browsers send it
	data   *os.Root // the data folder, where the photo is read from
	out    *os.Root // the folder the site's pages are written to
	now    func() time.Time
	log    *slog.Logger
	pages  map[string]*template.Template
	// added remembers which item each "new item" form made, by the form's token.
	// A form sent a second time (after the browser's Back button, say) then saves
	// to that item, not to a second one. Forgotten at a restart, which is fine: it
	// only matters for a form that's still open.
	addedMu sync.Mutex
	added   map[string]int64
	behind  atomic.Bool // a published change was saved, but the site's pages couldn't be written
}

// NewServer returns the editor for the site at editorURL, such as
// https://edit.example.org. It reads the photo from data and writes the site's
// pages to out when something is published.
func NewServer(st *Store, sealer *Sealer, editorURL string, data, out *os.Root, log *slog.Logger) (*Server, error) {
	base, host, err := editorAddress(editorURL)
	if err != nil {
		return nil, err
	}
	s := &Server{st: st, sealer: sealer, base: base, host: host, data: data, out: out, now: time.Now, log: log, pages: map[string]*template.Template{}, added: map[string]int64{}}
	for _, name := range []string{"login", "enroll", "codes", "home", "item", "preview", "history", "message", "confirm", "people", "person", "invite", "password", "newcodes", "account"} {
		t, err := template.ParseFS(editorFiles, "editor/layout.html", "editor/"+name+".html")
		if err != nil {
			return nil, fmt.Errorf("editor pages: %w", err)
		}
		s.pages[name] = t
	}
	return s, nil
}

// editorAddress checks the editor's address and returns it in two forms: base,
// which links are built on (https://edit.example.org), and host, the name (and
// port, if any) as a browser sends it: lower case, without the port a browser
// leaves out.
func editorAddress(editorURL string) (base, host string, err error) {
	u, err := url.Parse(editorURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		strings.Trim(u.Path, "/") != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", "", fmt.Errorf("editor address %q: want an address such as https://edit.example.org", editorURL)
	}
	host = strings.ToLower(u.Host)
	if port := u.Port(); (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		host = strings.TrimSuffix(host, ":"+port)
	}
	return u.Scheme + "://" + host, host, nil
}

// Handler returns the editor's request handler: its pages, wrapped in the checks
// every request gets.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /login", s.loginForm)
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("POST /logout-everywhere", s.logoutEverywhere)
	mux.HandleFunc("GET /items/{id}", s.editForm)
	mux.HandleFunc("POST /items/{id}", s.saveItem)
	mux.HandleFunc("GET /items/{id}/preview", s.preview)
	mux.HandleFunc("GET /items/{id}/history", s.history)
	mux.HandleFunc("POST /items/{id}/history", s.restoreVersion)
	mux.HandleFunc("GET /new/{kind}", s.newItemForm)
	mux.HandleFunc("POST /new/{kind}", s.saveItem)
	mux.HandleFunc("GET /enroll/{token}", s.enrollForm)
	mux.HandleFunc("POST /enroll/{token}", s.enroll)
	mux.HandleFunc("GET /confirm", s.confirmForm)
	mux.HandleFunc("POST /confirm", s.confirm)
	mux.HandleFunc("GET /account", s.account)
	mux.HandleFunc("GET /account/password", s.passwordForm)
	mux.HandleFunc("POST /account/password", s.changePassword)
	mux.HandleFunc("GET /account/codes", s.codesForm)
	mux.HandleFunc("POST /account/codes", s.newCodes)
	mux.HandleFunc("GET /people", s.people)
	mux.HandleFunc("GET /people/new", s.inviteForm)
	mux.HandleFunc("POST /people/new", s.invite)
	mux.HandleFunc("GET /people/{id}", s.personPage)
	mux.HandleFunc("POST /people/{id}", s.changePerson)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.HandlerFunc(s.static)))

	// Refuse requests that another website made a browser send (cross-site request
	// forgery). Browsers say where a request came from; anything but this site's own
	// pages may only read (GET), never submit.
	sameSite := http.NewCrossOriginProtection()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self' data:; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=(), payment=(), usb=()")
		// Nothing here may be kept by a browser or anything in between.
		h.Set("Cache-Control", "no-store")

		// Only answer for the editor's own address, so that links and cookies can't
		// be made for another name that happens to reach this server.
		if r.Host != s.host && r.URL.Path != "/health" {
			s.message(w, r, http.StatusMisdirectedRequest, "Not found", "This address isn't the editor's.")
			return
		}
		// Read the form here, so that one that's too large gets a clear answer
		// instead of looking like a form with empty fields.
		r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
		if err := r.ParseForm(); err != nil {
			status, problem := http.StatusBadRequest, "That form couldn't be read. Go back and try again."
			if tooLarge := new(http.MaxBytesError); errors.As(err, &tooLarge) {
				status, problem = http.StatusRequestEntityTooLarge, "That's more text than a form here can take. Go back and shorten it."
			}
			s.message(w, r, status, "Not accepted", problem)
			return
		}
		sameSite.Handler(mux).ServeHTTP(w, r)
	})
}

// view is what every editor page shows. Each page that shows more has its own
// type, with a view inside it, in that page's file.
type view struct {
	Title    string
	SiteName string
	User     *User  // the signed-in person, if any
	Problem  string // what went wrong with the form, if anything
	Notice   string // what just worked, if anything
	Nav      string // which of the header's links this page belongs under, if any
}

func (v *view) common() *view { return v }

// editorPage is the data for one editor page: a *view, or a type with a view
// inside it.
type editorPage interface{ common() *view }

// messageView is a page that only says something. Fields, if any, are shown
// under the message for the person to copy.
type messageView struct {
	view
	Message string
	Fields  []field
}

// render writes one page. A page that fails to build is a bug in a template.
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, name string, v editorPage) {
	v.common().SiteName, _ = s.st.SiteInfo(r.Context())
	v.common().Nav = navSection(r.URL.Path)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := s.pages[name].ExecuteTemplate(w, "layout.html", v); err != nil {
		s.log.ErrorContext(r.Context(), "page failed", "page", name, "error", err.Error())
	}
}

// navSection says which of the header's links a page belongs under: "content",
// "people" or "account", or "" for a page that belongs under none.
func navSection(path string) string {
	switch {
	case path == "/" || strings.HasPrefix(path, "/items/") || strings.HasPrefix(path, "/new/"):
		return "content"
	case strings.HasPrefix(path, "/people"):
		return "people"
	case strings.HasPrefix(path, "/account"):
		return "account"
	}
	return ""
}

func (s *Server) message(w http.ResponseWriter, r *http.Request, status int, title, message string) {
	user, _ := s.user(r)
	s.render(w, r, status, "message", &messageView{view: view{Title: title, User: user}, Message: message})
}

// fail answers a request that hit a problem on our side (the database, say). The
// person sees only that something went wrong; the log has the details.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	s.log.ErrorContext(r.Context(), "request failed", "path", r.Pattern, "error", err.Error())
	s.message(w, r, http.StatusInternalServerError, "Something went wrong", "That didn't work, and it isn't your fault. Try again in a moment.")
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	var files fs.FS = editorFiles
	name := "editor/editor.css"
	if r.URL.Path == "style.css" {
		files, name = appFiles, "static/style.css"
	} else if r.URL.Path != "editor.css" {
		http.NotFound(w, r)
		return
	}
	http.ServeFileFS(w, r, files, name)
}

// user returns the person signed in on this request, or errNotFound.
func (s *Server) user(r *http.Request) (*User, error) {
	session := sessionHash(r)
	if session == nil {
		return nil, errNotFound
	}
	return s.st.SessionUser(r.Context(), session, s.now(), sessionIdle, sessionLimit)
}

// signedIn returns the signed-in person. If nobody is, it sends the browser to
// the sign-in page and returns nil.
func (s *Server) signedIn(w http.ResponseWriter, r *http.Request) *User {
	user, err := s.user(r)
	switch {
	case errors.Is(err, errNotFound):
		if r.Method == http.MethodGet {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
		} else {
			s.message(w, r, http.StatusUnauthorized, "Signed out", "You're signed out. Sign in and try again.")
		}
		return nil
	case err != nil:
		s.fail(w, r, err)
		return nil
	}
	return user
}

// sessionHash returns the hash the database keeps for this request's session,
// or nil if the request has no session cookie.
func sessionHash(r *http.Request) []byte {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil
	}
	return hashSecret(c.Value)
}

// allowed returns the signed-in person if their role includes the permission.
// Otherwise it answers the request (sign in, or "not allowed") and returns nil.
func (s *Server) allowed(w http.ResponseWriter, r *http.Request, p Permission) *User {
	user := s.signedIn(w, r)
	if user == nil || !s.may(w, r, user, p) {
		return nil
	}
	return user
}

// may reports whether the person's role includes the permission. If not, it
// answers the request with "not allowed" and records the refusal.
func (s *Server) may(w http.ResponseWriter, r *http.Request, user *User, p Permission) bool {
	if !user.Role.Can(p) {
		s.log.WarnContext(r.Context(), "refused", "user", user.ID, "permission", string(p), "path", r.Pattern)
		if err := s.st.Audit(r.Context(), user.ID, "refused", string(p)+" "+r.Pattern, s.now()); err != nil {
			s.fail(w, r, err)
			return false
		}
		s.message(w, r, http.StatusForbidden, "Not allowed", "Your account isn't allowed to do that.")
		return false
	}
	return true
}

func (s *Server) setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge, // seconds; 0: until the browser closes; -1: delete now
		Secure:   true,
		HttpOnly: true, // scripts can't read it
		SameSite: http.SameSiteStrictMode,
	})
}
