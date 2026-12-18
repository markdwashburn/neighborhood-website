-- Editing in the browser: each item can have a draft (a version that isn't on the
-- site yet), and each version records who saved it.

-- The version being worked on; empty when the item has no unpublished changes.
ALTER TABLE items ADD COLUMN draft_version INTEGER REFERENCES versions (id);

-- Who saved the version; empty for content that came from a content folder.
ALTER TABLE versions ADD COLUMN author_id INTEGER REFERENCES users (id);

-- The site's introduction used to be a list of paragraphs. It's now one text with
-- light formatting (Markdown), where an empty line separates paragraphs.
UPDATE versions
SET data = json_set(data, '$.intro', (
  SELECT group_concat(value, char(10) || char(10)) FROM json_each(versions.data, '$.intro')))
WHERE json_type(data, '$.intro') = 'array';
