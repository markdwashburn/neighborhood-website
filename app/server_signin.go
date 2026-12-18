package main

// The editor's sign-in and sign-out pages: an email address, a password and a
// code from an authenticator app (or a recovery code), with a growing wait after
// failed tries.

import (
	"context"
	"errors"
	"net/http"
	"time"
)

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
