package main

// Who is asking: finding the signed-in person behind a request, checking that
// their role allows what they're asking for, and the cookies that carry it.

import (
	"errors"
	"net/http"
)

// sessionCookie is the cookie that holds a signed-in person's session token. The
// "__Host-" prefix makes browsers accept it only over a secure connection, for
// this exact site, never for a neighboring one.
const sessionCookie = "__Host-session"

// deviceCookie marks a browser that a person has signed in from. It lets nobody
// in; it only gives that browser its own count of failed sign-ins (see signIn).
const deviceCookie = "__Host-device"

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
			http.Redirect(w, r, "/sign-in", http.StatusSeeOther)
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
		s.log.WarnContext(r.Context(), "refused", "user", user.ID, "permission", string(p), "route", r.Pattern)
		if err := s.st.Audit(r.Context(), user.ID, "refused", string(p)+" "+r.Pattern, s.now()); err != nil {
			s.fail(w, r, err)
			return false
		}
		s.notAllowed(w, r)
		return false
	}
	return true
}

// notAllowed answers a request for something the person's account may not do.
func (s *Server) notAllowed(w http.ResponseWriter, r *http.Request) {
	s.message(w, r, http.StatusForbidden, "Not allowed", "Your account isn't allowed to do that.")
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
