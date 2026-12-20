package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// renderNow is the moment the tests pretend to build the site.
var renderNow = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

const fullJSON = `{
	"schemaVersion": 3,
	"siteName": "Maple Hill Neighborhood",
	"organizationName": "Maple Hill Neighborhood Association",
	"tagline": "Good neighbors, one block at a time",
	"description": "News and events for Maple Hill.",
	"intro": "First paragraph.",
	"siteUrl": "https://example.org",
	"timeZone": "America/New_York",
	"photo": {"file": "hero.png", "alt": "A street", "caption": "Our street",
		"credit": {"text": "Photo: someone", "url": "https://example.org/photo"}},
	"events": [
		{"title": "Meeting", "start": "2027-01-07T19:00", "end": "2027-01-07T20:30", "location": "Library"},
		{"title": "Cookie swap", "start": "2026-12-19T14:00", "end": "2026-12-19T16:00"},
		{"title": "Last year's party", "start": "2025-12-19T14:00"}
	],
	"news": [
		{"published": "2026-12-02T15:00:00Z", "title": "Older news"},
		{"published": "2026-12-10T15:00:00Z", "updated": "2026-12-12T15:00:00Z", "title": "Newer news", "text": "Details."},
		{"published": "2026-12-10T15:00:00Z", "title": "Same-day news"}
	],
	"links": [{"url": "https://www.instagram.com/", "text": "Instagram"}, {"url": "https://example.org/list", "text": "Our newsletter"}]
}`

func TestRenderFull(t *testing.T) {
	dir := renderSite(t, fullJSON, map[string][]byte{"images/hero.png": pngBytes(t, 4, 3)})
	for _, name := range []string{"index.html", "404.html", "error.html", "calendar.ics",
		"style.css", "robots.txt", "favicon.svg", "apple-touch-icon.png", "images/hero.png"} {
		if !exists(dir, name) {
			t.Errorf("output is missing %s", name)
		}
	}
	index := readOut(t, dir, "index.html")
	mustContain(t, "index.html", index,
		"<h1>Maple Hill Neighborhood</h1>",
		`<meta name="description" content="News and events for Maple Hill.">`,
		`<img src="/images/hero.png" width="4" height="3" alt="A street">`,
		"<figcaption>Our street</figcaption>",
		`<a href="/#events">Events</a>`,
		`<a href="/#news">News</a>`,
		`<a href="/" aria-current="page">Home</a>`,
		"Saturday, 2–4 PM",
		// The year shows only for events that aren't in the current year.
		`<span>Dec</span> 19</time>`,
		`<span>Jan</span> 7 <span class="year">2027</span></time>`,
		"Thursday, 7–8:30 PM · Library",
		`<a href="/calendar.ics">`,
		`<time datetime="2026-12-10">December 10, 2026</time> · Updated <time datetime="2026-12-12">December 12, 2026</time>`,
		`<time datetime="2026-12-02">December 2, 2026</time></p>`, // never published again: no "Updated"
		`<ul class="footer-links" aria-label="Links">`,
		`<a href="https://www.instagram.com/">Instagram</a>`,
		`<a href="https://example.org/list">Our newsletter</a>`,
		`<a href="https://example.org/photo">Photo: someone</a>`,
		"Maple Hill Neighborhood Association",
	)
	mustNotContain(t, "index.html", index, "Last year") // past events aren't shown
	if !before(index, "Cookie swap", "Meeting") {
		t.Error("events aren't soonest first")
	}
	if !before(index, "Newer news", "Older news") {
		t.Error("news isn't newest first")
	}

	notFound := readOut(t, dir, "404.html")
	mustContain(t, "404.html", notFound, "<title>Page not found · Maple Hill Neighborhood</title>",
		"<h1>Page not found</h1>")
	mustNotContain(t, "404.html", notFound, "aria-current", "Photo: someone") // the credit goes with the photo
}

// TestRenderPhotoUppercase checks that a photo named the way phones name them, such as
// IMG_1.PNG, is accepted, and that the site gets it with a lowercase extension.
func TestRenderPhotoUppercase(t *testing.T) {
	dir := renderSite(t, `{"schemaVersion": 3, "siteName": "A", "photo": {"file": "IMG_1.PNG", "alt": "x"}}`,
		map[string][]byte{"images/IMG_1.PNG": pngBytes(t, 4, 3)})
	if !exists(dir, "images/IMG_1.png") {
		t.Error("output is missing images/IMG_1.png")
	}
	mustContain(t, "index.html", readOut(t, dir, "index.html"), `src="/images/IMG_1.png"`)
}

