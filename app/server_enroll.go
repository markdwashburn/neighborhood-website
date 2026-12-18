package main

// The editor's sign-up pages, reached through a one-time link: choose a password,
// add the account to an authenticator app, and receive the recovery codes.

import (
	"errors"
	"html/template"
	"net/http"
)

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
