package uiconfig

// registerDefaultRules defines starter UI permission flags.
// Extend or replace these groups with your application's feature flags and role rules.
func (r *registry) registerDefaultRules() {
	NewGroup("sidebar").
		WithComponent("nav_home", Always(true)).
		WithComponent("nav_users", RequireRole("ADMIN")).
		WithComponent("nav_aws_accounts", RequirePermission("aws_account#read")).
		Register(r)

	NewGroup("aws").
		WithComponent("view_accounts", RequirePermission("aws_account#read")).
		WithComponent("manage_accounts", RequirePermission("aws_account#manage")).
		Register(r)

	NewGroup("user").
		WithComponent("list", RequireRole("ADMIN")).
		WithComponent("view_detail", RequireRoleOrSelf("ADMIN")).
		WithComponent("edit", RequireRoleOrSelf("ADMIN")).
		WithComponent("edit_role", RequireRole("ADMIN")).
		WithComponent("delete", RequireRole("ADMIN")).
		Register(r)
}
