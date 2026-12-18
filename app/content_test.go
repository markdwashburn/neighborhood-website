package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMinimal(t *testing.T) {
	c, err := Load(writeContent(t, `{"schemaVersion": 2, "siteName": "Maple Hill"}`, nil))
	if err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}
	if c.SiteName != "Maple Hill" {
		t.Errorf("SiteName = %q, want %q", c.SiteName, "Maple Hill")
	}
	if c.Photo != nil || len(c.Events) != 0 || len(c.News) != 0 {
		t.Errorf("optional parts = %+v, %v, %v, want none", c.Photo, c.Events, c.News)
	}
}

func TestLoadFull(t *testing.T) {
	root := writeContent(t, `{
		"schemaVersion": 2,
		"siteName": "Maple Hill Neighborhood",
		"organizationName": "Maple Hill Neighborhood Association",
		"tagline": "Good neighbors, one block at a time",
		"intro": "First paragraph.",
		"siteUrl": "https://example.org",
		"timeZone": "America/New_York",
		"photo": {"file": "hero.png", "alt": "A street", "credit": {"text": "Photo: someone", "url": "https://example.org/photo"}},
		"events": [{"title": "Meeting", "start": "2027-01-07T19:00", "end": "2027-01-07T20:30"}],
		"news": [{"date": "2026-12-10", "title": "News"}],
		"social": {"facebook": "https://www.facebook.com/"}
	}`, map[string][]byte{"images/hero.png": pngBytes(t, 4, 3)})
	c, err := Load(root)
	if err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}
	if c.Photo.Width != 4 || c.Photo.Height != 3 {
		t.Errorf("photo size = %dx%d, want 4x3", c.Photo.Width, c.Photo.Height)
	}
	// 19:00 in New York in January is 00:00 the next day in UTC.
	if got, want := c.Events[0].StartTime.UTC().Format(localTimeLayout), "2027-01-08T00:00"; got != want {
		t.Errorf("event start in UTC = %s, want %s", got, want)
	}
}

