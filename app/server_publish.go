package main

// Publishing in the editor: putting a saved draft on the site, and writing the
// site's pages again after any change to what's published.

import (
	"errors"
	"fmt"
	"net/http"
)

// publishDraft puts the item's saved draft on the site: the version whose
// preview the page showed. Fields typed since that save are not part of it.
func (s *Server) publishDraft(w http.ResponseWriter, r *http.Request, user *User, it *Item, base int64) {
	ctx := r.Context()
	if it.ID == 0 {
		s.message(w, r, http.StatusBadRequest, "Save the draft first", "A new item is published from its preview. Go back and select “Save and preview”.")
		return
	}
	if it.Draft == 0 { // a second press of the button, say
		s.redirectDone(w, r, user, it.ID, "same")
		return
	}
	err := s.republish(func(check func(*Content) error) error {
		return s.st.Publish(ctx, it.ID, base, user.ID, s.now(), check)
	})
	var problems *contentError
	switch {
	case err == nil:
		s.redirectDone(w, r, user, it.ID, "published")
	case errors.Is(err, errConflict):
		s.storedItemPage(w, r, http.StatusConflict, user, it,
			"Someone else changed this just now, so nothing was published. This is the newer version: check it, then try again.")
	case errors.As(err, &problems): // the whole site wouldn't pass its checks with this change
		s.storedItemPage(w, r, http.StatusUnprocessableEntity, user, it,
			"Not published: the site wouldn't be right with this change. It's still saved as a draft. "+problems.summary())
	default:
		s.editFailed(w, r, err)
	}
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
		s.behind.Store(true)
		return fmt.Errorf("%w: %w", errNotWritten, err)
	}
	s.behind.Store(false)
	return nil
}

// errNotWritten means a change to what's on the site was saved, but the site's
// pages couldn't be written afterwards, so the site still shows the old ones.
var errNotWritten = errors.New("the change is saved, but the site's pages weren't written")
