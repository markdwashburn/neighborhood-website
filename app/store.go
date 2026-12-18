package main

// The database: one SQLite file that holds the site's content, each item with all
// its versions. The table definitions are in migrations/.
//
// Every query passes its values as arguments (the "?" placeholders), never by
// building SQL text from them, so content can't change what a query does.

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	_ "modernc.org/sqlite" // the SQLite driver, registered under the name "sqlite"
)

// migrationFiles holds the numbered SQL files that create and change the tables.
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

// dbName is the database's file name in the data folder; snapshotPattern names the
// copies a backup makes there while it runs ("*" becomes random digits).
const (
	dbName          = "site.db"
	snapshotPattern = "backup-*.tmp"
)

// The kinds of item, as stored in items.kind.
const (
	kindSite  = "site"
	kindEvent = "event"
	kindNews  = "news"
)

// errNoContent means the database has no content yet.
var errNoContent = errors.New("the database has no content yet")

// Store is the open database.
type Store struct {
	db   *sql.DB
	file string // the database file's full path
}

// dsnOptions are the settings every connection gets:
//   - check references between tables (off by default in SQLite);
//   - wait up to 5 seconds for another program's write to finish, and take the
//     write lock when a change starts, so two programs writing at once take turns
//     instead of one failing;
//   - defensive mode and untrusted schema: SQLite's own hardening against a
//     database file that was tampered with.
const dsnOptions = "_foreign_keys=1&_busy_timeout=5000&_txlock=immediate&_defensive=1&_pragma=trusted_schema(0)"

// OpenStore opens the database in the data folder, creating it if it's missing,
// and brings its tables up to date.
func OpenStore(ctx context.Context, dataDir string) (*Store, error) {
	return openStoreFile(ctx, filepath.Join(dataDir, dbName), false)
}

// openStoreFile opens a database file. With untrusted set (a file from a backup),
// it first checks that the file holds exactly the tables this app creates.
func openStoreFile(ctx context.Context, file string, untrusted bool) (*Store, error) {
	file, err := filepath.Abs(file)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	// Create the file ourselves, so that only the app's user can read it (SQLite
	// would create it readable by everyone).
	f, err := os.OpenFile(file, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}

	dsn := url.URL{Scheme: "file", Path: file, RawQuery: dsnOptions}
	db, err := openDB(dsn.String())
	if err != nil {
		return nil, err
	}
	if untrusted {
		err = checkSchema(ctx, db)
	}
	if err == nil {
		err = migrate(ctx, db, len(migrationNames()))
	}
	if err != nil {
		_ = db.Close() // the error above is the one to report
		return nil, err
	}
	return &Store{db: db, file: file}, nil
}

func openDB(dsn string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	db.SetMaxOpenConns(1) // one connection: the editor's requests take turns at the database
	return db, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

// migrationNames returns the SQL files in migrations/, in the order they apply.
func migrationNames() []string {
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		panic(err) // only a malformed pattern, which is a bug here
	}
	slices.Sort(names)
	return names
}

// formatVersion returns how many migrations a database has had. The database
// records it itself (SQLite's user_version).
func formatVersion(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&n)
	return n, err
}

// migrate applies the migrations this database hasn't had yet, in order, up to
// the first upTo of them.
func migrate(ctx context.Context, db *sql.DB, upTo int) error {
	have, err := formatVersion(ctx, db)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	names := migrationNames()
	if have < 0 {
		return fmt.Errorf("database: not one this app made (format %d)", have)
	}
	if have > len(names) {
		return fmt.Errorf("database: made by a newer version of the app (format %d; this version knows %d)", have, len(names))
	}
	for i := have; i < upTo; i++ {
		if err := applyMigration(ctx, db, names[i], i+1); err != nil {
			return fmt.Errorf("database: %s: %w", names[i], err)
		}
	}
	return nil
}

// applyMigration runs one migration file and records its number, as one change:
// if any part fails, none of it is kept. It does nothing if another program
// applied the migration first.
func applyMigration(ctx context.Context, db *sql.DB, name string, number int) error {
	script, err := migrationFiles.ReadFile(name)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil) // waits here while another program is writing
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing once Commit has succeeded
	have, err := formatVersion(ctx, tx)
	if err != nil || have >= number {
		return err
	}
	if _, err := tx.ExecContext(ctx, string(script)); err != nil {
		return err
	}
	// PRAGMA doesn't take "?" placeholders; number is our own integer, not input.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", number)); err != nil {
		return err
	}
	return tx.Commit()
}

// checkSchema checks that a database holds exactly the tables, indexes and other
// definitions that this app's migrations create for the database's format, and
// nothing else (such as a trigger that changes rows as they're saved).
func checkSchema(ctx context.Context, db *sql.DB) error {
	have, err := formatVersion(ctx, db)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if have < 0 || have > len(migrationNames()) {
		return migrate(ctx, db, 0) // reports what's wrong with that format number
	}
	got, err := schema(ctx, db)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}

	// What that format looks like when this app makes it: built in memory.
	ref, err := openDB(":memory:")
	if err != nil {
		return err
	}
	defer func() { _ = ref.Close() }() // in memory: nothing to lose
	if err := migrate(ctx, ref, have); err != nil {
		return err
	}
	want, err := schema(ctx, ref)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if !slices.Equal(got, want) {
		return errors.New("database: its tables aren't the ones this app creates")
	}
	return nil
}

