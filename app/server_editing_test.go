package main

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const editJSON = `{
	"schemaVersion": 2,
	"siteName": "Maple Hill Neighborhood",
	"tagline": "Good neighbors",
	"intro": "First paragraph.",
	"siteUrl": "https://example.org",
	"timeZone": "America/New_York",
	"events": [{"title": "Meeting", "start": "2027-01-07T19:00", "location": "Library"}],
	"news": [{"date": "2026-12-10", "title": "Coat drive", "summary": "Details."}]
}`

// newSignedInEditor returns an editor whose site has content, with a person of
// that role signed in.
func newSignedInEditor(t *testing.T, role Role) *editor {
	t.Helper()
	e := newEditor(t)
	if err := e.st.ReplaceContent(context.Background(), mustParse(t, editJSON), e.now); err != nil {
		t.Fatal(err)
	}
	sam := e.enroll("sam@example.org", role)
	wantStatus(t, "signing in", e.signIn(sam, testPassword, e.code(sam)), http.StatusSeeOther)
	return e
}

var (
	baseOnPage = regexp.MustCompile(`name="base" value="(\d+)"`)
	itemLink   = regexp.MustCompile(`<a href="(/items/\d+)">([^<]+)</a>`)
)

// itemPath finds an item's page by the title the list of content shows.
func (e *editor) itemPath(title string) string {
	e.t.Helper()
	_, page := e.get("/")
	for _, m := range itemLink.FindAllStringSubmatch(page, -1) {
		if m[2] == title {
			return m[1]
		}
	}
	e.t.Fatalf("no item titled %q in the list of content", title)
	return ""
}

// submit loads an item's form and submits it with the fields changed as given.
func (e *editor) submit(path, action string, change url.Values) (*http.Response, string) {
	e.t.Helper()
	_, page := e.get(path)
	m := baseOnPage.FindStringSubmatch(page)
	if m == nil {
		e.t.Fatalf("%s: no form on the page", path)
	}
	form := url.Values{"base": {m[1]}, "action": {action}}
	for _, in := range regexp.MustCompile(`(?s)<(?:input|textarea) id="f-[^"]+" name="([^"]+)"(?: type="[^"]+" value="([^"]*)"|[^>]*>([^<]*)</textarea>)`).FindAllStringSubmatch(page, -1) {
		form.Set(in[1], htmlUnescape(in[2]+in[3]))
	}
	for name, v := range change {
		form[name] = v
	}
	return e.post(path, form)
}

func htmlUnescape(s string) string {
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&#34;", `"`, "&#39;", "'", "&amp;", "&").Replace(s)
}

func (e *editor) site(name string) string {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.outDir, name))
	if err != nil {
		e.t.Fatalf("the site has no %s: %v", name, err)
	}
	return string(data)
}

