package main

// The editor's content pages: the list of everything on the site, the form for
// one item (with a preview, and buttons to save a draft, publish, discard or take
// down), and an item's history. Every page needs a signed-in person with the
// right permission, checked here on each request. What each kind of item's form
// holds is described in forms.go.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// allowed returns the signed-in person if their role includes the permission.
// Otherwise it answers the request (sign in, or "not allowed") and returns nil.
func (s *Server) allowed(w http.ResponseWriter, r *http.Request, p Permission) *User {
	user := s.signedIn(w, r)
	if user == nil || !s.may(w, r, user, p) {
		return nil
	}
	return user
}

// may reports whether the person's role includes the permission. If not, it
// answers the request with "not allowed" and records the refusal.
func (s *Server) may(w http.ResponseWriter, r *http.Request, user *User, p Permission) bool {
	if !user.Role.Can(p) {
		s.log.WarnContext(r.Context(), "refused", "user", user.ID, "permission", string(p), "path", r.Pattern)
		if err := s.st.Audit(r.Context(), user.ID, "refused", string(p)+" "+r.Pattern, s.now()); err != nil {
			s.fail(w, r, err)
			return false
		}
		s.message(w, r, http.StatusForbidden, "Not allowed", "Your account isn't allowed to do that.")
		return false
	}
	return true
}

// listed is one line in the editor's list of content.
type listed struct {
	ID     int64
	Title  string
	When   string // an event's start or a news item's date, for sorting and display
	Status string
}

func itemStatus(it Item) string {
	switch {
	case it.Published == 0:
		return "Draft, not on the site"
	case it.Draft != 0:
		return "On the site, with changes that aren't published"
	}
	return "On the site"
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	user := s.allowed(w, r, PermEditContent)
	if user == nil {
		return
	}
	items, err := s.st.Items(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := &homeView{view: view{Title: "Editor", User: user, Notice: notices[r.URL.Query().Get("done")]}}
	for _, it := range items {
		vals, err := forms[it.Kind].values(it.Data)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		line := listed{ID: it.ID, Title: vals["title"], Status: itemStatus(it)}
		switch it.Kind {
		case kindSite:
			line.Title = "Site name, introduction and links"
			v.SiteItem = &line
		case kindEvent:
			line.When = strings.Replace(vals["start"], "T", " at ", 1)
			v.Events = append(v.Events, line)
		case kindNews:
			line.When = vals["date"]
			v.News = append(v.News, line)
		}
	}
	slices.SortStableFunc(v.Events, func(a, b listed) int { return strings.Compare(a.When, b.When) })
	slices.SortStableFunc(v.News, func(a, b listed) int { return strings.Compare(b.When, a.When) })
	s.render(w, r, http.StatusOK, "home", v)
}

// notices are the confirmations shown after a change, chosen by the "done" value
// in the address the browser is sent to.
var notices = map[string]string{
	"saved":     "Draft saved. It isn't on the site until you publish it.",
	"published": "Published. The site now shows this version.",
	"discarded": "Draft discarded.",
	"down":      "Taken off the site. It's kept as a draft, so you can publish it again.",
	"restored":  "The earlier version is now this item's draft. Check it, then publish.",
	"same":      "Nothing was changed, so there was nothing to publish.",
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
		Item: it, Fields: f.fields(vals, c.problems), Preview: c.preview,
		CanPublish: user.Role.Can(PermPublish), Invalid: len(c.problems) > 0,
	}
	v.CanTakeDown = v.CanPublish && it.Published != 0 && it.Kind != kindSite
	if it.ID != 0 {
		v.Title, v.Status, v.SavedAt = f.title(), itemStatus(*it), it.SavedAt.In(s.showIn(r)).Format(savedAtLayout)
	}
	if v.Invalid && problem == "" {
		v.Problem = "Some fields need fixing. Nothing was saved."
	}
	s.render(w, r, status, "item", v)
}

// storedItemPage shows an item's form with its stored fields, and a problem if
// there was one: the page for opening an item, and the answer when a button that
// sends no fields (discard, take down) didn't work.
func (s *Server) storedItemPage(w http.ResponseWriter, r *http.Request, status int, user *User, it *Item, problem string) {
	f := forms[it.Kind]
	vals, err := f.values(it.Data)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	c, err := f.check(vals, it.Data, s.siteZone(r)) // for the preview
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
	vals := values{}
	if it.Kind == kindNews {
		vals["date"] = s.now().In(s.showIn(r)).Format(dateLayout)
	}
	s.itemPage(w, r, http.StatusOK, user, it, vals, checked{}, "")
}

