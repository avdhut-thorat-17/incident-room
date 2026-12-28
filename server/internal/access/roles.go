package access

// Role identifies a participant's scoped role inside one incident (§6.1).
type Role string

const (
	RoleOwner     Role = "owner"
	RoleOperator  Role = "operator"
	RoleResponder Role = "responder"
	RoleObserver  Role = "observer"
)

// IsValidInviteRole reports whether a role can be granted via an invite link.
// Owners are created only when starting an incident, never via invite.
func IsValidInviteRole(r Role) bool {
	switch r {
	case RoleOperator, RoleResponder, RoleObserver:
		return true
	default:
		return false
	}
}

// Action identifies an operation governed by the role matrix in §6.1.
type Action string

const (
	ActionViewShared      Action = "view_shared"
	ActionContribute      Action = "contribute"
	ActionSharePosition   Action = "share_position"
	ActionEditZones       Action = "edit_zones"
	ActionManageDrones    Action = "manage_drones"
	ActionManageInvites   Action = "manage_invites"
	ActionRemoveMember    Action = "remove_member"
	ActionCloseIncident   Action = "close_incident"
	ActionTransferCommand Action = "transfer_command"
	ActionUpdateStatus    Action = "update_status"
	ActionManageGroups    Action = "manage_groups"
	ActionManageRollcall  Action = "manage_rollcall"
)

// Can checks whether a role is allowed to perform an action according to §6.1.
func Can(role Role, action Action) bool {
	switch action {
	case ActionViewShared, ActionContribute, ActionSharePosition:
		// Observers may optionally share their own position (§6.1).
		return role == RoleOwner || role == RoleOperator || role == RoleResponder || role == RoleObserver
	case ActionEditZones:
		return role == RoleOwner || role == RoleOperator || role == RoleResponder
	case ActionManageDrones, ActionUpdateStatus, ActionManageGroups, ActionManageRollcall:
		return role == RoleOwner || role == RoleOperator
	case ActionManageInvites, ActionRemoveMember, ActionCloseIncident, ActionTransferCommand:
		return role == RoleOwner
	default:
		return false
	}
}
