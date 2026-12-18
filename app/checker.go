package main

// The field checks content.json uses. A checker collects every problem it finds,
// so all of them can be reported at once and fixed in one pass.

import (
	"errors"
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

type checker struct {
	errs []error
}

// fail records a problem with a field.
func (k *checker) fail(field, problem string) {
	k.errs = append(k.errs, fmt.Errorf("content.json: %s: %s", field, problem))
}

// err returns all the problems found, or nil if there were none.
func (k *checker) err() error {
	return errors.Join(k.errs...)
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
	before := len(k.errs)
	k.text(field, value, maxURL, optional)
	if len(k.errs) > before {
		return
	}
	u, err := url.Parse(value)
	if err != nil || !strings.HasPrefix(value, "https://") || u.Host == "" || u.User != nil {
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

// date checks a required date, such as 2026-12-10. It returns the zero time if the
// value is missing or wrong.
func (k *checker) date(field, value string) time.Time {
	return k.parseTime(field, value, dateLayout, "2026-12-10", time.UTC, required)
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
