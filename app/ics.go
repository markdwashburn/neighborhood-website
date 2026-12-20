package main

// The calendar feed (calendar.ics), in the iCalendar format of RFC 5545:
// https://www.rfc-editor.org/rfc/rfc5545

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// utcLayout writes a time in UTC, as RFC 5545 section 3.3.5 form 2 (ending in Z).
// Calendar apps convert it to each subscriber's own time zone.
const utcLayout = "20060102T150405Z"

// calendar returns the feed for all events, past and upcoming, so subscribers keep
// their history. Every line ends in CRLF and is folded at 75 octets (section 3.1).
//
// PRODID names this app and is the same for every site that runs it. What tells
// one site's calendar from another's is below it, from RFC 7986
// (https://www.rfc-editor.org/rfc/rfc7986): the calendar's own ID, its name, the
// site it belongs to (URL) and where the feed itself is (SOURCE).
func calendar(c *Content, now time.Time) []byte {
	site := strings.TrimRight(c.SiteURL, "/")
	var b strings.Builder
	line := func(s string) { b.WriteString(fold(s)) }
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//neighborhood-website//EN")
	line("UID:" + hashID("calendar", c.SiteURL))
	line("NAME:" + escapeText(c.SiteName))
	line("X-WR-CALNAME:" + escapeText(c.SiteName)) // the same, for apps from before NAME existed
	line("URL:" + site + "/")
	line("SOURCE;VALUE=URI:" + site + "/calendar.ics")
	for _, e := range c.Events {
		// With no METHOD in the calendar, DTSTAMP means the same as LAST-MODIFIED
		// (section 3.8.7.2): when the event last changed, not when this file was made.
		changed := e.Changed
		if changed.IsZero() {
			changed = now
		}
		stamp := changed.UTC().Format(utcLayout)
		line("BEGIN:VEVENT")
		line("UID:" + e.ID)
		line("DTSTAMP:" + stamp)
		line("LAST-MODIFIED:" + stamp)
		line("SEQUENCE:" + strconv.Itoa(e.Sequence))
		line("DTSTART:" + e.StartTime.UTC().Format(utcLayout))
		if !e.EndTime.IsZero() {
			line("DTEND:" + e.EndTime.UTC().Format(utcLayout))
		}
		line("SUMMARY:" + escapeText(e.Title))
		if e.Location != "" {
			line("LOCATION:" + escapeText(e.Location))
		}
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return []byte(b.String())
}

// An event's calendar ID is what calendar apps know it by. It has to stay the
// same for as long as the event exists, so that an app updates the event instead
// of adding a copy, and no other site's event may have it. It must not name the
// site: RFC 7986 section 5.3 rules out host and domain names in IDs.
//
// An event made in the editor gets a random ID (newEventID). madeEventID is for
// an event written in a content folder without one: the same site, title and
// start always give the same ID, so importing the folder again doesn't make
// every subscriber's calendar start over.
func madeEventID(siteURL string, e Event) string {
	return hashID("event", siteURL, e.StartTime.UTC().Format(utcLayout), e.Title)
}

// hashID makes an ID from some texts: the same texts always give the same ID,
// and the ID doesn't show them.
func hashID(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return fmt.Sprintf("%x", sum[:16])
}

// newEventID returns a random ID for a new event: a version 4 UUID (RFC 4122
// section 4.4), as RFC 7986 recommends.
func newEventID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])  // never fails
	b[6] = b[6]&0x0f | 0x40 // version 4
	b[8] = b[8]&0x3f | 0x80 // the RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// escapeText escapes a TEXT value (section 3.3.11): backslash, semicolon and comma
// get a backslash in front; a colon is left as is. Check already rejects line
// breaks and other control characters in content.
var escapeText = strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`).Replace

// fold ends a content line with CRLF, splitting it into pieces of at most 75
// octets; each continuation starts with a space (section 3.1). It never splits a
// character that takes several bytes in UTF-8.
func fold(s string) string {
	const limit = 75
	var b strings.Builder
	room := limit // octets left on the current line
	for _, r := range s {
		n := utf8.RuneLen(r)
		if n > room {
			b.WriteString("\r\n ")
			room = limit - 1 // the leading space counts
		}
		b.WriteRune(r)
		room -= n
	}
	b.WriteString("\r\n")
	return b.String()
}
