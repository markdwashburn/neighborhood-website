package main

import (
	"os"
	"strings"
	"testing"
)

// TestRunCheckOnly checks that -check reads and checks the content, writes nothing,
// and still fails on content with a problem.
func TestRunCheckOnly(t *testing.T) {
	out := t.TempDir()

	good := writeContent(t, `{"schemaVersion": 1, "siteName": "A"}`, nil).Name()
	if err := run(good, out, true); err != nil {
		t.Fatalf("run() with -check: error = %v", err)
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > 0 {
		t.Errorf("run() with -check wrote %d file(s), want none", len(entries))
	}

	bad := writeContent(t, `{"schemaVersion": 1, "siteName": ""}`, nil).Name()
	if err := run(bad, out, true); err == nil || !strings.Contains(err.Error(), "siteName") {
		t.Errorf("run() with -check on bad content: error = %v, want one about siteName", err)
	}
}