// TestEditDraftPublishRestore follows the site's general text from a draft to
// the site, and back to its first version through the history.
func TestEditDraftPublishRestore(t *testing.T) {
	e := newSignedInEditor(t, RoleEditor)
	path := e.itemPath("Site name, introduction and links")

	res, _ := e.submit(path, "save", url.Values{"tagline": {"A new tagline"}, "intro": {"Hello **neighbors**.\r\n\r\n## Meetings\r\n\r\n- First Thursday\r\n\r\n| Day | Where |\r\n|---|---|\r\n| Monday | Hall |"}})
	wantStatus(t, "saving a draft", res, http.StatusSeeOther)
	if _, err := os.Stat(filepath.Join(e.outDir, "index.html")); err == nil {
		t.Error("saving a draft wrote the site")
	}
	if to := res.Header.Get("Location"); to != path+"/preview?done=saved" {
		t.Errorf("saving a draft goes to %q, want the item's preview", to)
	}
	_, page := e.get(path)
	mustContain(t, "the item's page", page, "Published, with unpublished changes", "A new tagline", "Preview and publish", "by Sam Example")
	mustNotContain(t, "the item's page", page, `value="publish"`) // publishing is only on the preview, which has no fields
	// The preview shows the saved draft as the site will, and offers to publish it.
	_, page = e.get(path + "/preview")
	mustContain(t, "the preview", page, "A new tagline", "<strong>neighbors</strong>", "<h2>Meetings</h2>", "<th>Day</th>",
		`value="publish">Publish</button>`, "Keep editing")
	mustNotContain(t, "the preview", page, "<textarea", `id="f-`)

	res, _ = e.submit(path, "publish", nil)
	wantStatus(t, "publishing", res, http.StatusSeeOther)
	index := e.site("index.html")
	mustContain(t, "index.html", index, "A new tagline", "<p>Hello <strong>neighbors</strong>.</p>", "<h2>Meetings</h2>", "<li>First Thursday</li>", "Coat drive")

	// Back to the first version: it becomes a draft, then goes on the site.
	_, page = e.get(path + "/history")
	versions := regexp.MustCompile(`name="version" value="(\d+)"`).FindAllStringSubmatch(page, -1)
	if len(versions) != 2 {
		t.Fatalf("history shows %d versions, want 2", len(versions))
	}
	mustContain(t, "history", page, "Published", "from a content folder", "by Sam Example")
	// Formatted text is shown as the site shows it, not as it was typed.
	mustContain(t, "history", page, "<strong>neighbors</strong>", "<h2>Meetings</h2>", "<li>First Thursday</li>", "<th>Day</th>", "<td>Hall</td>")
	base := baseOnPage.FindStringSubmatch(page)[1]
	res, _ = e.post(path+"/history", url.Values{"version": {versions[1][1]}, "base": {"1"}})
	wantStatus(t, "restoring from an out-of-date history page", res, http.StatusConflict)
	res, _ = e.post(path+"/history", url.Values{"version": {versions[1][1]}, "base": {base}})
	wantStatus(t, "restoring", res, http.StatusSeeOther)
	mustContain(t, "index.html before publishing the restored draft", e.site("index.html"), "A new tagline")
	res, _ = e.submit(path, "publish", nil)
	wantStatus(t, "publishing the restored draft", res, http.StatusSeeOther)
	index = e.site("index.html")
	mustContain(t, "index.html", index, "Good neighbors", "<p>First paragraph.</p>")
	mustNotContain(t, "index.html", index, "A new tagline")

	// Importing a content folder drops drafts, so the editor shows what was imported.
	res, _ = e.submit(path, "save", url.Values{"tagline": {"Left as a draft"}})
	wantStatus(t, "saving another draft", res, http.StatusSeeOther)
	if err := e.st.ReplaceContent(context.Background(), mustParse(t, editJSON), e.now); err != nil {
		t.Fatal(err)
	}
	if _, page = e.get(path); strings.Contains(page, "Left as a draft") {
		t.Error("a draft survived an import")
	}

	// What the form can't change is kept: the site's address and time zone.
	c, err := e.st.Content(context.Background())
	if err != nil || c.SiteURL != "https://example.org" || c.TimeZone != "America/New_York" {
		t.Errorf("after editing: site address %q, time zone %q, error %v; want them unchanged", c.SiteURL, c.TimeZone, err)
	}
}

// TestEditRefused: a form with a problem saves nothing and says what's wrong,
// with the person's text still in the form.
func TestEditRefused(t *testing.T) {
	e := newSignedInEditor(t, RoleEditor)
	site, news := e.itemPath("Site name, introduction and links"), e.itemPath("Coat drive")
	tests := []struct {
		name, path string
		change     url.Values
		want       string
	}{
		{"script in the introduction", site, url.Values{"intro": {"Hi <script>alert(1)</script>"}}, "Introduction: HTML isn&#39;t supported"},
		{"unsafe link", news, url.Values{"summary": {"[click](javascript:alert(1))"}}, "Text: links must start with https:// or mailto:"},
		{"no title", news, url.Values{"title": {""}}, "Title: required"},
		{"bad date", news, url.Values{"date": {"tomorrow"}}, "Date: must look like 2026-12-10"},
		{"link that isn't https", site, url.Values{"social.facebook": {"http://www.facebook.com/"}}, "Facebook page: must be a complete address"},
		{"title far too long", news, url.Values{"title": {strings.Repeat("a", 151)}}, "Title: longer than 150 characters"},
	}
	for _, tt := range tests {
		res, page := e.submit(tt.path, "save", tt.change)
		if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(page, tt.want) || !strings.Contains(page, `aria-invalid="true"`) {
			t.Errorf("%s: status %d, want 422 with %q on the page", tt.name, res.StatusCode, tt.want)
		}
		if strings.Contains(page, "<script>alert") {
			t.Errorf("%s: the page shows the submitted HTML unescaped", tt.name)
		}
	}
	items, err := e.st.Items(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Draft != 0 {
			t.Errorf("item %d has a draft after only refused saves", it.ID)
		}
	}
}

