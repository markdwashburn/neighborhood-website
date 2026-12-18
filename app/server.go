package main

// The editor: the web pages where people sign in and change the site's content
// (the content pages themselves are in server_editing.go). It listens only on the
// internal network; the web server passes the editor's address on to it. The
// public site never comes through here.

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// editorFiles holds the editor's page templates and stylesheet, built into the
// program.
//
//go:embed editor
var editorFiles embed.FS

// How long things last.
const (
	sessionIdle   = 2 * time.Hour  // a session ends when it isn't used for this long (time to write a long text)
	sessionLimit  = 8 * time.Hour  // and always this long after signing in
	enrollmentFor = time.Hour      // how long an enrollment link works
	failuresFade  = 24 * time.Hour // failed sign-ins older than this no longer count
)

// sessionCookie is the cookie that holds a signed-in person's session token. The
// "__Host-" prefix makes browsers accept it only over a secure connection, for
// this exact site, never for a neighboring one.
const sessionCookie = "__Host-session"

// maxFormBytes is the most a submitted form may hold. The largest real one is the
// site's general text: an introduction of up to 10,000 characters, which can take
// several bytes each on the way here.
const maxFormBytes = 128 << 10

// Server is the editor.
type Server struct {
	st     *Store
	sealer *Sealer
	host   string   // the editor's own address, such as edit.example.org
	data   *os.Root // the data folder, where the photo is read from
	out    *os.Root // the folder the site's pages are written to
	now    func() time.Time
	log    *slog.Logger
	pages  map[string]*template.Template
}

// NewServer returns the editor for the site at editorURL, such as
// https://edit.example.org. It reads the photo from data and writes the site's
// pages to out when something is published.
func NewServer(st *Store, sealer *Sealer, editorURL string, data, out *os.Root, log *slog.Logger) (*Server, error) {
	_, host, err := editorAddress(editorURL)
	if err != nil {
		return nil, err
	}
	s := &Server{st: st, sealer: sealer, host: host, data: data, out: out, now: time.Now, log: log, pages: map[string]*template.Template{}}
	for _, name := range []string{"login", "enroll", "codes", "home", "item", "history", "message"} {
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
	mux.HandleFunc("GET /items/{id}/history", s.history)
	mux.HandleFunc("POST /items/{id}/history", s.copyVersion)
	mux.HandleFunc("GET /new/{kind}", s.newItemForm)
	mux.HandleFunc("POST /new/{kind}", s.saveItem)
	mux.HandleFunc("GET /enroll/{token}", s.enrollForm)
	mux.HandleFunc("POST /enroll/{token}", s.enroll)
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
// type below, with a view inside it.
type view struct {
	Title    string
	SiteName string
	User     *User  // the signed-in person, if any
	Problem  string // what went wrong with the form, if anything
	Notice   string // what just worked, if anything
}

func (v *view) common() *view { return v }

// editorPage is the data for one editor page: a *view, or one of the types below.
type editorPage interface{ common() *view }

// messageView is a page that only says something. Fields, if any, are shown
// under the message for the person to copy.
type messageView struct {
	view
	Message string
	Fields  []field
}

// homeView is the list of content.
type homeView struct {
	view
	SiteItem *listed
	Events   []listed
	News     []listed
}

// itemView is one item's form.
type itemView struct {
	view
	Item        *Item
	Status      string
	SavedAt     string
	Fields      []field
	Preview     template.HTML
	CanPublish  bool
	CanTakeDown bool // it's on the site, and isn't the general text, which always is
	Invalid     bool // some fields have problems, listed above the form
}

// historyView is one item's saved versions.
type historyView struct {
	view
	Item     *Item
	Versions []shownVersion
}

// enrollView is the page where a new person sets up their sign-in.
type enrollView struct {
	view
	Enrollee    *User
	Token       string
	Secret      string
	QR          template.URL
	MinPassword int
	MaxPassword int
}

// codesView shows a person's new recovery codes, once.
type codesView struct {
	view
	Codes []string
}

// render writes one page. A page that fails to build is a bug in a template.
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, name string, v editorPage) {
	v.common().SiteName, _ = s.st.SiteInfo(r.Context())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := s.pages[name].ExecuteTemplate(w, "layout.html", v); err != nil {
		s.log.ErrorContext(r.Context(), "page failed", "page", name, "error", err.Error())
	}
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
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil, errNotFound
	}
	return s.st.SessionUser(r.Context(), hashSecret(c.Value), s.now(), sessionIdle, sessionLimit)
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

func (s *Server) setCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge, // 0: until the browser closes; -1: delete now
		Secure:   true,
		HttpOnly: true, // scripts can't read it
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) loginForm(w http.ResponseWriter, r *http.Request) {
	if _, err := s.user(r); err == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, "login", &view{Title: "Sign in"})
}

