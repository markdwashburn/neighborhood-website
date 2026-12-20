package main

// The editing part of the database (tested through the editor's pages, in
// server_editing_test.go): drafts, publishing, unpublishing items and
// each item's history. An item has up to two versions that matter: the one on
// the site (published) and the one being worked on (the draft). Every save adds
// a version; none is ever changed or removed, so anything can be brought back.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// errConflict means the item changed after the page being saved was loaded:
// someone else saved it in the meantime.
var errConflict = errors.New("someone else changed this while you were editing")

// Item is one piece of content as the editor sees it.
type Item struct {
	ID        int64
	Kind      string // kindSite, kindEvent or kindNews
	Published int64  // the version on the site; 0 when it isn't on the site
	Draft     int64  // the version being worked on; 0 when there are no unpublished changes
	Current   int64  // the version an edit starts from: the draft, or else the published one
	Data      string // the current version's fields, as JSON
	// When it went on the site and when it was last published again since then,
	// in UTC, such as 2026-12-10T15:04:05Z; empty while that doesn't apply.
	PublishedAt, UpdatedAt string
	SavedAt                time.Time
	SavedBy                string // the name of whoever saved the current version; empty for imported content
}

// Version is one saved state of an item.
type Version struct {
	ID      int64
	Data    string
	SavedAt time.Time
	SavedBy string
}

const itemQuery = `
	SELECT i.id, i.kind, COALESCE(i.published_version, 0), COALESCE(i.draft_version, 0),
	       v.id, v.data, v.saved_at, COALESCE(u.name, ''),
	       COALESCE(i.published_at, ''), COALESCE(i.updated_at, '')
	FROM items i
	JOIN versions v ON v.id = COALESCE(i.draft_version, i.published_version)
	LEFT JOIN users u ON u.id = v.saved_by`

func scanItem(r row) (Item, error) {
	var it Item
	var at string
	err := r.Scan(&it.ID, &it.Kind, &it.Published, &it.Draft, &it.Current, &it.Data, &at, &it.SavedBy, &it.PublishedAt, &it.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return it, errNotFound
	}
	if err != nil {
		return it, fmt.Errorf("database: %w", err)
	}
	if it.SavedAt, err = time.Parse(timeFormat, at); err != nil {
		return it, fmt.Errorf("database: %w", err)
	}
	return it, nil
}

// Items returns every item that is on the site or has a draft, oldest first.
func (s *Store) Items(ctx context.Context) ([]Item, error) {
	return queryAll(ctx, s.db, scanItem, itemQuery+` ORDER BY i.id`)
}

// Item returns one item that is on the site or has a draft, or errNotFound.
func (s *Store) Item(ctx context.Context, id int64) (*Item, error) {
	it, err := scanItem(s.db.QueryRowContext(ctx, itemQuery+` WHERE i.id = ?`, id))
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// checkBase makes sure the item is still at the version the editor's page was
// loaded with.
func checkBase(ctx context.Context, tx *sql.Tx, itemID, base int64) error {
	var current int64
	err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(draft_version, published_version, 0) FROM items WHERE id = ?`, itemID).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	if current != base {
		return errConflict
	}
	return nil
}

// SaveDraft saves fields as the item's draft and returns the item's ID. With
// itemID 0 it adds a new item of that kind, which starts as a draft only. base is
// the version the editor's page was loaded with: if the item has changed since,
// nothing is saved and it returns errConflict.
func (s *Store) SaveDraft(ctx context.Context, itemID int64, kind string, fields any, base, author int64, now time.Time) (int64, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) (err error) {
		action := "saved a draft"
		if itemID == 0 {
			if kind != kindEvent && kind != kindNews {
				return fmt.Errorf("can't add an item of kind %q", kind)
			}
			calendarID := ""
			if kind == kindEvent {
				calendarID = newEventID()
			}
			if itemID, err = insertItem(ctx, tx, kind, calendarID); err != nil {
				return err
			}
			action = "added a draft"
		} else if err := checkBase(ctx, tx, itemID, base); err != nil {
			return err
		}
		version, err := addVersion(ctx, tx, itemID, fields, author, now)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE items SET draft_version = ? WHERE id = ?`, version, itemID); err != nil {
			return err
		}
		return audit(ctx, tx, author, action, fmt.Sprintf("item %d, version %d", itemID, version), now)
	})
	return itemID, err
}