// saveItem handles every button on an item's form: save a draft, publish,
// discard the draft, or take the item off the site.
func (s *Server) saveItem(w http.ResponseWriter, r *http.Request) {
	if _, err := s.user(r); errors.Is(err, errNotFound) {
		s.signedOutWithText(w, r)
		return
	}
	user := s.allowed(w, r, PermEditContent)
	if user == nil {
		return
	}
	var it *Item
	if r.PathValue("id") != "" {
		it = s.item(w, r)
	} else {
		it = s.newItem(w, r)
	}
	if it == nil {
		return
	}
	action := r.PostFormValue("action")
	if (action == "publish" || action == "takedown") && !s.may(w, r, user, PermPublish) {
		return
	}
	// base is the version the person's page was loaded with.
	base, _ := strconv.ParseInt(r.PostFormValue("base"), 10, 64)
	switch action {
	case "save", "publish":
		s.saveFields(w, r, user, it, base, action == "publish")
	case "discard":
		err := s.st.DiscardDraft(r.Context(), it.ID, base, user.ID, s.now())
		next := it.ID
		if it.Published == 0 {
			next = 0 // the item was only ever a draft: it's gone from the editor
		}
		s.withdrawn(w, r, user, it, next, "discarded", err)
	case "takedown":
		err := s.republish(func(check func(*Content) error) error {
			return s.st.TakeDown(r.Context(), it.ID, base, user.ID, s.now(), check)
		})
		s.withdrawn(w, r, user, it, it.ID, "down", err)
	default:
		s.message(w, r, http.StatusBadRequest, "Not understood", "That form didn't say what to do. Go back and try again.")
	}
}

