package main

// The site's content in the database: replacing all of it from a content folder,
// and reading what is on the site now.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// errNoContent means the database has no content yet.
var errNoContent = errors.New("the database has no content yet")

// ReplaceContent makes c the site's content: a new version of the site item, and
// new items for c's events and news in place of the ones on the site now. Earlier
// items and versions are kept as history. It's one change: all of it or none.
func (s *Store) ReplaceContent(ctx context.Context, c *Content, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return replaceContent(ctx, tx, c, now) })
}

func replaceContent(ctx context.Context, tx *sql.Tx, c *Content, now time.Time) error {
	var siteID int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM items WHERE kind = ?", kindSite).Scan(&siteID)
	if errors.Is(err, sql.ErrNoRows) {
		siteID, err = insertItem(ctx, tx, kindSite, "")
	}
	if err != nil {
		return err
	}
	if err := publish(ctx, tx, siteID, c.Site, now, "", ""); err != nil {
		return err
	}

	// Unpublish the current events and news; their versions stay as history.
	_, err = tx.ExecContext(ctx,
		"UPDATE items SET "+unpublished+" WHERE kind IN (?, ?)", kindEvent, kindNews)
	if err != nil {
		return err
	}
	// Drafts were written against the content being replaced: drop them, so the
	// editor shows exactly what was imported.
	if _, err := tx.ExecContext(ctx, "UPDATE items SET draft_version = NULL"); err != nil {
		return err
	}
	// What publishing keeps beside an item (its times, and an event's calendar ID
	// and count) comes from the file, so an export that's imported again changes
	// nothing for the site's visitors or their calendars.
	for _, e := range c.Events {
		// An event that was here before under the same calendar ID keeps counting
		// from where it was: calendar apps may ignore a count that goes back.
		var countBefore int
		err := tx.QueryRowContext(ctx,
			"SELECT COALESCE(MAX(publish_count), 0) FROM items WHERE calendar_id = ?", e.ID).Scan(&countBefore)
		if err != nil {
			return err
		}
		id, err := insertItem(ctx, tx, kindEvent, e.ID)
		if err != nil {
			return err
		}
		if err := publish(ctx, tx, id, e.typed(), now, e.Published, e.Updated); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			"UPDATE items SET publish_count = ? WHERE id = ?", max(e.Sequence+1, countBefore), id)
		if err != nil {
			return err
		}
	}
	for _, n := range c.News {
		id, err := insertItem(ctx, tx, kindNews, "")
		if err != nil {
			return err
		}
		if err := publish(ctx, tx, id, n.typed(), now, n.Published, n.Updated); err != nil {
			return err
		}
	}
	return nil
}

// insertItem adds an item of a kind. An event comes with its calendar ID; the
// other kinds have none.
func insertItem(ctx context.Context, tx *sql.Tx, kind, calendarID string) (int64, error) {
	res, err := tx.ExecContext(ctx, "INSERT INTO items (kind, calendar_id) VALUES (?, NULLIF(?, ''))", kind, calendarID)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// publish saves fields, from a content folder, as a new version of an item and
// makes it the one on the site. published and updated are the item's times in
// the file; without them, it's published now.
func publish(ctx context.Context, tx *sql.Tx, itemID int64, fields any, now time.Time, published, updated string) error {
	versionID, err := addVersion(ctx, tx, itemID, fields, 0, now)
	if err != nil {
		return err
	}
	if published == "" {
		published, updated = stamp(now), ""
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE items SET published_version = ?, published_at = ?, updated_at = NULLIF(?, ''),
		                 publish_count = publish_count + 1
		WHERE id = ?`, versionID, published, updated, itemID)
	return err
}

// addVersion saves fields as a new version of an item and returns the version's
// ID. author is the person who saved it, or 0 for content from a content folder.
func addVersion(ctx context.Context, tx *sql.Tx, itemID int64, fields any, author int64, now time.Time) (int64, error) {
	data, err := json.Marshal(fields)
	if err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx,
		"INSERT INTO versions (item_id, data, saved_at, saved_by) VALUES (?, ?, ?, NULLIF(?, 0))",
		itemID, string(data), stamp(now), author)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SiteInfo returns the two things about the site that the editor's pages need all
// the time: its name ("Site" if there's no content yet) and its time zone (nil if
// it has none). It reads just those, not the whole content.
func (s *Store) SiteInfo(ctx context.Context) (name string, zone *time.Location) {
	var zoneName string
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(v.data ->> '$.siteName', ''), COALESCE(v.data ->> '$.timeZone', '')
		FROM items i JOIN versions v ON v.id = i.published_version
		WHERE i.kind = ?`, kindSite).Scan(&name, &zoneName)
	if err != nil || name == "" {
		name = "Site"
	}
	if zoneName != "" {
		zone, _ = time.LoadLocation(zoneName) // checked when it was saved; nil if it's wrong anyway
	}
	return name, zone
}

// Content returns the site's content: the published version of every item, checked
// again the same way as content read from a content folder. It doesn't read the
// photo's file; Photo.ReadFile does that.
func (s *Store) Content(ctx context.Context) (*Content, error) {
	return publishedContent(ctx, s.db)
}

// publishedContent reads the site's content as q sees it. Inside a change in
// progress, that's the site as it would be once the change is kept.
func publishedContent(ctx context.Context, q queryer) (*Content, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT i.kind, v.data, COALESCE(i.published_at, ''), COALESCE(i.updated_at, ''),
		       COALESCE(i.calendar_id, ''), i.publish_count
		FROM items i JOIN versions v ON v.id = i.published_version
		ORDER BY i.id`)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	defer func() { _ = rows.Close() }() // read-only: closing can't lose data

	c := Content{SchemaVersion: SchemaVersion}
	hasSite := false
	for rows.Next() {
		var kind, data, publishedAt, updatedAt, calendarID string
		var publishCount int
		if err := rows.Scan(&kind, &data, &publishedAt, &updatedAt, &calendarID, &publishCount); err != nil {
			return nil, fmt.Errorf("database: %w", err)
		}
		switch kind {
		case kindSite:
			hasSite = true
			err = decodeItem(data, &c.Site)
		case kindEvent:
			var e Event
			err = decodeItem(data, &e)
			e.ID, e.Sequence, e.Published, e.Updated = calendarID, max(publishCount-1, 0), publishedAt, updatedAt
			c.Events = append(c.Events, e)
		case kindNews:
			var n News
			err = decodeItem(data, &n)
			n.Published, n.Updated = publishedAt, updatedAt
			c.News = append(c.News, n)
		default:
			err = errors.New("unknown kind")
		}
		if err != nil {
			return nil, fmt.Errorf("database: %s item: %w", kind, err)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if !hasSite {
		return nil, errNoContent
	}
	if err := c.Check(); err != nil {
		return nil, err
	}
	return &c, nil
}

// decodeItem reads one item's stored fields, rejecting fields this version of the
// app doesn't know.
func decodeItem(data string, into any) error {
	dec := json.NewDecoder(bytes.NewReader([]byte(data)))
	dec.DisallowUnknownFields()
	return dec.Decode(into)
}