// TestRenderLimits checks that the home page shows at most 10 upcoming events (the
// soonest) and 10 news items (the newest), while the calendar feed has every event.
func TestRenderLimits(t *testing.T) {
	var events, news []string
	for i := 1; i <= 12; i++ {
		events = append(events, fmt.Sprintf(`{"title": "Event %02d", "start": "2027-01-%02dT10:00"}`, i, i))
		news = append(news, fmt.Sprintf(`{"title": "News %02d", "published": "2026-11-%02dT15:00:00Z"}`, i, i))
	}
	dir := renderSite(t, `{"schemaVersion": 3, "siteName": "A", "timeZone": "UTC", "siteUrl": "https://example.org",
		"events": [`+strings.Join(events, ",")+`], "news": [`+strings.Join(news, ",")+`]}`, nil)
	index := readOut(t, dir, "index.html")
	mustContain(t, "index.html", index, "Event 01", "Event 10", "News 12", "News 03")
	mustNotContain(t, "index.html", index, "Event 11", "Event 12", "News 01", "News 02")
	if got := strings.Count(readOut(t, dir, "calendar.ics"), "BEGIN:VEVENT"); got != 12 {
		t.Errorf("calendar.ics has %d events, want all 12", got)
	}
}

// TestRenderMinimal checks that everything optional is left out cleanly.
func TestRenderMinimal(t *testing.T) {
	dir := renderSite(t, `{"schemaVersion": 3, "siteName": "Maple Hill"}`, nil)
	index := readOut(t, dir, "index.html")
	mustContain(t, "index.html", index, "<h1>Maple Hill</h1>", `class="wrap hero no-photo"`)
	mustNotContain(t, "index.html", index, "<img", "<figure", "Upcoming events", "Recent news",
		"calendar.ics", `class="band"`, "footer-links", "/#events", "/#news", "/#about",
		`class="credit"`, `name="description"`, `class="lead"`)
	if exists(dir, "calendar.ics") {
		t.Error("calendar.ics was written without events")
	}
}

// TestRenderOnlyPastEvents checks that the feed still exists for subscribers, but
// the page shows no events section and no link to it.
func TestRenderOnlyPastEvents(t *testing.T) {
	dir := renderSite(t, `{"schemaVersion": 3, "siteName": "A", "timeZone": "UTC", "siteUrl": "https://example.org",
		"events": [{"title": "Old", "start": "2025-01-01T10:00"}]}`, nil)
	mustNotContain(t, "index.html", readOut(t, dir, "index.html"), "Upcoming events", "/calendar.ics")
	mustContain(t, "calendar.ics", readOut(t, dir, "calendar.ics"), "SUMMARY:Old")
}

// TestRenderEscapes checks that content can't add HTML: html/template escapes
// plain fields, and the Markdown converter escapes the longer texts.
func TestRenderEscapes(t *testing.T) {
	dir := renderSite(t, `{"schemaVersion": 3, "siteName": "<script>alert(1)</script>",
		"tagline": "\"><img src=x onerror=alert(1)>", "intro": "Tom & Jerry's"}`, nil)
	index := readOut(t, dir, "index.html")
	mustNotContain(t, "index.html", index, "<script>alert", "<img src=x")
	mustContain(t, "index.html", index, "&lt;script&gt;alert(1)&lt;/script&gt;", "<p>Tom &amp; Jerry's</p>")
}

// TestRenderClearsOutput checks that files from an earlier build are removed.
func TestRenderClearsOutput(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "old", "page.html")
	if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	render(t, `{"schemaVersion": 3, "siteName": "A"}`, nil, dir)
	if exists(dir, "old") {
		t.Error("Render() left a file from an earlier build")
	}
}

// TestCalendarsDiffer: two sites running this app, even with the same event,
// publish calendars that can't be taken for one another. Each says which site it
// belongs to, no ID is shared, and no ID gives the site's address away.
func TestCalendarsDiffer(t *testing.T) {
	uid := regexp.MustCompile(`UID:([^\r]+)`)
	seen := map[string]string{}
	for _, site := range []string{"oak", "maple"} {
		dir := renderSite(t, fmt.Sprintf(`{"schemaVersion": 3, "siteName": "%s", "timeZone": "UTC",
			"siteUrl": "https://%s.example.org", "events": [{"title": "Meeting", "start": "2027-01-07T19:00"}]}`, site, site), nil)
		feed := readOut(t, dir, "calendar.ics")
		mustContain(t, site+"'s calendar.ics", feed,
			"PRODID:-//neighborhood-website//EN\r\n", // the app: the one thing that's the same
			"NAME:"+site+"\r\n", "X-WR-CALNAME:"+site+"\r\n",
			"URL:https://"+site+".example.org/\r\n",
			"SOURCE;VALUE=URI:https://"+site+".example.org/calendar.ics\r\n")
		ids := uid.FindAllStringSubmatch(feed, -1)
		if len(ids) != 2 {
			t.Fatalf("%s's calendar has %d IDs, want one for the calendar and one for the event", site, len(ids))
		}
		for _, m := range ids {
			if other, ok := seen[m[1]]; ok {
				t.Errorf("%s's calendar shares the ID %s with %s's", site, m[1], other)
			}
			seen[m[1]] = site
			if !validCalendarID.MatchString(m[1]) || strings.Contains(m[1], "example") {
				t.Errorf("%s's calendar has the ID %s, want only letters, digits and dashes, with nothing of the site's address", site, m[1])
			}
		}
	}
}

