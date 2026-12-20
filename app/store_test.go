package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := OpenStore(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func mustParse(t *testing.T, contentJSON string) *Content {
	t.Helper()
	c, err := Parse([]byte(contentJSON))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestStoreKeepsHistory checks that replacing the content keeps the earlier
// versions, and shows only the new content.
func TestStoreKeepsHistory(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	if _, err := st.Content(ctx); err != errNoContent {
		t.Errorf("Content() on a new database: error = %v, want errNoContent", err)
	}

	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	for _, src := range []string{oakJSON, `{"schemaVersion": 3, "siteName": "Maple Hill"}`} {
		if err := st.ReplaceContent(ctx, mustParse(t, src), now); err != nil {
			t.Fatalf("ReplaceContent() error = %v", err)
		}
	}
	c, err := st.Content(ctx)
	if err != nil {
		t.Fatalf("Content() error = %v", err)
	}
	if c.SiteName != "Maple Hill" || len(c.News) != 0 {
		t.Errorf("Content() = %q with %d news item(s), want Maple Hill with none", c.SiteName, len(c.News))
	}

	counts := map[string]int{}
	for name, query := range map[string]string{
		"site items":       "SELECT count(*) FROM items WHERE kind = 'site'",
		"versions":         "SELECT count(*) FROM versions",
		"unpublished news": "SELECT count(*) FROM items WHERE kind = 'news' AND published_version IS NULL",
	} {
		var n int
		if err := st.db.QueryRowContext(ctx, query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		counts[name] = n
	}
	if counts["site items"] != 1 || counts["versions"] != 3 || counts["unpublished news"] != 1 {
		t.Errorf("after two imports: %v, want 1 site item, 3 versions and 1 unpublished news item", counts)
	}
}

// TestStoreTextIsData checks that text that looks like SQL is stored and returned
// as text.
func TestStoreTextIsData(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	name := `x'); DROP TABLE items; --`
	c := &Content{SchemaVersion: SchemaVersion, Site: Site{SiteName: name}}
	if err := c.Check(); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceContent(ctx, c, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := st.Content(ctx)
	if err != nil || got.SiteName != name {
		t.Errorf("Content() = %v, %v; want the site name back unchanged", got, err)
	}
}

// TestStoreRechecksContent checks that content changed in the database behind the
// app's back is checked again before it's used.
func TestStoreRechecksContent(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	if err := st.ReplaceContent(ctx, mustParse(t, oakJSON), time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ data, want string }{
		{`{"siteName": ""}`, "siteName"},
		{`{"siteName": "A", "surprise": 1}`, "surprise"},
		{`not json`, "site item"},
	} {
		if _, err := st.db.ExecContext(ctx, "UPDATE versions SET data = ? WHERE item_id = (SELECT id FROM items WHERE kind = 'site')", tc.data); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Content(ctx); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Content() with stored data %s: error = %v, want one mentioning %q", tc.data, err, tc.want)
		}
	}
}

// TestStoreRules checks the rules the database itself enforces.
func TestStoreRules(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	if err := st.ReplaceContent(ctx, mustParse(t, oakJSON), time.Now()); err != nil {
		t.Fatal(err)
	}
	for name, stmt := range map[string]string{
		"unknown kind":             "INSERT INTO items (kind) VALUES ('page')",
		"second site item":         "INSERT INTO items (kind) VALUES ('site')",
		"version without an item":  "INSERT INTO versions (item_id, data, saved_at) VALUES (999, '{}', 'now')",
		"publishing no version":    "UPDATE items SET published_version = 999",
		"wrong type (STRICT)":      "INSERT INTO versions (item_id, data, saved_at) VALUES (1, x'00', 'now')",
		"deleting a used version":  "DELETE FROM versions",
		"deleting an item in use ": "DELETE FROM items",
	} {
		if _, err := st.db.ExecContext(ctx, stmt); err == nil {
			t.Errorf("%s: the database accepted %q", name, stmt)
		}
	}
}

// TestStoreNewerFormat checks that a database from a newer version of the app is
// refused, not guessed at.
func TestStoreNewerFormat(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := OpenStore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(ctx, dir); err == nil || !strings.Contains(err.Error(), "newer version") {
		t.Errorf("OpenStore() error = %v, want one about a newer version", err)
	}
}

// TestStoreOpenTwice checks that opening an up-to-date database changes nothing,
// and that a folder name with URL characters in it works.
func TestStoreOpenTwice(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "a b?c#d%20.db")
	for range 2 {
		st, err := openStoreFile(ctx, file, false)
		if err != nil {
			t.Fatalf("openStoreFile() error = %v", err)
		}
		if err := st.Verify(ctx); err != nil {
			t.Error(err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// TestStoreConcurrentOpen checks that several programs opening a new database at
// the same time all succeed: the tables are created once.
func TestStoreConcurrentOpen(t *testing.T) {
	ctx := context.Background()
	for range 10 {
		dir := t.TempDir()
		errs := make(chan error, 4)
		for range cap(errs) {
			go func() {
				st, err := OpenStore(ctx, dir)
				if err == nil {
					err = st.Close()
				}
				errs <- err
			}()
		}
		for range cap(errs) {
			if err := <-errs; err != nil {
				t.Fatalf("OpenStore() at the same time as others: error = %v", err)
			}
		}
	}
}

// TestStoreConcurrentWrites checks that two programs changing the content at the
// same time take turns instead of one failing.
func TestStoreConcurrentWrites(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	c := mustParse(t, oakJSON)
	errs := make(chan error, 2)
	for range cap(errs) {
		st, err := OpenStore(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		go func() {
			for range 50 {
				if err := st.ReplaceContent(ctx, c, time.Now()); err != nil {
					errs <- err
					return
				}
			}
			errs <- nil
		}()
	}
	for range cap(errs) {
		if err := <-errs; err != nil {
			t.Errorf("ReplaceContent() at the same time as another: error = %v", err)
		}
	}
}

// TestSnapshot checks that the copy a backup makes is complete, readable only by
// the app's user, like the database, and leaves no file behind.
func TestSnapshot(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := OpenStore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	f, err := st.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 || info.Size() == 0 {
		t.Errorf("snapshot: mode %o and %d bytes, want mode 600 and a full copy", perm, info.Size())
	}
	head := make([]byte, 15)
	if _, err := f.ReadAt(head, 0); err != nil || string(head) != "SQLite format 3" {
		t.Errorf("snapshot starts with %q (%v), want a SQLite database", head, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("after Snapshot() the folder holds %d entries, want only the database", len(entries))
	}
}

// TestStoreSettings checks that the settings in dsnOptions are really in effect:
// an option the SQLite library doesn't know is ignored without an error.
func TestStoreSettings(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	for pragma, want := range map[string]int{"foreign_keys": 1, "busy_timeout": 5000, "trusted_schema": 0} {
		var got int
		if err := st.db.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("PRAGMA %s = %d, want %d", pragma, got, want)
		}
	}
	// Defensive mode: SQLite ignores the switch that lets statements edit the table
	// definitions directly, so the edit is refused.
	if _, err := st.db.ExecContext(ctx, "PRAGMA writable_schema = ON"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, "UPDATE sqlite_schema SET sql = sql"); err == nil {
		t.Error("the table definitions could be edited directly: defensive mode is off")
	}
}

// TestStoreBadFormatNumber checks that a database file with a format number below
// zero is refused with an error, as a file from a backup and as the live database.
func TestStoreBadFormatNumber(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), dbName)
	db, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA user_version = -1"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, untrusted := range []bool{true, false} {
		if _, err := openStoreFile(ctx, file, untrusted); err == nil || !strings.Contains(err.Error(), "not one this app made") {
			t.Errorf("openStoreFile(untrusted = %v) error = %v, want one saying the app didn't make it", untrusted, err)
		}
	}
}

// TestImportKeepsCalendarCount: importing a content folder again never takes an
// event's calendar count back, which calendar apps may ignore.
func TestImportKeepsCalendarCount(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	event := `{"schemaVersion": 3, "siteName": "A", "siteUrl": "https://example.org", "timeZone": "America/New_York", "events": [{"title": "Potluck", "start": "2027-02-01T18:00"%s}]}`
	for _, step := range []struct {
		extra string
		want  int
	}{
		{`, "sequence": 3`, 3},
		{``, 3},                // a hand-written file has no count: the stored one stays
		{`, "sequence": 5`, 5}, // a larger count in the file wins
	} {
		if err := st.ReplaceContent(ctx, mustParse(t, fmt.Sprintf(event, step.extra)), now); err != nil {
			t.Fatalf("ReplaceContent() error = %v", err)
		}
		c, err := st.Content(ctx)
		if err != nil || len(c.Events) != 1 {
			t.Fatalf("Content() = %d event(s), error %v", len(c.Events), err)
		}
		if c.Events[0].Sequence != step.want {
			t.Errorf("after importing with %q the count is %d, want %d", step.extra, c.Events[0].Sequence, step.want)
		}
	}
}

// TestPublishAfterFuturePublicationTime: a news item that a content folder gave
// a publication time still to come can be changed and published; it's never
// "updated" before it was published.
func TestPublishAfterFuturePublicationTime(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	src := `{"schemaVersion": 3, "siteName": "A", "news": [{"title": "N", "published": "2026-12-25T15:00:00Z"}]}`
	if err := st.ReplaceContent(ctx, mustParse(t, src), now); err != nil {
		t.Fatalf("ReplaceContent() error = %v", err)
	}
	author, err := st.CreateUser(ctx, "sam@example.org", "Sam Example", RoleEditor, now)
	if err != nil {
		t.Fatal(err)
	}
	items, err := st.Items(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Kind != kindNews {
			continue
		}
		_, err := st.SaveDraft(ctx, it.ID, kindNews, News{Title: "N2"}.typed(), it.Current, author, now)
		if err != nil {
			t.Fatalf("SaveDraft() error = %v", err)
		}
		again, err := st.Item(ctx, it.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Publish(ctx, it.ID, again.Current, author, now, func(*Content) error { return nil }); err != nil {
			t.Fatalf("Publish() error = %v", err)
		}
	}
	c, err := st.Content(ctx)
	if err != nil || len(c.News) != 1 {
		t.Fatalf("Content() = %d news item(s), error %v", len(c.News), err)
	}
	if n := c.News[0]; n.Title != "N2" || n.Updated != n.Published {
		t.Errorf("the item is %q, published %s, updated %s; want N2 with updated no earlier than published", n.Title, n.Published, n.Updated)
	}
}