// saveFields saves the submitted fields as the item's draft and, if publish is
// set, puts that draft on the site.
func (s *Server) saveFields(w http.ResponseWriter, r *http.Request, user *User, it *Item, base int64, publish bool) {
	ctx, now := r.Context(), s.now()
	f := forms[it.Kind]
	vals := submittedValues(r, f)
	c, err := f.check(vals, it.Data, s.siteZone(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(c.problems) > 0 {
		s.itemPage(w, r, http.StatusUnprocessableEntity, user, it, vals, c, "")
		return
	}
	data, err := json.Marshal(c.fields)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Stored fields were written by this same json.Marshal, so equal text means
	// the form changes nothing.
	changed := it.ID == 0 || string(data) != it.Data
	if publish && !changed && it.Draft == 0 {
		// Nothing to publish, but write the pages again: that's the way to retry
		// after errNotWritten.
		err := s.republish(func(check func(*Content) error) error {
			c, err := s.st.Content(ctx)
			if err != nil {
				return err
			}
			return check(c)
		})
		if err != nil {
			s.editFailed(w, r, err)
			return
		}
		s.redirectDone(w, r, user, it.ID, "same")
		return
	}

	// The item as the person's page had it: if someone else has changed it since,
	// the page shown again must still be refused when it's saved a second time.
	submitted := *it
	submitted.Current = base
	done := "saved"
	if changed || !publish { // publishing a form that changes nothing publishes the draft as it is
		var id int64
		if id, err = s.st.SaveDraft(ctx, it.ID, it.Kind, c.fields, base, user.ID, now); err == nil {
			it, err = s.st.Item(ctx, id)
		}
		if err == nil {
			base = it.Current
		}
	}
	if err == nil && publish {
		done = "published"
		err = s.republish(func(check func(*Content) error) error {
			return s.st.Publish(ctx, it.ID, base, user.ID, now, check)
		})
	}

	var problems *contentError
	switch {
	case err == nil:
		s.redirectDone(w, r, user, it.ID, done)
	case errors.Is(err, errConflict):
		s.itemPage(w, r, http.StatusConflict, user, &submitted, vals, c,
			"Someone else changed this while you were editing, so nothing was saved. Copy your text somewhere safe, open this item again, and make your changes to the newer version.")
	case errors.As(err, &problems): // the whole site wouldn't pass its checks with this change
		s.itemPage(w, r, http.StatusUnprocessableEntity, user, it, vals, c,
			"Saved as a draft, but not published: the site wouldn't be right with this change. "+problems.summary())
	default:
		s.editFailed(w, r, err)
	}
}

// withdrawn answers a request to discard the item's draft or to take the item
// off the site, given how that went (err). If it worked, the browser goes on to
// item next (0: the list of content) with the confirmation named by done.
func (s *Server) withdrawn(w http.ResponseWriter, r *http.Request, user *User, it *Item, next int64, done string, err error) {
	var problems *contentError
	switch {
	case err == nil:
		s.redirectDone(w, r, user, next, done)
	case errors.Is(err, errConflict):
		s.storedItemPage(w, r, http.StatusConflict, user, it,
			"Someone else changed this just now, so nothing was done. This is the newer version: check it, then try again.")
	case errors.As(err, &problems):
		s.storedItemPage(w, r, http.StatusUnprocessableEntity, user, it,
			"Not taken off the site: the site wouldn't be right without it. "+problems.summary())
	default:
		s.editFailed(w, r, err)
	}
}

// redirectDone sends the browser on after a change that worked: to the item's page,
// or to the list of content when itemID is 0, with the confirmation named by done.
func (s *Server) redirectDone(w http.ResponseWriter, r *http.Request, user *User, itemID int64, done string) {
	s.log.InfoContext(r.Context(), "content changed", "user", user.ID, "item", itemID, "result", done)
	to := "/"
	if itemID != 0 {
		to = "/items/" + strconv.FormatInt(itemID, 10)
	}
	http.Redirect(w, r, to+"?done="+done, http.StatusSeeOther)
}

// editFailed answers a change that failed for a reason the person can't fix in
// the form.
func (s *Server) editFailed(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errNotWritten) {
		s.log.ErrorContext(r.Context(), "site not written", "path", r.Pattern, "error", err.Error())
		s.message(w, r, http.StatusInternalServerError, "Saved, but the site wasn't updated",
			"Your change is saved, but the site's pages couldn't be written, so the site still shows the old ones. "+
				"To try again, open the site's general text and choose “Save and publish” without changing anything. "+
				"If that fails too, tell the person who runs the site.")
		return
	}
	if errors.Is(err, errNotFound) {
		s.message(w, r, http.StatusNotFound, "Not found", "That item, or its draft, isn't there any more.")
		return
	}
	s.fail(w, r, err)
}

// signedOutWithText answers a save from someone whose session has ended. It shows
// what they typed, so that an hour's writing isn't lost with the session: they can
// copy it, sign in and paste it back. Only the person who sent the text sees it.
func (s *Server) signedOutWithText(w http.ResponseWriter, r *http.Request) {
	v := &messageView{view: view{Title: "Signed out"},
		Message: "You're signed out, so nothing was saved. Copy your text from below, sign in, and paste it back into the form."}
	// The item isn't looked up for someone who isn't signed in, so its kind isn't
	// known here: show every field of any kind's form that came with a value.
	seen := map[string]bool{}
	for _, kind := range []string{kindSite, kindEvent, kindNews} {
		for _, f := range forms[kind].fields(submittedValues(r, forms[kind]), nil) {
			if f.Value != "" && !seen[f.Name] {
				seen[f.Name] = true
				v.Fields = append(v.Fields, f)
			}
		}
	}
	s.render(w, r, http.StatusUnauthorized, "message", v)
}

// republish makes a change to what's on the site and then writes the site's
// pages again. do gets a check to run on the site's content as it would be: the
// check builds every page, so a change that can't be shown is never kept. One
// change at a time, here or in another process (the render command, say).
func (s *Server) republish(do func(check func(*Content) error) error) error {
	unlock, err := lockOutput(s.out)
	if err != nil {
		return err
	}
	defer unlock()
	var files map[string][]byte
	err = do(func(c *Content) error {
		if c.Photo != nil {
			if err := c.Photo.ReadFile(s.data); err != nil {
				return err
			}
		}
		var err error
		files, err = build(c, s.now())
		return err
	})
	if err != nil {
		return err
	}
	if err := writeFiles(s.out, files); err != nil {
		return fmt.Errorf("%w: %w", errNotWritten, err)
	}
	return nil
}

// errNotWritten means a change to what's on the site was saved, but the site's
// pages couldn't be written afterwards, so the site still shows the old ones.
var errNotWritten = errors.New("the change is saved, but the site's pages weren't written")

// shownVersion is one line in an item's history.
type shownVersion struct {
	ID      int64
	SavedAt string
	SavedBy string
	Marks   []string // "on the site", "current draft"
	Fields  []field  // the fields that have a value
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
			shown.Marks = append(shown.Marks, "on the site")
		}
		if ver.ID == it.Draft {
			shown.Marks = append(shown.Marks, "current draft")
		}
		vals, err := forms[it.Kind].values(ver.Data)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		for _, f := range forms[it.Kind].fields(vals, nil) {
			if f.Value != "" {
				shown.Fields = append(shown.Fields, f)
			}
		}
		v.Versions = append(v.Versions, shown)
	}
	s.render(w, r, http.StatusOK, "history", v)
}

// copyVersion copies an earlier version into the item's draft. Nothing on the site
// changes until that draft is published.
func (s *Server) copyVersion(w http.ResponseWriter, r *http.Request) {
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
		s.message(w, r, http.StatusConflict, "Changed meanwhile", "Someone else changed this item after you opened its history, so nothing was copied. Open the history again and retry.")
	default:
		s.editFailed(w, r, err)
	}
}