func TestCalendar(t *testing.T) {
	src := []byte(`{"schemaVersion": 3, "siteName": "Hill; Valley, \\ Co",
		"timeZone": "America/New_York", "siteUrl": "https://example.org",
		"events": [{"title": "Meeting: budget", "start": "2027-01-07T19:00", "end": "2027-01-07T20:30",
			"location": "` + strings.Repeat("é", 60) + `"}]}`)
	c, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	ics := string(calendar(c, renderNow))
	mustContain(t, "calendar.ics", ics,
		"BEGIN:VCALENDAR\r\nVERSION:2.0\r\n",
		`X-WR-CALNAME:Hill\; Valley\, \\ Co`+"\r\n",
		"DTSTART:20270108T000000Z\r\n", // 19:00 New York = 00:00 UTC the next day
		"DTEND:20270108T013000Z\r\n",
		"DTSTAMP:20261217T120000Z\r\n",
		"SUMMARY:Meeting: budget\r\n", // a colon isn't escaped
		"URL:https://example.org/\r\n", "SOURCE;VALUE=URI:https://example.org/calendar.ics\r\n",
	)
	if !strings.HasSuffix(ics, "END:VCALENDAR\r\n") {
		t.Error("calendar.ics doesn't end with END:VCALENDAR and CRLF")
	}
	for _, l := range strings.Split(strings.TrimSuffix(ics, "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Errorf("line longer than 75 octets: %q", l)
		}
		if !utf8.ValidString(l) {
			t.Errorf("a fold split a character: %q", l)
		}
		if strings.Contains(l, "\n") {
			t.Errorf("line ending without CR: %q", l)
		}
	}
	// The same event gets the same ID on every build: read the content again.
	again, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := again.Events[0].ID, c.Events[0].ID; got != want || len(got) != 32 {
		t.Errorf("the event's ID on a second build = %q, want %q (32 characters)", got, want)
	}
}

func TestEventMeta(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	at := func(s string) time.Time {
		tm, err := time.ParseInLocation(localTimeLayout, s, ny)
		if err != nil {
			t.Fatal(err)
		}
		return tm
	}
	cases := []struct {
		name string
		e    Event
		want string
	}{
		{name: "no end", e: Event{StartTime: at("2027-01-23T10:00")}, want: "Saturday, 10 AM"},
		{name: "same half of day", e: Event{StartTime: at("2026-12-19T14:00"), EndTime: at("2026-12-19T16:00")}, want: "Saturday, 2–4 PM"},
		{name: "minutes", e: Event{StartTime: at("2027-01-07T19:00"), EndTime: at("2027-01-07T20:30"), Location: "Library"},
			want: "Thursday, 7–8:30 PM · Library"},
		{name: "across noon", e: Event{StartTime: at("2027-01-23T11:00"), EndTime: at("2027-01-23T13:00")}, want: "Saturday, 11 AM–1 PM"},
		{name: "next day", e: Event{StartTime: at("2027-01-23T22:00"), EndTime: at("2027-01-24T01:00")},
			want: "Saturday, 10 PM to Sunday, 1 AM"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := eventMeta(tc.e); got != tc.want {
				t.Errorf("eventMeta() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestWriteFilesReplaces: writing the site again replaces what changed and removes
// what's no longer part of it, leaving no half-written files behind.
func TestWriteFilesReplaces(t *testing.T) {
	dir := t.TempDir()
	out, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	first := map[string][]byte{"index.html": []byte("one"), "images/a.png": []byte("a"), "old/deep/x.txt": []byte("x")}
	second := map[string][]byte{"index.html": []byte("two"), "images/b.png": []byte("b")}
	for _, files := range []map[string][]byte{first, second} {
		if err := writeFiles(out, files); err != nil {
			t.Fatalf("writeFiles() error = %v", err)
		}
	}
	var got []string
	err = filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			data, _ := os.ReadFile(name) //nolint:gosec // a file in the test's own folder
			got = append(got, filepath.ToSlash(strings.TrimPrefix(name, dir+"/"))+"="+string(data))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"images/b.png=b", "index.html=two"}; !slices.Equal(got, want) {
		t.Errorf("after the second write the folder holds %v, want %v", got, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "old")); err == nil {
		t.Error("an emptied folder from the first write is still there")
	}

	// The lock keeps a second writer out until the first is done.
	unlock, err := lockOutput(out)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		if second, err := lockOutput(out); err == nil {
			second()
		}
		close(done)
	}()
	select {
	case <-done:
		t.Error("a second writer got the lock while the first held it")
	case <-time.After(50 * time.Millisecond):
	}
	unlock()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("the second writer never got the lock after the first let go")
	}
}
