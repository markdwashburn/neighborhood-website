-- The site's content. Each item (the site's general text, an event or a news item)
-- keeps every version of itself; the site shows each item's published version.

CREATE TABLE items (
  id                INTEGER PRIMARY KEY,
  kind              TEXT NOT NULL CHECK (kind IN ('site', 'event', 'news')),
  -- The version the site shows; empty when the item isn't on the site (any more).
  published_version INTEGER REFERENCES versions (id)
) STRICT;

-- There is exactly one 'site' item.
CREATE UNIQUE INDEX items_one_site ON items (kind) WHERE kind = 'site';

CREATE TABLE versions (
  id         INTEGER PRIMARY KEY,
  item_id    INTEGER NOT NULL REFERENCES items (id),
  data       TEXT NOT NULL,   -- the item's fields, as JSON
  created_at TEXT NOT NULL    -- UTC, such as 2026-12-18T15:04:05Z
) STRICT;

CREATE INDEX versions_item ON versions (item_id);