// TestEditConflict: a save from a page that's out of date is refused, and the
// text that would have been lost is still on the page.
func TestEditConflict(t *testing.T) {
	e := newSignedInEditor(t, RoleEditor)
	path := e.itemPath("Coat drive")
	_, page := e.get(path)
	stale := baseOnPage.FindStringSubmatch(page)[1]

	res, _ := e.submit(path, "save", url.Values{"title": {"Saved first"}})
	wantStatus(t, "the first save", res, http.StatusSeeOther)
	for _, action := range []string{"save", "publish", "discard", "takedown"} {
		res, page = e.post(path, url.Values{"base": {stale}, "action": {action}, "title": {"Saved second"}, "date": {"2026-12-10"}})
		if res.StatusCode != http.StatusConflict {
			t.Errorf("%s from an out-of-date page: status %d, want 409", action, res.StatusCode)
		}
	}
	// A button that sends no fields shows the item as it's stored now, not an empty form.
	mustContain(t, "the conflict page after a take-down", page, "Someone else changed this", "Saved first")
	// Saving the same out-of-date page again is refused again.
	res, page = e.post(path, url.Values{"base": {stale}, "action": {"save"}, "title": {"Saved second"}, "date": {"2026-12-10"}})
	wantStatus(t, "an out-of-date save", res, http.StatusConflict)
	if again := baseOnPage.FindStringSubmatch(page)[1]; again != stale || !strings.Contains(page, "Saved second") {
		t.Errorf("the conflict page carries version %s, want the out-of-date %s and the typed text, so a second save is refused too", again, stale)
	}
	if _, page = e.get(path); !strings.Contains(page, "Saved first") {
		t.Error("the first save was overwritten")
	}
}

// TestEventLifecycle: a new event is a draft until it's published, a clash with
// another event keeps it off the site, and taking it down removes it again.
func TestEventLifecycle(t *testing.T) {
	e := newSignedInEditor(t, RoleEditor)
	_, page := e.get("/new/event")
	mustContain(t, "the new-event form", page, `type="datetime-local"`, "New event")

	form := url.Values{"action": {"publish"}, "base": {"0"}, "title": {"Meeting"}, "start": {"2027-01-07T19:00"}}
	res, _ := e.post("/new/event", form)
	wantStatus(t, "publishing a new event that was never saved", res, http.StatusBadRequest)
	form.Set("action", "save")
	form.Set("token", "form-1")
	res, _ = e.post("/new/event", form)
	wantStatus(t, "saving a new event", res, http.StatusSeeOther)
	// The same form sent again (after the browser's Back button) saves to the
	// same event; it doesn't add another.
	first := res.Header.Get("Location")
	res, _ = e.post("/new/event", form)
	if again := res.Header.Get("Location"); res.StatusCode != http.StatusSeeOther || again != first {
		t.Errorf("sending the new-event form twice: status %d, goes to %q, want %q again", res.StatusCode, again, first)
	}
	_, list := e.get("/")
	if strings.Count(list, ">Meeting</a>") != 2 || !strings.Contains(list, "Draft") {
		t.Fatal("the new event isn't listed as a draft")
	}
	var path string
	for _, m := range itemLink.FindAllStringSubmatch(list, -1) {
		if m[2] == "Meeting" {
			path = m[1] // the later of the two
		}
	}
	res, page = e.submit(path, "publish", nil)
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(page, "same title and start") {
		t.Fatalf("publishing a second event with the same title and start: status %d, want 422 naming the clash", res.StatusCode)
	}
	// It's still a draft; fix it there, then publish. Fields sent with a publish
	// are ignored: only the saved draft goes on the site.
	res, _ = e.submit(path, "save", url.Values{"title": {"Potluck"}, "end": {"2027-01-07T21:00"}, "location": {"Park"}})
	wantStatus(t, "saving the fixed event", res, http.StatusSeeOther)
	res, _ = e.submit(path, "publish", url.Values{"title": {"Never saved"}})
	wantStatus(t, "publishing the fixed event", res, http.StatusSeeOther)
	mustNotContain(t, "index.html", e.site("index.html"), "Never saved")
	mustContain(t, "index.html", e.site("index.html"), "Potluck", "Meeting", "Park")
	mustContain(t, "calendar.ics", e.site("calendar.ics"), "SUMMARY:Potluck")

	res, _ = e.submit(path, "save", url.Values{"end": {"2027-01-07T18:00"}})
	wantStatus(t, "an end before the start", res, http.StatusUnprocessableEntity)

	res, _ = e.submit(path, "takedown", nil)
	wantStatus(t, "taking it down", res, http.StatusSeeOther)
	mustNotContain(t, "index.html", e.site("index.html"), "Potluck")
	mustNotContain(t, "calendar.ics", e.site("calendar.ics"), "Potluck")
	_, page = e.get(path)
	mustContain(t, "the item after taking it down", page, "Draft")

	res, _ = e.submit(path, "discard", nil)
	if res.StatusCode != http.StatusSeeOther || !strings.HasPrefix(res.Header.Get("Location"), "/?") {
		t.Errorf("discarding: status %d to %q, want a redirect to the list", res.StatusCode, res.Header.Get("Location"))
	}
	res, _ = e.get(path)
	wantStatus(t, "the discarded item", res, http.StatusNotFound)

	// The site's general text can't be taken down.
	res, _ = e.submit(e.itemPath("Site name, introduction and links"), "takedown", nil)
	wantStatus(t, "taking the general text down", res, http.StatusNotFound)
	mustContain(t, "index.html", e.site("index.html"), "Maple Hill Neighborhood")
}

