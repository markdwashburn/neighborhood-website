package main

// Helpers shared by the tests.

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// writeContent makes a throwaway content folder with the given content.json and
// files, and opens it the way the program does.
func writeContent(t *testing.T, contentJSON string, files map[string][]byte) *os.Root {
	t.Helper()
	dir := t.TempDir() // deleted automatically when the test ends
	write := func(name string, data []byte) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("content.json", []byte(contentJSON))
	for name, data := range files {
		write(name, data)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

// pngBytes makes a tiny real PNG image of the given size.
func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// render loads content from a throwaway folder and renders it into outDir.
func render(t *testing.T, contentJSON string, files map[string][]byte, outDir string) {
	t.Helper()
	c, err := Load(writeContent(t, contentJSON, files))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	out, err := os.OpenRoot(outDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	if err := Render(c, out, renderNow); err != nil {
		t.Fatalf("Render() error = %v", err)
	}
}

// renderSite renders content into a new throwaway folder and returns its path.
func renderSite(t *testing.T, contentJSON string, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	render(t, contentJSON, files, dir)
	return dir
}

// readOut returns one output file's text.
func readOut(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// exists reports whether an output file exists.
func exists(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

// mustContain reports each of wants that text (the file name) doesn't contain.
func mustContain(t *testing.T, name, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s doesn't contain %q", name, want)
		}
	}
}

// mustNotContain reports each of unwanted that text (the file name) contains.
func mustNotContain(t *testing.T, name, text string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(text, u) {
			t.Errorf("%s contains %q, want it left out", name, u)
		}
	}
}

// uuid4 matches a random (version 4) UUID.
var uuid4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// before reports whether first appears before second in text.
func before(text, first, second string) bool {
	return strings.Index(text, first) < strings.Index(text, second)
}
