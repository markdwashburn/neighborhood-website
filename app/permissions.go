package main

import "strings"

// Who may do what. A permission names one action; a role is a named set of
// permissions; each person has one role. Anything not listed here is refused.

// Permission names one action that a signed-in person may be allowed to do.
type Permission string

// The permissions.
const (
	PermEditContent Permission = "content.edit"    // change drafts
	PermPublish     Permission = "content.publish" // put a draft on the site
	PermManageUsers Permission = "users.manage"    // invite people and change their accounts
)

// Role is a named set of permissions, as stored in users.role.
type Role string

// The roles.
const (
	RoleEditor Role = "editor"
	RoleAdmin  Role = "admin"
)

// rolePermissions lists what each role may do. The table under the role chooser
// (editor/layout.html) says the same in words: change both together.
var rolePermissions = map[Role][]Permission{
	RoleEditor: {PermEditContent, PermPublish},
	RoleAdmin:  {PermEditContent, PermPublish, PermManageUsers},
}

// Label is the role's name as pages show it: "Editor", "Admin".
func (r Role) Label() string {
	if r == "" {
		return ""
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// Can reports whether the role includes the permission. An unknown role or
// permission gets false.
func (r Role) Can(p Permission) bool {
	for _, have := range rolePermissions[r] {
		if have == p {
			return true
		}
	}
	return false
}

// Valid reports whether the role is one of the roles above.
func (r Role) Valid() bool {
	_, ok := rolePermissions[r]
	return ok
}

// ManagesUsers reports whether the person may invite people and change their
// accounts; the editor's header uses it to decide whether to link to People.
func (u *User) ManagesUsers() bool { return u.Role.Can(PermManageUsers) }

// Enrolled reports whether the person has set up their sign-in.
func (u *User) Enrolled() bool { return u.PasswordHash != "" }
