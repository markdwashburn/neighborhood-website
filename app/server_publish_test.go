package main

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestNewsDates: nobody types a news item's dates. Going on the site sets its
// date, and every later publish its "Updated" date; saving a draft sets neither.
// An item that's unpublished and published again is new on the site.
func TestNewsDates(t *testing.T) {
	e := newEditor(t)
	if err := e.st.ReplaceContent(context.Background(), mustParse(t, editJSON), e.now); err != nil {
		t.Fatal(err)
	}
	sam := e.enroll("sam@example.org", RoleEditor)
	// later moves the clock on by some days and signs in again: no session lasts that long.
	later := func(days int) {
		t.Helper()
		e.now = e.now.Add(time.Duration(days) * 24 * time.Hour)
		wantStatus(t, "signing in", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)
	}
	later(0)
	_, page := e.get("/new/news")
	mustNotContain(t, "the new-news form", page, `type="date"`, `name="date"`)

	res, _ := e.post("/new/news", url.Values{"action": {"save"}, "base": {"0"}, "title": {"Street fair"}})
	wantStatus(t, "saving a news item", res, http.StatusSeeOther)
	path := e.itemPath("Street fair")
	_, page = e.get(path + "/preview")
	mustContain(t, "the first preview", page, "Date on the site", "December 18, 2026, if you publish today")
	mustNotContain(t, "the first preview", page, "Updated")

	// Published a day after it was written: the date is the day it went on the site.
	later(1)
	res, _ = e.submit(path, "publish", nil)
	wantStatus(t, "publishing", res, http.StatusSeeOther)
	mustContain(t, "index.html", e.site("index.html"), `<time datetime="2026-12-19">December 19, 2026</time></p>`)
	if !before(e.site("index.html"), "Street fair", "Coat drive") {
		t.Error("the newer news item isn't listed first")
	}

	// A later draft changes nothing on the site; publishing it adds "Updated",
	// even on the same day, and leaves the first date alone.
	res, _ = e.submit(path, "save", url.Values{"text": {"Now with **music**."}})
	wantStatus(t, "saving a change", res, http.StatusSeeOther)
	mustNotContain(t, "index.html after a draft", e.site("index.html"), "Updated")
	_, page = e.get(path + "/preview")
	mustContain(t, "the second preview", page, "December 19, 2026 · Updated December 19, 2026, if you publish today")
	res, _ = e.submit(path, "publish", nil)
	wantStatus(t, "publishing the change", res, http.StatusSeeOther)
	mustContain(t, "index.html", e.site("index.html"),
		`<time datetime="2026-12-19">December 19, 2026</time> · Updated <time datetime="2026-12-19">December 19, 2026</time>`)

	// Unpublished and published again days later: it's new on the site, with
	// that day's date and no "Updated".
	res, _ = e.submit(path, "unpublish", nil)
	wantStatus(t, "unpublishing", res, http.StatusSeeOther)
	later(3)
	_, page = e.get(path + "/preview")
	mustContain(t, "the preview of an unpublished item", page, "December 22, 2026, if you publish today")
	mustNotContain(t, "the preview of an unpublished item", page, "Updated")
	res, _ = e.submit(path, "publish", nil)
	wantStatus(t, "publishing again", res, http.StatusSeeOther)
	mustContain(t, "index.html", e.site("index.html"), `<time datetime="2026-12-22">December 22, 2026</time></p>`)
	mustNotContain(t, "index.html", e.site("index.html"), "December 19", "Updated")

	// A change after that is an update again.
	later(1)
	res, _ = e.submit(path, "save", url.Values{"text": {"Now with **music** and food."}})
	wantStatus(t, "saving a later change", res, http.StatusSeeOther)
	res, _ = e.submit(path, "publish", nil)
	wantStatus(t, "publishing the later change", res, http.StatusSeeOther)
	mustContain(t, "index.html", e.site("index.html"),
		`<time datetime="2026-12-22">December 22, 2026</time> · Updated <time datetime="2026-12-23">December 23, 2026</time>`)
	_, page = e.get(path + "/preview")
	mustContain(t, "the preview of what's published", page, "December 22, 2026 · Updated December 23, 2026")
	mustNotContain(t, "the preview of what's published", page, "if you publish today")

	// Imported news keeps the date in its file.
	mustContain(t, "index.html", e.site("index.html"), `<time datetime="2026-12-10">December 10, 2026</time></p>`)
	c, err := e.st.Content(context.Background())
	if err != nil || len(c.News) != 2 || c.News[1].Published != "2026-12-22T12:00:00Z" || c.News[1].Updated != "2026-12-23T12:00:00Z" {
		t.Errorf("the content to export has news %+v (error %v), want the street fair's two times", c.News, err)
	}
}

