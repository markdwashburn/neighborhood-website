package main

// The form for the site's details, with its rows of links.

import (
	"fmt"
	"strconv"
	"time"
	"unicode/utf8"
)

// linkField names one field ("url" or "text") of link row i; with no part, it's
// what both names start with.
func linkField(i int, part string) string { return fmt.Sprintf("links.%d.%s", i, part) }

// foldEmptyLinkRows folds away the link rows after the last one that's in use.
// Each folded row sits behind an "Add another link" button, inside the row
// before it, so the buttons appear one at a time. It's the browser's own
// <details> element: no script is involved.
//
// A folded row is still sent with the form, and the app can't tell folded from
// unfolded. So a row can't be folded again once it's open (the stylesheet takes
// its button away): otherwise someone could fill a row in, fold it, and have it
// saved all the same. To drop a link, they empty its fields.
//
// The link rows must be the form's last fields: maxLinks rows of two fields, an
// address and a text.
func foldEmptyLinkRows(fields []field) []field {
	first := len(fields) - 2*maxLinks
	used := 0 // rows in use: up to the last with a value or a problem
	for row := range maxLinks {
		for _, f := range fields[first+2*row : first+2*row+2] {
			if f.Value != "" || f.Problem != "" {
				used = row + 1
			}
		}
	}
	for row := used; row < maxLinks; row++ {
		address := &fields[first+2*row]
		address.Reveal = "Add another link"
		if row == 0 {
			address.Reveal = "Add a link"
		}
	}
	return fields
}

// closeLinkRowGaps moves the submitted link rows up over any empty rows, so the
// links are numbered from 1 without gaps, on the form shown again as in what's
// saved.
func closeLinkRowGaps(vals values) {
	next := 0
	for row := range maxLinks {
		address, text := vals[linkField(row, "url")], vals[linkField(row, "text")]
		if address == "" && text == "" {
			continue
		}
		vals[linkField(row, "url")], vals[linkField(row, "text")] = "", ""
		vals[linkField(next, "url")], vals[linkField(next, "text")] = address, text
		next++
	}
}

// linkInputs returns the inputs for the links at the bottom of each page: one
// row for each link the site may have, with an address and a text.
func linkInputs() []input[Site] {
	// at returns where a field of link i lives, adding empty links up to it.
	at := func(i int, pick func(*Link) *string) func(*Site) *string {
		return func(s *Site) *string {
			for len(s.Links) <= i {
				s.Links = append(s.Links, Link{})
			}
			return pick(&s.Links[i])
		}
	}
	var inputs []input[Site]
	for i := range maxLinks {
		n := strconv.Itoa(i + 1)
		address := field{Name: linkField(i, "url"), Label: "Link " + n + " address", Type: "url", Help: linkHelp}
		if i == 0 {
			address.Heading = "Links at the bottom of each page"
			address.Intro = "To any other site: social media, a newsletter, the city's pages. Up to " + strconv.Itoa(maxLinks) + " links. To remove one, empty its address and text."
		}
		text := field{Name: linkField(i, "text"), Label: "Link " + n + " text",
			Type: "text", Help: "What the link says. Leave it empty to use the site's name, such as Facebook or example.org."}
		inputs = append(inputs,
			input[Site]{address, at(i, func(l *Link) *string { return &l.URL })},
			input[Site]{text, at(i, func(l *Link) *string { return &l.Text })})
	}
	return inputs
}

// checkSite checks the site's details as the form sends it: the links come
// as one row each, empty rows included. A row with an address and no text gets
// its text from the address; empty rows are dropped. (closeLinkRowGaps has
// already moved the rows up, so a row's number here is its number on the form.)
func checkSite(s *Site, k *checker, _ *time.Location) {
	rows := s.Links
	s.Links = nil
	s.check(k)
	for i, l := range rows {
		if l == (Link{}) {
			continue
		}
		if l.Text == "" {
			l.Text = linkText(l.URL)
		}
		k.where = linkField(i, "") // the row's field names in the form
		switch {
		case l.Text == "":
			k.link("url", l.URL) // the address is what needs fixing
		case utf8.RuneCountInString(l.Text) > maxShortText && rows[i].Text == "":
			l.Text = ""
			k.fail("text", "required: this address is too long to make a text from")
		default:
			l.check(k)
		}
		k.where = ""
		s.Links = append(s.Links, l)
	}
}

// The site's details. The photo, the site's address and the time zone aren't
// listed, so the editor can't change them and keeps them as they are.
var siteForm = form[Site]{
	name: "Site details",
	inputs: append([]input[Site]{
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
	}, linkInputs()...),
	checkItem: checkSite,
	arrange:   foldEmptyLinkRows,
	tidyVals:  closeLinkRowGaps,
}
