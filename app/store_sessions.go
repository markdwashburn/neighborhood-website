package main

// Sessions and failed sign-ins in the database: who is signed in, and how long
// someone who keeps failing has to wait.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// CountSignIn counts one more try under that key (see tryKey: an email address
// someone tried to sign in with, a known browser, or a person confirming who
// they are) and reports whether the try may go ahead, with the number of tries in a
// row so far, this one included. It may not go ahead while the wait for the
// earlier tries is still running; wait says how long that is. Tries older than
// fade are forgotten, for every key. Counting and checking happen in one
// step, so tries sent at the same moment are counted one after another.
func (s *Store) CountSignIn(ctx context.Context, key []byte, now time.Time, fade time.Duration, wait func(tries int) time.Duration) (bool, int, error) {
	allowed, tries := false, 0
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sign_in_attempts WHERE last_failure_at <= ?`, stamp(now.Add(-fade))); err != nil {
			return err
		}
		var at string
		err := tx.QueryRowContext(ctx,
			`SELECT failures, last_failure_at FROM sign_in_attempts WHERE key_hash = ?`, key).Scan(&tries, &at)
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
			`INSERT INTO sign_in_attempts (key_hash, failures, last_failure_at) VALUES (?, 1, ?)
			 ON CONFLICT (key_hash) DO UPDATE SET failures = failures + 1, last_failure_at = excluded.last_failure_at`,
			key, stamp(now))
		return err
	})
	if err != nil {
		return false, 0, err
	}
	return allowed, tries, nil
}

// ClearSignInFailures forgets the tries under that key, once one of them has
// succeeded.
func (s *Store) ClearSignInFailures(ctx context.Context, key []byte) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sign_in_attempts WHERE key_hash = ?`, key)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}

// AddSession signs the person in: it stores a session under the token's hash.
// The person has just given their password and code, so the session starts out
// confirmed (see SessionConfirmed). replaces is the session the browser had
// until now, if any (nil if none): it ends, whoever's it was, so that a copy of
// its token is worth nothing once someone signs in over it.
func (s *Store) AddSession(ctx context.Context, userID int64, tokenHash, replaces []byte, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, replaces); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, confirmed_at) VALUES (?, ?, ?, ?, ?)`,
			tokenHash, userID, stamp(now), stamp(now), stamp(now))
		if err != nil {
			return err
		}
		return audit(ctx, tx, userID, "signed in", "", now)
	})
}

// SessionUser returns the person signed in with that session, and notes that the
// session was just used. A session ends when it hasn't been used for idle, or is
// older than limit; then, or if the person was deactivated, it returns errNotFound.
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
			 WHERE s.token_hash = ? AND u.deactivated = 0`, tokenHash))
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
