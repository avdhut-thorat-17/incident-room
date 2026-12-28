package access

import "testing"

func TestRoleMatrix(t *testing.T) {
	tests := []struct {
		action Action
		want   map[Role]bool
	}{
		{
			action: ActionViewShared,
			want:   map[Role]bool{RoleOwner: true, RoleOperator: true, RoleResponder: true, RoleObserver: true},
		},
		{
			action: ActionContribute,
			want:   map[Role]bool{RoleOwner: true, RoleOperator: true, RoleResponder: true, RoleObserver: true},
		},
		{
			action: ActionEditZones,
			want:   map[Role]bool{RoleOwner: true, RoleOperator: true, RoleResponder: true, RoleObserver: false},
		},
		{
			action: ActionManageDrones,
			want:   map[Role]bool{RoleOwner: true, RoleOperator: true, RoleResponder: false, RoleObserver: false},
		},
		{
			action: ActionManageInvites,
			want:   map[Role]bool{RoleOwner: true, RoleOperator: false, RoleResponder: false, RoleObserver: false},
		},
		{
			action: ActionRemoveMember,
			want:   map[Role]bool{RoleOwner: true, RoleOperator: false, RoleResponder: false, RoleObserver: false},
		},
		{
			action: ActionCloseIncident,
			want:   map[Role]bool{RoleOwner: true, RoleOperator: false, RoleResponder: false, RoleObserver: false},
		},
		{
			action: ActionTransferCommand,
			want:   map[Role]bool{RoleOwner: true, RoleOperator: false, RoleResponder: false, RoleObserver: false},
		},
	}

	for _, tc := range tests {
		for role, want := range tc.want {
			if got := Can(role, tc.action); got != want {
				t.Errorf("Can(%q, %q) = %v, want %v", role, tc.action, got, want)
			}
		}
	}
}

func TestIsValidInviteRole(t *testing.T) {
	if IsValidInviteRole(RoleOwner) {
		t.Fatal("owner must never be invitable")
	}
	for _, r := range []Role{RoleOperator, RoleResponder, RoleObserver} {
		if !IsValidInviteRole(r) {
			t.Fatalf("expected %q to be valid invite role", r)
		}
	}
	if IsValidInviteRole(Role("admin")) {
		t.Fatal("unexpected role should be invalid")
	}
}
