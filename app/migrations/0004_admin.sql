-- Admin pages, the "confirm it's you" check and device cookies.

-- When the person last proved who they are in this session: by signing in, or
-- with their password and an authenticator code before changing accounts.
ALTER TABLE sessions ADD COLUMN confirmed_at TEXT;

-- Browsers a person has signed in from. Each gets a cookie; only a hash of its
-- token is kept. A browser with one counts its own failed sign-ins, so that a
-- stranger's failed tries on the same account don't make it wait.
CREATE TABLE devices (
  token_hash BLOB PRIMARY KEY,
  user_id    INTEGER NOT NULL REFERENCES users (id),
  created_at TEXT NOT NULL
) STRICT;

CREATE INDEX devices_user ON devices (user_id);

-- Tries are now counted per email address, per known browser, or per person
-- confirming who they are: the key is a hash of whichever it is.
-- Counts from before can't be matched to the new keys, so they start over.
ALTER TABLE login_attempts RENAME COLUMN email_hash TO key_hash;
DELETE FROM login_attempts;
