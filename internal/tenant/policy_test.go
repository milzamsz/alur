package tenant

import "testing"

func TestCanMatrix(t *testing.T) {
	pub := func(role string) ProjectAccess { return ProjectAccess{"public", role} }
	priv := func(role string) ProjectAccess { return ProjectAccess{"private", role} }
	cases := []struct {
		name                       string
		actor                      string
		p                          ProjectAccess
		view, comment, edit, admin bool
	}{
		{"owner private no row", RoleOwner, priv(""), true, true, true, true},
		{"admin public", RoleAdmin, pub(""), true, true, true, true},
		{"member public no row", RoleMember, pub(""), true, true, true, false},
		{"member private no row", RoleMember, priv(""), false, false, false, false},
		{"member private as member", RoleMember, priv("member"), true, true, true, false},
		{"member private as project admin", RoleMember, priv("admin"), true, true, true, true},
		{"member public as viewer", RoleMember, pub("viewer"), true, false, false, false},
		{"guest public no row", RoleGuest, pub(""), false, false, false, false},
		{"guest viewer", RoleGuest, priv("viewer"), true, false, false, false},
		{"guest commenter", RoleGuest, priv("commenter"), true, true, false, false},
		{"guest editor", RoleGuest, priv("editor"), true, true, true, false},
	}
	for _, c := range cases {
		a := Actor{Role: c.actor}
		got := [4]bool{a.Can(View, c.p), a.Can(Comment, c.p), a.Can(Edit, c.p), a.Can(Admin, c.p)}
		want := [4]bool{c.view, c.comment, c.edit, c.admin}
		if got != want {
			t.Errorf("%s: got %v want %v", c.name, got, want)
		}
	}
}

func TestGuestsCannotCreateProjectsOrManageMembers(t *testing.T) {
	g := Actor{Role: RoleGuest}
	if g.CanCreateProject() || g.CanManageMembers() {
		t.Fatal("guests must not create projects or manage members")
	}
	if !(Actor{Role: RoleMember}).CanCreateProject() || (Actor{Role: RoleMember}).CanManageMembers() {
		t.Fatal("members create projects but do not manage members")
	}
}
