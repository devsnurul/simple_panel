package identity

import "slices"

type Role string

const (
	Owner     Role = "owner"
	Admin     Role = "admin"
	Developer Role = "developer"
	Operator  Role = "operator"
	Viewer    Role = "viewer"
)

type Permission string

const (
	ReadUsers   Permission = "users.read"
	ManageUsers Permission = "users.manage"
	ReadAudit   Permission = "audit.read"
	ReadTasks   Permission = "tasks.read"
	ManageTasks Permission = "tasks.manage"

	ReadServers   Permission = "servers.read"
	ManageServers Permission = "servers.manage"

	// ConnectAI lets a user connect AI applications that act with their rights.
	ConnectAI Permission = "ai.connect"
	ManageAI  Permission = "ai.manage"
)

var rolePermissions = map[Role][]Permission{
	Owner:     {ReadUsers, ManageUsers, ReadAudit, ReadTasks, ManageTasks, ReadServers, ManageServers, ConnectAI, ManageAI},
	Admin:     {ReadUsers, ManageUsers, ReadAudit, ReadTasks, ManageTasks, ReadServers, ManageServers, ConnectAI, ManageAI},
	Developer: {ReadTasks, ReadServers, ConnectAI},
	Operator:  {ReadTasks, ManageTasks, ReadServers, ConnectAI},
	Viewer:    {ReadTasks, ReadServers, ConnectAI},
}

func (r Role) Valid() bool { _, ok := rolePermissions[r]; return ok }

func (r Role) Permissions() []Permission { return rolePermissions[r] }

func (r Role) Can(p Permission) bool { return slices.Contains(rolePermissions[r], p) }

// canAssign reports whether r may give, or act on an account that has, the
// target role. Administrators must not be able to create or remove their peers
// or owners.
func (r Role) canAssign(target Role) bool {
	return r == Owner || (r == Admin && target != Owner && target != Admin)
}
