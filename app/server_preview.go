package main

// An item's preview in the editor: its saved fields for reading, and the button
// that publishes a saved draft. What the button does is in server_editing.go.

import (
	"html/template"
	"net/http"
)

// previewView is the page that shows an item's draft before it's published.
type previewView struct {
	view
	Item       *Item
	Status     string
	Fields     []shownField
	Line       template.HTML // for an event: its line as the site shows it
	CanPublish bool
}

// preview shows the item's current version for reading: the saved draft, with
// the button that publishes it, or the published version when there's no draft.
// Nothing on this page can be changed, so what's published is what was read.
func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	user := s.allowed(w, r, PermEditContent)
	if user == nil {
		return
	}
	it := s.item(w, r)
	if it == nil {
		return
	}
	v := &previewView{
		view:   view{Title: "Preview", User: user, Notice: notices[r.URL.Query().Get("done")]},
		Item:   it,
		Status: itemStatus(*it), CanPublish: it.Draft != 0 && user.Role.Can(PermPublish),
	}
	var err error
	if v.Fields, err = shownFields(it.Kind, it.Data); err != nil {
		s.fail(w, r, err)
		return
	}
	f := forms[it.Kind]
	vals, err := f.values(it.Data)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	c, err := f.check(vals, it.Data, s.siteZone(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v.Line = c.line
	s.render(w, r, http.StatusOK, "preview", v)
}
