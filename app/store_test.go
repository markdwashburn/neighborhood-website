package main

import (
	"context"
	"database/sql"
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
	for _, src := range []string{oakJSON, `{"schemaVersion": 2, "siteName": "Maple Hill"}`} {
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
		"version without an item":  "INSERT INTO versions (item_id, data, created_at) VALUES (999, '{}', 'now')",
		"publishing no version":    "UPDATE items SET published_version = 999",
		"wrong type (STRICT)":      "INSERT INTO versions (item_id, data, created_at) VALUES (1, x'00', 'now')",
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

// TestIntroMigration: a database from before editing kept the introduction as a
// list of paragraphs; the upgrade turns it into one text.
func TestIntroMigration(t *testing.T) {
	ctx := context.Background()
	db, err := openDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := migrate(ctx, db, 2); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO items (id, kind) VALUES (1, 'site'), (2, 'news');
		INSERT INTO versions (id, item_id, data, created_at) VALUES
			(1, 1, '{"siteName":"A","intro":["One \"quoted\".","Two."]}', '2026-12-18T12:00:00Z'),
			(2, 1, '{"siteName":"B"}', '2026-12-18T12:00:00Z'),
			(3, 2, '{"date":"2026-12-10","title":"T"}', '2026-12-18T12:00:00Z');
		UPDATE items SET published_version = 1 WHERE id = 1;
		UPDATE items SET published_version = 3 WHERE id = 2;`)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, len(migrationNames())); err != nil {
		t.Fatalf("migrate() error = %v", err)
	}
	c, err := publishedContent(ctx, db)
	if err != nil {
		t.Fatalf("content after the upgrade: error = %v", err)
	}
	if c.Intro != "One \"quoted\".\n\nTwo." {
		t.Errorf("after the upgrade: intro %q, error %v; want the two paragraphs with an empty line between", c.Intro, err)
	}
	var untouched string
	if err := db.QueryRowContext(ctx, `SELECT data FROM versions WHERE id = 2`).Scan(&untouched); err != nil || untouched != `{"siteName":"B"}` {
		t.Errorf("a version without an introduction became %q (%v)", untouched, err)
	}
}

// TestAdminMigration: a database from before the People pages keeps its
// people, their sessions and its count of failed sign-ins through the upgrade.
// A session from before must confirm who's there before changing accounts.
func TestAdminMigration(t *testing.T) {
	ctx := context.Background()
	db, err := openDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := migrate(ctx, db, 3); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO users (id, email, name, role, created_at) VALUES (1, 'sam@example.org', 'Sam Example', 'admin', '2026-12-18T12:00:00Z');
		INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at) VALUES (x'01', 1, '2026-12-18T12:00:00Z', '2026-12-18T12:00:00Z');
		INSERT INTO login_attempts (email_hash, failures, last_failure_at) VALUES (x'02', 4, '2026-12-18T12:00:00Z');`)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, len(migrationNames())); err != nil {
		t.Fatalf("migrate() error = %v", err)
	}
	st := &Store{db: db}
	now := time.Date(2026, 12, 18, 12, 1, 0, 0, time.UTC)
	if u, err := st.SessionUser(ctx, []byte{1}, now, time.Hour, time.Hour); err != nil || u.Email != "sam@example.org" {
		t.Errorf("the session from before the upgrade: %+v, %v; want Sam's", u, err)
	}
	if ok, err := st.SessionConfirmed(ctx, []byte{1}, now, time.Hour); err != nil || ok {
		t.Errorf("SessionConfirmed() for a session from before the upgrade = %v, %v; want false", ok, err)
	}
	if allowed, tries, err := st.CountLogin(ctx, []byte{2}, now, 24*time.Hour, func(int) time.Duration { return 0 }); err != nil || !allowed || tries != 1 {
		t.Errorf("CountLogin() after the upgrade = %v, %d, %v; want true, 1: earlier counts start over", allowed, tries, err)
	}
	if err := st.ReplaceDevice(ctx, 1, nil, []byte{3}, now, time.Hour); err != nil {
		t.Errorf("ReplaceDevice() after the upgrade: error = %v", err)
	}
}
