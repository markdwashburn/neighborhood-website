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

func (s *Server) signInForm(w http.ResponseWriter, r *http.Request) {
	if _, err := s.user(r); err == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, "signin", &view{Title: "Sign in"})
}

// signIn checks an email address, password and code. Whatever is wrong, the
// answer is the same, so it gives nothing away about which accounts exist.
func (s *Server) signIn(w http.ResponseWriter, r *http.Request) {
	ctx, now := r.Context(), s.now()
	email := normalizeEmail(r.PostFormValue("email"))
	password, code := r.PostFormValue("password"), normalizeCode(r.PostFormValue("code"))
	// Tries are counted per email address. A browser that this person signed in
	// from before has a cookie that says so, and gets a count of its own: a
	// stranger who fails on purpose, again and again, slows down only browsers
	// the person hasn't used (OWASP's device cookies).
	who := tryKey("email", email)
	var device []byte
	if c, err := r.Cookie(deviceCookie); err == nil {
		sent := hashSecret(c.Value)
		known, err := s.st.KnownDevice(ctx, sent, email, now, deviceFor)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if known {
			device, who = sent, tryKey("device", c.Value)
		}
	}

	// The try is counted before it's checked, so that many tries sent at the same
	// moment can't all slip in ahead of the slow-down.
	allowed, tries, err := s.st.CountSignIn(ctx, who, now, failuresFade, signInWait)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !allowed {
		s.render(w, r, http.StatusTooManyRequests, "signin", &view{Title: "Sign in",
			Problem: "Too many attempts. Wait a few minutes, then try again."})
		return
	}

	user, how, err := s.checkSignIn(ctx, email, password, code, now)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if user == nil {
		s.log.InfoContext(ctx, "sign-in failed", "failures", tries)
		s.render(w, r, http.StatusUnauthorized, "signin", &view{Title: "Sign in",
			Problem: "That email address, password or code isn't right."})
		return
	}

	token, newDevice := newToken(), newToken()
	err = errors.Join(
		s.st.ClearSignInFailures(ctx, who),
		s.st.AddSession(ctx, user.ID, hashSecret(token), sessionHash(r), now),
		// A new cookie each time, so one that was copied stops being known.
		s.st.ReplaceDevice(ctx, user.ID, device, hashSecret(newDevice), now, deviceFor),
	)
	if err == nil && how == "recovery code" {
		err = s.st.Audit(ctx, user.ID, "used a recovery code", "", now)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.InfoContext(ctx, "signed in", "user", user.ID, "with", how)
	s.setCookie(w, sessionCookie, token, 0)
	s.setCookie(w, deviceCookie, newDevice, int(deviceFor.Seconds()))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// checkSignIn returns the person the email address, password and code belong to,
// and whether the code was from the authenticator or a recovery code. It returns
// nil if anything doesn't match.
func (s *Server) checkSignIn(ctx context.Context, email, password, code string, now time.Time) (*User, string, error) {
	user, err := s.st.UserByEmail(ctx, email)
	if errors.Is(err, errNotFound) || (err == nil && (!user.Enrolled() || user.Deactivated)) {
		verifyPassword(password, dummyHash()) // take as long as a real check would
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
	if ok, err := s.checkCode(ctx, user, code, now); err != nil || !ok {
		return nil, "", err
	}
	return user, "authenticator", nil
}

// checkCode reports whether code is the person's current authenticator code,
// and uses it up: a code works once, so someone who saw it typed can't use it
// again.
func (s *Server) checkCode(ctx context.Context, user *User, code string, now time.Time) (bool, error) {
	secret, err := s.sealer.Open(user.ID, user.TOTPSecret)
	if err != nil {
		return false, err
	}
	step, ok := totpStep(secret, code, now)
	if !ok {
		return false, nil
	}
	return s.st.UseTOTPStep(ctx, user.ID, step)
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) {
	s.endSessions(w, r, false)
}

func (s *Server) signOutEverywhere(w http.ResponseWriter, r *http.Request) {
	s.endSessions(w, r, true)
}

// endSessions signs the person out: of this browser, or of every browser.
func (s *Server) endSessions(w http.ResponseWriter, r *http.Request, everywhere bool) {
	user := s.signedIn(w, r)
	if user == nil {
		return
	}
	var err error
	if everywhere {
		err = s.st.EndAllSessions(r.Context(), user.ID, s.now())
	} else {
		err = s.st.EndSession(r.Context(), user.ID, sessionHash(r), s.now())
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setCookie(w, sessionCookie, "", -1)
	http.Redirect(w, r, "/sign-in", http.StatusSeeOther)
}
