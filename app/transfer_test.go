package main

import (
	"archive/tar"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// untar returns the files in a tar archive, by name.
func untar(t *testing.T, archive []byte) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	tr := tar.NewReader(bytes.NewReader(archive))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		if files[h.Name], err = io.ReadAll(tr); err != nil {
			t.Fatal(err)
		}
	}
}

// entry is one entry of a tar archive made for a test.
type entry struct {
	name string
	kind byte
	data []byte
}

func tarOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, e := range entries {
		h := &tar.Header{Typeflag: e.kind, Name: e.name, Mode: 0o600, Size: int64(len(e.data)), Linkname: "site.db"}
		if e.kind != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(e.data); err != nil && e.kind == tar.TypeReg {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestRestoreRefusesBadBackups checks that restore refuses archives that aren't
// what backup writes, and leaves the current data as it was.
func TestRestoreRefusesBadBackups(t *testing.T) {
	s := newSite(t)
	s.mustRun(writeContent(t, mapleJSON, map[string][]byte{"images/hill.png": pngBytes(t, 4, 3)}).Name(), nil)
	good := untar(t, s.mustRun("", nil, "backup"))
	db, photo := good[dbName], good["images/hill.png"]

	// A database whose content names a photo, for the "photo missing" case, and an
	// empty one.
	empty := newSite(t)
	if _, err := empty.run(filepath.Join(t.TempDir(), "missing"), nil); err == nil {
		t.Fatal("a first start without content succeeded")
	}
	emptyDB, err := os.ReadFile(filepath.Join(empty.data, dbName))
	if err != nil {
		t.Fatal(err)
	}

	reg := byte(tar.TypeReg)
	tests := []struct {
		name    string
		archive []byte
		want    string
	}{
		{"not a tar archive", []byte("hello"), "tar archive"},
		{"empty", tarOf(t), "no site.db"},
		{"no database", tarOf(t, entry{"images/hill.png", reg, photo}), "no site.db"},
		{"database twice", tarOf(t, entry{dbName, reg, db}, entry{dbName, reg, db}), "not a file a backup contains"},
		{"path leaving the folder", tarOf(t, entry{"../site.db", reg, db}), "not a file a backup contains"},
		{"absolute path", tarOf(t, entry{"/etc/passwd", reg, db}), "not a file a backup contains"},
		{"nested path", tarOf(t, entry{dbName, reg, db}, entry{"images/a/b.png", reg, photo}), "not a file a backup contains"},
		{"unexpected file", tarOf(t, entry{dbName, reg, db}, entry{"notes.txt", reg, photo}), "not a file a backup contains"},
		{"script as image", tarOf(t, entry{dbName, reg, db}, entry{"images/x.html", reg, photo}), "not a file a backup contains"},
		{"symbolic link", tarOf(t, entry{dbName, reg, db}, entry{"images/hill.png", tar.TypeSymlink, nil}), "not a regular file"},
		{"folder", tarOf(t, entry{"images", tar.TypeDir, nil}), "not a regular file"},
		{"not a database", tarOf(t, entry{dbName, reg, []byte("not a database")}), "database"},
		{"database without content", tarOf(t, entry{dbName, reg, emptyDB}), "no content"},
		{"photo missing", tarOf(t, entry{dbName, reg, db}), "hill.png"},
		{"photo not an image", tarOf(t, entry{dbName, reg, db}, entry{"images/hill.png", reg, []byte("x")}), "hill.png"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.run("", tc.archive, "restore")
			if err == nil {
				t.Fatalf("restore error = nil, want one mentioning %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("restore error = %q, want it to mention %q", err, tc.want)
			}
			if entries, _ := os.ReadDir(s.data); len(entries) != 2 {
				t.Errorf("the data folder holds %d entries afterward, want 2", len(entries))
			}
			s.mustRun("", nil) // the site still builds from the data that was there
			mustContain(t, "index.html", readOut(t, s.out, "index.html"), "Maple Hill")
		})
	}
}

func TestUnpackFileLimit(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := unpackFile(root, "a", strings.NewReader("12345"), 5); err != nil {
		t.Errorf("unpackFile() at the limit: error = %v", err)
	}
	if err := unpackFile(root, "b", strings.NewReader("123456"), 5); err == nil {
		t.Error("unpackFile() over the limit: error = nil")
	}
}

// tarModes returns the mode of each file in a tar archive, by name.
func tarModes(t *testing.T, archive []byte) map[string]int64 {
	t.Helper()
	modes := map[string]int64{}
	tr := tar.NewReader(bytes.NewReader(archive))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return modes
		}
		if err != nil {
			t.Fatal(err)
		}
		modes[h.Name] = h.Mode
	}
}

// TestArchiveModes checks that an export unpacks readable by other users (the
// site's container reads a content folder as its own user), and a backup doesn't.
func TestArchiveModes(t *testing.T) {
	s := newSite(t)
	s.mustRun(writeContent(t, mapleJSON, map[string][]byte{"images/hill.png": pngBytes(t, 4, 3)}).Name(), nil)
	for cmd, want := range map[string]int64{"export": 0o644, "backup": 0o600} {
		modes := tarModes(t, s.mustRun("", nil, cmd))
		if len(modes) != 2 {
			t.Errorf("%s: %d files in the archive, want 2", cmd, len(modes))
		}
		for name, mode := range modes {
			if mode != want {
				t.Errorf("%s: %s has mode %o, want %o", cmd, name, mode, want)
			}
		}
	}
}