// login checks an email address, password and code. Whatever is wrong, the
// answer is the same, so it gives nothing away about which accounts exist.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ctx, now := r.Context(), s.now()
	email := normalizeEmail(r.PostFormValue("email"))
	password, code := r.PostFormValue("password"), normalizeCode(r.PostFormValue("code"))
	who := hashSecret(email)

	// The try is counted before it's checked, so that many tries sent at the same
	// moment can't all slip in ahead of the slow-down.
	allowed, tries, err := s.st.CountLogin(ctx, who, now, failuresFade, loginWait)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !allowed {
		s.render(w, r, http.StatusTooManyRequests, "login", &view{Title: "Sign in",
			Problem: "Too many tries. Wait a few minutes, then try again."})
		return
	}

	user, how, err := s.checkLogin(ctx, email, password, code, now)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if user == nil {
		s.log.InfoContext(ctx, "sign-in failed", "failures", tries)
		s.render(w, r, http.StatusUnauthorized, "login", &view{Title: "Sign in",
			Problem: "That email address, password or code isn't right."})
		return
	}

	token := newToken()
	err = errors.Join(
		s.st.ClearLoginFailures(ctx, who),
		s.st.AddSession(ctx, user.ID, hashSecret(token), now),
	)
	if err == nil && how == "recovery code" {
		err = s.st.Audit(ctx, user.ID, "used a recovery code", "", now)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.InfoContext(ctx, "signed in", "user", user.ID, "with", how)
	s.setCookie(w, token, 0)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// checkLogin returns the person the email address, password and code belong to,
// and whether the code was from the authenticator or a recovery code. It returns
// nil if anything doesn't match.
func (s *Server) checkLogin(ctx context.Context, email, password, code string, now time.Time) (*User, string, error) {
	user, err := s.st.UserByEmail(ctx, email)
	if errors.Is(err, errNotFound) || (err == nil && (user.PasswordHash == "" || user.Disabled)) {
		verifyPassword(password, dummyHash) // take as long as a real check would
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	if !verifyPassword(password, user.PasswordHash) {
		return nil, "", nil
	}

	if len(code) != 6 { // not an authenticator code: perhaps a recovery code
		ok, err := s.st.UseRecoveryCode(ctx, user.ID, hashSecret(code))
		if err != nil || !ok {
			return nil, "", err
		}
		return user, "recovery code", nil
	}
	secret, err := s.sealer.Open(user.ID, user.TOTPSecret)
	if err != nil {
		return nil, "", err
	}
	step, ok := totpStep(secret, code, now)
	if !ok {
		return nil, "", nil
	}
	// A code works once: someone who saw it typed can't use it again.
	if fresh, err := s.st.UseTOTPStep(ctx, user.ID, step); err != nil || !fresh {
		return nil, "", err
	}
	return user, "authenticator", nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.signOut(w, r, false)
}

func (s *Server) logoutEverywhere(w http.ResponseWriter, r *http.Request) {
	s.signOut(w, r, true)
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request, everywhere bool) {
	user := s.signedIn(w, r)
	if user == nil {
		return
	}
	var err error
	if everywhere {
		err = s.st.EndAllSessions(r.Context(), user.ID, s.now())
	} else if c, cerr := r.Cookie(sessionCookie); cerr == nil {
		err = s.st.EndSession(r.Context(), user.ID, hashSecret(c.Value), s.now())
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setCookie(w, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// enrollee returns the person an enrollment link is for, with their
// authenticator secret, which is made the first time the link is opened. If the
// link doesn't work (any more), it answers the request and returns nil.
func (s *Server) enrollee(w http.ResponseWriter, r *http.Request) (*User, string) {
	ctx, link := r.Context(), hashSecret(r.PathValue("token"))
	user, err := s.st.EnrollmentUser(ctx, link, s.now())
	if err == nil && len(user.TOTPSecret) == 0 {
		// The first time the link is opened. If two requests get here at the same
		// moment, only one secret is stored, and both read that one back.
		if err = s.st.SetTOTPSecret(ctx, user.ID, s.sealer.Seal(user.ID, newTOTPSecret())); err == nil {
			user, err = s.st.EnrollmentUser(ctx, link, s.now())
		}
	}
	if errors.Is(err, errNotFound) {
		s.linkGone(w, r)
		return nil, ""
	}
	if err != nil {
		s.fail(w, r, err)
		return nil, ""
	}
	secret, err := s.sealer.Open(user.ID, user.TOTPSecret)
	if err != nil {
		s.fail(w, r, err)
		return nil, ""
	}
	return user, secret
}

// linkGone answers a request for an enrollment link that was used, replaced or
// has expired.
func (s *Server) linkGone(w http.ResponseWriter, r *http.Request) {
	s.message(w, r, http.StatusNotFound, "This link doesn't work",
		"The link was already used or is too old. If you have just set up your sign-in with it, you can sign in now. "+
			"Otherwise, ask the person who invited you for a new link.")
}

func (s *Server) enrollPage(w http.ResponseWriter, r *http.Request, status int, user *User, secret, problem string) {
	site, _ := s.st.SiteInfo(r.Context())
	qr, err := totpQR(site+" editor", user.Email, secret)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, status, "enroll", &enrollView{
		view:     view{Title: "Set up your sign-in", Problem: problem},
		Enrollee: user, Token: r.PathValue("token"),
		Secret: secret, QR: template.URL(qr), //nolint:gosec // an image this program just made, not anyone's input
		MinPassword: minPasswordLength, MaxPassword: maxPasswordLength,
	})
}

func (s *Server) enrollForm(w http.ResponseWriter, r *http.Request) {
	if user, secret := s.enrollee(w, r); user != nil {
		s.enrollPage(w, r, http.StatusOK, user, secret, "")
	}
}

func (s *Server) enroll(w http.ResponseWriter, r *http.Request) {
	user, secret := s.enrollee(w, r)
	if user == nil {
		return
	}
	ctx, now := r.Context(), s.now()
	password := r.PostFormValue("password")
	_, codeOK := totpStep(secret, normalizeCode(r.PostFormValue("code")), now)
	var problem string
	switch err := checkNewPassword(password); {
	case err != nil:
		problem = "Choose another password: " + err.Error() + "."
	case password != r.PostFormValue("confirm"):
		problem = "The two passwords aren't the same. Type them again."
	case !codeOK:
		problem = "That code isn't right. Enter the six-digit code your authenticator app is showing."
	}
	if problem != "" {
		s.enrollPage(w, r, http.StatusBadRequest, user, secret, problem)
		return
	}

	codes := newRecoveryCodes()
	hashes := make([][]byte, len(codes))
	for i, c := range codes {
		hashes[i] = hashSecret(normalizeCode(c))
	}
	// The code typed here still works for signing in straight away: it only
	// showed that the authenticator is set up.
	err := s.st.CompleteEnrollment(ctx, hashSecret(r.PathValue("token")), hashPassword(password), hashes, now)
	if errors.Is(err, errNotFound) { // used a moment ago, by a second press of the button perhaps
		s.linkGone(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.InfoContext(ctx, "enrolled", "user", user.ID)
	s.render(w, r, http.StatusOK, "codes", &codesView{view{Title: "Save your recovery codes"}, codes})
}

// Invite adds a person and returns the one-time link where they choose a
// password and set up their authenticator. For someone who exists but hasn't
// enrolled, it makes a new link in place of the old one. For someone who has
// enrolled, it does that only with reset, which first removes their password,
// authenticator and recovery codes: the way back in for a person who lost them.
func Invite(ctx context.Context, st *Store, email, name string, role Role, reset bool, editorURL string, now time.Time) (string, error) {
	base, _, err := editorAddress(editorURL)
	if err != nil {
		return "", err
	}
	email = normalizeEmail(email)
	if !emailLike.MatchString(email) || len(email) > 254 {
		return "", fmt.Errorf("%q doesn't look like an email address", email)
	}
	user, err := st.UserByEmail(ctx, email)
	var id int64
	switch {
	case errors.Is(err, errNotFound) && reset:
		return "", fmt.Errorf("nobody has the email address %q", email)
	case errors.Is(err, errNotFound):
		if name == "" || len(name) > 100 {
			return "", errors.New("give the person's name (up to 100 characters)")
		}
		id, err = st.CreateUser(ctx, email, name, role, now)
	case err != nil:
	case user.Role != role:
		return "", fmt.Errorf("%s has the role %q, not %q", email, user.Role, role)
	case reset:
		id, err = user.ID, st.ResetSignIn(ctx, user.ID, now)
	case user.PasswordHash != "":
		return "", fmt.Errorf("%w, and has set up their sign-in (to start that over, add -reset)", errEmailTaken)
	default:
		id = user.ID
	}
	if err != nil {
		return "", err
	}
	token := newToken()
	if err := st.AddEnrollment(ctx, id, hashSecret(token), now.Add(enrollmentFor)); err != nil {
		return "", err
	}
	if err := st.Audit(ctx, id, "invited", "role "+string(role), now); err != nil {
		return "", err
	}
	return base + "/enroll/" + token, nil
}

// emailLike is a loose check: something, an @, something with a dot.
var emailLike = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
