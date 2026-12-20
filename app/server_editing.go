package main

// Saving in the editor: what happens when a form is sent. A save stores a draft;
// other buttons publish the saved draft, discard it, or unpublish the item. Every
// request needs a signed-in person with the right permission (allowed, in
// server_auth.go). The pages that show the forms are in server_items.go, and what each kind
// of item's form holds is described in forms.go.

import (
	"errors"
	"net/http"
	"strconv"
)

// saveItem handles every button on an item's page: save a draft, publish the
// saved draft, discard the draft, or unpublish the item.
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
	// base is the version the person's page was loaded with.
	base, _ := strconv.ParseInt(r.PostFormValue("base"), 10, 64)
	if made := s.madeBy(r, it); made != nil {
		// This "new item" form was already saved once: save to the item it made.
		it, base = made, made.Current
	}
	action := r.PostFormValue("action")
	if (action == "publish" || action == "unpublish") && !s.may(w, r, user, PermPublish) {
		return
	}
	switch action {
	case "save":
		s.saveFields(w, r, user, it, base)
	case "publish":
		s.publishDraft(w, r, user, it, base)
	case "discard":
		err := s.st.DiscardDraft(r.Context(), it.ID, base, user.ID, s.now())
		next := it.ID
		if it.Published == 0 {
			next = 0 // the item was only ever a draft: it's gone from the editor
		}
		s.removed(w, r, user, it, next, "discarded", err)
	case "unpublish":
		err := s.republish(func(check func(*Content) error) error {
			return s.st.Unpublish(r.Context(), it.ID, base, user.ID, s.now(), check)
		})
		s.removed(w, r, user, it, it.ID, "unpublished", err)
	default:
		s.message(w, r, http.StatusBadRequest, "Something went wrong", "The editor didn't recognize that request. Go back and try again.")
	}
}

// saveFields saves the submitted fields as the item's draft. Publishing is a
// separate step, from the page that shows the saved draft's preview.
func (s *Server) saveFields(w http.ResponseWriter, r *http.Request, user *User, it *Item, base int64) {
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
	id, err := s.st.SaveDraft(r.Context(), it.ID, it.Kind, c.fields, base, user.ID, s.now())
	switch {
	case err == nil:
		s.remember(r, it, id)
		s.log.InfoContext(r.Context(), "content changed", "user", user.ID, "item", id, "result", "saved")
		http.Redirect(w, r, "/items/"+strconv.FormatInt(id, 10)+"/preview?done=saved", http.StatusSeeOther)
	case errors.Is(err, errConflict):
		// The item as the person's page had it: if someone else has changed it
		// since, the page shown again must still be refused when it's saved again.
		submitted := *it
		submitted.Current = base
		s.itemPage(w, r, http.StatusConflict, user, &submitted, vals, c,
			"Someone else changed this while you were editing, so nothing was saved. Copy your text somewhere safe, open this item again, and make your changes to the newer version.")
	default:
		s.editFailed(w, r, err)
	}
}

// removed answers a request to discard the item's draft or to unpublish the
// item, given how that went (err). If it worked, the browser goes on to
// item next (0: the list of content) with the confirmation named by done.
func (s *Server) removed(w http.ResponseWriter, r *http.Request, user *User, it *Item, next int64, done string, err error) {
	var problems *contentError
	switch {
	case err == nil:
		s.redirectDone(w, r, user, next, done)
	case errors.Is(err, errConflict):
		s.storedItemPage(w, r, http.StatusConflict, user, it,
			"Someone else changed this just now, so nothing was done. This is the newer version: check it, then try again.")
	case errors.As(err, &problems):
		s.storedItemPage(w, r, http.StatusUnprocessableEntity, user, it,
			"Not unpublished: the site wouldn't be right without it. "+problems.summary())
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
		s.log.ErrorContext(r.Context(), "site not written", "route", r.Pattern, "error", err.Error())
		s.message(w, r, http.StatusInternalServerError, "Saved, but the site wasn't updated",
			"Your change is saved, but the site's pages couldn't be written, so the site still shows the old ones. "+
				"Tell the person who runs the site. The pages catch up at the next publish that works, or when the site is restarted.")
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
