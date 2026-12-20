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
	IntroHTML  template.HTML // the introduction, from its Markdown
	Title      string
	IsHome     bool
	Upcoming   []eventView
	RecentNews []newsView
	Calendar   bool // whether calendar.ics exists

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
	Title     string
	Text      template.HTML // from its Markdown
	Published dateView      // when it was first published
	Updated   *dateView     // when it was last published again; nil if it wasn't
}

// Render writes the whole site to out: the home page, the error pages (the
// site's and the editor's), the calendar feed if there are events, the app's
// static files and the content's photo. It builds every file in memory first, then writes them and removes
// files the site no longer has, so a failure while building leaves the previous
// site in place.
func Render(c *Content, out *os.Root, now time.Time) error {
	files, err := build(c, now)
	if err != nil {
		return err
	}
	return writeFiles(out, files)
}

// build returns every output file, by its path in the output folder.
func build(c *Content, now time.Time) (map[string][]byte, error) {
	files, err := staticFiles()
	if err != nil {
		return nil, err
	}
	if c.Photo != nil {
		files[path.Join(imagesDir, c.Photo.File)] = c.Photo.Data // Photo.ReadFile read and checked it
	}
	if len(c.Events) > 0 {
		files["calendar.ics"] = calendar(c, now)
	}
	editorPages, err := editorErrorFiles(c.SiteName)
	if err != nil {
		return nil, err
	}
	maps.Copy(files, editorPages)

	p, err := newPage(c, now)
	if err != nil {
		return nil, err
	}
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

// introHTML formats the site's introduction. It sits under the page's <h1>, so
// its subheadings are <h2>.
func introHTML(text string) (template.HTML, error) { return markdownHTML(text, 2) }

// newsHTML formats a news item's text. The item's title is an <h3>, so
// subheadings in its text are <h4>.
func newsHTML(text string) (template.HTML, error) { return markdownHTML(text, 4) }

// newPage prepares what the templates show: upcoming events (soonest first),
// recent news (newest first).
func newPage(c *Content, now time.Time) (page, error) {
	p := page{Content: c, Calendar: len(c.Events) > 0} // build writes calendar.ics then
	var err error
	if p.IntroHTML, err = introHTML(c.Intro); err != nil {
		return page{}, fmt.Errorf("intro: %w", err)
	}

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

	// News shows the date it was published where the site is.
	zone := time.UTC
	if z, err := time.LoadLocation(c.TimeZone); c.TimeZone != "" && err == nil {
		zone = z
	}
	news := slices.Clone(c.News)
	slices.SortStableFunc(news, func(a, b News) int { return b.PublishedTime.Compare(a.PublishedTime) })
	for _, n := range news[:min(len(news), maxNews)] {
		text, err := newsHTML(n.Text)
		if err != nil {
			return page{}, fmt.Errorf("news %q: %w", n.Title, err)
		}
		view := newsView{Title: n.Title, Text: text, Published: showDate(n.PublishedTime, zone)}
		if !n.UpdatedTime.IsZero() {
			updated := showDate(n.UpdatedTime, zone)
			view.Updated = &updated
		}
		p.RecentNews = append(p.RecentNews, view)
	}
	return p, nil
}
