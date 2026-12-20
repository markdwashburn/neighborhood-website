package main

// Remembering which item each "new item" form made, so that a form sent twice
// doesn't make two items.

import (
	"net/http"
)

// maxAdded is how many "new item" forms the editor remembers at once.
const maxAdded = 500

// remember notes that the "new item" form in the request made the item id.
func (s *Server) remember(r *http.Request, it *Item, id int64) {
	token := r.PostFormValue("token")
	if it.ID != 0 || token == "" || len(token) > 64 {
		return
	}
	s.addedMu.Lock()
	defer s.addedMu.Unlock()
	if len(s.added) >= maxAdded {
		clear(s.added) // rare, and the cost is only a possible second draft
	}
	s.added[token] = id
}

// madeBy returns the item that the "new item" form in the request made when it
// was saved before, or nil: it's not a new-item form, it wasn't saved, or that
// item is gone.
func (s *Server) madeBy(r *http.Request, it *Item) *Item {
	token := r.PostFormValue("token")
	if it.ID != 0 || token == "" {
		return nil
	}
	s.addedMu.Lock()
	id, ok := s.added[token]
	s.addedMu.Unlock()
	if !ok {
		return nil
	}
	made, err := s.st.Item(r.Context(), id)
	if err != nil || made.Kind != it.Kind {
		return nil
	}
	return made
}
