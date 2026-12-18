package main

// The editor's forms: for each kind of item, which fields a person can change,
// where each field's value lives in the item, and how the item is checked and
// previewed. Each kind is described once, below; everything else in the editor
// works from these descriptions.

import (
	"html/template"
	"net/http"
	"strings"
	"time"
)

// field describes one input on a form.
type field struct {
	Name     string // the field's name in the content, such as "title" or "social.facebook"
	Label    string
	Type     string // text, url, date, datetime-local, or textarea
	Required bool
	Markdown bool   // a longer text that may use formatting
	Help     string // shown under the input
	Value    string
	Problem  string // what's wrong with the value, if anything
}

// values holds an item's editable fields as text, by field name.
type values map[string]string

// checked is an item's fields after checking: what to store, the problems found
// (by field name), and how the item will look on the site if there are none.
type checked struct {
	fields   any
	problems map[string]string
	preview  template.HTML
}

// kindForm is the form for one kind of item.
type kindForm interface {
	// title names the kind, such as "Event".
	title() string
	// fields lists the form's inputs, filled with vals and marked with problems.
	fields(vals values, problems map[string]string) []field
	// values reads an item's stored fields into form values.
	values(data string) (values, error)
	// check builds an item from form values and checks it the same way content
	// from a content folder is checked. before is the item's stored fields ("{}"
	// for a new item): what the form can't change is kept from there. zone is the
	// site's time zone, or nil if it has none.
	check(vals values, before string, zone *time.Location) (checked, error)
}

// forms has the form for each kind of item.
var forms = map[string]kindForm{kindSite: siteForm, kindEvent: eventForm, kindNews: newsForm}

const (
	markdownHelp = `Leave an empty line between paragraphs. You can use **bold**, *italic*, ` +
		`lists (lines that start with "- " or "1. "), links written as [text](https://example.org), ` +
		`subheadings (lines that start with "## "), and simple tables (a row such as "| Day | Place |", ` +
		`then "|---|---|", then one row for each line of the table).`
	linkHelp = "A complete address that starts with https://"
)

// The site's general text. The photo, the site's address and the time zone aren't
// listed, so the editor can't change them and keeps them as they are.
var siteForm = form[Site]{
	name: "General text",
	inputs: []input[Site]{
		{field{Name: "siteName", Label: "Site name", Type: "text", Required: true},
			func(s *Site) *string { return &s.SiteName }},
		{field{Name: "organizationName", Label: "Organization name", Type: "text", Help: "Shown at the bottom of each page."},
			func(s *Site) *string { return &s.OrganizationName }},
		{field{Name: "tagline", Label: "Tagline", Type: "text", Help: "One line under the site's name."},
			func(s *Site) *string { return &s.Tagline }},
		{field{Name: "description", Label: "Description for search engines", Type: "textarea",
			Help: "One or two plain sentences. Search engines and shared links show it."},
			func(s *Site) *string { return &s.Description }},
		{field{Name: "intro", Label: "Introduction", Type: "textarea", Markdown: true, Help: markdownHelp},
			func(s *Site) *string { return &s.Intro }},
		{field{Name: "social.facebook", Label: "Facebook page", Type: "url", Help: linkHelp},
			func(s *Site) *string { return &s.Social.Facebook }},
		{field{Name: "social.instagram", Label: "Instagram page", Type: "url", Help: linkHelp},
			func(s *Site) *string { return &s.Social.Instagram }},
	},
	checkItem: func(s *Site, k *checker, _ *time.Location) { s.check(k) },
	preview: func(s *Site) template.HTML {
		html, _ := introHTML(s.Intro) // already checked
		return html
	},
}

