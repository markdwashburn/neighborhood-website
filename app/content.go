package main

// The site's content: what content.json may contain, and the checks it must pass.
// Everything here is treated as untrusted data, even though trusted people write it,
// both when it's read from a content folder and when it comes back out of the database.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // lets image.DecodeConfig read JPEG headers
	_ "image/png"  // and PNG headers
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
)

// SchemaVersion is the content format this program reads. Change it only when an
// existing content.json would no longer work, and say in CHANGELOG.md what to change.
const SchemaVersion = 2

// Limits on size, length and count.
const (
	maxContentBytes = 1 << 20 // content.json: 1 MiB
	maxPhotoBytes   = 2 << 20 // a photo: 2 MiB
	maxShortText    = 150     // names, titles, alt text (in characters)
	maxLongText     = 2000    // descriptions and captions
	maxMarkdown     = 10000   // texts with formatting: the introduction, a news item's text
	maxURL          = 2000
	maxItems        = 100 // events, news items
)

// Content is the whole of content.json. Only schemaVersion and siteName are required;
// every other field may be left out, and the page then leaves out what depends on it.
type Content struct {
	SchemaVersion int     `json:"schemaVersion"`
	Site                  // the fields below are written at the top level of content.json
	Events        []Event `json:"events,omitempty"`
	News          []News  `json:"news,omitempty"`
}

// Site is the site's general text and settings: everything that isn't an event or a
// news item. The database keeps it as one item.
type Site struct {
	SiteName         string `json:"siteName"`
	OrganizationName string `json:"organizationName,omitempty"`
	Tagline          string `json:"tagline,omitempty"`
	Description      string `json:"description,omitempty"`
	Intro            string `json:"intro,omitempty"` // Markdown
	SiteURL          string `json:"siteUrl,omitempty"`
	TimeZone         string `json:"timeZone,omitempty"`
	Photo            *Photo `json:"photo,omitempty"`
	Social           Social `json:"social,omitzero"`
}

// Photo is the page's one photo. Alt text is required whenever there's a photo.
type Photo struct {
	File    string  `json:"file,omitempty"`
	Alt     string  `json:"alt,omitempty"`
	Caption string  `json:"caption,omitempty"`
	Credit  *Credit `json:"credit,omitempty"`

	// Filled in by ReadFile.
	Width  int    `json:"-"`
	Height int    `json:"-"`
	Data   []byte `json:"-"`
}

// Credit names who made the photo, with an optional link to its source.
type Credit struct {
	Text string `json:"text,omitempty"`
	URL  string `json:"url,omitempty"`
}

// Event is one entry in the events list and the calendar feed.
type Event struct {
	Title    string `json:"title,omitempty"`
	Start    string `json:"start,omitempty"` // local time, such as 2027-01-07T19:00
	End      string `json:"end,omitempty"`
	Location string `json:"location,omitempty"`

	// Filled in by Check.
	StartTime time.Time `json:"-"`
	EndTime   time.Time `json:"-"` // zero when there's no end
}

// ends returns when an event is over: its end, or its start if it has no end.
func (e Event) ends() time.Time {
	if e.EndTime.IsZero() {
		return e.StartTime
	}
	return e.EndTime
}

// News is one news item.
type News struct {
	Date    string `json:"date,omitempty"` // such as 2026-12-10
	Title   string `json:"title,omitempty"`
	Summary string `json:"summary,omitempty"` // Markdown

	// Filled in by Check.
	DateTime time.Time `json:"-"`
}

// Social holds links to the neighborhood's social media pages.
type Social struct {
	Facebook  string `json:"facebook,omitempty"`
	Instagram string `json:"instagram,omitempty"`
}

