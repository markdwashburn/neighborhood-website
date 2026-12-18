package main

// Who may do what. A permission names one action; a role is a named set of
// permissions; each person has one role. Anything not listed here is refused.

// Permission names one action that a signed-in person may be allowed to do.
type Permission string

// The permissions.
const (
	PermEditContent Permission = "content.edit"    // change drafts
	PermPublish     Permission = "content.publish" // put a draft on the site
	PermManageUsers Permission = "users.manage"    // invite and remove people
)

// Role is a named set of permissions, as stored in users.role.
type Role string

// The roles.
const (
	RoleEditor Role = "editor"
	RoleAdmin  Role = "admin"
)

// rolePermissions lists what each role may do.
var rolePermissions = map[Role][]Permission{
	RoleEditor: {PermEditContent, PermPublish},
	RoleAdmin:  {PermEditContent, PermPublish, PermManageUsers},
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
