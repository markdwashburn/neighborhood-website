package main

// How dates and times are written on the site's pages.

import (
	"time"
)

// dateView is a date for a <time> element.
type dateView struct {
	DateTime string // such as 2026-12-10
	Display  string // such as December 10, 2026
}

// showDate prepares the date of a moment, in the time zone given, for a page.
func showDate(t time.Time, zone *time.Location) dateView {
	t = t.In(zone)
	return dateView{DateTime: t.Format(dateLayout), Display: t.Format(longDate)}
}

// longDate is how a full date is written out, such as December 10, 2026.
const longDate = "January 2, 2006"

// eventMeta describes when and where an event is, such as
// "Thursday, 7–8:30 PM · Library" or "Saturday, 11 AM–1 PM".
func eventMeta(e Event) string {
	start, end := e.StartTime, e.EndTime
	when := day(start) + ", "
	switch {
	case end.IsZero():
		when += clock(start, true)
	case !sameDay(start, end):
		when += clock(start, true) + " to " + day(end) + ", " + clock(end, true)
	case start.Format("PM") == end.Format("PM"): // "7–8:30 PM", not "7 PM–8:30 PM"
		when += clock(start, false) + "–" + clock(end, true)
	default:
		when += clock(start, true) + "–" + clock(end, true)
	}
	if e.Location != "" {
		when += " · " + e.Location
	}
	return when
}

// day writes the day of the week, such as Thursday.
func day(t time.Time) string { return t.Format("Monday") }

// sameDay reports whether two times fall on the same date.
func sameDay(a, b time.Time) bool { return a.Format(dateLayout) == b.Format(dateLayout) }

// clock writes a time of day as 7 PM or 8:30 PM, with or without AM/PM.
func clock(t time.Time, ampm bool) string {
	layout := "3:04"
	if t.Minute() == 0 {
		layout = "3"
	}
	if ampm {
		layout += " PM"
	}
	return t.Format(layout)
}