// TestBackupNeedsADatabase checks that backup and export refuse a data folder
// without a database, or with an empty one, and don't create one.
func TestBackupNeedsADatabase(t *testing.T) {
	for _, cmd := range []string{"backup", "export"} {
		s := newSite(t)
		if out, err := s.run("", nil, cmd); err == nil || len(out) > 0 {
			t.Errorf("%s of an empty folder: error = %v and %d bytes written, want an error and nothing", cmd, err, len(out))
		}
		if entries, _ := os.ReadDir(s.data); len(entries) > 0 {
			t.Errorf("%s of an empty folder created %d file(s) in it", cmd, len(entries))
		}

		// A database that never got content: a failed first start leaves one.
		if _, err := s.run(filepath.Join(t.TempDir(), "missing"), nil); err == nil {
			t.Fatal("a first start without content succeeded")
		}
		if out, err := s.run("", nil, cmd); err == nil || len(out) > 0 || !strings.Contains(err.Error(), "no content") {
			t.Errorf("%s of an empty database: error = %v and %d bytes written, want a \"no content\" error and nothing", cmd, err, len(out))
		}
	}
}

// TestBackupsAtTheSameTime checks that backups that overlap each get a complete
// archive, and leave nothing behind.
func TestBackupsAtTheSameTime(t *testing.T) {
	s := newSite(t)
	s.mustRun(writeContent(t, mapleJSON, map[string][]byte{"images/hill.png": pngBytes(t, 4, 3)}).Name(), nil)
	want := len(untar(t, s.mustRun("", nil, "backup"))[dbName])

	type result struct {
		archive []byte
		err     error
	}
	results := make(chan result, 4)
	for range cap(results) {
		go func() {
			for range 10 {
				archive, err := s.run("", nil, "backup")
				results <- result{archive, err}
			}
		}()
	}
	for range 10 * cap(results) {
		r := <-results
		if r.err != nil {
			t.Fatalf("backup at the same time as others: error = %v", r.err)
		}
		if got := len(untar(t, r.archive)[dbName]); got != want {
			t.Fatalf("backup at the same time as others: database of %d bytes, want %d", got, want)
		}
	}
	if entries, _ := os.ReadDir(s.data); len(entries) != 2 {
		t.Errorf("after the backups the data folder holds %d entries, want 2", len(entries))
	}
}

// TestRestoreRefusesChangedTables checks that restore refuses a database whose
// tables aren't exactly the ones this app creates, even when its content is valid.
func TestRestoreRefusesChangedTables(t *testing.T) {
	changes := map[string]string{
		"added trigger": "CREATE TRIGGER sneaky AFTER INSERT ON versions BEGIN UPDATE versions SET data = '{}' WHERE id = new.id; END",
		"added table":   "CREATE TABLE extra (x)",
		"added view":    "CREATE VIEW v AS SELECT * FROM items",
		"dropped index": "DROP INDEX items_one_site",
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			s := newSite(t)
			s.mustRun(writeContent(t, oakJSON, nil).Name(), nil)
			good := s.mustRun("", nil, "backup")

			// Change the tables with a plain connection, as someone tampering would.
			file := filepath.Join(t.TempDir(), dbName)
			if err := os.WriteFile(file, untar(t, good)[dbName], 0o600); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", file)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(context.Background(), change); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			changed, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}

			_, err = s.run("", tarOf(t, entry{dbName, tar.TypeReg, changed}), "restore")
			if err == nil || !strings.Contains(err.Error(), "tables aren't the ones") {
				t.Errorf("restore error = %v, want one saying the tables aren't the ones this app creates", err)
			}
			s.mustRun("", good, "restore") // an untouched backup still restores
		})
	}
}

// TestRestoreRemovesOldJournal checks that a restore removes the files SQLite kept
// beside the old database, which would otherwise be applied to the new one.
func TestRestoreRemovesOldJournal(t *testing.T) {
	s := newSite(t)
	s.mustRun(writeContent(t, oakJSON, nil).Name(), nil)
	backup := s.mustRun("", nil, "backup")
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		if err := os.WriteFile(filepath.Join(s.data, dbName+suffix), []byte("left over"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s.mustRun("", backup, "restore")
	if entries, _ := os.ReadDir(s.data); len(entries) != 1 {
		t.Errorf("after the restore the data folder holds %d entries, want only the database", len(entries))
	}
	s.mustRun("", nil)
	mustContain(t, "index.html", readOut(t, s.out, "index.html"), "Oak Street")
}

func TestIsTerminal(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = null.Close() }()
	if isTerminal(null) {
		t.Error("isTerminal(/dev/null) = true, want false: it's a fine place to send a backup")
	}
	file, err := os.Create(filepath.Join(t.TempDir(), "f"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	if isTerminal(file) {
		t.Error("isTerminal(a file) = true, want false")
	}
}

// TestLockData: a restore's lock is refused while an editor holds the data
// folder, and given once the editor has stopped.
func TestLockData(t *testing.T) {
	dir := t.TempDir()
	stopEditor, err := lockData(dir, false)
	if err != nil {
		t.Fatalf("lockData(shared) error = %v", err)
	}
	second, err := lockData(dir, false)
	if err != nil {
		t.Fatalf("a second shared lock: error = %v", err)
	}
	second()
	if _, err := lockData(dir, true); !errors.Is(err, errDataInUse) {
		t.Errorf("lockData(exclusive) while an editor runs: error = %v, want errDataInUse", err)
	}
	stopEditor()
	unlock, err := lockData(dir, true)
	if err != nil {
		t.Fatalf("lockData(exclusive) after the editor stopped: error = %v", err)
	}
	unlock()
}