// A photo file name: letters, digits, dots, dashes and underscores, ending in a
// supported type, in either case (phones name photos IMG_1234.JPG). No folders, so it
// can only name a file in images/.
var photoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.(?i:jpg|jpeg|png)$`)

// Load reads content.json and the photo from the content folder and checks them.
func Load(dir *os.Root) (*Content, error) {
	data, err := readLimited(dir, "content.json", maxContentBytes)
	if err != nil {
		return nil, fmt.Errorf("content.json: %w", err)
	}
	c, err := Parse(data)
	if err != nil {
		return nil, err
	}
	if c.Photo != nil {
		if err := c.Photo.ReadFile(dir); err != nil {
			return nil, fmt.Errorf("content.json: photo.file: %w", err)
		}
	}
	return c, nil
}

// Parse decodes content.json's text and runs Check. It rejects unknown fields and
// anything after the JSON value. It doesn't read any files; Load does that.
func Parse(data []byte) (*Content, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var c Content
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("content.json: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("content.json: extra data after the closing brace")
	}
	if err := c.Check(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Check checks every field and reports all problems at once, each named by its
// field. It also fills in the event and news times.
func (c *Content) Check() error {
	var k checker
	if c.SchemaVersion != SchemaVersion {
		k.fail("schemaVersion", fmt.Sprintf(
			"is %d, but this version of the app reads %d; see CHANGELOG.md for what to change",
			c.SchemaVersion, SchemaVersion))
	}
	site := &c.Site
	zone := site.check(&k)
	c.checkEvents(&k, zone)
	c.checkNews(&k)
	return k.err()
}

// check checks the site's general text and settings. It returns the site's time
// zone, or nil if it's missing or wrong.
func (s *Site) check(k *checker) *time.Location {
	k.text("siteName", s.SiteName, maxShortText, required)
	k.text("organizationName", s.OrganizationName, maxShortText, optional)
	k.text("tagline", s.Tagline, maxShortText, optional)
	k.text("description", s.Description, maxLongText, optional)
	k.markdown("intro", s.Intro, maxMarkdown)
	k.link("siteUrl", s.SiteURL)
	k.link("social.facebook", s.Social.Facebook)
	k.link("social.instagram", s.Social.Instagram)
	zone := k.timeZone("timeZone", s.TimeZone)
	if s.Photo != nil {
		s.Photo.check(k)
	}
	return zone
}

func (p *Photo) check(k *checker) {
	if !photoName.MatchString(p.File) {
		k.fail("photo.file", "must be a plain file name in images/ ending in .jpg, .jpeg or .png")
	}
	k.text("photo.alt", p.Alt, maxShortText, required) // screen readers need it
	k.text("photo.caption", p.Caption, maxLongText, optional)
	if p.Credit != nil {
		k.text("photo.credit.text", p.Credit.Text, maxShortText, required)
		k.link("photo.credit.url", p.Credit.URL)
	}
}

// check checks one event and reads its times in zone, the site's time zone
// (nil when the site has none: the times then can't be read).
func (e *Event) check(k *checker, zone *time.Location) {
	k.text("title", e.Title, maxShortText, required)
	k.text("location", e.Location, maxShortText, optional)
	if zone == nil {
		return
	}
	e.StartTime = k.localTime("start", e.Start, zone, required)
	e.EndTime = k.localTime("end", e.End, zone, optional)
	if !e.StartTime.IsZero() && !e.EndTime.IsZero() && !e.EndTime.After(e.StartTime) {
		k.fail("end", "must be after start")
	}
}

// check checks one news item and reads its date.
func (n *News) check(k *checker) {
	k.text("title", n.Title, maxShortText, required)
	k.markdown("summary", n.Summary, maxMarkdown)
	n.DateTime = k.date("date", n.Date)
}

// checkEvents checks the events and reads their times in zone, the site's time zone.
func (c *Content) checkEvents(k *checker, zone *time.Location) {
	if len(c.Events) == 0 {
		return
	}
	if c.TimeZone == "" {
		k.fail("timeZone", "required when there are events")
	}
	if c.SiteURL == "" {
		k.fail("siteUrl", "required when there are events (it makes each calendar entry's ID unique)")
	}
	k.count("events", len(c.Events))
	seen := map[string]int{} // each event's calendar ID, and where it first appeared
	all := k.where
	for i := range c.Events {
		e := &c.Events[i]
		k.where = fmt.Sprintf("%sevents[%d].", all, i)
		e.check(k, zone)
		k.where = all
		// Two events with the same title and start would get the same calendar ID,
		// and calendar apps would show only one of them.
		if !e.StartTime.IsZero() {
			id := eventID(*e)
			if first, ok := seen[id]; ok {
				k.fail(fmt.Sprintf("events[%d]", i), fmt.Sprintf("same title and start as events[%d]", first))
			} else {
				seen[id] = i
			}
		}
	}
}

func (c *Content) checkNews(k *checker) {
	k.count("news", len(c.News))
	all := k.where
	for i := range c.News {
		k.where = fmt.Sprintf("%snews[%d].", all, i)
		c.News[i].check(k)
	}
	k.where = all
}

// ReadFile reads the photo from images/ and checks it: within the size limit, and
// really the JPEG or PNG its name says. It records the photo's size in pixels,
// which the page needs so the layout doesn't jump while the photo loads.
func (p *Photo) ReadFile(dir *os.Root) error {
	name := path.Join(imagesDir, p.File)
	data, err := readLimited(dir, name, maxPhotoBytes)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("%s: not a readable JPEG or PNG image", name)
	}
	ext := strings.TrimPrefix(path.Ext(p.File), ".")
	want := strings.ToLower(ext)
	if want == "jpg" {
		want = "jpeg" // .jpg and .jpeg are both JPEG
	}
	if format != want {
		return fmt.Errorf("%s: the file is a %s image, but its name ends in .%s", name, format, ext)
	}
	// The site gets the photo with a lowercase extension, so its type doesn't depend on
	// how a web server treats .JPG.
	p.File = strings.TrimSuffix(p.File, ext) + strings.ToLower(ext)
	p.Width, p.Height, p.Data = cfg.Width, cfg.Height, data
	return nil
}

// readLimited reads a regular file in dir, refusing files larger than limit bytes.
// It reads at most limit+1 bytes, so a file that grows while it's read can't use up
// memory.
func readLimited(dir *os.Root, name string, limit int64) ([]byte, error) {
	f, err := dir.Open(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, errors.New("not found")
	case errors.Is(err, fs.ErrPermission):
		// The renderer runs as its own user, so the file must be readable by others.
		return nil, errors.New("can't be read: make it readable by other users")
	case err != nil: // such as a link that leads outside the content folder
		return nil, fmt.Errorf("can't be opened: %w", err)
	}
	defer func() { _ = f.Close() }() // read-only: closing can't lose data
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("larger than %g MiB", float64(limit)/(1<<20))
	}
	return data, nil
}
