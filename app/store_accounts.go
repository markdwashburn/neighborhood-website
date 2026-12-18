package main

// The accounts part of the database: people, their one-time enrollment links,
// sessions, recovery codes, failed sign-ins and the audit log. Like store.go,
// every query passes its values as arguments.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// timeFormat is how times are stored: UTC, to the second. Text in this format
// sorts in time order, which the queries below rely on.
const timeFormat = "2006-01-02T15:04:05Z"

// errNotFound means the person, link or session doesn't exist (or has expired).
var errNotFound = errors.New("not found")

// errEmailTaken means a person with that email address already exists.
var errEmailTaken = errors.New("someone with that email address already exists")

// User is one person who can sign in.
type User struct {
	ID           int64
	Email        string
	Name         string
	Role         Role
	PasswordHash string // empty until the person has enrolled
	TOTPSecret   []byte // encrypted; empty until enrollment has started
	Disabled     bool
}

func stamp(t time.Time) string { return t.UTC().Format(timeFormat) }

// CreateUser adds a person who hasn't enrolled yet and returns their ID.
func (s *Store) CreateUser(ctx context.Context, email, name string, role Role, now time.Time) (int64, error) {
	if !role.Valid() {
		return 0, fmt.Errorf("database: unknown role %q", role)
	}
	var taken bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE email = ?)`, email).Scan(&taken)
	if err != nil {
		return 0, fmt.Errorf("database: %w", err)
	}
	if taken {
		return 0, errEmailTaken
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO users (email, name, role, created_at) VALUES (?, ?, ?, ?)`,
		email, name, string(role), stamp(now))
	if err != nil {
		return 0, fmt.Errorf("database: %w", err)
	}
	return res.LastInsertId()
}

const userColumns = `u.id, u.email, u.name, u.role, COALESCE(u.password_hash, ''), u.totp_secret, u.disabled`

func scanUser(row interface{ Scan(...any) error }, extra ...any) (*User, error) {
	var u User
	var role string
	err := row.Scan(append([]any{&u.ID, &u.Email, &u.Name, &role, &u.PasswordHash, &u.TOTPSecret, &u.Disabled}, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	u.Role = Role(role)
	return &u, nil
}

// UserByEmail returns the person with that email address, or errNotFound.
func (s *Store) UserByEmail(ctx context.Context, email string) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users u WHERE u.email = ?`, email))
}

// AddEnrollment stores a one-time enrollment link for the person, replacing any
// earlier one. An authenticator secret that the earlier link showed is dropped
// with it, so whoever saw that page is left with nothing that works.
func (s *Store) AddEnrollment(ctx context.Context, userID int64, tokenHash []byte, expires time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for _, change := range []string{
			`DELETE FROM enrollments WHERE user_id = ?`,
			`UPDATE users SET totp_secret = NULL WHERE id = ? AND password_hash IS NULL`,
		} {
			if _, err := tx.ExecContext(ctx, change, userID); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO enrollments (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
			tokenHash, userID, stamp(expires))
		return err
	})
}

// EnrollmentUser returns the person an unexpired enrollment link is for, or
// errNotFound.
func (s *Store) EnrollmentUser(ctx context.Context, tokenHash []byte, now time.Time) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM enrollments e JOIN users u ON u.id = e.user_id
		 WHERE e.token_hash = ? AND e.expires_at > ? AND u.disabled = 0`,
		tokenHash, stamp(now)))
}

// SetTOTPSecret stores the person's encrypted authenticator secret, unless they
// already have one: a secret that a page has shown is never swapped for another.
func (s *Store) SetTOTPSecret(ctx context.Context, userID int64, encrypted []byte) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET totp_secret = ? WHERE id = ? AND totp_secret IS NULL`, encrypted, userID)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}

// CompleteEnrollment sets the person's password and recovery codes and uses up
// the enrollment link, all or nothing. It returns errNotFound if the link was
// used or expired in the meantime.
func (s *Store) CompleteEnrollment(ctx context.Context, tokenHash []byte, passwordHash string, recoveryHashes [][]byte, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var userID int64
		err := tx.QueryRowContext(ctx,
			`DELETE FROM enrollments WHERE token_hash = ? AND expires_at > ? RETURNING user_id`,
			tokenHash, stamp(now)).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, passwordHash, userID); err != nil {
			return err
		}
		// A fresh start: nothing from before this enrollment still works.
		for _, table := range []string{`DELETE FROM recovery_codes WHERE user_id = ?`, `DELETE FROM sessions WHERE user_id = ?`} {
			if _, err := tx.ExecContext(ctx, table, userID); err != nil {
				return err
			}
		}
		for _, h := range recoveryHashes {
			if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_codes (code_hash, user_id) VALUES (?, ?)`, h, userID); err != nil {
				return err
			}
		}
		return audit(ctx, tx, userID, "enrolled", "", now)
	})
}

// ResetSignIn removes everything the person signs in with (password,
// authenticator secret, recovery codes, sessions), so that they must enroll again.
func (s *Store) ResetSignIn(ctx context.Context, userID int64, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for _, change := range []string{
			`UPDATE users SET password_hash = NULL, totp_secret = NULL WHERE id = ?`,
			`DELETE FROM recovery_codes WHERE user_id = ?`,
			`DELETE FROM sessions WHERE user_id = ?`,
		} {
			if _, err := tx.ExecContext(ctx, change, userID); err != nil {
				return err
			}
		}
		return audit(ctx, tx, userID, "sign-in reset", "", now)
	})
}