// TestLoadRejects lists content that must be rejected, with words the error must
// contain, so the message points at the problem.
func TestLoadRejects(t *testing.T) {
	onePNG := map[string][]byte{"images/a.png": pngBytes(t, 1, 1)}
	cases := []struct {
		name  string
		json  string
		files map[string][]byte
		want  string
	}{
		{name: "not JSON", json: `{`, want: "content.json"},
		{name: "unknown field", json: `{"schemaVersion": 2, "siteName": "A", "taglin": "x"}`, want: `unknown field "taglin"`},
		{name: "extra data", json: `{"schemaVersion": 2, "siteName": "A"} {}`, want: "extra data"},
		{name: "wrong schema version", json: `{"schemaVersion": 1, "siteName": "A"}`, want: "schemaVersion"},
		{name: "missing schema version", json: `{"siteName": "A"}`, want: "schemaVersion"},
		{name: "missing site name", json: `{"schemaVersion": 2}`, want: "siteName: required"},
		{name: "control character", json: `{"schemaVersion": 2, "siteName": "A\u0007B"}`, want: "control character"},
		{name: "line break", json: `{"schemaVersion": 2, "siteName": "A\nB"}`, want: "control character"},
		{name: "too long", json: `{"schemaVersion": 2, "siteName": "` + strings.Repeat("a", 151) + `"}`, want: "longer than 150"},
		{name: "spaces around", json: `{"schemaVersion": 2, "siteName": " A"}`, want: "spaces"},
		{name: "javascript link", json: `{"schemaVersion": 2, "siteName": "A", "social": {"facebook": "javascript:alert(1)"}}`, want: "https://"},
		{name: "http link", json: `{"schemaVersion": 2, "siteName": "A", "social": {"facebook": "http://example.org"}}`, want: "https://"},
		{name: "relative link", json: `{"schemaVersion": 2, "siteName": "A", "siteUrl": "/about"}`, want: "https://"},
		{name: "link with user", json: `{"schemaVersion": 2, "siteName": "A", "siteUrl": "https://u:p@example.org"}`, want: "https://"},
		{name: "intro as a list (the old format)", json: `{"schemaVersion": 2, "siteName": "A", "intro": ["One."]}`, want: "intro"},
		{name: "HTML in the intro", json: `{"schemaVersion": 2, "siteName": "A", "intro": "<b>Hello</b>"}`, want: "intro: HTML isn't supported"},
		{name: "unsafe link in news", json: `{"schemaVersion": 2, "siteName": "A", "news": [{"date": "2026-12-10", "title": "T", "summary": "[x](javascript:alert(1))"}]}`, want: "news[0].summary: links must start with"},
		{name: "unknown time zone", json: `{"schemaVersion": 2, "siteName": "A", "timeZone": "Mars/Base"}`, want: "unknown time zone"},
		{name: "Local time zone", json: `{"schemaVersion": 2, "siteName": "A", "timeZone": "Local"}`, want: "timeZone"},
		{name: "path as time zone", json: `{"schemaVersion": 2, "siteName": "A", "timeZone": "../../etc/passwd"}`, want: "timeZone"},
		{
			name: "events without time zone",
			json: `{"schemaVersion": 2, "siteName": "A", "siteUrl": "https://example.org",
				"events": [{"title": "E", "start": "2027-01-07T19:00"}]}`,
			want: "timeZone: required",
		},
		{
			name: "events without site URL",
			json: `{"schemaVersion": 2, "siteName": "A", "timeZone": "UTC",
				"events": [{"title": "E", "start": "2027-01-07T19:00"}]}`,
			want: "siteUrl: required",
		},
		{
			name: "bad event time",
			json: `{"schemaVersion": 2, "siteName": "A", "timeZone": "UTC", "siteUrl": "https://example.org",
				"events": [{"title": "E", "start": "Jan 7 at 7"}]}`,
			want: "events[0].start",
		},
		{
			name: "end before start",
			json: `{"schemaVersion": 2, "siteName": "A", "timeZone": "UTC", "siteUrl": "https://example.org",
				"events": [{"title": "E", "start": "2027-01-07T19:00", "end": "2027-01-07T18:00"}]}`,
			want: "after start",
		},
		{
			name: "duplicate event",
			json: `{"schemaVersion": 2, "siteName": "A", "timeZone": "UTC", "siteUrl": "https://example.org",
				"events": [{"title": "E", "start": "2027-01-07T19:00"}, {"title": "F", "start": "2027-01-07T19:00"},
				{"title": "E", "start": "2027-01-07T19:00"}]}`,
			want: "events[2]: same title and start as events[0]",
		},
		{name: "bad news date", json: `{"schemaVersion": 2, "siteName": "A", "news": [{"title": "N", "date": "12/10/2026"}]}`, want: "news[0].date"},
		{name: "photo without alt", json: `{"schemaVersion": 2, "siteName": "A", "photo": {"file": "a.png"}}`, files: onePNG, want: "photo.alt: required"},
		{name: "photo path", json: `{"schemaVersion": 2, "siteName": "A", "photo": {"file": "../content.json", "alt": "x"}}`, want: "plain file name"},
		{name: "photo SVG", json: `{"schemaVersion": 2, "siteName": "A", "photo": {"file": "a.svg", "alt": "x"}}`, want: "plain file name"},
		{name: "photo missing", json: `{"schemaVersion": 2, "siteName": "A", "photo": {"file": "a.png", "alt": "x"}}`, want: "not found"},
		{
			name:  "photo not an image",
			json:  `{"schemaVersion": 2, "siteName": "A", "photo": {"file": "a.png", "alt": "x"}}`,
			files: map[string][]byte{"images/a.png": []byte("<svg/>")},
			want:  "not a readable",
		},
		{
			name:  "photo wrong type",
			json:  `{"schemaVersion": 2, "siteName": "A", "photo": {"file": "a.jpg", "alt": "x"}}`,
			files: map[string][]byte{"images/a.jpg": pngBytes(t, 1, 1)},
			want:  "png image",
		},
		{
			name:  "photo too large",
			json:  `{"schemaVersion": 2, "siteName": "A", "photo": {"file": "a.png", "alt": "x"}}`,
			files: map[string][]byte{"images/a.png": make([]byte, maxPhotoBytes+1)},
			want:  "larger than",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(writeContent(t, tc.json, tc.files))
			if err == nil {
				t.Fatalf("Load() error = nil, want an error mentioning %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Load() error = %q, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestLoadTooLarge(t *testing.T) {
	big := `{"schemaVersion": 2, "siteName": "A", "description": "` + strings.Repeat("a", maxContentBytes) + `"}`
	_, err := Load(writeContent(t, big, nil))
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("Load() error = %v, want a size error", err)
	}
}

// TestPhotoSymlinkOutside checks that a photo that's a symlink pointing outside the
// content folder isn't read.
func TestPhotoSymlinkOutside(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(outside, pngBytes(t, 1, 1), 0o644); err != nil {
		t.Fatal(err)
	}
	root := writeContent(t, `{"schemaVersion": 2, "siteName": "A", "photo": {"file": "a.png", "alt": "x"}}`,
		map[string][]byte{"images/.keep": nil})
	if err := os.Symlink(outside, filepath.Join(root.Name(), "images", "a.png")); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "can't be opened") {
		t.Errorf("Load() error = %v, want \"can't be opened\" for a symlink leaving the folder", err)
	}
}

// TestLoadUnreadable checks that a file the renderer isn't allowed to read is reported
// as unreadable, not as missing: the renderer runs as its own user.
func TestLoadUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read any file") // the test containers run as an ordinary user
	}
	root := writeContent(t, `{"schemaVersion": 2, "siteName": "A"}`, nil)
	if err := os.Chmod(filepath.Join(root.Name(), "content.json"), 0o200); err != nil {
		t.Fatal(err)
	}
	_, err := Load(root)
	if err == nil || !strings.Contains(err.Error(), "make it readable") {
		t.Errorf("Load() error = %v, want one saying to make the file readable", err)
	}
}