// TestEditingNeedsSignInAndPermission: every content page refuses a visitor who
// isn't signed in, and a person whose role doesn't include the permission.
func TestEditingNeedsSignInAndPermission(t *testing.T) {
	e := newSignedInEditor(t, RoleEditor)
	path := e.itemPath("Coat drive")
	_, page := e.get(path)
	base := baseOnPage.FindStringSubmatch(page)[1]
	form := url.Values{"base": {base}, "action": {"publish"}, "title": {"Changed"}, "date": {"2026-12-10"}}
	pages := []string{"/", path, path + "/preview", path + "/history", "/new/event", "/new/news"}
	posts := []string{path, path + "/history", "/new/news"}

	// A role that may edit but not publish, and one that may do nothing.
	was := rolePermissions[RoleEditor]
	t.Cleanup(func() { rolePermissions[RoleEditor] = was })
	rolePermissions[RoleEditor] = []Permission{PermEditContent}
	for _, action := range []string{"publish", "takedown"} {
		form.Set("action", action)
		res, _ := e.post(path, form)
		wantStatus(t, action+" without the permission to publish", res, http.StatusForbidden)
	}
	if _, page = e.get(path); strings.Contains(page, `value="publish"`) || strings.Contains(page, ">Unpublish<") {
		t.Error("the form offers publishing to someone who may not publish")
	}
	rolePermissions[RoleEditor] = nil
	for _, p := range pages {
		res, _ := e.get(p)
		wantStatus(t, "GET "+p+" without any permission", res, http.StatusForbidden)
	}
	for _, p := range posts {
		res, _ := e.post(p, form)
		wantStatus(t, "POST "+p+" without any permission", res, http.StatusForbidden)
	}
	rolePermissions[RoleEditor] = was

	e.newBrowser() // signed out
	for _, p := range pages {
		res, _ := e.get(p)
		if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
			t.Errorf("GET %s signed out: status %d, want a redirect to /login", p, res.StatusCode)
		}
	}
	for _, p := range posts {
		res, _ := e.post(p, form)
		wantStatus(t, "POST "+p+" signed out", res, http.StatusUnauthorized)
	}
	// A save from an ended session shows the typed text back, and nothing else.
	form.Set("summary", "An hour of <b>writing</b>")
	_, page = e.post(path, form)
	mustContain(t, "the signed-out page", page, "An hour of &lt;b&gt;writing&lt;/b&gt;", "nothing was saved")
	mustNotContain(t, "the signed-out page", page, "Coat drive")
	if _, page := e.get("/login"); strings.Contains(page, "Coat drive") {
		t.Error("the sign-in page shows content")
	}
	c, err := e.st.Content(context.Background())
	if err != nil || c.News[0].Title != "Coat drive" {
		t.Errorf("after only refused requests: news title %q, error %v; want it unchanged", c.News[0].Title, err)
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
