package main

import "testing"

// TestRoleCan checks each role's permissions, and that anything unknown is refused.
func TestRoleCan(t *testing.T) {
	tests := []struct {
		role Role
		perm Permission
		want bool
	}{
		{RoleEditor, PermEditContent, true},
		{RoleEditor, PermPublish, true},
		{RoleEditor, PermManageUsers, false},
		{RoleAdmin, PermManageUsers, true},
		{RoleAdmin, PermEditContent, true},
		{RoleAdmin, "content.delete-everything", false},
		{"owner", PermEditContent, false},
		{"", PermEditContent, false},
	}
	for _, tt := range tests {
		if got := tt.role.Can(tt.perm); got != tt.want {
			t.Errorf("Role(%q).Can(%q) = %v, want %v", tt.role, tt.perm, got, tt.want)
		}
	}
	if Role("owner").Valid() || !RoleAdmin.Valid() {
		t.Error("Valid() should accept only the listed roles")
	}
}
