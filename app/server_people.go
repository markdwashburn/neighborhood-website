package main

// The People pages, for admins: who can sign in, inviting someone, resetting a
// person's sign-in, changing a role, and deactivating or reactivating an account.
// Nothing is emailed: an invite or reset makes a one-time link, shown once, for
// the admin to pass on.

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// listedPerson is one line of the list of people.
type listedPerson struct {
	*User
	Status string
	Tone   string // how the status looks: "ok", "wait" or "off"
	You    bool
}

// peopleView is the list of people, by role.
type peopleView struct {
	view
	Admins, Editors []listedPerson
}

// personView is one person's page.
type personView struct {
	view
	Person listedPerson
}

// inviteView is the invite form, with what was typed.
type inviteView struct {
	view
	Name, Email string
	Role        Role
}

// accountStatus says in a few words where a person's account stands, and how
// that status looks: "ok", "wait" or "off".
func accountStatus(u *User) (status, tone string) {
	switch {
	case u.Disabled && !u.Enrolled():
		return "Deactivated, never set up", "off"
	case u.Disabled:
		return "Deactivated", "off"
	case !u.Enrolled():
		return "Invited, not set up yet", "wait"
	}
	return "Active", "ok"
}

// listPerson returns the person as the People pages show them to that admin.
func listPerson(u, admin *User) listedPerson {
	status, tone := accountStatus(u)
	return listedPerson{u, status, tone, u.ID == admin.ID}
}

