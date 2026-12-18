package main

// Saving in the editor: what happens when a form is sent. A save stores a draft or
// publishes; other buttons discard a draft or take an item off the site. Every
// request needs a signed-in person with the right permission (allowed, in
// server.go). The pages that show the forms are in server_items.go, and what each kind
// of item's form holds is described in forms.go.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
)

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