// TestCheckReportsAll checks that several problems are reported together, so they
// can be fixed in one pass.
func TestCheckReportsAll(t *testing.T) {
	c := Content{SchemaVersion: 1, Site: Site{Tagline: " x", Social: Social{Facebook: "http://x"}}}
	err := c.Check()
	for _, want := range []string{"siteName", "tagline", "social.facebook"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Check() error = %v, want it to mention %s", err, want)
		}
	}
}

// FuzzParse feeds Parse many generated inputs. Plain `go test` runs only the seed
// inputs below; `go test -fuzz=FuzzParse` keeps generating new ones. Whatever the
// input, Parse must not crash, and anything it accepts must meet the rules the page
// relies on.
func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"schemaVersion": 2, "siteName": "A"}`))
	f.Add([]byte(`{"schemaVersion": 2, "siteName": "A", "social": {"facebook": "https://x.org/"}}`))
	f.Add([]byte(`{"schemaVersion": 2, "siteName": "A", "timeZone": "UTC", "siteUrl": "https://x.org",
		"events": [{"title": "E", "start": "2027-01-07T19:00"}]}`))
	f.Add([]byte(`{"schemaVersion": 2, "siteName": "<script>", "siteUrl": "javascript:x"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		c, err := Parse(data)
		if err != nil {
			return
		}
		var k checker
		if k.text("siteName", c.SiteName, maxShortText, required); k.err() != nil {
			t.Errorf("Parse(%q) accepted siteName %q", data, c.SiteName)
		}
		for _, u := range []string{c.SiteURL, c.Social.Facebook, c.Social.Instagram} {
			if u != "" && !strings.HasPrefix(u, "https://") {
				t.Errorf("Parse(%q) accepted link %q", data, u)
			}
		}
		for _, e := range c.Events {
			if e.StartTime.IsZero() {
				t.Errorf("Parse(%q) accepted an event without a start time", data)
			}
		}

		// Whatever is accepted must also build, and its calendar lines must follow
		// RFC 5545: at most 75 octets, ending in CRLF, with no other line breaks.
		files, err := build(c, renderNow)
		if err != nil {
			t.Fatalf("build() of accepted content %q: %v", data, err)
		}
		for _, line := range strings.SplitAfter(string(files["calendar.ics"]), "\r\n") {
			if line == "" {
				continue
			}
			body, ok := strings.CutSuffix(line, "\r\n")
			if !ok || len(body) > 75 || strings.ContainsAny(body, "\r\n") {
				t.Errorf("calendar.ics from %q has a bad line %q", data, line)
			}
		}
	})
}