// TestEventCalendarIdentity: to a calendar app, an event stays the same event
// through changes of title and time and through being unpublished: its ID
// never changes, and its sequence number goes up with every publish.
func TestEventCalendarIdentity(t *testing.T) {
	e := newSignedInEditor(t, RoleEditor)
	res, _ := e.post("/new/event", url.Values{"action": {"save"}, "base": {"0"}, "title": {"Potluck"}, "start": {"2027-02-01T18:00"}})
	wantStatus(t, "saving a new event", res, http.StatusSeeOther)
	path := e.itemPath("Potluck")
	entry := regexp.MustCompile(`(?s)BEGIN:VEVENT\r\nUID:([^\r]+)\r\nDTSTAMP:([^\r]+)\r\nLAST-MODIFIED:([^\r]+)\r\nSEQUENCE:(\d+)\r\nDTSTART:[^\r]+\r\nSUMMARY:(Potluck|Picnic)\r\n`)
	// published publishes the event's draft and returns its calendar entry's
	// ID, time stamp and sequence number.
	published := func(what string) (id, stamp, sequence string) {
		t.Helper()
		res, _ := e.submit(path, "publish", nil)
		wantStatus(t, what, res, http.StatusSeeOther)
		m := entry.FindStringSubmatch(e.site("calendar.ics"))
		if m == nil || m[2] != m[3] {
			t.Fatalf("%s: calendar.ics has no entry for the event with matching time stamps:\n%s", what, e.site("calendar.ics"))
		}
		return m[1], m[2], m[4]
	}
	id, stamp, sequence := published("publishing")
	if !uuid4.MatchString(id) {
		t.Errorf("a new event's calendar ID is %q, want a random UUID with nothing of the site in it", id)
	}
	if sequence != "0" || stamp != "20261218T120000Z" {
		t.Errorf("a new event has sequence %s and time stamp %s, want 0 and the time it was published", sequence, stamp)
	}

	e.now = e.now.Add(time.Hour)
	res, _ = e.submit(path, "save", url.Values{"title": {"Picnic"}, "start": {"2027-02-02T12:00"}})
	wantStatus(t, "saving a new title and start", res, http.StatusSeeOther)
	if again, stamp, sequence := published("publishing the change"); again != id || sequence != "1" || stamp != "20261218T130000Z" {
		t.Errorf("after a change: ID %s, sequence %s, time stamp %s; want the same ID %s, 1, and the time of the change", again, sequence, stamp, id)
	}

	res, _ = e.submit(path, "unpublish", nil)
	wantStatus(t, "unpublishing", res, http.StatusSeeOther)
	mustNotContain(t, "calendar.ics", e.site("calendar.ics"), "Picnic")
	if again, _, sequence := published("publishing again"); again != id || sequence != "2" {
		t.Errorf("after unpublishing and publishing again: ID %s, sequence %s; want the same ID %s and 2", again, sequence, id)
	}

	// An export that's imported again changes none of it.
	c, err := e.st.Content(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.ReplaceContent(context.Background(), c, e.now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	c, err = e.st.Content(context.Background())
	if err != nil || len(c.Events) != 2 || c.Events[1].ID != id || c.Events[1].Sequence != 2 || c.Events[1].Published != "2026-12-18T13:00:00Z" {
		t.Errorf("after an export and import: events %+v (error %v), want the picnic's ID, sequence and time unchanged", c.Events, err)
	}
}

// TestPublishWhenSiteCantBeWritten: if the pages can't be written after a
// publish, the person is told the change is saved, and the list of content says
// the site is out of date until a publish writes its pages.
func TestPublishWhenSiteCantBeWritten(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the administrator can write to a read-only folder")
	}
	e := newSignedInEditor(t, RoleEditor)
	path := e.itemPath("Coat drive")
	res, _ := e.submit(path, "save", url.Values{"title": {"Glove drive"}})
	wantStatus(t, "saving the draft", res, http.StatusSeeOther)
	if err := os.Chmod(e.outDir, 0o500); err != nil {
		t.Fatal(err)
	}
	res, page := e.submit(path, "publish", nil)
	if err := os.Chmod(e.outDir, 0o700); err != nil { //nolint:gosec // the test's own folder
		t.Fatal(err)
	}
	wantStatus(t, "a publish with a read-only output folder", res, http.StatusInternalServerError)
	mustContain(t, "the page after it", page, "Your change is saved")

	// The list of content says the site is out of date until a publish works.
	_, page = e.get("/")
	mustContain(t, "the list while the site is behind", page, "The site is out of date")
	res, _ = e.submit(path, "save", url.Values{"title": {"Mitten drive"}})
	wantStatus(t, "saving another draft", res, http.StatusSeeOther)
	res, _ = e.submit(path, "publish", nil)
	wantStatus(t, "publishing once the folder is writable", res, http.StatusSeeOther)
	if !strings.Contains(e.site("index.html"), "Mitten drive") {
		t.Error("the later publish didn't write the site's pages")
	}
	_, page = e.get("/")
	mustNotContain(t, "the list once the site is up to date", page, "The site is out of date")
}
