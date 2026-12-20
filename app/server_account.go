package main

// The pages for a signed-in person's own account: "confirm it's you", change
// your password, and new recovery codes.

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
)

// confirmView is the page that asks for the password and a code again.
type confirmView struct {
	view
	Next    string // the page to go on to
	Minutes int    // how long confirming lasts
}

// passwordView is the "change your password" page.
type passwordView struct {
	view
	MinPassword int
	MaxPassword int
}

// confirmable matches the pages that ask people to confirm who they are first:
// the only places the confirm page sends anyone on to. Keep it in step with the
// addresses in Handler. A person's number has at most 18 digits, which fits the
// database's whole numbers.
var confirmable = regexp.MustCompile(`^/(people(/new|/[0-9]{1,18})?|account/(password|codes))$`)

// anyRole, given to confirmed in place of a permission, asks for no permission:
// the page is for every signed-in person.
const anyRole Permission = ""

// confirmed returns the signed-in person, if their role includes the permission
// (when one is given) and they proved who they are in the last few minutes: by
// signing in, or on the confirm page. Changing accounts, passwords and recovery
// codes needs that, so a session left open, or stolen, can't do it. Otherwise it
// answers the request and returns nil.
func (s *Server) confirmed(w http.ResponseWriter, r *http.Request, p Permission) *User {
	user := s.signedIn(w, r)
	if user == nil || (p != anyRole && !s.may(w, r, user, p)) {
		return nil
	}
	ok, err := s.st.SessionConfirmed(r.Context(), sessionHash(r), s.now(), confirmedFor)
	switch {
	case err != nil:
		s.fail(w, r, err)
	case ok:
		return user
	case r.Method == http.MethodGet:
		http.Redirect(w, r, "/confirm?next="+url.QueryEscape(r.URL.Path), http.StatusSeeOther)
	default:
		s.confirmPage(w, r, http.StatusForbidden, user, r.URL.Path,
			"That wasn't done: it's been a while since you confirmed it's you. Confirm, then do it again.")
	}
	return nil
}

// account shows the signed-in person who they're signed in as, and the links
// to change how they sign in.
func (s *Server) account(w http.ResponseWriter, r *http.Request) {
	if user := s.signedIn(w, r); user != nil {
		s.render(w, r, http.StatusOK, "account", &view{Title: "Your account", User: user})
	}
}

func (s *Server) confirmPage(w http.ResponseWriter, r *http.Request, status int, user *User, next, problem string) {
	s.render(w, r, status, "confirm", &confirmView{
		view: view{Title: "Confirm it's you", User: user, Problem: problem},
		Next: next, Minutes: int(confirmedFor.Minutes())})
}

// nextPage returns where the confirm page goes on to: the page asked for if
// it's one of ours that needs confirming, Site content otherwise.
func nextPage(next string) string {
	if confirmable.MatchString(next) {
		return next
	}
	return "/"
}

func (s *Server) confirmForm(w http.ResponseWriter, r *http.Request) {
	if user := s.signedIn(w, r); user != nil {
		s.confirmPage(w, r, http.StatusOK, user, nextPage(r.URL.Query().Get("next")), "")
	}
}

// confirm checks the signed-in person's password and authenticator code again.
// Wrong tries slow down like failed sign-ins do, counted per person.
func (s *Server) confirm(w http.ResponseWriter, r *http.Request) {
	user := s.signedIn(w, r)
	if user == nil {
		return
	}
	ctx, now := r.Context(), s.now()
	next := nextPage(r.PostFormValue("next"))
	who := tryKey("confirm", strconv.FormatInt(user.ID, 10))
	allowed, tries, err := s.st.CountSignIn(ctx, who, now, failuresFade, signInWait)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !allowed {
		s.confirmPage(w, r, http.StatusTooManyRequests, user, next, "Too many attempts. Wait a few minutes, then try again.")
		return
	}
	code := normalizeCode(r.PostFormValue("code"))
	ok := verifyPassword(r.PostFormValue("password"), user.PasswordHash) && len(code) == 6
	if ok {
		ok, err = s.checkCode(ctx, user, code, now)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !ok {
		s.log.InfoContext(ctx, "confirming failed", "user", user.ID, "failures", tries)
		s.confirmPage(w, r, http.StatusUnauthorized, user, next,
			"That password or code isn't right. Use the six-digit code your authenticator app is showing now.")
		return
	}
	if err := errors.Join(s.st.ClearSignInFailures(ctx, who), s.st.ConfirmSession(ctx, user.ID, sessionHash(r), now)); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) passwordPage(w http.ResponseWriter, r *http.Request, status int, user *User, problem string) {
	s.render(w, r, status, "password", &passwordView{
		view:        view{Title: "Change your password", User: user, Problem: problem},
		MinPassword: minPasswordLength, MaxPassword: maxPasswordLength})
}

func (s *Server) passwordForm(w http.ResponseWriter, r *http.Request) {
	if user := s.confirmed(w, r, anyRole); user != nil {
		s.passwordPage(w, r, http.StatusOK, user, "")
	}
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	user := s.confirmed(w, r, anyRole)
	if user == nil {
		return
	}
	password := r.PostFormValue("password")
	if problem := passwordProblem(password, r.PostFormValue("confirm")); problem != "" {
		s.passwordPage(w, r, http.StatusUnprocessableEntity, user, problem)
		return
	}
	if err := s.st.SetPassword(r.Context(), user.ID, hashPassword(password), sessionHash(r), s.now()); err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.InfoContext(r.Context(), "password changed", "user", user.ID)
	s.message(w, r, http.StatusOK, "Password changed", "Your new password works from now on. You've been signed out on your other devices.")
}

func (s *Server) codesForm(w http.ResponseWriter, r *http.Request) {
	if user := s.confirmed(w, r, anyRole); user != nil {
		s.render(w, r, http.StatusOK, "newcodes", &view{Title: "New recovery codes", User: user})
	}
}

func (s *Server) newCodes(w http.ResponseWriter, r *http.Request) {
	user := s.confirmed(w, r, anyRole)
	if user == nil {
		return
	}
	codes := newRecoveryCodes()
	if err := s.st.ReplaceRecoveryCodes(r.Context(), user.ID, recoveryHashes(codes), s.now()); err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.InfoContext(r.Context(), "new recovery codes", "user", user.ID)
	s.render(w, r, http.StatusOK, "codes", &codesView{view{Title: "Save your recovery codes", User: user}, codes, true})
}
