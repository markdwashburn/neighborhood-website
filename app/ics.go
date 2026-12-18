package main

// The calendar feed (calendar.ics), in the iCalendar format of RFC 5545:
// https://www.rfc-editor.org/rfc/rfc5545

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// utcLayout writes a time in UTC, as RFC 5545 section 3.3.5 form 2 (ending in Z).
// Calendar apps convert it to each subscriber's own time zone.
const utcLayout = "20060102T150405Z"

// calendar returns the feed for all events, past and upcoming, so subscribers keep
// their history. Every line ends in CRLF and is folded at 75 octets (section 3.1).
func calendar(c *Content, now time.Time) []byte {
	host := ""
	if u, err := url.Parse(c.SiteURL); err == nil {
		host = u.Hostname()
	}

	var b strings.Builder
	line := func(s string) { b.WriteString(fold(s)) }
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//neighborhood-website//EN")
	line("X-WR-CALNAME:" + escapeText(c.SiteName))
	stamp := now.UTC().Format(utcLayout)
	for _, e := range c.Events {
		line("BEGIN:VEVENT")
		line("UID:" + eventID(e) + "@" + host)
		line("DTSTAMP:" + stamp)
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

// eventID gives an event an ID that stays the same from one build to the next
// while its start time and title don't change, so calendar apps update the event
// instead of adding a copy.
func eventID(e Event) string {
	sum := sha256.Sum256([]byte(e.StartTime.UTC().Format(utcLayout) + "\x00" + e.Title))
	return fmt.Sprintf("%x", sum[:12])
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