var eventForm = form[Event]{
	name: "Event",
	inputs: []input[Event]{
		{field{Name: "title", Label: "Title", Type: "text", Required: true},
			func(e *Event) *string { return &e.Title }},
		{field{Name: "start", Label: "Starts", Type: "datetime-local", Required: true},
			func(e *Event) *string { return &e.Start }},
		{field{Name: "end", Label: "Ends", Type: "datetime-local", Help: "Leave empty if there's no set end."},
			func(e *Event) *string { return &e.End }},
		{field{Name: "location", Label: "Location", Type: "text"},
			func(e *Event) *string { return &e.Location }},
	},
	checkItem: func(e *Event, k *checker, zone *time.Location) {
		if zone == nil {
			k.fail("start", "the site has no time zone set, so event times can't be read; set one in the content first")
		}
		e.check(k, zone)
	},
	preview: func(e *Event) template.HTML {
		line := e.Title + " · " + e.StartTime.Format(longDate) + " · " + eventMeta(*e)
		return template.HTML("<p>" + template.HTMLEscapeString(line) + "</p>") //nolint:gosec // escaped right here
	},
}

var newsForm = form[News]{
	name: "News item",
	inputs: []input[News]{
		{field{Name: "title", Label: "Title", Type: "text", Required: true},
			func(n *News) *string { return &n.Title }},
		{field{Name: "date", Label: "Date", Type: "date", Required: true},
			func(n *News) *string { return &n.Date }},
		{field{Name: "summary", Label: "Text", Type: "textarea", Markdown: true, Help: markdownHelp},
			func(n *News) *string { return &n.Summary }},
	},
	checkItem: func(n *News, k *checker, _ *time.Location) { n.check(k) },
	preview: func(n *News) template.HTML {
		html, _ := newsHTML(n.Summary) // already checked
		return html
	},
}

// form describes how an item of type T (a Site, an Event, a News) is edited.
//
// Each input names a field and says where its value lives in the item. For an
// event's title, "at" returns the place of e.Title, so the same list of inputs
// serves to fill the form from a stored event (read that place) and to build an
// event from a submitted form (write to it).
type form[T any] struct {
	name      string
	inputs    []input[T]
	checkItem func(item *T, k *checker, zone *time.Location)
	preview   func(item *T) template.HTML // for an item that passed its checks
}

// input is one field of a form, with the place in the item where its value lives.
type input[T any] struct {
	field
	at func(item *T) *string
}

func (f form[T]) title() string { return f.name }

func (f form[T]) fields(vals values, problems map[string]string) []field {
	out := make([]field, len(f.inputs))
	for i, in := range f.inputs {
		out[i] = in.field
		out[i].Value, out[i].Problem = vals[in.Name], problems[in.Name]
	}
	return out
}

func (f form[T]) values(data string) (values, error) {
	var item T
	if err := decodeItem(data, &item); err != nil {
		return nil, err
	}
	vals := values{}
	for _, in := range f.inputs {
		vals[in.Name] = *in.at(&item)
	}
	return vals, nil
}

func (f form[T]) check(vals values, before string, zone *time.Location) (checked, error) {
	var item T
	if err := decodeItem(before, &item); err != nil {
		return checked{}, err
	}
	for _, in := range f.inputs {
		*in.at(&item) = vals[in.Name]
	}
	var k checker
	f.checkItem(&item, &k, zone)
	out := checked{fields: item}
	if len(k.problems) == 0 {
		out.preview = f.preview(&item)
		return out, nil
	}
	out.problems = map[string]string{}
	for _, p := range k.problems {
		if out.problems[p.Field] == "" { // the first problem with a field is enough
			out.problems[p.Field] = p.Text
		}
	}
	return out, nil
}

// submittedValues reads a submitted form: only the fields the form has, without
// spaces at either end, with line breaks in one form.
func submittedValues(r *http.Request, f kindForm) values {
	vals := values{}
	for _, in := range f.fields(nil, nil) {
		vals[in.Name] = strings.TrimSpace(strings.ReplaceAll(r.PostFormValue(in.Name), "\r\n", "\n"))
	}
	return vals
}
