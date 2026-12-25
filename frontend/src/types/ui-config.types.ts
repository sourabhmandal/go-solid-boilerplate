/**
 * Known UI config keys matching go-backend-template's internal/uiconfig/default_rules.go.
 * Add new backend permission keys here as you extend the application.
 */
export type KnownUIConfigKey =
  | "sidebar_nav_home"
  | "sidebar_nav_users"
  | "user_list"
  | "user_view_detail"
  | "user_edit"
  | "user_edit_role"
  | "user_delete";

/**
 * Either a known backend permission key or any custom string key.
 */
export type UIConfigKey = KnownUIConfigKey | (string & {});

/**
 * Flattened permission map returned by GET /api/config.
 */
export type UIConfigMap = Record<string, boolean>;
