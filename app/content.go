package main

// The site's content: what content.json may contain, and the checks it must pass.
// Everything here is treated as untrusted data, even though trusted people write it,
// both when it's read from a content folder and when it comes back out of the database.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"
)

// SchemaVersion is the content format this program reads. Change it only when an
// existing content.json would no longer work, and say in CHANGELOG.md what to change.
const SchemaVersion = 3

// Limits on size, length and count.
const (
	maxContentBytes = 1 << 20 // content.json: 1 MiB
	maxPhotoBytes   = 2 << 20 // a photo: 2 MiB
	maxShortText    = 150     // names, titles, alt text (in characters)
	maxLongText     = 2000    // descriptions and captions
	maxMarkdown     = 10000   // texts with formatting: the introduction, a news item's text
	maxURL          = 2000
	maxItems        = 100 // events, news items
	maxLinks        = 6   // links at the bottom of each page: what fits on one or two lines of a phone-width footer
)

// Content is the whole of content.json. Only schemaVersion and siteName are required;
// every other field may be left out, and the page then leaves out what depends on it.
type Content struct {
	SchemaVersion int     `json:"schemaVersion"`
	Site                  // the fields below are written at the top level of content.json
	Events        []Event `json:"events,omitempty"`
	News          []News  `json:"news,omitempty"`
}

// Site is the site's details and settings: everything that isn't an event or a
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
	Links            []Link `json:"links,omitempty"` // shown at the bottom of each page
}

// Event is one entry in the events list and the calendar feed.
type Event struct {
	Title    string `json:"title,omitempty"`
	Start    string `json:"start,omitempty"` // local time, such as 2027-01-07T19:00
	End      string `json:"end,omitempty"`
	Location string `json:"location,omitempty"`

	// What calendar apps follow an event by. Nobody types these: the database
	// keeps them beside the event, not in its fields, and export writes them so
	// that an import doesn't make every subscriber's calendar start over.
	ID        string `json:"id,omitempty"`        // its calendar ID; Check makes one for an event without
	Sequence  int    `json:"sequence,omitempty"`  // how many times it was published again
	Published string `json:"published,omitempty"` // when it went on the site, in UTC, such as 2026-12-10T15:04:05Z
	Updated   string `json:"updated,omitempty"`   // when it was last published again since then, if it was

	// Filled in by Check.
	StartTime time.Time `json:"-"`
	EndTime   time.Time `json:"-"` // zero when there's no end
	Changed   time.Time `json:"-"` // when it last changed on the site; zero if that isn't known
}

// ends returns when an event is over: its end, or its start if it has no end.
func (e Event) ends() time.Time {
	if e.EndTime.IsZero() {
		return e.StartTime
	}
	return e.EndTime
}

// typed returns the event with only the fields a person writes: what the
// database keeps as a version.
func (e Event) typed() Event {
	return Event{Title: e.Title, Start: e.Start, End: e.End, Location: e.Location}
}

// News is one news item. Its times aren't typed: publishing sets them. The
// database keeps them beside the item, not in its fields.
type News struct {
	Published string `json:"published,omitempty"` // when it went on the site, in UTC, such as 2026-12-10T15:04:05Z
	Updated   string `json:"updated,omitempty"`   // when it was last published again since then, if it was
	Title     string `json:"title,omitempty"`
	Text      string `json:"text,omitempty"` // Markdown

	// Filled in by Check.
	PublishedTime time.Time `json:"-"`
	UpdatedTime   time.Time `json:"-"` // zero when it wasn't published again
}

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

// typed returns the news item with only the fields a person writes: what the
// database keeps as a version.
func (n News) typed() News { return News{Title: n.Title, Text: n.Text} }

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

// readLimited reads a regular file in dir, refusing files larger than limit bytes.
// It reads at most limit+1 bytes, so a file that grows while it's read can't use up
// memory.
func readLimited(dir *os.Root, name string, limit int64) ([]byte, error) {
	f, err := dir.Open(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, errors.New("not found")
	case errors.Is(err, fs.ErrPermission):
		// The app runs as its own user, so the file must be readable by others.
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
