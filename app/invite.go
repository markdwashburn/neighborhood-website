package main

// Sign-up links: how an admin adds a person, or starts someone's sign-in over,
// from the command line.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"
)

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