// schema returns a database's definitions (tables, indexes, triggers, views), in a
// fixed order.
func schema(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx,
		"SELECT type || ' ' || name || ' ' || tbl_name || ' ' || coalesce(sql, '') FROM sqlite_schema ORDER BY 1")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() // read-only: closing can't lose data
	var defs []string
	for rows.Next() {
		var def string
		if err := rows.Scan(&def); err != nil {
			return nil, err
		}
		defs = append(defs, def)
	}
	return defs, rows.Err()
}

// ReplaceContent makes c the site's content: a new version of the site item, and
// new items for c's events and news in place of the ones on the site now. Earlier
// items and versions are kept as history. It's one change: all of it or none.
func (s *Store) ReplaceContent(ctx context.Context, c *Content, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // does nothing once Commit has succeeded
	if err := replaceContent(ctx, tx, c, now); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}

func replaceContent(ctx context.Context, tx *sql.Tx, c *Content, now time.Time) error {
	var siteID int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM items WHERE kind = ?", kindSite).Scan(&siteID)
	if errors.Is(err, sql.ErrNoRows) {
		siteID, err = insertItem(ctx, tx, kindSite)
	}
	if err != nil {
		return err
	}
	if err := publish(ctx, tx, siteID, c.Site, now); err != nil {
		return err
	}

	// Take the current events and news off the site; their versions stay as history.
	_, err = tx.ExecContext(ctx,
		"UPDATE items SET published_version = NULL WHERE kind IN (?, ?)", kindEvent, kindNews)
	if err != nil {
		return err
	}
	// Drafts were written against the content being replaced: drop them, so the
	// editor shows exactly what was imported.
	if _, err := tx.ExecContext(ctx, "UPDATE items SET draft_version = NULL"); err != nil {
		return err
	}
	for _, e := range c.Events {
		if err := publishNew(ctx, tx, kindEvent, e, now); err != nil {
			return err
		}
	}
	for _, n := range c.News {
		if err := publishNew(ctx, tx, kindNews, n, now); err != nil {
			return err
		}
	}
	return nil
}

func insertItem(ctx context.Context, tx *sql.Tx, kind string) (int64, error) {
	res, err := tx.ExecContext(ctx, "INSERT INTO items (kind) VALUES (?)", kind)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// publishNew adds an item and publishes fields as its first version.
func publishNew(ctx context.Context, tx *sql.Tx, kind string, fields any, now time.Time) error {
	id, err := insertItem(ctx, tx, kind)
	if err != nil {
		return err
	}
	return publish(ctx, tx, id, fields, now)
}

// publish saves fields as a new version of an item and makes it the one on the site.
func publish(ctx context.Context, tx *sql.Tx, itemID int64, fields any, now time.Time) error {
	versionID, err := addVersion(ctx, tx, itemID, fields, 0, now)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE items SET published_version = ? WHERE id = ?", versionID, itemID)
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
		"INSERT INTO versions (item_id, data, created_at, author_id) VALUES (?, ?, ?, NULLIF(?, 0))",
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

// row is one row of a query's result, ready to be read.
type row interface{ Scan(dest ...any) error }

// queryAll runs a query and reads every row with scan.
func queryAll[T any](ctx context.Context, q queryer, scan func(row) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	defer func() { _ = rows.Close() }() // read-only: closing can't lose data
	var all []T
	for rows.Next() {
		one, err := scan(rows)
		if err != nil {
			return nil, err
		}
		all = append(all, one)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	return all, nil
}

// Content returns the site's content: the published version of every item, checked
// again the same way as content read from a content folder. It doesn't read the
// photo's file; Photo.ReadFile does that.
func (s *Store) Content(ctx context.Context) (*Content, error) {
	return publishedContent(ctx, s.db)
}

// queryer is a database or a change in progress (a transaction): either can be
// asked for rows.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// publishedContent reads the site's content as q sees it. Inside a change in
// progress, that's the site as it would be once the change is kept.
func publishedContent(ctx context.Context, q queryer) (*Content, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT i.kind, v.data
		FROM items i JOIN versions v ON v.id = i.published_version
		ORDER BY i.id`)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	defer func() { _ = rows.Close() }() // read-only: closing can't lose data

	c := Content{SchemaVersion: SchemaVersion}
	hasSite := false
	for rows.Next() {
		var kind, data string
		if err := rows.Scan(&kind, &data); err != nil {
			return nil, fmt.Errorf("database: %w", err)
		}
		switch kind {
		case kindSite:
			hasSite = true
			err = decodeItem(data, &c.Site)
		case kindEvent:
			var e Event
			err = decodeItem(data, &e)
			c.Events = append(c.Events, e)
		case kindNews:
			var n News
			err = decodeItem(data, &n)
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

// Snapshot makes a complete, consistent copy of the database and returns it as an
// open file, for the caller to read and close. Other programs may be using the
// database meanwhile.
//
// The copy is made beside the database, private (mode 600) and under a name no
// other backup running now is using. Its name is removed as soon as the copy is
// complete, so the file disappears when it's closed, or when the program ends in
// any way. Only a program killed while still copying leaves a file behind.
func (s *Store) Snapshot(ctx context.Context) (*os.File, error) {
	f, err := os.CreateTemp(filepath.Dir(s.file), snapshotPattern)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	_, err = s.db.ExecContext(ctx, "VACUUM INTO ?", f.Name()) // SQLite fills our empty file
	if removeErr := os.Remove(f.Name()); err == nil {
		err = removeErr
	}
	if err != nil {
		_ = f.Close() // the error above is the one to report
		return nil, fmt.Errorf("database: %w", err)
	}
	return f, nil
}

// Verify checks the database file's structure for damage.
func (s *Store) Verify(ctx context.Context) error {
	var result string
	if err := s.db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("database: damaged: %s", result)
	}
	return nil
}