// Publish puts the item's draft on the site. Before the change is kept, check is
// given the whole site's content as it would then be; if check (or the content's
// own checks) finds a problem, nothing changes and Publish returns that problem.
// now becomes when the item was published, if it isn't on the site, and when it
// was updated if it is. An item is never updated before it was published: one
// that a content folder gave a publication time still to come gets that time.
// (The times are text in one fixed form, so the later one is the larger.)
func (s *Store) Publish(ctx context.Context, itemID, base, author int64, now time.Time, check func(*Content) error) error {
	// Every value on the right is the one from before the change.
	return s.changePublished(ctx, itemID, base, author, now, check, "published",
		`UPDATE items SET published_version = draft_version, draft_version = NULL,
		   updated_at = CASE WHEN published_at IS NULL THEN NULL ELSE MAX(?1, published_at) END,
		   published_at = COALESCE(published_at, ?1),
		   publish_count = publish_count + 1
		 WHERE id = ?2 AND draft_version IS NOT NULL`, stamp(now), itemID)
}

// unpublished is the change to an item that unpublishes it. Its times are
// forgotten, so if it comes back it's new on the site, with no "Updated".
const unpublished = `published_version = NULL, published_at = NULL, updated_at = NULL`

// Unpublish stops the site from showing the item. What was on the site stays as the item's
// draft (unless it already has one), so it can be published again.
func (s *Store) Unpublish(ctx context.Context, itemID, base, author int64, now time.Time, check func(*Content) error) error {
	return s.changePublished(ctx, itemID, base, author, now, check, "unpublished",
		`UPDATE items SET draft_version = COALESCE(draft_version, published_version), `+unpublished+`
		 WHERE id = ? AND published_version IS NOT NULL AND kind <> '`+kindSite+`'`, itemID)
}

func (s *Store) changePublished(ctx context.Context, itemID, base, author int64, now time.Time, check func(*Content) error, action, change string, args ...any) error {
	var problem error // a problem with the content, reported as it is
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := checkBase(ctx, tx, itemID, base); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, change, args...)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return errors.Join(err, errNotFound)
		}
		c, err := publishedContent(ctx, tx)
		if err == nil {
			err = check(c)
		}
		if err != nil {
			problem = err
			return err // undoes the change
		}
		return audit(ctx, tx, author, action, fmt.Sprintf("item %d", itemID), now)
	})
	if problem != nil {
		return problem
	}
	return err
}

// DiscardDraft throws the item's draft away, leaving what's on the site as it
// is. An item that isn't on the site disappears from the editor; its versions
// stay in the database.
func (s *Store) DiscardDraft(ctx context.Context, itemID, base, author int64, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := checkBase(ctx, tx, itemID, base); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE items SET draft_version = NULL WHERE id = ? AND draft_version IS NOT NULL`, itemID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return errors.Join(err, errNotFound)
		}
		return audit(ctx, tx, author, "discarded a draft", fmt.Sprintf("item %d", itemID), now)
	})
}

// Versions returns every saved version of an item, newest first.
func (s *Store) Versions(ctx context.Context, itemID int64) ([]Version, error) {
	scan := func(r row) (Version, error) {
		var v Version
		var at string
		err := r.Scan(&v.ID, &v.Data, &at, &v.SavedBy)
		if err == nil {
			v.SavedAt, err = time.Parse(timeFormat, at)
		}
		if err != nil {
			return v, fmt.Errorf("database: %w", err)
		}
		return v, nil
	}
	return queryAll(ctx, s.db, scan, `
		SELECT v.id, v.data, v.saved_at, COALESCE(u.name, '')
		FROM versions v LEFT JOIN users u ON u.id = v.saved_by
		WHERE v.item_id = ? ORDER BY v.id DESC`, itemID)
}
