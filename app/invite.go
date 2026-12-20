package main

// Sign-up links: how an admin adds a person, or resets someone's sign-in,
// from the command line or the editor's People pages.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Invite adds a person and returns the one-time link where they choose a
// password and set up their authenticator. For someone who exists but hasn't
// enrolled, it makes a new link in place of the old one. For someone who has
// enrolled, it does that only with reset, which first removes their password,
// authenticator and recovery codes: the way back in for a person who lost them.
// actor is the admin who asked, or 0 for the command line. It returns
// errNotAllowed if actor is no longer an admin, and a refused error (or
// errEmailTaken) when the person's account doesn't allow it.
func Invite(ctx context.Context, st *Store, actor int64, email, name string, role Role, reset bool, editorURL string, now time.Time) (string, error) {
	base, _, err := editorAddress(editorURL)
	if err != nil {
		return "", err
	}
	email = normalizeEmail(email)
	if err := checkEmail(email); err != nil {
		return "", err
	}
	user, err := st.UserByEmail(ctx, email)
	var id int64
	switch {
	case errors.Is(err, errNotFound) && reset:
		return "", refused(fmt.Sprintf("nobody has the email address %q", email))
	case errors.Is(err, errNotFound):
		if err := checkName(name); err != nil {
			return "", err
		}
		id, err = st.CreateUser(ctx, email, name, role, now)
	case err != nil:
	case user.Deactivated:
		return "", refused(email + "'s account is deactivated")
	case user.Role != role:
		return "", refused(fmt.Sprintf("%s has the role %q, not %q", email, user.Role, role))
	case reset:
		id = user.ID
	case user.Enrolled():
		return "", fmt.Errorf("%w, and has set up their sign-in (to start that over, add -reset)", errEmailTaken)
	default:
		id = user.ID
	}
	if err != nil {
		return "", err
	}
	token := newToken()
	if err := st.AddEnrollment(ctx, actor, id, reset, hashSecret(token), now.Add(enrollmentFor), now); err != nil {
		return "", err
	}
	if err := st.Audit(ctx, actor, "sign-up link made", personRef(id)+", role "+string(role), now); err != nil {
		return "", err
	}
	return base + "/enroll/" + token, nil
}

// refused is why Invite won't make a link for an account as it is now: not a
// failure of the site.
type refused string

func (r refused) Error() string { return string(r) }

// checkEmail says what's wrong with a new person's email address, or nil.
func checkEmail(email string) error {
	if !emailLike.MatchString(email) || len(email) > 254 {
		return fmt.Errorf("%q doesn't look like an email address", email)
	}
	return nil
}

// checkName says what's wrong with a new person's name, or nil.
func checkName(name string) error {
	if strings.TrimSpace(name) == "" || len(name) > 100 || strings.ContainsAny(name, "\r\n") {
		return errors.New("give the person's name (up to 100 characters)")
	}
	return nil
}

// emailLike is a loose check: something, an @, something with a dot.
var emailLike = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