// UseTOTPStep records that the person used the authenticator code of that time
// step. It reports false if that step, or a later one, was already used.
func (s *Store) UseTOTPStep(ctx context.Context, userID, step int64) (bool, error) {
	return s.changedOne(ctx, `UPDATE users SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?`, step, userID, step)
}

// UseRecoveryCode uses up one of the person's recovery codes. It reports false
// if they have no such code.
func (s *Store) UseRecoveryCode(ctx context.Context, userID int64, codeHash []byte) (bool, error) {
	return s.changedOne(ctx, `DELETE FROM recovery_codes WHERE code_hash = ? AND user_id = ?`, codeHash, userID)
}

func (s *Store) changedOne(ctx context.Context, query string, args ...any) (bool, error) {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("database: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("database: %w", err)
	}
	return n == 1, nil
}

// CountLogin counts one more sign-in try for that email address (given as a
// hash) and reports whether the try may go ahead, with the number of tries in a
// row so far, this one included. It may not go ahead while the wait for the
// earlier tries is still running; wait says how long that is. Tries older than
// fade are forgotten, for every address. Counting and checking happen in one
// step, so tries sent at the same moment are counted one after another.
func (s *Store) CountLogin(ctx context.Context, emailHash []byte, now time.Time, fade time.Duration, wait func(tries int) time.Duration) (bool, int, error) {
	allowed, tries := false, 0
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM login_attempts WHERE last_failure_at <= ?`, stamp(now.Add(-fade))); err != nil {
			return err
		}
		var at string
		err := tx.QueryRowContext(ctx,
			`SELECT failures, last_failure_at FROM login_attempts WHERE email_hash = ?`, emailHash).Scan(&tries, &at)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if tries > 0 {
			last, err := time.Parse(timeFormat, at)
			if err != nil {
				return err
			}
			if now.Before(last.Add(wait(tries))) {
				return nil
			}
		}
		allowed, tries = true, tries+1
		_, err = tx.ExecContext(ctx,
			`INSERT INTO login_attempts (email_hash, failures, last_failure_at) VALUES (?, 1, ?)
			 ON CONFLICT (email_hash) DO UPDATE SET failures = failures + 1, last_failure_at = excluded.last_failure_at`,
			emailHash, stamp(now))
		return err
	})
	if err != nil {
		return false, 0, err
	}
	return allowed, tries, nil
}

// ClearLoginFailures forgets the sign-in tries for that email address, once
// one of them has succeeded.
func (s *Store) ClearLoginFailures(ctx context.Context, emailHash []byte) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM login_attempts WHERE email_hash = ?`, emailHash)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}

// AddSession signs the person in: it stores a session under the token's hash.
func (s *Store) AddSession(ctx context.Context, userID int64, tokenHash []byte, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at) VALUES (?, ?, ?, ?)`,
			tokenHash, userID, stamp(now), stamp(now))
		if err != nil {
			return err
		}
		return audit(ctx, tx, userID, "signed in", "", now)
	})
}

// SessionUser returns the person signed in with that session, and notes that the
// session was just used. A session ends when it hasn't been used for idle, or is
// older than limit; then, or if the person was disabled, it returns errNotFound.
func (s *Store) SessionUser(ctx context.Context, tokenHash []byte, now time.Time, idle, limit time.Duration) (*User, error) {
	var user *User
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM sessions WHERE last_seen_at <= ? OR created_at <= ?`,
			stamp(now.Add(-idle)), stamp(now.Add(-limit))); err != nil {
			return err
		}
		u, err := scanUser(tx.QueryRowContext(ctx,
			`SELECT `+userColumns+` FROM sessions s JOIN users u ON u.id = s.user_id
			 WHERE s.token_hash = ? AND u.disabled = 0`, tokenHash))
		if err != nil {
			return err
		}
		user = u
		_, err = tx.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, stamp(now), tokenHash)
		return err
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}

// EndSession signs out one session.
func (s *Store) EndSession(ctx context.Context, userID int64, tokenHash []byte, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ? AND user_id = ?`, tokenHash, userID); err != nil {
			return err
		}
		return audit(ctx, tx, userID, "signed out", "", now)
	})
}

// EndAllSessions signs the person out everywhere.
func (s *Store) EndAllSessions(ctx context.Context, userID int64, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID); err != nil {
			return err
		}
		return audit(ctx, tx, userID, "signed out everywhere", "", now)
	})
}

// Audit adds a line to the audit log. userID is 0 when nobody was signed in.
// The detail must never hold a password, code, token or key.
func (s *Store) Audit(ctx context.Context, userID int64, action, detail string, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return audit(ctx, tx, userID, action, detail, now) })
}

func audit(ctx context.Context, tx *sql.Tx, userID int64, action, detail string, now time.Time) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO audit_log (at, user_id, action, detail) VALUES (?, NULLIF(?, 0), ?, ?)`,
		stamp(now), userID, action, detail)
	return err
}

// inTx runs change inside one transaction: all of it happens, or none.
func (s *Store) inTx(ctx context.Context, change func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // does nothing after a commit
	if err := change(tx); err != nil {
		if errors.Is(err, errNotFound) {
			return err
		}
		return fmt.Errorf("database: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}
