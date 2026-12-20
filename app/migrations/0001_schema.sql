-- The database's tables. Times are UTC text, such as 2026-12-18T15:04:05Z, which
-- sorts in time order. Secrets are never stored as they are: passwords, codes and
-- tokens as hashes, the authenticator secret encrypted.
--
-- A later change to the tables goes in a new numbered file beside this one.

-- The people who can sign in to the editor.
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
  deactivated    INTEGER NOT NULL DEFAULT 0 CHECK (deactivated IN (0, 1)),
  created_at     TEXT NOT NULL
) STRICT;

-- The site's content. Each item (the site's details, an event or a news item)
-- keeps every version of itself. The site shows an item's published version; its
-- draft is the version being worked on in the editor.
CREATE TABLE items (
  id                INTEGER PRIMARY KEY,
  kind              TEXT NOT NULL CHECK (kind IN ('site', 'event', 'news')),
  -- The version the site shows; empty when the item isn't on the site.
  published_version INTEGER REFERENCES versions (id),
  -- The version being worked on; empty when the item has no unpublished changes.
  draft_version     INTEGER REFERENCES versions (id),
  -- When the item went on the site, and when it was last published again since
  -- then (empty until that happens). Publishing sets them and nobody types them.
  -- Unpublishing empties both: an item that comes back is new on the site.
  published_at      TEXT,
  updated_at        TEXT,
  -- For an event: what a calendar app knows it by (never the site's name or
  -- address), and how many times it has been published, which tells the app that
  -- its copy is out of date. Neither changes when the event is unpublished: to a
  -- calendar it's the same event.
  calendar_id       TEXT,
  publish_count     INTEGER NOT NULL DEFAULT 0
) STRICT;

-- There is exactly one 'site' item.
CREATE UNIQUE INDEX items_one_site ON items (kind) WHERE kind = 'site';

-- One saved state of an item. A version is never changed or removed.
CREATE TABLE versions (
  id         INTEGER PRIMARY KEY,
  item_id    INTEGER NOT NULL REFERENCES items (id),
  data       TEXT NOT NULL,   -- the fields a person writes, as JSON
  saved_at   TEXT NOT NULL,
  -- Who saved it; empty for content that came from a content folder.
  saved_by   INTEGER REFERENCES users (id)
) STRICT;

CREATE INDEX versions_item ON versions (item_id);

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
  last_seen_at TEXT NOT NULL,
  -- When the person last proved who they are in this session: by signing in, or
  -- with their password and an authenticator code before changing accounts.
  confirmed_at TEXT
) STRICT;

CREATE INDEX sessions_user ON sessions (user_id);

-- Browsers a person has signed in from. Each gets a cookie; only a hash of its
-- token is kept. A browser with one counts its own failed sign-ins, so that a
-- stranger's failed tries on the same account don't make it wait.
CREATE TABLE devices (
  token_hash BLOB PRIMARY KEY,
  user_id    INTEGER NOT NULL REFERENCES users (id),
  created_at TEXT NOT NULL
) STRICT;

CREATE INDEX devices_user ON devices (user_id);

-- Codes for signing in without the authenticator. A code is deleted when used.
CREATE TABLE recovery_codes (
  code_hash BLOB PRIMARY KEY,
  user_id   INTEGER NOT NULL REFERENCES users (id)
) STRICT;

-- Failed sign-in tries in a row, counted per email address tried (so that
-- addresses nobody has an account for are slowed down too), per known browser, or
-- per person confirming who they are. The key is a hash of whichever it is, kept
-- only for a day; a hash of an address can still be matched against a list of
-- likely addresses.
CREATE TABLE sign_in_attempts (
  key_hash        BLOB PRIMARY KEY,
  failures        INTEGER NOT NULL,
  last_failure_at TEXT NOT NULL
) STRICT;

-- What happened and who did it: sign-ins, sign-outs, enrollments, changes to
-- content and to accounts.
CREATE TABLE audit_log (
  id      INTEGER PRIMARY KEY,
  at      TEXT NOT NULL,
  user_id INTEGER REFERENCES users (id),   -- empty when nobody was signed in
  action  TEXT NOT NULL,
  detail  TEXT NOT NULL DEFAULT ''
) STRICT;
