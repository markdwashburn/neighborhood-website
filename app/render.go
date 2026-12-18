package main

// Building the site: fill the templates with checked content and write the
// finished files to the output folder, which the web server then serves as is.

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"time"
)

// appFiles holds the templates and the app's own static files, built into the
// program. Templates come only from here, never from the content folder.
//
//go:embed templates static
var appFiles embed.FS

// How many upcoming events and news items the home page shows.
const (
	maxUpcoming = 10
	maxNews     = 10
)

// page is everything a template can use. Templates read it; they never change it.
type page struct {
	*Content
	Title       string
	IsHome      bool
	Upcoming    []eventView
	RecentNews  []newsView
	SocialLinks []socialLink
	Calendar    bool // whether calendar.ics exists

	// Error pages only.
	Heading string
	Message string
}

type eventView struct {
	Title    string
	DateTime string // for the <time> element, such as 2027-01-07T19:00
	Month    string // such as Jan
	Day      string // such as 7
	Year     string // such as 2027; empty when the event is this year
	Meta     string // such as "Thursday, 7–8:30 PM · Library"
}

type newsView struct {
	Title    string
	Summary  string
	DateTime string // such as 2026-12-10
	Display  string // such as December 10, 2026
}

type socialLink struct {
	Name string
	URL  string
}

// Render writes the whole site to out: the home page, the error pages, the
// calendar feed if there are events, the app's static files and the content's
// photo. It builds every file in memory first, then empties out and writes them,
// so a failure while building leaves the previous site in place.
func Render(c *Content, out *os.Root, now time.Time) error {
	files, err := build(c, now)
	if err != nil {
		return err
	}
	if err := clearDir(out); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if dir := path.Dir(name); dir != "." {
			if err := out.MkdirAll(dir, 0o755); err != nil {
				return fmt.Errorf("output: %w", err)
			}
		}
		if err := out.WriteFile(name, files[name], 0o644); err != nil {
			return fmt.Errorf("output: %w", err)
		}
	}
	return nil
}

// build returns every output file, by its path in the output folder.
func build(c *Content, now time.Time) (map[string][]byte, error) {
	files, err := staticFiles()
	if err != nil {
		return nil, err
	}
	if c.Photo != nil {
		files[path.Join("images", c.Photo.File)] = c.Photo.Data // Load read and checked it
	}
	if len(c.Events) > 0 {
		files["calendar.ics"] = calendar(c, now)
	}

	p := newPage(c, now)
	pages := []struct {
		file, template string
		page           page
	}{
		{"index.html", "index.html", p.home()},
		{"404.html", "error.html", p.errorPage("Page not found", "There's no page at this address.")},
		{"error.html", "error.html", p.errorPage("Request not allowed", "This site couldn't handle that request.")},
	}
	for _, pg := range pages {
		if files[pg.file], err = execute(pg.template, pg.page); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// staticFiles returns the app's own static files (stylesheet, icons, robots.txt),
// by their path in the output folder.
func staticFiles() (map[string][]byte, error) {
	static, err := fs.Sub(appFiles, "static")
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	err = fs.WalkDir(static, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files[name], err = fs.ReadFile(static, name)
		return err
	})
	return files, err
}

// home returns the home page: titled with the site name, and marked as the
// current page in the navigation.
func (p page) home() page {
	p.Title = p.SiteName
	p.IsHome = true
	return p
}

// errorPage returns an error page with the given heading and message.
func (p page) errorPage(heading, message string) page {
	p.Title = heading + " · " + p.SiteName
	p.Heading = heading
	p.Message = message
	return p
}

// execute fills the layout with one page's template.
func execute(name string, p page) ([]byte, error) {
	t, err := template.New("layout.html").ParseFS(appFiles, "templates/layout.html", "templates/"+name)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, p); err != nil {
		return nil, fmt.Errorf("template %s: %w", name, err)
	}
	return b.Bytes(), nil
}

// newPage prepares what the templates show: upcoming events (soonest first),
// recent news (newest first) and the social links that are set.
func newPage(c *Content, now time.Time) page {
	p := page{Content: c, Calendar: len(c.Events) > 0} // build writes calendar.ics then

	events := slices.Clone(c.Events)
	slices.SortStableFunc(events, func(a, b Event) int { return a.StartTime.Compare(b.StartTime) })
	for _, e := range events {
		if e.ends().Before(now) {
			continue
		}
		year := ""
		if e.StartTime.Year() != now.In(e.StartTime.Location()).Year() {
			year = e.StartTime.Format("2006") // so "Dec 19" next year isn't read as this week
		}
		p.Upcoming = append(p.Upcoming, eventView{
			Title:    e.Title,
			DateTime: e.StartTime.Format(localTimeLayout),
			Month:    e.StartTime.Format("Jan"),
			Day:      e.StartTime.Format("2"),
			Year:     year,
			Meta:     eventMeta(e),
		})
		if len(p.Upcoming) == maxUpcoming {
			break
		}
	}

	news := slices.Clone(c.News)
	slices.SortStableFunc(news, func(a, b News) int { return b.DateTime.Compare(a.DateTime) })
	for _, n := range news[:min(len(news), maxNews)] {
		p.RecentNews = append(p.RecentNews, newsView{
			Title:    n.Title,
			Summary:  n.Summary,
			DateTime: n.Date,
			Display:  n.DateTime.Format("January 2, 2006"),
		})
	}

	for _, l := range []socialLink{{"Facebook", c.Social.Facebook}, {"Instagram", c.Social.Instagram}} {
		if l.URL != "" {
			p.SocialLinks = append(p.SocialLinks, l)
		}
	}
	return p
}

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

// clearDir empties the output folder, so files from an earlier run don't linger.
// It works through os.Root, so it can't delete anything outside the folder.
func clearDir(out *os.Root) error {
	entries, err := fs.ReadDir(out.FS(), ".")
	if err != nil {
		return fmt.Errorf("output: %w", err)
	}
	for _, e := range entries {
		if err := out.RemoveAll(e.Name()); err != nil {
			return fmt.Errorf("output: %w", err)
		}
	}
	return nil
}
