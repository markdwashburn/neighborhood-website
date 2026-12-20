package main

// The database's tables: creating them from the SQL files in migrations/,
// bringing an older database up to date, and checking that a database file from
// a backup has exactly the tables this app creates.

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
)

// migrationFiles holds the numbered SQL files that create and change the tables.
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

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
