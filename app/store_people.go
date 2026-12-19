package main

// The accounts part of the database behind the People and account pages:
// finding and listing people, turning accounts off and on, roles, changing a
// password, new recovery codes, the "confirm it's you" mark on a session, and
// the browsers a person has signed in from.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// UserByID returns the person with that ID, or errNotFound.
func (s *Store) UserByID(ctx context.Context, id int64) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = ?`, id))
}

// stillAdmin checks, inside a change to someone's account, that the admin
// making it may still do so: if two admins change each other's accounts at the
// same moment (turn off, demote, start the sign-in over), only the first change
// happens, so an admin always remains. An actor of 0 is the command line, which
// may.
func stillAdmin(ctx context.Context, tx *sql.Tx, actor int64) error {
	if actor == 0 {
		return nil
	}
	admin, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = ?`, actor))
	if errors.Is(err, errNotFound) || (err == nil && (admin.Disabled || !admin.Enrolled() || !admin.Role.Can(PermManageUsers))) {
		return errNotAllowed
	}
	return err
}

// Users returns everyone, by name.
func (s *Store) Users(ctx context.Context) ([]*User, error) {
	return queryAll(ctx, s.db, func(r row) (*User, error) { return scanUser(r) },
		`SELECT `+userColumns+` FROM users u ORDER BY u.name COLLATE NOCASE, u.id`)
}

// SetDisabled turns a person's account off or on, for the admin actor. Turning
// it off signs them out everywhere and ends any enrollment link; their password
// and authenticator are kept, so turning it on again lets them sign in as
// before. It returns errNotAllowed if actor is no longer an admin.
func (s *Store) SetDisabled(ctx context.Context, actor, userID int64, disabled bool, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := stillAdmin(ctx, tx, actor); err != nil {
			return err
		}
		changes, action := []string{`UPDATE users SET disabled = 0 WHERE id = ?`}, "account turned on"
		if disabled {
			changes, action = []string{
				`UPDATE users SET disabled = 1 WHERE id = ?`,
				`DELETE FROM sessions WHERE user_id = ?`,
				`DELETE FROM enrollments WHERE user_id = ?`,
				`DELETE FROM devices WHERE user_id = ?`,
			}, "account turned off"
		}
		for _, change := range changes {
			if _, err := tx.ExecContext(ctx, change, userID); err != nil {
				return err
			}
		}
		return audit(ctx, tx, actor, action, personRef(userID), now)
	})
}

// SetRole changes a person's role, for the admin actor. It returns
// errNotAllowed if actor is no longer an admin.
func (s *Store) SetRole(ctx context.Context, actor, userID int64, role Role, now time.Time) error {
	if !role.Valid() {
		return fmt.Errorf("database: unknown role %q", role)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := stillAdmin(ctx, tx, actor); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET role = ? WHERE id = ?`, string(role), userID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "role changed", personRef(userID)+", role "+string(role), now)
	})
}

// SetPassword changes the person's own password and signs them out everywhere
// except in the session they changed it from.
func (s *Store) SetPassword(ctx context.Context, userID int64, passwordHash string, keepSession []byte, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, passwordHash, userID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, userID, keepSession); err != nil {
			return err
		}
		return audit(ctx, tx, userID, "password changed", "", now)
	})
}

// ReplaceRecoveryCodes swaps the person's recovery codes for new ones; the old
// ones stop working.
func (s *Store) ReplaceRecoveryCodes(ctx context.Context, userID int64, hashes [][]byte, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ?`, userID); err != nil {
			return err
		}
		for _, h := range hashes {
			if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_codes (code_hash, user_id) VALUES (?, ?)`, h, userID); err != nil {
				return err
			}
		}
		return audit(ctx, tx, userID, "new recovery codes", "", now)
	})
}

// SessionConfirmed reports whether the person proved who they are in this
// session (by signing in, or on the "confirm it's you" page) less than window ago.
func (s *Store) SessionConfirmed(ctx context.Context, tokenHash []byte, now time.Time, window time.Duration) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM sessions WHERE token_hash = ? AND confirmed_at > ?)`,
		tokenHash, stamp(now.Add(-window))).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("database: %w", err)
	}
	return ok, nil
}

// ConfirmSession notes that the person has just proved who they are.
func (s *Store) ConfirmSession(ctx context.Context, userID int64, tokenHash []byte, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET confirmed_at = ? WHERE token_hash = ? AND user_id = ?`, stamp(now), tokenHash, userID); err != nil {
			return err
		}
		return audit(ctx, tx, userID, "confirmed", "", now)
	})
}

// KnownDevice reports whether the browser cookie with that hash was given, less
// than keep ago, to the person with that email address when they signed in.
func (s *Store) KnownDevice(ctx context.Context, tokenHash []byte, email string, now time.Time, keep time.Duration) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM devices d JOIN users u ON u.id = d.user_id
		 WHERE d.token_hash = ? AND u.email = ? AND d.created_at > ?)`,
		tokenHash, email, stamp(now.Add(-keep))).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("database: %w", err)
	}
	return ok, nil
}

// ReplaceDevice records the cookie a browser gets when its person signs in, in
// place of the one it sent (old, which may be nil), and forgets cookies older
// than keep.
func (s *Store) ReplaceDevice(ctx context.Context, userID int64, old, tokenHash []byte, now time.Time, keep time.Duration) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE token_hash = ? OR created_at <= ?`, old, stamp(now.Add(-keep))); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO devices (token_hash, user_id, created_at) VALUES (?, ?, ?)`, tokenHash, userID, stamp(now))
		return err
	})
}
