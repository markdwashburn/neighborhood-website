package main

// The checks content must pass, whether it comes from a content folder or from
// the editor's forms. The single-field checks they use are in checker.go.

import (
	"fmt"
	"regexp"
	"time"
)

// An event's calendar ID: letters, digits and dashes, which is what RFC 7986
// section 5.3 allows an ID that isn't a UUID to have.
var validCalendarID = regexp.MustCompile(`^[A-Za-z0-9-]{1,100}$`)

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

// check checks the site's details and settings. It returns the site's time
// zone, or nil if it's missing or wrong.
func (s *Site) check(k *checker) *time.Location {
	k.text("siteName", s.SiteName, maxShortText, required)
	k.text("organizationName", s.OrganizationName, maxShortText, optional)
	k.text("tagline", s.Tagline, maxShortText, optional)
	k.text("description", s.Description, maxLongText, optional)
	k.markdown("intro", s.Intro, maxMarkdown)
	k.link("siteUrl", s.SiteURL)
	if len(s.Links) > maxLinks {
		k.fail("links", fmt.Sprintf("more than %d links", maxLinks))
	}
	all := k.where
	for i, l := range s.Links {
		k.where = fmt.Sprintf("%slinks[%d].", all, i)
		l.check(k)
	}
	k.where = all
	zone := k.timeZone("timeZone", s.TimeZone)
	if s.Photo != nil {
		s.Photo.check(k)
	}
	return zone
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

// check checks what a person writes in a news item: its title and text.
func (n *News) check(k *checker) {
	k.text("title", n.Title, maxShortText, required)
	k.markdown("text", n.Text, maxMarkdown)
}

// checkTimes checks and reads when a published news item was published.
func (n *News) checkTimes(k *checker) {
	n.PublishedTime, n.UpdatedTime = k.publishTimes(n.Published, n.Updated, required)
}

// checkCalendar checks what calendar apps follow a published event by, and
// reads when it last changed on the site.
func (e *Event) checkCalendar(k *checker) {
	if e.ID != "" && !validCalendarID.MatchString(e.ID) {
		k.fail("id", "may have only letters, digits and dashes, at most 100")
	}
	if e.Sequence < 0 {
		k.fail("sequence", "must not be negative")
	}
	published, updated := k.publishTimes(e.Published, e.Updated, optional)
	e.Changed = published
	if !updated.IsZero() {
		e.Changed = updated
	}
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
		k.fail("siteUrl", "required when there are events (the calendar feed says which site it belongs to)")
	}
	k.count("events", len(c.Events))
	seen := map[string]int{} // each event's calendar ID, and its title and start, with where it first appeared
	all := k.where
	for i := range c.Events {
		e := &c.Events[i]
		k.where = fmt.Sprintf("%sevents[%d].", all, i)
		e.check(k, zone)
		e.checkCalendar(k)
		k.where = all
		if e.StartTime.IsZero() {
			continue
		}
		if e.ID == "" {
			e.ID = madeEventID(c.SiteURL, *e)
		}
		// Calendar apps show only one of two events with the same calendar ID. Two
		// with the same title and start are most likely one event entered twice.
		for _, key := range []string{"id " + e.ID, e.StartTime.UTC().Format(utcLayout) + " " + e.Title} {
			if first, ok := seen[key]; ok && first != i {
				k.fail(fmt.Sprintf("events[%d]", i), fmt.Sprintf("same title and start as events[%d], or the same id", first))
				break
			}
			seen[key] = i
		}
	}
}

func (c *Content) checkNews(k *checker) {
	k.count("news", len(c.News))
	all := k.where
	for i := range c.News {
		k.where = fmt.Sprintf("%snews[%d].", all, i)
		c.News[i].check(k)
		c.News[i].checkTimes(k)
	}
	k.where = all
}
