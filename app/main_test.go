package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// site is a throwaway data folder and output folder for running commands.
type site struct {
	t         *testing.T
	data, out string
}

func newSite(t *testing.T) site {
	t.Helper()
	return site{t: t, data: t.TempDir(), out: t.TempDir()}
}

// run runs one command against the site, with the given content folder and
// standard input, and returns what it wrote to standard output.
func (s site) run(content string, stdin []byte, args ...string) ([]byte, error) {
	s.t.Helper()
	for flag, value := range map[string]string{"data": s.data, "out": s.out, "content": content} {
		if slices.Contains(commandFlags[command(args)], flag) { // only the folders this command uses
			args = append(args, "-"+flag, value)
		}
	}
	var stdout bytes.Buffer
	err := run(context.Background(), args, bytes.NewReader(stdin), &stdout, io.Discard)
	return stdout.Bytes(), err
}

// mustRun is run for commands that have to succeed.
func (s site) mustRun(content string, stdin []byte, args ...string) []byte {
	s.t.Helper()
	stdout, err := s.run(content, stdin, args...)
	if err != nil {
		s.t.Fatalf("run(%v) error = %v", args, err)
	}
	return stdout
}

const (
	oakJSON   = `{"schemaVersion": 3, "siteName": "Oak Street", "news": [{"published": "2026-01-05T15:00:00Z", "title": "Oak news"}]}`
	mapleJSON = `{"schemaVersion": 3, "siteName": "Maple Hill", "siteUrl": "https://example.org", "timeZone": "America/New_York", "photo": {"file": "hill.png", "alt": "A hill"},
		"events": [{"title": "Cleanup", "start": "2030-05-01T10:00"}]}`
)

// TestRunCheck checks that "check" reads and checks the content, writes nothing,
// and fails on content with a problem.
func TestRunCheck(t *testing.T) {
	s := newSite(t)
	good := writeContent(t, `{"schemaVersion": 3, "siteName": "A"}`, nil).Name()
	s.mustRun(good, nil, "check")
	for _, dir := range []string{s.data, s.out} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) > 0 {
			t.Errorf("check wrote %d file(s) to %s, want none", len(entries), dir)
		}
	}

	bad := writeContent(t, `{"schemaVersion": 3, "siteName": ""}`, nil).Name()
	if _, err := s.run(bad, nil, "check"); err == nil || !strings.Contains(err.Error(), "siteName") {
		t.Errorf("check on bad content: error = %v, want one about siteName", err)
	}
}

// TestRunFirstStart checks that the first run fills the database from the content
// folder, and that later runs use the database, not the folder.
func TestRunFirstStart(t *testing.T) {
	s := newSite(t)
	oak := writeContent(t, oakJSON, nil).Name()
	maple := writeContent(t, mapleJSON, map[string][]byte{"images/hill.png": pngBytes(t, 4, 3)}).Name()

	s.mustRun(oak, nil)
	mustContain(t, "index.html", readOut(t, s.out, "index.html"), "Oak Street", "Oak news")

	// A changed content folder is ignored: the database has content now.
	s.mustRun(maple, nil)
	mustContain(t, "index.html", readOut(t, s.out, "index.html"), "Oak Street")

	// So is a missing one.
	s.mustRun(filepath.Join(t.TempDir(), "missing"), nil)

	info, err := os.Stat(filepath.Join(s.data, dbName))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("database file mode = %o, want 600 (readable by the app's user only)", perm)
	}
}

// TestRunFirstStartFails checks that a first start with bad or missing content
// fails and leaves the database empty, so that a corrected folder is imported.
func TestRunFirstStartFails(t *testing.T) {
	s := newSite(t)
	if _, err := s.run(filepath.Join(t.TempDir(), "missing"), nil); err == nil || !strings.Contains(err.Error(), "no content folder") {
		t.Errorf("first start without a content folder: error = %v, want one saying there's no content folder", err)
	}
	bad := writeContent(t, `{"schemaVersion": 3, "siteName": ""}`, nil).Name()
	if _, err := s.run(bad, nil); err == nil || !strings.Contains(err.Error(), "siteName") {
		t.Errorf("first start with bad content: error = %v, want one about siteName", err)
	}
	s.mustRun(writeContent(t, oakJSON, nil).Name(), nil)
	mustContain(t, "index.html", readOut(t, s.out, "index.html"), "Oak Street")
}

// TestRunImport checks that "import" replaces the content, events and news
// included, and that a bad folder changes nothing.
func TestRunImport(t *testing.T) {
	s := newSite(t)
	oak := writeContent(t, oakJSON, nil).Name()
	maple := writeContent(t, mapleJSON, map[string][]byte{"images/hill.png": pngBytes(t, 4, 3)}).Name()
	s.mustRun(oak, nil)

	s.mustRun(maple, nil, "import")
	s.mustRun(maple, nil)
	page := readOut(t, s.out, "index.html")
	mustContain(t, "index.html", page, "Maple Hill", "Cleanup", "images/hill.png")
	mustNotContain(t, "index.html", page, "Oak")
	if !exists(s.out, "images/hill.png") {
		t.Error("the imported photo isn't on the site")
	}

	bad := writeContent(t, `{"schemaVersion": 3, "siteName": "Bad", "tagline": " x"}`, nil).Name()
	if _, err := s.run(bad, nil, "import"); err == nil {
		t.Error("import of bad content: error = nil")
	}
	s.mustRun(bad, nil)
	mustContain(t, "index.html", readOut(t, s.out, "index.html"), "Maple Hill")
}

