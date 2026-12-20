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
// same moment (deactivate, demote, reset the sign-in), only the first change
// happens, so an admin always remains. An actor of 0 is the command line, which
// may.
func stillAdmin(ctx context.Context, tx *sql.Tx, actor int64) error {
	if actor == 0 {
		return nil
	}
	admin, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = ?`, actor))
	if errors.Is(err, errNotFound) || (err == nil && (admin.Deactivated || !admin.Enrolled() || !admin.Role.Can(PermManageUsers))) {
		return errNotAllowed
	}
	return err
}

// Users returns everyone, by name.
func (s *Store) Users(ctx context.Context) ([]*User, error) {
	return queryAll(ctx, s.db, func(r row) (*User, error) { return scanUser(r) },
		`SELECT `+userColumns+` FROM users u ORDER BY u.name COLLATE NOCASE, u.id`)
}

// SetDeactivated turns a person's account off or on, for the admin actor. Turning
// it off signs them out everywhere and ends any sign-up link; their password
// and authenticator are kept, so turning it on again lets them sign in as
// before. It returns errNotAllowed if actor is no longer an admin.
func (s *Store) SetDeactivated(ctx context.Context, actor, userID int64, deactivated bool, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := stillAdmin(ctx, tx, actor); err != nil {
			return err
		}
		changes, action := []string{`UPDATE users SET deactivated = 0 WHERE id = ?`}, "account reactivated"
		if deactivated {
			changes, action = []string{
				`UPDATE users SET deactivated = 1 WHERE id = ?`,
				`DELETE FROM sessions WHERE user_id = ?`,
				`DELETE FROM enrollments WHERE user_id = ?`,
				`DELETE FROM devices WHERE user_id = ?`,
			}, "account deactivated"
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
