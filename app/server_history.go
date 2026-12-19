package main

// An item's history in the editor: the list of its versions, and restoring an
// earlier version as the draft. shownFields, which lays out one version for
// reading, is used by the preview page too.

import (
	"errors"
	"html/template"
	"net/http"
	"slices"
	"strconv"
)

// shownHeadingLevel is the level a subheading in formatted text gets on the
// preview and history pages: one below the page's own heading.
const shownHeadingLevel = 2

// historyView is one item's saved versions.
type historyView struct {
	view
	Item     *Item
	Versions []shownVersion
}

// shownVersion is one line in an item's history.
type shownVersion struct {
	ID      int64
	SavedAt string
	SavedBy string
	Marks   []string     // "Published", "Current draft"
	Fields  []shownField // the fields that have a value
}

// shownField is one field of a saved version. Formatted text is shown as the
// site shows it; if that version's text doesn't pass today's formatting rules,
// HTML is empty and the text is shown as it was typed.
type shownField struct {
	Label string
	Value string
	HTML  template.HTML
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	user := s.allowed(w, r, PermEditContent)
	if user == nil {
		return
	}
	it := s.item(w, r)
	if it == nil {
		return
	}
	versions, err := s.st.Versions(r.Context(), it.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := &historyView{view: view{Title: "History", User: user}, Item: it}
	showIn := s.showIn(r)
	for _, ver := range versions {
		shown := shownVersion{ID: ver.ID, SavedBy: ver.SavedBy, SavedAt: ver.SavedAt.In(showIn).Format(savedAtLayout)}
		if ver.ID == it.Published {
			shown.Marks = append(shown.Marks, "Published")
		}
		if ver.ID == it.Draft {
			shown.Marks = append(shown.Marks, "Current draft")
		}
		if shown.Fields, err = shownFields(it.Kind, ver.Data); err != nil {
			s.fail(w, r, err)
			return
		}
		v.Versions = append(v.Versions, shown)
	}
	s.render(w, r, http.StatusOK, "history", v)
}

// shownFields returns the fields of one saved version of an item (its stored
// data) that have a value, for reading.
func shownFields(kind, data string) ([]shownField, error) {
	vals, err := forms[kind].values(data)
	if err != nil {
		return nil, err
	}
	var shown []shownField
	for _, f := range forms[kind].fields(vals, nil) {
		if f.Value == "" {
			continue
		}
		sf := shownField{Label: f.Label, Value: f.Value}
		if f.Markdown {
			sf.HTML, _ = markdownHTML(f.Value, shownHeadingLevel)
		}
		shown = append(shown, sf)
	}
	return shown, nil
}

// restoreVersion copies an earlier version into the item's draft. Nothing on the site
// changes until that draft is published.
func (s *Server) restoreVersion(w http.ResponseWriter, r *http.Request) {
	user := s.allowed(w, r, PermEditContent)
	if user == nil {
		return
	}
	it := s.item(w, r)
	if it == nil {
		return
	}
	want, _ := strconv.ParseInt(r.PostFormValue("version"), 10, 64)
	base, _ := strconv.ParseInt(r.PostFormValue("base"), 10, 64) // the version the history page was loaded with
	versions, err := s.st.Versions(r.Context(), it.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	i := slices.IndexFunc(versions, func(v Version) bool { return v.ID == want })
	if i < 0 {
		s.message(w, r, http.StatusNotFound, "Not found", "This item has no such version.")
		return
	}
	// Only what the form can change comes from the old version, checked as if typed.
	f := forms[it.Kind]
	vals, err := f.values(versions[i].Data)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	c, err := f.check(vals, it.Data, s.siteZone(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(c.problems) > 0 {
		s.itemPage(w, r, http.StatusUnprocessableEntity, user, it, vals, c,
			"That earlier version doesn't pass today's checks. Fix the fields below, then save.")
		return
	}
	_, err = s.st.SaveDraft(r.Context(), it.ID, it.Kind, c.fields, base, user.ID, s.now())
	switch {
	case err == nil:
		s.redirectDone(w, r, user, it.ID, "restored")
	case errors.Is(err, errConflict):
		s.message(w, r, http.StatusConflict, "Someone else changed this item", "It changed after you opened its history, so nothing was restored. Open the history again and try again.")
	default:
		s.editFailed(w, r, err)
	}
}
