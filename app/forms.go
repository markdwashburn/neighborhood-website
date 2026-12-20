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
	Name    string // the field's name in the content, such as "title" or "links.0.url"
	Label   string
	Heading string // starts a group of fields: shown above this one
	Intro   string // explains the group, under its heading
	// Reveal folds the form away from this field on, behind a button with these
	// words, until the person asks for it. The button goes away once it's used.
	Reveal   string
	Type     string // text, url, datetime-local, or textarea
	Required bool
	Markdown bool   // a longer text that may use formatting
	Help     string // shown under the input
	Value    string
	Problem  string // what's wrong with the value, if anything
}

// values holds an item's editable fields as text, by field name.
type values map[string]string

// checked is an item's fields after checking: what to store, the problems found
// (by field name), and, for a kind that has one, the line that shows the item on the site.
type checked struct {
	fields   any
	problems map[string]string
	line     template.HTML
}

// kindForm is the form for one kind of item.
type kindForm interface {
	// title names the kind, such as "Event".
	title() string
	// fields lists the form's inputs, filled with vals and marked with problems.
	fields(vals values, problems map[string]string) []field
	// pageFields lists the inputs as the item's page lays them out: fields, with
	// any folding the form has.
	pageFields(vals values, problems map[string]string) []field
	// tidy puts submitted values in the order the form keeps them in. It runs as
	// a form is read, before any checking, so a problem names a field where the
	// form shown again has it.
	tidy(vals values)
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
	line: func(e *Event) template.HTML {
		line := e.Title + " · " + e.StartTime.Format(longDate) + " · " + eventMeta(*e)
		return template.HTML("<p>" + template.HTMLEscapeString(line) + "</p>") //nolint:gosec // escaped right here
	},
}

var newsForm = form[News]{
	name: "News item",
	inputs: []input[News]{
		{field{Name: "title", Label: "Title", Type: "text", Required: true},
			func(n *News) *string { return &n.Title }},
		{field{Name: "text", Label: "Text", Type: "textarea", Markdown: true, Help: markdownHelp},
			func(n *News) *string { return &n.Text }},
	},
	checkItem: func(n *News, k *checker, _ *time.Location) { n.check(k) },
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
	arrange   func([]field) []field       // optional: lays the fields out for the item's page
	tidyVals  func(values)                // optional: puts submitted values in the form's order
	line      func(item *T) template.HTML // optional: one line that shows an item that passed its checks as the site will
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

func (f form[T]) pageFields(vals values, problems map[string]string) []field {
	out := f.fields(vals, problems)
	if f.arrange != nil {
		out = f.arrange(out)
	}
	return out
}

func (f form[T]) tidy(vals values) {
	if f.tidyVals != nil {
		f.tidyVals(vals)
	}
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
		if f.line != nil {
			out.line = f.line(&item)
		}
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
	f.tidy(vals)
	return vals
}
