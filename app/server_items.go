package main

// The editor's content pages: the list of everything on the site, and the page
// for one item, with its form. What happens when a form is sent is in
// server_editing.go; the item's preview is in server_preview.go.

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// contentListView is the list of content.
type contentListView struct {
	view
	Behind   bool // the site's pages are older than what's published, shown to people who publish
	SiteItem *contentRow
	Events   []contentRow
	News     []contentRow
}

// itemView is one item's form.
type itemView struct {
	view
	Item         *Item
	Status       string
	SavedAt      string
	Fields       []field
	CanUnpublish bool   // it's on the site, and isn't the site details, which always is
	NewToken     string // for a new item: names this form, so sending it twice makes one item
	Invalid      bool   // some fields have problems, contentRow above the form
}

// contentRow is one line in the editor's list of content.
type contentRow struct {
	ID     int64
	Title  string
	When   string // an event's start or a news item's published date, for sorting and display
	Status string
	Tone   string // how the status looks: "ok", "wait" or "off"
}

// itemStatus says where an item stands, and how that looks in a list: "ok" (on
// the site as it is), "wait" (changes not yet published) or "off" (not on the
// site).
func itemStatus(it Item) (status, tone string) {
	switch {
	case it.Published == 0:
		return "Draft", "off"
	case it.Draft != 0:
		return "Published, with unpublished changes", "wait"
	}
	return "Published", "ok"
}

func (s *Server) contentList(w http.ResponseWriter, r *http.Request) {
	user := s.allowed(w, r, PermEditContent)
	if user == nil {
		return
	}
	items, err := s.st.Items(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := &contentListView{view: view{Title: "Site content", User: user, Notice: notices[r.URL.Query().Get("done")]},
		Behind: s.behind.Load() && user.Role.Can(PermPublish)}
	showIn := s.showIn(r)
	for _, it := range items {
		vals, err := forms[it.Kind].values(it.Data)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		status, tone := itemStatus(it)
		line := contentRow{ID: it.ID, Title: vals["title"], Status: status, Tone: tone}
		switch it.Kind {
		case kindSite:
			line.Title = "Site name, introduction and links"
			v.SiteItem = &line
		case kindEvent:
			line.When = strings.Replace(vals["start"], "T", " at ", 1)
			v.Events = append(v.Events, line)
		case kindNews:
			if at, err := time.Parse(timeFormat, it.PublishedAt); err == nil {
				line.When = at.In(showIn).Format(dateLayout)
			}
			v.News = append(v.News, line)
		}
	}
	slices.SortStableFunc(v.Events, func(a, b contentRow) int { return strings.Compare(a.When, b.When) })
	// Newest first, with news that was never published (no date yet) on top.
	slices.Reverse(v.News)
	slices.SortStableFunc(v.News, func(a, b contentRow) int {
		if a.When == "" || b.When == "" {
			return cmp.Compare(a.When, b.When) // the one without a date first
		}
		return cmp.Compare(b.When, a.When)
	})
	s.render(w, r, http.StatusOK, "content", v)
}

// notices are the confirmations shown after a change, chosen by the "done" value
// in the address the browser is sent to.
var notices = map[string]string{
	"saved":       "Draft saved.",
	"published":   "Published. The site now shows this version.",
	"discarded":   "Draft discarded.",
	"unpublished": "Unpublished: it's no longer on the site. It's kept as a draft, so you can publish it again.",
	"restored":    "Restored as a draft. Check it, then publish.",
	"same":        "Nothing new to publish.",
}

const savedAtLayout = longDate + " at 3:04 PM"

// siteZone returns the site's time zone, which event times are read in, or nil
// if the site has none.
func (s *Server) siteZone(r *http.Request) *time.Location {
	_, zone := s.st.SiteInfo(r.Context())
	return zone
}

// showIn returns the time zone the editor shows times in: the site's, or UTC
// if the site has none.
func (s *Server) showIn(r *http.Request) *time.Location {
	if zone := s.siteZone(r); zone != nil {
		return zone
	}
	return time.UTC
}

// itemPage shows an item's form with vals in its fields: the item's stored
// fields, or what the person just submitted, with c from checking them.
func (s *Server) itemPage(w http.ResponseWriter, r *http.Request, status int, user *User, it *Item, vals values, c checked, problem string) {
	f := forms[it.Kind]
	v := &itemView{
		view: view{Title: "New " + strings.ToLower(f.title()), User: user, Problem: problem,
			Notice: notices[r.URL.Query().Get("done")]},
		Item: it, Fields: f.pageFields(vals, c.problems),
		Invalid: len(c.problems) > 0,
	}
	v.CanUnpublish = user.Role.Can(PermPublish) && it.Published != 0 && it.Kind != kindSite
	if it.ID == 0 {
		if v.NewToken = r.PostFormValue("token"); v.NewToken == "" || len(v.NewToken) > 64 {
			v.NewToken = newToken()
		}
	}
	if it.ID != 0 {
		v.Status, _ = itemStatus(*it)
		v.Title, v.SavedAt = f.title(), it.SavedAt.In(s.showIn(r)).Format(savedAtLayout)
	}
	if v.Invalid && problem == "" {
		v.Problem = "Some fields need fixing. Nothing was saved."
	}
	s.render(w, r, status, "item", v)
}

// storedItemPage shows an item's form with its stored fields, and a problem if
// there was one: the page for opening an item, and the answer when a button that
// sends no fields (publish, discard, unpublish) didn't work.
func (s *Server) storedItemPage(w http.ResponseWriter, r *http.Request, status int, user *User, it *Item, problem string) {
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
	s.itemPage(w, r, status, user, it, vals, c, problem)
}

// item finds the item named in the address. If there's none, it answers the
// request and returns nil.
func (s *Server) item(w http.ResponseWriter, r *http.Request) *Item {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.message(w, r, http.StatusNotFound, "Not found", "There's no such item.")
		return nil
	}
	it, err := s.st.Item(r.Context(), id)
	if errors.Is(err, errNotFound) {
		s.message(w, r, http.StatusNotFound, "Not found", "There's no such item. It may have been discarded.")
		return nil
	}
	if err != nil {
		s.fail(w, r, err)
		return nil
	}
	return it
}

// newItem returns an empty item of the kind named in the address. Only events
// and news can be added; for anything else it answers the request and returns nil.
func (s *Server) newItem(w http.ResponseWriter, r *http.Request) *Item {
	kind := r.PathValue("kind")
	if kind != kindEvent && kind != kindNews {
		s.message(w, r, http.StatusNotFound, "Not found", "There's no such page.")
		return nil
	}
	return &Item{Kind: kind, Data: "{}"}
}

func (s *Server) editForm(w http.ResponseWriter, r *http.Request) {
	user := s.allowed(w, r, PermEditContent)
	if user == nil {
		return
	}
	if it := s.item(w, r); it != nil {
		s.storedItemPage(w, r, http.StatusOK, user, it, "")
	}
}

func (s *Server) newItemForm(w http.ResponseWriter, r *http.Request) {
	user := s.allowed(w, r, PermEditContent)
	if user == nil {
		return
	}
	it := s.newItem(w, r)
	if it == nil {
		return
	}
	s.itemPage(w, r, http.StatusOK, user, it, values{}, checked{}, "")
}