// TestRunExport checks that an export is a content folder that imports again as
// the same content.
func TestRunExport(t *testing.T) {
	s := newSite(t)
	photo := pngBytes(t, 4, 3)
	s.mustRun(writeContent(t, mapleJSON, map[string][]byte{"images/hill.png": photo}).Name(), nil)

	files := untar(t, s.mustRun("", nil, "export"))
	if !bytes.Equal(files["images/hill.png"], photo) {
		t.Error("the exported photo differs from the imported one")
	}
	exported := writeContent(t, string(files["content.json"]), map[string][]byte{"images/hill.png": files["images/hill.png"]}).Name()

	again := newSite(t)
	again.mustRun(exported, nil)
	if got, want := readOut(t, again.out, "index.html"), readOut(t, s.out, "index.html"); got != want {
		t.Errorf("a site made from the export differs from the original:\n%s\nwant:\n%s", got, want)
	}
}

// TestRunBackupRestore checks that a backup restores into another data folder as
// the same site, replacing what was there.
func TestRunBackupRestore(t *testing.T) {
	s := newSite(t)
	s.mustRun(writeContent(t, mapleJSON, map[string][]byte{"images/hill.png": pngBytes(t, 4, 3)}).Name(), nil)
	backup := s.mustRun("", nil, "backup")
	if entries, _ := os.ReadDir(s.data); len(entries) != 2 {
		t.Errorf("after a backup the data folder holds %d entries, want 2 (the database and images)", len(entries))
	}

	other := newSite(t)
	other.mustRun(writeContent(t, oakJSON, nil).Name(), nil)
	other.mustRun("", backup, "restore")
	other.mustRun("", nil)
	if got, want := readOut(t, other.out, "index.html"), readOut(t, s.out, "index.html"); got != want {
		t.Errorf("the restored site differs from the original:\n%s\nwant:\n%s", got, want)
	}
	if !exists(other.out, "images/hill.png") {
		t.Error("the restored photo isn't on the site")
	}
	if entries, _ := os.ReadDir(other.data); len(entries) != 2 {
		t.Errorf("after a restore the data folder holds %d entries, want 2", len(entries))
	}
}

// TestRunRefusesBadArguments: an unknown command, an extra argument, and a flag
// the command doesn't take.
func TestRunRefusesBadArguments(t *testing.T) {
	s := newSite(t)
	if _, err := s.run("", nil, "delete"); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Errorf("error = %v, want one about an unknown command", err)
	}
	if _, err := s.run("", nil, "check", "extra"); err == nil {
		t.Error("an extra argument was accepted")
	}
	if _, err := s.run("", nil, "backup", "-email", "sam@example.org"); err == nil || !strings.Contains(err.Error(), "backup doesn't take -email") {
		t.Errorf("a flag for another command: error = %v, want one saying backup doesn't take -email", err)
	}
}

// TestCreateAdmin checks that create-admin prints a working one-time link, and
// refuses bad input and people who already enrolled.
func TestCreateAdmin(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	var out, log bytes.Buffer
	args := []string{"create-admin", "-data", data, "-url", "https://edit.example.org", "-email", " Sam@Example.org", "-name", "Sam Example"}
	if err := run(ctx, args, nil, &out, &log); err != nil {
		t.Fatalf("create-admin: error = %v", err)
	}
	link := strings.TrimSpace(out.String())
	if !strings.HasPrefix(link, "https://edit.example.org/enroll/") || len(link) != len("https://edit.example.org/enroll/")+43 {
		t.Fatalf("create-admin printed %q, want a sign-up link", link)
	}
	st, err := OpenStore(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	token := link[strings.LastIndex(link, "/")+1:]
	u, err := st.EnrollmentUser(ctx, hashSecret(token), time.Now())
	if err != nil || u.Email != "sam@example.org" || u.Role != RoleAdmin {
		t.Errorf("the link is for %+v (%v), want the new admin", u, err)
	}

	// Asking again, before they enroll, gives a new link; the old one stops working.
	out.Reset()
	if err := run(ctx, args, nil, &out, &log); err != nil {
		t.Fatalf("create-admin again: error = %v", err)
	}
	if _, err := st.EnrollmentUser(ctx, hashSecret(token), time.Now()); err == nil || strings.TrimSpace(out.String()) == link {
		t.Error("create-admin again: the first link should stop working")
	}

	for name, bad := range map[string][]string{
		"no email":       {"create-admin", "-data", data, "-name", "Sam"},
		"not an email":   {"create-admin", "-data", data, "-email", "sam", "-name", "Sam"},
		"no name":        {"create-admin", "-data", data, "-email", "pat@example.org"},
		"bad editor URL": {"create-admin", "-data", data, "-url", "edit.example.org", "-email", "pat@example.org", "-name", "Pat"},
	} {
		if err := run(ctx, bad, nil, &out, &log); err == nil {
			t.Errorf("create-admin with %s: no error", name)
		}
	}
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
