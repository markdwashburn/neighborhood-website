package main

// The field checks content.json uses. A checker collects every problem it finds,
// so all of them can be reported at once and fixed in one pass.

import (
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Whether a field must be filled in.
const (
	required = true
	optional = false
)

// problem is one thing wrong with the content: which field, and what's wrong.
type problem struct {
	Field string // such as "siteName", or "events[2].start" in a whole content file
	Text  string
}

type checker struct {
	// where is written before each field's name: "events[2]." inside a content
	// file's third event, and nothing for the site's own fields or for one item
	// checked on its own (a form in the editor).
	where    string
	problems []problem
}

// fail records a problem with a field.
func (k *checker) fail(field, text string) {
	k.problems = append(k.problems, problem{k.where + field, text})
}

// contentError is a set of problems with the content itself (a missing title,
// say), as opposed to a fault on our side: whoever wrote the content can fix it.
type contentError struct{ problems []problem }

// Error lists the problems the way a person fixing content.json needs them, one
// to a line.
func (e *contentError) Error() string {
	lines := make([]string, len(e.problems))
	for i, p := range e.problems {
		lines[i] = "content.json: " + p.Field + ": " + p.Text
	}
	return strings.Join(lines, "\n")
}

// markdown checks a longer text that may use the allowed Markdown formatting
// (markdown.go): valid characters, no control characters other than line breaks,
// at most limit characters.
func (k *checker) markdown(field, value string, limit int) {
	switch {
	case value == "":
	case !utf8.ValidString(value) || strings.ContainsRune(value, utf8.RuneError):
		k.fail(field, "contains invalid characters")
	case utf8.RuneCountInString(value) > limit:
		k.fail(field, fmt.Sprintf("longer than %d characters", limit))
	case strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) >= 0:
		k.fail(field, "contains a control character (such as a tab)")
	case strings.TrimSpace(value) != value:
		k.fail(field, "starts or ends with spaces or empty lines")
	default:
		if _, err := parseMarkdown([]byte(value)); err != nil {
			k.fail(field, err.Error())
		}
	}
}

// summary lists the problems in one line, for a message in the editor.
func (e *contentError) summary() string {
	parts := make([]string, len(e.problems))
	for i, p := range e.problems {
		parts[i] = p.Field + ": " + p.Text
	}
	return strings.Join(parts, "; ")
}

// err returns all the problems found, or nil if there were none.
func (k *checker) err() error {
	if len(k.problems) == 0 {
		return nil
	}
	return &contentError{k.problems}
}

// text checks a piece of plain text: valid characters, no control characters
// (such as tabs or line breaks), no spaces at either end, at most limit characters.
func (k *checker) text(field, value string, limit int, need bool) {
	switch {
	case value == "":
		if need {
			k.fail(field, "required")
		}
	case !utf8.ValidString(value) || strings.ContainsRune(value, utf8.RuneError):
		k.fail(field, "contains invalid characters")
	case utf8.RuneCountInString(value) > limit:
		k.fail(field, fmt.Sprintf("longer than %d characters", limit))
	case strings.IndexFunc(value, unicode.IsControl) >= 0:
		k.fail(field, "contains a control character (such as a tab or line break)")
	case strings.TrimSpace(value) != value:
		k.fail(field, "starts or ends with spaces")
	}
}

// link checks an optional link. Only complete https addresses are allowed: no
// javascript:, no http:, no relative paths, no user names or passwords.
func (k *checker) link(field, value string) {
	if value == "" {
		return
	}
	before := len(k.problems)
	k.text(field, value, maxURL, optional)
	if len(k.problems) > before {
		return
	}
	u, err := url.Parse(value)
	if err != nil || !strings.HasPrefix(value, "https://") || u.Hostname() == "" || u.User != nil {
		k.fail(field, "must be a complete address starting with https://")
	}
}

// count checks that a list isn't too long.
func (k *checker) count(field string, n int) {
	if n > maxItems {
		k.fail(field, fmt.Sprintf("more than %d items", maxItems))
	}
}

// timeZone checks an optional time zone name, such as America/New_York, and
// returns it, or nil if it's missing or wrong.
func (k *checker) timeZone(field, name string) *time.Location {
	if name == "" {
		return nil
	}
	// Names like EST are ambiguous, and Local means the server's own zone.
	if name != "UTC" && !strings.Contains(name, "/") {
		k.fail(field, "must be a time zone name such as America/New_York")
		return nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		k.fail(field, "unknown time zone")
		return nil
	}
	return loc
}

// The formats people write dates and times in. Go writes layouts using its
// reference time, Mon Jan 2 15:04:05 2006.
const (
	localTimeLayout = "2006-01-02T15:04"
	dateLayout      = "2006-01-02"
)

// localTime checks a local date and time, such as 2027-01-07T19:00, read in the
// given time zone. It returns the zero time if the value is missing or wrong.
func (k *checker) localTime(field, value string, loc *time.Location, need bool) time.Time {
	return k.parseTime(field, value, localTimeLayout, "2027-01-07T19:00", loc, need)
}

// utcTime checks a moment written in UTC, such as 2026-12-10T15:04:05Z. It returns
// the zero time if the value is missing or wrong.
func (k *checker) utcTime(field, value string, need bool) time.Time {
	return k.parseTime(field, value, timeFormat, "2026-12-10T15:04:05Z", time.UTC, need)
}

// publishTimes checks and reads when an item went on the site and when it was
// last published again, if it was: that can't be the earlier of the two.
func (k *checker) publishTimes(published, updated string, need bool) (publishedAt, updatedAt time.Time) {
	publishedAt = k.utcTime("published", published, need)
	updatedAt = k.utcTime("updated", updated, optional)
	if !updatedAt.IsZero() && updatedAt.Before(publishedAt) {
		k.fail("updated", "must not be before published")
	}
	return publishedAt, updatedAt
}

func (k *checker) parseTime(field, value, layout, example string, loc *time.Location, need bool) time.Time {
	if value == "" {
		if need {
			k.fail(field, "required")
		}
		return time.Time{}
	}
	t, err := time.ParseInLocation(layout, value, loc)
	if err != nil {
		k.fail(field, "must look like "+example)
		return time.Time{}
	}
	return t
}
