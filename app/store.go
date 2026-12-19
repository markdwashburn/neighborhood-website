package main

// The database: one SQLite file that holds the site's content, each item with all
// its versions. This file opens it, creates and updates its tables (defined in
// migrations/), makes backups and holds the small helpers the other store_*.go
// files share; reading and writing content is in
// store_content.go and store_editing.go, accounts in store_accounts.go.
//
// Every query passes its values as arguments (the "?" placeholders), never by
// building SQL text from them, so content can't change what a query does.

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"

	_ "modernc.org/sqlite" // the SQLite driver, registered under the name "sqlite"
	"time"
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
func formatVersion(ctx context.Context, q queryer) (int, error) {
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

// timeFormat is how times are stored: UTC, to the second. Text in this format
// sorts in time order, which queries rely on.
const timeFormat = "2006-01-02T15:04:05Z"

func stamp(t time.Time) string { return t.UTC().Format(timeFormat) }

// errNotFound means the person, link, session or item doesn't exist (or has
// expired).
var errNotFound = errors.New("not found")

// row is one row of a query's result, ready to be read.
type row interface{ Scan(dest ...any) error }

// queryer is a database or a change in progress (a transaction): either can be
// asked for rows.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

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

// inTx runs change inside one transaction: all of it happens, or none.
func (s *Store) inTx(ctx context.Context, change func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // does nothing after a commit
	if err := change(tx); err != nil {
		if errors.Is(err, errNotFound) || errors.Is(err, errNotAllowed) {
			return err
		}
		return fmt.Errorf("database: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}
