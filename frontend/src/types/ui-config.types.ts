import { z } from "zod";

/**
 * Known UI config keys matching go-backend-template's internal/uiconfig/default_rules.go.
 * Add new backend permission keys here as you extend the application.
 */
export const knownUIConfigKeySchema = z.enum([
  "sidebar_nav_home",
  "sidebar_nav_users",
  "user_list",
  "user_view_detail",
  "user_edit",
  "user_edit_role",
  "user_delete",
  "sidebar_nav_aws_accounts",
  "aws_view_accounts",
  "aws_manage_accounts",
]);
export type KnownUIConfigKey = z.infer<typeof knownUIConfigKeySchema>;

/**
 * Either a known backend permission key or any custom string key.
 */
export type UIConfigKey = KnownUIConfigKey | (string & {});

/**
 * Flattened permission map returned by GET /api/config.
 */
export const uiConfigMapSchema = z.record(z.string(), z.boolean());
export type UIConfigMap = z.infer<typeof uiConfigMapSchema>;
