package main

// The accounts part of the database: people, their one-time sign-up links,
// recovery codes and the audit log. Sessions and failed sign-ins are in
// store_sessions.go. Like store.go,
// every query passes its values as arguments.

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// errNotAllowed means the person asking may not (or may no longer) do that.
var errNotAllowed = errors.New("not allowed")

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
	Deactivated  bool
}

// CreateUser adds a person who hasn't enrolled yet and returns their ID.
func (s *Store) CreateUser(ctx context.Context, email, name string, role Role, now time.Time) (int64, error) {
	if !role.Valid() {
		return 0, fmt.Errorf("database: unknown role %q", role)
	}
	// One statement, so that two people adding the same address at the same moment
	// can't both get past a check.
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO users (email, name, role, created_at) VALUES (?, ?, ?, ?) ON CONFLICT (email) DO NOTHING`,
		email, name, string(role), stamp(now))
	if err != nil {
		return 0, fmt.Errorf("database: %w", err)
	}
	if added, err := res.RowsAffected(); err != nil || added == 0 {
		return 0, cmp.Or(err, errEmailTaken)
	}
	return res.LastInsertId()
}

const userColumns = `u.id, u.email, u.name, u.role, COALESCE(u.password_hash, ''), u.totp_secret, u.deactivated`

func scanUser(from row, extra ...any) (*User, error) {
	var u User
	var role string
	err := from.Scan(append([]any{&u.ID, &u.Email, &u.Name, &role, &u.PasswordHash, &u.TOTPSecret, &u.Deactivated}, extra...)...)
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

// AddEnrollment gives the person a new sign-up link in place of any earlier
// one, for the admin actor (0 for the command line). With reset, it first
// removes everything they sign in with (password, authenticator secret,
// recovery codes, sessions, known browsers), so that they must enroll again.
// All of it happens or none: it returns errNotAllowed, and changes nothing, if
// actor is no longer an admin.
func (s *Store) AddEnrollment(ctx context.Context, actor, userID int64, reset bool, tokenHash []byte, expires, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := stillAdmin(ctx, tx, actor); err != nil {
			return err
		}
		changes := []string{`DELETE FROM enrollments WHERE user_id = ?`}
		if reset {
			changes = append(changes,
				`UPDATE users SET password_hash = NULL WHERE id = ?`,
				`DELETE FROM recovery_codes WHERE user_id = ?`,
				`DELETE FROM sessions WHERE user_id = ?`,
				`DELETE FROM devices WHERE user_id = ?`)
		}
		// Someone with no password gets a new authenticator secret when they enroll.
		changes = append(changes, `UPDATE users SET totp_secret = NULL WHERE id = ? AND password_hash IS NULL`)
		for _, change := range changes {
			if _, err := tx.ExecContext(ctx, change, userID); err != nil {
				return err
			}
		}
		if reset {
			if err := audit(ctx, tx, actor, "sign-in reset", personRef(userID), now); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO enrollments (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
			tokenHash, userID, stamp(expires))
		return err
	})
}

// EnrollmentUser returns the person an unexpired sign-up link is for, or
// errNotFound.
func (s *Store) EnrollmentUser(ctx context.Context, tokenHash []byte, now time.Time) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM enrollments e JOIN users u ON u.id = e.user_id
		 WHERE e.token_hash = ? AND e.expires_at > ? AND u.deactivated = 0`,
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
// the sign-up link, all or nothing. It returns errNotFound if the link was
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

// personRef names someone in an audit line's detail: by number, never by email
// address.
func personRef(userID int64) string { return fmt.Sprintf("person %d", userID) }

// Audit adds a line to the audit log. userID is who did it: 0 when nobody was
// signed in (the command line).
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