func (s *Server) people(w http.ResponseWriter, r *http.Request) {
	admin := s.confirmed(w, r, PermManageUsers)
	if admin == nil {
		return
	}
	users, err := s.st.Users(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := &peopleView{view: view{Title: "People", User: admin}}
	for _, u := range users {
		if p := listPerson(u, admin); u.Role == RoleAdmin {
			v.Admins = append(v.Admins, p)
		} else {
			v.Editors = append(v.Editors, p)
		}
	}
	s.render(w, r, http.StatusOK, "people", v)
}

func (s *Server) inviteForm(w http.ResponseWriter, r *http.Request) {
	if admin := s.confirmed(w, r, PermManageUsers); admin != nil {
		s.render(w, r, http.StatusOK, "invite", &inviteView{view: view{Title: "Invite someone", User: admin}, Role: RoleEditor})
	}
}

func (s *Server) invite(w http.ResponseWriter, r *http.Request) {
	admin := s.confirmed(w, r, PermManageUsers)
	if admin == nil {
		return
	}
	ctx := r.Context()
	v := &inviteView{view: view{Title: "Invite someone", User: admin},
		Name: strings.TrimSpace(r.PostFormValue("name")), Email: normalizeEmail(r.PostFormValue("email")), Role: Role(r.PostFormValue("role"))}
	err := checkName(v.Name)
	if err == nil {
		err = checkEmail(v.Email)
	}
	if err == nil && !v.Role.Valid() {
		err = errors.New("choose a role")
	}
	if err == nil {
		// Adding the person here, before making their link, means that two admins
		// inviting the same address at the same moment can't both succeed.
		_, err = s.st.CreateUser(ctx, v.Email, v.Name, v.Role, s.now())
		if err != nil && !errors.Is(err, errEmailTaken) {
			s.fail(w, r, err)
			return
		}
	}
	if err != nil {
		v.Problem = "Not invited: " + err.Error() + "."
		s.render(w, r, http.StatusBadRequest, "invite", v)
		return
	}
	s.newLink(w, r, admin, "Invited", &User{Email: v.Email, Name: v.Name, Role: v.Role}, false)
}

// newLink makes a one-time enrollment link for the person and shows it, once,
// for the admin to pass on. With reset, it first removes what the person signs
// in with.
func (s *Server) newLink(w http.ResponseWriter, r *http.Request, admin *User, title string, user *User, reset bool) {
	link, err := Invite(r.Context(), s.st, admin.ID, user.Email, user.Name, user.Role, reset, s.base, s.now())
	var no refused
	switch {
	case errors.Is(err, errNotAllowed): // another admin changed this admin's account a moment ago
		s.message(w, r, http.StatusForbidden, "Not allowed", "Your account isn't allowed to do that.")
		return
	case errors.As(err, &no) || errors.Is(err, errEmailTaken): // someone changed the person's account a moment ago
		s.message(w, r, http.StatusConflict, "No link made", "This account was changed a moment ago, so no link was made. Open it again from People.")
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.log.InfoContext(r.Context(), "enrollment link made", "user", admin.ID, "reset", reset)
	s.render(w, r, http.StatusOK, "message", &messageView{
		view: view{Title: title, User: admin},
		Message: fmt.Sprintf("Send this link to %s yourself: it isn't emailed. It works once, within %.0f minutes, and is shown only once. "+
			"Anyone who has it can set up that account, so send it somewhere only they will read it.", user.Name, enrollmentFor.Minutes()),
		Fields: []field{{Name: "link", Label: "Link for " + user.Name, Value: link}},
	})
}

// person returns the person a People page is about. If there's no such person,
// it answers the request and returns nil.
func (s *Server) person(w http.ResponseWriter, r *http.Request) *User {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		id = 0 // nobody has it
	}
	user, err := s.st.UserByID(r.Context(), id)
	if errors.Is(err, errNotFound) {
		s.message(w, r, http.StatusNotFound, "Not found", "There's no such person.")
		return nil
	}
	if err != nil {
		s.fail(w, r, err)
		return nil
	}
	return user
}

func (s *Server) showPerson(w http.ResponseWriter, r *http.Request, status int, admin, user *User, problem, notice string) {
	s.render(w, r, status, "person", &personView{
		view:   view{Title: user.Name, User: admin, Problem: problem, Notice: notice},
		Person: listPerson(user, admin)})
}

func (s *Server) personPage(w http.ResponseWriter, r *http.Request) {
	admin := s.confirmed(w, r, PermManageUsers)
	if admin == nil {
		return
	}
	if user := s.person(w, r); user != nil {
		s.showPerson(w, r, http.StatusOK, admin, user, "", "")
	}
}

// changePerson carries out one of the buttons on a person's page. Nobody can
// change their own account here, so there's always an admin left.
func (s *Server) changePerson(w http.ResponseWriter, r *http.Request) {
	admin := s.confirmed(w, r, PermManageUsers)
	if admin == nil {
		return
	}
	user := s.person(w, r)
	if user == nil {
		return
	}
	ctx, now := r.Context(), s.now()
	refuse := func(problem string) { s.showPerson(w, r, http.StatusBadRequest, admin, user, problem, "") }
	if user.ID == admin.ID {
		refuse("You can't change your own account here. Another admin can.")
		return
	}
	action, role := r.PostFormValue("action"), Role(r.PostFormValue("role"))
	var err error
	var notice string
	switch {
	case action == "off" && !user.Disabled:
		err = s.st.SetDisabled(ctx, admin.ID, user.ID, true, now)
		notice = "The account is deactivated, and signed out everywhere."
	case action == "on" && user.Disabled:
		err = s.st.SetDisabled(ctx, admin.ID, user.ID, false, now)
		notice = "The account is active again."
	case action == "role" && role.Valid():
		err = s.st.SetRole(ctx, admin.ID, user.ID, role, now)
		notice = "Role changed."
	case action == "link" && !user.Enrolled() && !user.Disabled:
		s.newLink(w, r, admin, "New sign-up link", user, false)
		return
	case action == "reset" && user.Enrolled() && !user.Disabled:
		s.newLink(w, r, admin, "New sign-up link", user, true)
		return
	default:
		refuse("That can't be done for this account as it is now.")
		return
	}
	if err == nil {
		user, err = s.st.UserByID(ctx, user.ID)
	}
	if errors.Is(err, errNotAllowed) { // another admin changed this admin's account a moment ago
		s.message(w, r, http.StatusForbidden, "Not allowed", "Your account isn't allowed to do that.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.InfoContext(ctx, "account changed", "user", admin.ID, "person", user.ID, "action", action)
	s.showPerson(w, r, http.StatusOK, admin, user, "", notice)
}
