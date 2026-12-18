-- The people who can sign in to the editor, and what signing in needs.
-- Times are UTC text, such as 2026-12-18T15:04:05Z. Secrets are never stored as
-- they are: passwords and codes as hashes, the authenticator secret encrypted.

CREATE TABLE users (
  id             INTEGER PRIMARY KEY,
  email          TEXT NOT NULL UNIQUE,   -- lower case
  name           TEXT NOT NULL,
  role           TEXT NOT NULL CHECK (role IN ('editor', 'admin')),
  password_hash  TEXT,                   -- empty until the person has enrolled
  totp_secret    BLOB,                   -- the authenticator secret, encrypted
  -- The time step of the last authenticator code accepted, so that a code can't
  -- be used twice.
  totp_last_step INTEGER NOT NULL DEFAULT 0,
  disabled       INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),
  created_at     TEXT NOT NULL
) STRICT;

-- One-time links that let a new person choose a password and set up their
-- authenticator. Only a hash of the link's token is kept.
CREATE TABLE enrollments (
  token_hash BLOB PRIMARY KEY,
  user_id    INTEGER NOT NULL REFERENCES users (id),
  expires_at TEXT NOT NULL
) STRICT;

-- Who is signed in. Only a hash of the cookie's token is kept.
CREATE TABLE sessions (
  token_hash   BLOB PRIMARY KEY,
  user_id      INTEGER NOT NULL REFERENCES users (id),
  created_at   TEXT NOT NULL,
  last_seen_at TEXT NOT NULL
) STRICT;

CREATE INDEX sessions_user ON sessions (user_id);

-- Codes for signing in without the authenticator. A code is deleted when used.
CREATE TABLE recovery_codes (
  code_hash BLOB PRIMARY KEY,
  user_id   INTEGER NOT NULL REFERENCES users (id)
) STRICT;

-- Sign-in tries in a row, counted per email address tried, so that addresses
-- nobody has an account for are slowed down too. Only a hash of each address is
-- kept, and only for a day; a hash can still be matched against a list of likely
-- addresses.
CREATE TABLE login_attempts (
  email_hash      BLOB PRIMARY KEY,
  failures        INTEGER NOT NULL,
  last_failure_at TEXT NOT NULL
) STRICT;

-- What happened and who did it: sign-ins, sign-outs, enrollments.
CREATE TABLE audit_log (
  id      INTEGER PRIMARY KEY,
  at      TEXT NOT NULL,
  user_id INTEGER REFERENCES users (id),   -- empty when nobody was signed in
  action  TEXT NOT NULL,
  detail  TEXT NOT NULL DEFAULT ''
) STRICT;
