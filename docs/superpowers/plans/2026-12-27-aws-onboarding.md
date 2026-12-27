# AWS Onboarding Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let a workspace admin connect AWS accounts (single or Organization) through a read-only `KumoLensReadOnly` role and see a verified coverage screen.

**Architecture:** A CloudFormation template in `deploy/` creates the role. A new Go package `internal/awsaccounts/` holds the coverage model, the AWS prober (STS AssumeRole + probe calls), the checker (org sync + per-account checks, run in a background goroutine under a DB-held claim), the service (external ID, connections, rechecks) and Gin handlers. Next.js pages under `/aws-accounts` show the connect flow and the coverage table, polling while checks run.

**Tech Stack:** Go 1.26, Gin, pgx/v5, sqlc, golang-migrate, AWS SDK for Go v2; Next.js 16, React 19, Zod, TanStack Query, shadcn/ui.

**Spec:** `docs/superpowers/specs/2026-12-27-aws-onboarding-design.md`

## Global Constraints

- Role name is always `KumoLensReadOnly`; ARN = `arn:aws:iam::<account_id>:role/KumoLensReadOnly`.
- Template uses managed policy `arn:aws:iam::aws:policy/job-function/ViewOnlyAccess` plus an inline read-only policy; no resources other than the IAM role; no write or data-read actions.
- Template parameter `ExternalId` has no default; scanner principal is the placeholder `__KUMOLENS_SCANNER_PRINCIPAL_ARN__` substituted at publish time.
- New env vars, required, no defaults, fail fast: `AWS_SCANNER_PRINCIPAL_ARN`, `AWS_ONBOARDING_TEMPLATE_URL`. Scanner AWS credentials/region come from the SDK default chain (`AWS_REGION` etc.); startup fails if the resolved region is empty.
- Realm always comes from the authenticated principal (`security.PrincipalFromGin(c)` → `Principal.Realm`), never from request input.
- Permissions: `aws_account#read` (list) and `aws_account#manage` (onboarding info, connect, recheck, delete).
- All errors are `*core.AppError` sent via `core.RespondWithError` / `core.RespondWithAppError`; DTO JSON tags are `snake_case`; frontend DTOs are `camelCase` Zod schemas.
- Claim staleness: 15 minutes. Background check context timeout: 14 minutes.
- Concurrency: 5 accounts at a time per check run, 8 regions at a time per account, 15s timeout per AWS call.
- Backend verification: `go vet ./... && go test -race ./...`. Frontend verification: `cd frontend && npm test && npx tsc --noEmit && npm run lint && npm run build`.

## Review Focus

1. An account ID typed as `1234-5678-9012` or with spaces is accepted as `123456789012`; 11/13 digits or letters return 400 (Task 6 test `TestCreateConnection_NormalizesAndValidatesAccountID`; Task 8 test for the frontend helper).
2. Recheck clicked twice, or from two tabs/instances, returns 409 and never runs two checks; a claim left by a crashed instance is reclaimable after 15 minutes (Task 2 query, Task 6 test `TestRecheck_ConflictWhenClaimed`).
3. An Organization with more accounts than one `ListAccounts` page, and with SUSPENDED accounts, syncs fully and does not probe suspended ones (Task 5 test `TestRunConnection_OrgSyncPaginatesAndSkipsSuspended`; Task 4 prober paginates).
4. Stack deployed with a wrong external ID, or StackSet deployed but the management-account stack missing, shows `not_connected` with a fix hint, not a generic error (Task 3 test `TestClassifyAssumeRoleError`; Task 5 test `TestRunConnection_RoleFailureMarksRestUnknown`).
5. A connection ID or account ID from another realm returns 404 on delete/recheck, never acts (Task 6 test `TestDeleteConnection_OtherRealmNotFound`, `TestRecheck_AccountFromOtherRealmNotFound`).

---

## File Structure

| Path | Responsibility |
|---|---|
| `deploy/cloudformation/kumolens-readonly-role.yaml` | The role template (with placeholder) |
| `deploy/cloudformation/template_test.go` | Static safety checks on the template |
| `Makefile` | `cfn-render` target |
| `internal/config/config.go`, `.env.example` | New env vars + `ParseAWSOnboardingConfig` |
| `pkg/schema/migrations/000002_aws_onboarding.{up,down}.sql`, `pkg/schema/schema.sql`, `pkg/schema/queries/aws_onboarding.sql`, `internal/repository/*` (generated) | Tables and queries |
| `internal/awsaccounts/coverage.go` | Status/verdict types, verdict computation, AWS error classification, permission check catalog |
| `internal/awsaccounts/prober.go` | `Assumer`/`AccountSession` interfaces and the AWS SDK implementation |
| `internal/awsaccounts/store.go` | `Store` interface + pgx implementation with transactions |
| `internal/awsaccounts/checker.go` | Runs a check for one connection |
| `internal/awsaccounts/service.go`, `dto.go` | Business rules and DTOs |
| `internal/awsaccounts/http.go` | Gin handlers |
| `internal/uiconfig/evaluator.go`, `default_rules.go` | `RequirePermission` evaluator, new flags |
| `internal/router/router.go`, `cmd/main.go` | Wiring |
| `frontend/src/types/aws.types.ts`, `frontend/src/api/aws.ts`, `frontend/src/lib/aws-accounts.ts` (+ test), `frontend/src/routes.ts`, `frontend/src/types/ui-config.types.ts`, `frontend/src/components/app-sidebar.tsx` | Frontend data layer |
| `frontend/src/app/(protected)/aws-accounts/connect/page.tsx`, `frontend/src/components/aws/*` | Connect flow |
| `frontend/src/app/(protected)/aws-accounts/page.tsx`, `frontend/src/components/aws/coverage-*.tsx` | Coverage screen |

---

### Task 1: CloudFormation template

**Files:**
- Create: `deploy/cloudformation/kumolens-readonly-role.yaml`
- Create: `deploy/cloudformation/template_test.go` (package `cloudformation`)
- Modify: `Makefile`

**Interfaces:**
- Produces: template file path used in docs/instructions; `make cfn-render ARN=<arn> OUT=<file>`.

- [ ] **Step 1: Write the failing test** `TestReadOnlyRoleTemplate` reading the YAML as text and asserting:
  - contains `RoleName: KumoLensReadOnly`
  - contains `__KUMOLENS_SCANNER_PRINCIPAL_ARN__`
  - contains `arn:aws:iam::aws:policy/job-function/ViewOnlyAccess`
  - contains `sts:ExternalId` and `!Ref ExternalId`
  - the `ExternalId` parameter block has no `Default:`
  - exactly one `Type: AWS::IAM::Role` and no other `Type: AWS::` lines except `AWS::IAM::Role`
  - none of these substrings: `s3:GetObject`, `secretsmanager:GetSecretValue`, `dynamodb:GetItem`, `dynamodb:Query`, `dynamodb:Scan`, `ssm:GetParameter`, `kms:Decrypt`, `:Create`, `:Put`, `:Delete`, `:Update`, and no line matching `Action: "*"` or `Action: '*'`
  - contains `MaxSessionDuration: 3600` and an `Outputs` section with `RoleArn`
- [ ] **Step 2: Run** `go test ./deploy/cloudformation/ -run TestReadOnlyRoleTemplate -v` — Expected: FAIL (file missing).
- [ ] **Step 3: Write the template.** `AWSTemplateFormatVersion: "2010-09-09"`, parameter `ExternalId` (`Type: String`, `MinLength: 32`, `NoEcho: false`), one role with the trust policy from the spec, `ManagedPolicyArns: [ViewOnlyAccess]`, one inline policy `KumoLensReadOnlyExtras` with exactly these actions: `cloudwatch:GetMetricData`, `cloudwatch:GetMetricStatistics`, `cloudwatch:ListMetrics`, `ce:Get*`, `ce:Describe*`, `ce:List*`, `compute-optimizer:Get*`, `compute-optimizer:Describe*`, `cost-optimization-hub:Get*`, `cost-optimization-hub:List*`, `cloudtrail:LookupEvents`, `organizations:List*`, `organizations:Describe*`, `ec2:DescribeRegions`, `logs:DescribeLogGroups` on `Resource: "*"`. Keep the list as is (overlap with ViewOnlyAccess is harmless and makes the template self-explanatory; this overrides the spec's "drop covered actions" note — it was left to the builder).
- [ ] **Step 4: Add Makefile target** `cfn-render` (add to `.PHONY`): fails with a message if `ARN` or `OUT` is empty; `sed "s#__KUMOLENS_SCANNER_PRINCIPAL_ARN__#$(ARN)#g" deploy/cloudformation/kumolens-readonly-role.yaml > $(OUT)`.
- [ ] **Step 5: Run** the test — Expected: PASS. Run `make cfn-render ARN=arn:aws:iam::111111111111:role/scanner OUT=/tmp/kl.yaml && grep -c 111111111111 /tmp/kl.yaml` — Expected: `1`. If `cfn-lint` is installed, `cfn-lint /tmp/kl.yaml` passes.
- [ ] **Step 6: Commit** `git commit -m "feat(aws): add read-only role CloudFormation template"`.

### Task 2: Config, schema and queries

**Files:**
- Modify: `internal/config/config.go`, `internal/config/config_test.go`, `.env.example`
- Create: `pkg/schema/migrations/000002_aws_onboarding.up.sql`, `000002_aws_onboarding.down.sql`, `pkg/schema/queries/aws_onboarding.sql`
- Modify: `pkg/schema/schema.sql`; regenerate `internal/repository/`
- Create: `internal/repository/aws_onboarding_test.go`

**Interfaces:**
- Produces:
  - `config.Config` fields `AWSScannerPrincipalARN string`, `AWSOnboardingTemplateURL string` (loaded with `getEnv(key, "")`).
  - `type AWSOnboardingConfig struct { ScannerPrincipalARN string; TemplateURL string }` and `func (c *Config) ParseAWSOnboardingConfig() (AWSOnboardingConfig, error)`.
  - sqlc methods on `*repository.Queries` (exact names below), models `AwsWorkspace`, `AwsConnection`, `AwsAccount`.

- [ ] **Step 1: Write failing config tests** `TestParseAWSOnboardingConfig`, table-driven:
  - both valid (`arn:aws:iam::123456789012:role/kumolens-scanner`, `https://bucket.s3.amazonaws.com/v1/kumolens-readonly-role.yaml`) → ok, values trimmed
  - empty ARN → error containing `AWS_SCANNER_PRINCIPAL_ARN is required`
  - empty URL → error containing `AWS_ONBOARDING_TEMPLATE_URL is required`
  - ARN `arn:aws:iam::12345:role/x` → error (must match `^arn:aws:iam::[0-9]{12}:(role|user)/.+$`)
  - URL `http://...` → error (must be `https` with a host)
- [ ] **Step 2: Run** `go test ./internal/config/ -run TestParseAWSOnboardingConfig -v` — Expected: FAIL.
- [ ] **Step 3: Implement** the fields, loading in `LoadConfig`, and `ParseAWSOnboardingConfig` following the `ParseDBPoolConfig` style. Add both vars (empty, with a comment) to `.env.example`.
- [ ] **Step 4: Run** config tests — Expected: PASS.
- [ ] **Step 5: Write the migration** (`up`), and mirror it in `schema.sql`:
  - `aws_workspaces`: `realm VARCHAR(255) PRIMARY KEY` (check `btrim(realm) <> ''`), `external_id VARCHAR(64) NOT NULL UNIQUE`, `created_at`, `updated_at` (`TIMESTAMPTZ NOT NULL DEFAULT now()`).
  - `aws_connections`: `id UUID PRIMARY KEY DEFAULT gen_random_uuid()`, `realm VARCHAR(255) NOT NULL REFERENCES aws_workspaces(realm) ON DELETE CASCADE`, `kind VARCHAR(16) NOT NULL CHECK (kind IN ('single','organization'))`, `root_account_id VARCHAR(12) NOT NULL CHECK (root_account_id ~ '^[0-9]{12}$')`, `coverage JSONB`, `check_started_at TIMESTAMPTZ`, timestamps, `UNIQUE (realm, root_account_id)`.
  - `aws_accounts`: `id UUID PK DEFAULT gen_random_uuid()`, `realm VARCHAR(255) NOT NULL`, `connection_id UUID NOT NULL REFERENCES aws_connections(id) ON DELETE CASCADE`, `account_id VARCHAR(12) NOT NULL` (same check), `account_name VARCHAR(255)`, `org_status VARCHAR(32)`, `check_status VARCHAR(16) NOT NULL DEFAULT 'pending' CHECK (check_status IN ('pending','checking','done','failed'))`, `coverage JSONB`, `last_checked_at TIMESTAMPTZ`, timestamps, `UNIQUE (realm, account_id)`; index `ix_aws_accounts_connection_id ON aws_accounts (connection_id)`.
  - `down`: drop the three tables in reverse order.
- [ ] **Step 6: Write queries** in `pkg/schema/queries/aws_onboarding.sql` (UPPERCASE keywords, aliases, explicit columns):
  - `EnsureAWSWorkspace :one` — `INSERT (realm, external_id) ... ON CONFLICT (realm) DO UPDATE SET updated_at = aws_workspaces.updated_at RETURNING realm, external_id` (returns the existing external ID unchanged).
  - `GetAWSWorkspace :one` — by realm.
  - `IsAWSAccountIDTaken :one` — `SELECT EXISTS(... aws_accounts WHERE realm=$1 AND account_id=$2) OR EXISTS(... aws_connections WHERE realm=$1 AND root_account_id=$2)`.
  - `CreateAWSConnection :one` — insert, returning all columns.
  - `GetAWSConnection :one` — by `realm`, `id`.
  - `ListAWSConnections :many` — by realm, `ORDER BY created_at`.
  - `ListAWSAccounts :many` — by realm, `ORDER BY account_name NULLS LAST, account_id`.
  - `ListAWSAccountsByConnection :many` — by `connection_id`.
  - `GetAWSAccountByAccountID :one` — by `realm`, `account_id`.
  - `UpsertAWSAccount :exec` — insert `(realm, connection_id, account_id, account_name, org_status)`; `ON CONFLICT (realm, account_id) DO UPDATE SET account_name = EXCLUDED.account_name, org_status = EXCLUDED.org_status, updated_at = now() WHERE aws_accounts.connection_id = EXCLUDED.connection_id` (rows owned by another connection are left alone).
  - `DeleteAWSAccountsNotListed :exec` — `DELETE FROM aws_accounts WHERE connection_id = $1 AND NOT (account_id = ANY($2::text[]))`.
  - `ClaimAWSConnections :many` — `UPDATE aws_connections SET check_started_at = now() WHERE realm = $1 AND id = ANY($2::uuid[]) AND (check_started_at IS NULL OR check_started_at < now() - INTERVAL '15 minutes') RETURNING id`.
  - `ReleaseAWSConnection :exec` — set `check_started_at = NULL` by id.
  - `MarkAWSAccountsChecking :exec` — set `check_status='checking'` for `connection_id = $1` and (`$2::text = ''` OR `account_id = $2`).
  - `SaveAWSAccountResult :exec` — set `check_status`, `coverage`, `last_checked_at = now()` by id.
  - `SaveAWSConnectionCoverage :exec` — by id.
  - `DeleteAWSConnection :one` — `DELETE ... WHERE realm=$1 AND id=$2 RETURNING id`.
- [ ] **Step 7: Run** `make sqlc` — Expected: generates `internal/repository/aws_onboarding.sql.go` without errors.
- [ ] **Step 8: Write** `TestAWSOnboardingQuerierParity` (same style as `realm_origins_test.go`): asserts every query name above exists on `Querier`, and that `schema.sql` contains `CREATE TABLE IF NOT EXISTS aws_workspaces`, `aws_connections`, `aws_accounts` and the string `INTERVAL '15 minutes'` exists in the queries file.
- [ ] **Step 9: Run** `go vet ./... && go test ./internal/repository/ ./internal/config/` — Expected: PASS. If a local Postgres is up, `make migrate-local` succeeds.
- [ ] **Step 10: Commit** `git commit -m "feat(aws): add onboarding config, schema and queries"`.

### Task 3: Coverage model and error classification

**Files:**
- Create: `internal/awsaccounts/coverage.go`, `internal/awsaccounts/coverage_test.go`

**Interfaces:**
- Produces:
  - `type Status string` constants: `StatusOK="ok"`, `StatusNotDeployed="not_deployed_or_untrusted"`, `StatusDeniedBySCP="denied_by_scp"`, `StatusDenied="denied"`, `StatusMissing="missing"`, `StatusNotEnrolled="not_enrolled"`, `StatusError="error"`, `StatusUnknown="unknown"`.
  - `type Verdict string` constants: `VerdictReady="ready"`, `VerdictPartial="partial"`, `VerdictNotConnected="not_connected"`, `VerdictSuspended="suspended"`, `VerdictUnknown="unknown"`, `VerdictChecking="checking"` (API only, never stored).
  - `type ProbeResult struct { Status Status \`json:"status"\`; Message string \`json:"message,omitempty"\` }`
  - `type RegionResult struct { Region string \`json:"region"\`; ProbeResult }` (embedded, flattened in JSON)
  - `type PermissionResult struct { Key string \`json:"key"\`; Action string \`json:"action"\`; ProbeResult }`
  - `type AccountCoverage struct { Role ProbeResult \`json:"role"\`; Regions []RegionResult \`json:"regions"\`; Permissions []PermissionResult \`json:"permissions"\`; Verdict Verdict \`json:"verdict"\` }`
  - `type ConnectionCoverage struct { CostServices []PermissionResult \`json:"cost_services"\`; CheckedAt time.Time \`json:"checked_at"\` }`
  - `type PermissionCheck struct { Key, Action string }`; `var AccountPermissionChecks = []PermissionCheck{...}` and `var CostServiceChecks = []PermissionCheck{...}` (values below).
  - `func ComputeVerdict(c AccountCoverage) Verdict`
  - `func ClassifyAssumeRoleError(err error) ProbeResult`
  - `func ClassifyRegionError(err error) ProbeResult`
  - `func ClassifyPermissionError(err error, action string) ProbeResult`

`AccountPermissionChecks` (key → action, in this order): `ec2_volumes`→`ec2:DescribeVolumes`, `ec2_snapshots`→`ec2:DescribeSnapshots`, `ec2_instances`→`ec2:DescribeInstances`, `ec2_nat_gateways`→`ec2:DescribeNatGateways`, `ec2_addresses`→`ec2:DescribeAddresses`, `rds_instances`→`rds:DescribeDBInstances`, `elbv2_load_balancers`→`elasticloadbalancing:DescribeLoadBalancers`, `logs_log_groups`→`logs:DescribeLogGroups`, `cloudwatch_metrics`→`cloudwatch:GetMetricData`, `cloudtrail_events`→`cloudtrail:LookupEvents`.
`CostServiceChecks`: `cost_explorer`→`ce:GetCostAndUsage`, `compute_optimizer`→`compute-optimizer:GetEnrollmentStatus`, `cost_optimization_hub`→`cost-optimization-hub:ListEnrollmentStatuses`.

Classification rule (shared helper): unwrap with `errors.As(err, &smithy.APIError)`. Denied codes: `AccessDenied`, `AccessDeniedException`, `UnauthorizedOperation`, `UnauthorizedException`, `AuthorizationError`. A denial whose message contains `service control policy` (case-insensitive) is SCP. Non-API errors and other codes → `StatusError` with `err.Error()` as message.

- [ ] **Step 1: Write failing tests:**
  - `TestComputeVerdict` table: role not ok → `not_connected`; role ok + all perms ok + regions `ok`/`denied_by_scp` → `ready`; any perm `missing` → `partial`; any perm `error` → `partial`; any region `denied` → `partial`; any region `error` → `partial`; role ok but zero regions → `partial`; `Verdict` already `suspended` stays `suspended`.
  - `TestClassifyAssumeRoleError`: `&smithy.GenericAPIError{Code:"AccessDenied"}` → `not_deployed_or_untrusted` with message `Role KumoLensReadOnly not found, not trusting Kumolens, or external ID mismatch. Deploy or redeploy the stack with this workspace's external ID.`; generic error → `error`.
  - `TestClassifyRegionError`: `UnauthorizedOperation` with message `... with an explicit deny in a service control policy` → `denied_by_scp`; `UnauthorizedOperation` without SCP text → `denied`; wrapped (`fmt.Errorf("x: %w", apiErr)`) still classified.
  - `TestClassifyPermissionError`: `AccessDeniedException` → `missing` with message `Missing permission <action>. Redeploy the latest stack.`; SCP denial → `missing` with message containing `blocked by a service control policy`; nil → `ok`.
- [ ] **Step 2: Run** `go test ./internal/awsaccounts/ -v` — Expected: FAIL (package missing).
- [ ] **Step 3: Implement** `coverage.go` (add `github.com/aws/smithy-go` to `go.mod` if not already direct).
- [ ] **Step 4: Run** tests — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "feat(aws): add coverage model and error classification"`.

### Task 4: AWS prober

**Files:**
- Create: `internal/awsaccounts/prober.go`, `internal/awsaccounts/prober_test.go`
- Modify: `go.mod`/`go.sum` (add `service/sts`, `ec2`, `organizations`, `rds`, `elasticloadbalancingv2`, `cloudwatchlogs`, `cloudwatch`, `cloudtrail`, `costexplorer`, `computeoptimizer`, `costoptimizationhub`)

**Interfaces:**
- Consumes: `PermissionCheck`, `AccountPermissionChecks`, `CostServiceChecks` (Task 3).
- Produces:
  - `type OrgAccount struct { AccountID, Name, Status string }`
  - `type Assumer interface { Assume(ctx context.Context, accountID, externalID, sessionName string) (AccountSession, error) }`
  - `type AccountSession interface { EnabledRegions(ctx context.Context) ([]string, error); ProbeRegion(ctx context.Context, region string) error; ProbePermission(ctx context.Context, region string, check PermissionCheck) error; ProbeCostService(ctx context.Context, check PermissionCheck) (enrolled bool, err error); ListOrgAccounts(ctx context.Context) ([]OrgAccount, error) }`
  - `func NewSDKAssumer(base aws.Config) Assumer`
  - `func RoleARN(accountID string) string`
  - `func SessionName(realm string) string`

- [ ] **Step 1: Write failing tests:**
  - `TestRoleARN`: `RoleARN("123456789012") == "arn:aws:iam::123456789012:role/KumoLensReadOnly"`.
  - `TestSessionName`: `"tenant-a"` → `"kumolens-tenant-a"`; `"bad realm/é"` → only `[A-Za-z0-9+=,.@_-]` kept (`"kumolens-badrealm"`); a 100-char realm → length 64.
  - `TestProbePermission_UnknownKeyErrors`: calling `ProbePermission` on an `sdkSession` with key `"nope"` returns an error mentioning `nope` (construct with `aws.Config{}`; no network call happens for unknown keys).
- [ ] **Step 2: Run** — Expected: FAIL.
- [ ] **Step 3: Implement.**
  - `Assume`: `sts.AssumeRole` with `RoleArn: RoleARN(id)`, `ExternalId`, `RoleSessionName: SessionName`, `DurationSeconds: 3600`; returns `sdkSession` holding an `aws.Config` copy with static credentials from the response.
  - `EnabledRegions`: `ec2.DescribeRegions` (`AllRegions: false`) in `us-east-1`; return region names sorted.
  - `ProbeRegion`: `ec2.DescribeVolumes` with `MaxResults: 5` in that region.
  - `ProbePermission`: `switch check.Key` over the 10 keys, each the cheapest call with smallest page size (`DescribeSnapshots` uses `OwnerIds: ["self"]`; `GetMetricData` uses one `MetricStat` for `AWS/EC2` `CPUUtilization` (no dimensions, period 300, stat `Average`) over the last 5 minutes — any non-denied response counts; `LookupEvents` `MaxResults: 1`). Unknown key → `fmt.Errorf`.
  - `ProbeCostService` (always `us-east-1`): `cost_explorer` → `GetCostAndUsage` for yesterday–today, `DAILY`, `UnblendedCost`, enrolled = true on success; `compute_optimizer` → `GetEnrollmentStatus`, enrolled when status is `Active`; `cost_optimization_hub` → `ListEnrollmentStatuses`, enrolled when any item status is `Active`. Cost Explorer's `DataUnavailableException` counts as enrolled=true (no data yet is fine).
  - `ListOrgAccounts`: paginate `organizations.ListAccounts` with `NewListAccountsPaginator` until done; map `Status` to string.
  - Wrap each call with `context.WithTimeout(ctx, 15*time.Second)`.
- [ ] **Step 4: Run** `go vet ./... && go test ./internal/awsaccounts/ -v` — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "feat(aws): add STS assumer and probe calls"`.

### Task 5: Store and checker

**Files:**
- Create: `internal/awsaccounts/store.go`, `internal/awsaccounts/checker.go`, `internal/awsaccounts/checker_test.go`, `internal/awsaccounts/fakes_test.go`

**Interfaces:**
- Consumes: Task 2 query methods and models; Task 3 types/classifiers; Task 4 `Assumer`, `AccountSession`, `OrgAccount`, `SessionName`.
- Produces:
  - `type Store interface` — exactly the Task 2 query methods used by this package (same signatures as `repository.Querier`) plus `SyncOrgAccounts(ctx context.Context, realm string, connectionID uuid.UUID, accounts []OrgAccount) error`.
  - `func NewPgStore(pool *pgxpool.Pool) Store` — embeds `*repository.Queries`; `SyncOrgAccounts` runs `UpsertAWSAccount` for each account and then `DeleteAWSAccountsNotListed` with all listed IDs inside one `pool.BeginTx` transaction (rollback on any error).
  - `type Checker struct` with `func NewChecker(store Store, assumer Assumer) *Checker`
  - `func (c *Checker) RunConnection(ctx context.Context, realm, externalID string, conn *repository.AwsConnection, onlyAccountID string)`

Algorithm of `RunConnection` (always `defer store.ReleaseAWSConnection(context.Background(), conn.ID)`; log errors with `slog`, never panic):
1. If `conn.Kind == "organization"`: assume the root account; on failure save every account of the connection as `failed` with role result from `ClassifyAssumeRoleError` and verdict `not_connected`, save connection coverage with all cost services `unknown`, and return. On success `ListOrgAccounts` → `SyncOrgAccounts`.
2. Cost services: using the root session (assume for single connections), run each `CostServiceChecks` item: success+enrolled → `ok`, success+not enrolled → `not_enrolled` (message `Not enabled. Enable it in the management account to use its recommendations.`), error → `ClassifyPermissionError`. Save via `SaveAWSConnectionCoverage`. If the root assume failed, all three are `unknown`.
3. Load `ListAWSAccountsByConnection`; filter to `onlyAccountID` if set; `MarkAWSAccountsChecking`.
4. For each account (5 at a time): if `org_status == "SUSPENDED"` save `done` with verdict `suspended` and role `unknown`, skip probing. Else assume → role result; if not ok, regions/permissions empty, verdict from `ComputeVerdict`, save `done`. Else `EnabledRegions` (error → save `failed`, role ok, verdict `unknown`), probe each region (8 at a time) with `ClassifyRegionError`, pick the permission region (`us-east-1` if ok, else first ok region; if none, every permission `unknown` with message `No reachable region`), run all `AccountPermissionChecks` with `ClassifyPermissionError`, compute verdict, save `done`.

- [ ] **Step 1: Write fakes** in `fakes_test.go`: `fakeStore` (in-memory maps keyed by realm/id; records calls, implements `SyncOrgAccounts` with the same skip-if-owned-by-other-connection rule), `fakeAssumer` (map accountID → `fakeSession` or error), `fakeSession` (configurable regions, per-region errors, per-key errors, enrollment flags, org accounts).
- [ ] **Step 2: Write failing tests:**
  - `TestRunConnection_SingleAccountReady`: all ok → account `done`, verdict `ready`, 10 permissions ok, cost services 3× `ok`, claim released.
  - `TestRunConnection_RoleFailureMarksRestUnknown`: assume returns `AccessDenied` → verdict `not_connected`, role status `not_deployed_or_untrusted`, regions and permissions empty, claim released.
  - `TestRunConnection_SCPRegionStillReady`: one region SCP-denied → verdict `ready`, that region `denied_by_scp`.
  - `TestRunConnection_PermissionRegionFallsBack`: `us-east-1` denied → permissions probed in first ok region (assert the region the fake received).
  - `TestRunConnection_OrgSyncPaginatesAndSkipsSuspended`: org with 25 accounts (fake returns all; pagination is the prober's job) incl. one `SUSPENDED` → 25 rows, suspended verdict `suspended` and never assumed; an account previously synced but no longer listed is deleted.
  - `TestRunConnection_OrgSkipsAccountOwnedBySingle`: account `X` owned by another (single) connection stays under that connection and is not checked by the org run.
  - `TestRunConnection_OnlyAccount`: with `onlyAccountID`, other accounts untouched.
  - `TestRunConnection_CostServicesNotEnrolled`: compute optimizer not enrolled → `not_enrolled`; account verdicts unaffected.
  - `TestRunConnection_OrgRootAssumeFails`: every account `failed`, verdict `not_connected`, claim released.
- [ ] **Step 3: Run** `go test -race ./internal/awsaccounts/ -run TestRunConnection -v` — Expected: FAIL.
- [ ] **Step 4: Implement** `store.go` and `checker.go`.
- [ ] **Step 5: Run** — Expected: PASS with `-race`.
- [ ] **Step 6: Commit** `git commit -m "feat(aws): add connection checker and pg store"`.

### Task 6: Service and DTOs

**Files:**
- Create: `internal/awsaccounts/dto.go`, `internal/awsaccounts/service.go`, `internal/awsaccounts/service_test.go`

**Interfaces:**
- Consumes: `Store` (Task 5), `config.AWSOnboardingConfig` (Task 2), coverage types (Task 3).
- Produces:
  - `type ConnectionRunner interface { RunConnection(ctx context.Context, realm, externalID string, conn *repository.AwsConnection, onlyAccountID string) }` (satisfied by `*Checker`)
  - `func NewService(store Store, runner ConnectionRunner, cfg config.AWSOnboardingConfig) *Service` — uses `crypto/rand` for external IDs and `go func()` for runs; tests override unexported fields `newExternalID func() (string, error)` and `runAsync func(func())`.
  - Methods (all return `*core.AppError` on failure):
    - `GetOnboarding(ctx, realm string) (*OnboardingResponseDTO, *core.AppError)`
    - `ListAccounts(ctx, realm string) (*AccountsResponseDTO, *core.AppError)`
    - `CreateConnection(ctx, realm string, req CreateConnectionRequestDTO) (*ConnectionDTO, *core.AppError)`
    - `Recheck(ctx, realm string, req RecheckRequestDTO) *core.AppError`
    - `DeleteConnection(ctx, realm string, id uuid.UUID) *core.AppError`
  - DTOs (`snake_case` tags):
    - `OnboardingResponseDTO{ ExternalID external_id, TemplateURL template_url, QuickCreateURL quick_create_url, ScannerPrincipalARN scanner_principal_arn, RoleName role_name, StackSetCommands []string stack_set_commands }`
    - `CreateConnectionRequestDTO{ Kind kind (binding:"required"), RootAccountID root_account_id (binding:"required") }`
    - `RecheckRequestDTO{ AccountID account_id (optional) }`
    - `ConnectionDTO{ ID id, Kind kind, RootAccountID root_account_id, Checking checking, CostServices []PermissionResult cost_services, CreatedAt created_at }`
    - `AccountDTO{ ID id, ConnectionID connection_id, AccountID account_id, AccountName account_name, OrgStatus org_status, Verdict verdict, LastCheckedAt last_checked_at, Interrupted interrupted, Coverage *AccountCoverage coverage }`
    - `AccountsResponseDTO{ Connections []ConnectionDTO connections, Accounts []AccountDTO accounts }`

Rules:
- External ID: 20 random bytes, hex-encoded (40 chars); created through `EnsureAWSWorkspace`.
- Quick-create URL (exact): `https://console.aws.amazon.com/cloudformation/home?region=us-east-1#/stacks/quickcreate?templateURL=<url.QueryEscape(templateURL)>&stackName=KumoLensReadOnly&param_ExternalId=<externalID>`.
- StackSet commands (exact two strings, `<root-ou-id>` stays literal for the admin to fill):
  - `aws cloudformation create-stack-set --stack-set-name KumoLensReadOnly --template-url <templateURL> --parameters ParameterKey=ExternalId,ParameterValue=<externalID> --capabilities CAPABILITY_NAMED_IAM --permission-model SERVICE_MANAGED --auto-deployment Enabled=true,RetainStacksOnAccountRemoval=false`
  - `aws cloudformation create-stack-instances --stack-set-name KumoLensReadOnly --deployment-targets OrganizationalUnitIds=<root-ou-id> --regions us-east-1`
- Account ID normalization: trim, remove spaces and `-`, then must match `^[0-9]{12}$` else `core.NewValidationError("root_account_id must be a 12-digit AWS account ID")`. Kind: trim + lowercase, must be `single` or `organization` else validation error.
- Create: `EnsureAWSWorkspace` first (FK); `IsAWSAccountIDTaken` → `core.NewConflictError("AWS account already connected")`; unique-violation from insert (race) maps to the same 409. For `single`, `UpsertAWSAccount` the root account row. Then claim the new connection and trigger a run (no account filter).
- Recheck: no `account_id` → claim all realm connections; with `account_id` (normalized as above) → `GetAWSAccountByAccountID` (`pgx.ErrNoRows` → `core.NewNotFoundError("AWS account not found")`), claim its connection only. Zero claimed → `core.NewConflictError("A check is already running")`. No connections at all → `core.NewNotFoundError("No AWS connections")`. For each claimed connection: `runAsync` with `context.WithTimeout(context.Background(), 14*time.Minute)`.
- List: `Checking` = `check_started_at` within the last 15 minutes. Account verdict: `check_status == "checking"` and connection checking → `checking`; `checking` but connection not checking → `unknown` with `Interrupted: true`; `pending`/`failed` with nil coverage → `unknown`; otherwise `coverage.verdict`.
- Delete: `DeleteAWSConnection` returning no row → `core.NewNotFoundError("AWS connection not found")`.
- DB errors → `core.NewInternalError("Failed to ...")`, wrapped context logged.

- [ ] **Step 1: Write failing tests** (fake store from Task 5, fake runner recording calls, synchronous `runAsync`):
  - `TestGetOnboarding_StableExternalIDAndURLs`: two calls return the same external ID; quick-create URL equals the exact format with the escaped template URL; `RoleName == "KumoLensReadOnly"`; two stack-set commands contain the external ID.
  - `TestCreateConnection_NormalizesAndValidatesAccountID`: `" 1234-5678-9012 "` → stored `123456789012`; `"12345678901"`, `"1234567890123"`, `"12345678901a"`, `""` → validation error (400); kind `"Organization"` accepted; kind `"payer"` → 400.
  - `TestCreateConnection_ConflictWhenAccountTaken`: existing single account `X` → creating single `X` → 409; creating organization with root `X` → 409.
  - `TestCreateConnection_SingleCreatesAccountAndRuns`: one account row, runner called once with empty filter.
  - `TestRecheck_ConflictWhenClaimed`: fake store's `ClaimAWSConnections` returns none → 409 `A check is already running`, runner not called.
  - `TestRecheck_AccountFromOtherRealmNotFound`: account exists in realm `b`, request from realm `a` → 404.
  - `TestRecheck_AllConnections`: two connections claimed → runner called twice.
  - `TestDeleteConnection_OtherRealmNotFound`: connection in realm `b`, delete from `a` → 404 and connection still present.
  - `TestListAccounts_InterruptedAndChecking`: account `checking` with stale claim (`check_started_at` 16 minutes ago) → verdict `unknown`, `interrupted=true`; with fresh claim → `checking`.
- [ ] **Step 2: Run** `go test -race ./internal/awsaccounts/ -run 'Test(GetOnboarding|CreateConnection|Recheck|DeleteConnection|ListAccounts)' -v` — Expected: FAIL.
- [ ] **Step 3: Implement** `dto.go` and `service.go`.
- [ ] **Step 4: Run** — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "feat(aws): add onboarding service"`.

### Task 7: HTTP handlers, permissions, UI flags and wiring

**Files:**
- Create: `internal/awsaccounts/http.go`, `internal/awsaccounts/http_test.go`
- Modify: `internal/uiconfig/evaluator.go`, `internal/uiconfig/default_rules.go`, `internal/uiconfig/uiconfig_test.go`, `internal/router/router.go`, `internal/router/router_test.go`, `cmd/main.go`

**Interfaces:**
- Consumes: `*Service` (Task 6), `NewChecker`, `NewPgStore`, `NewSDKAssumer` (Tasks 4–5), `ParseAWSOnboardingConfig` (Task 2).
- Produces:
  - `type Handler interface { GetOnboarding(c *gin.Context); ListAccounts(c *gin.Context); CreateConnection(c *gin.Context); Recheck(c *gin.Context); DeleteConnection(c *gin.Context) }`, `func NewHandler(svc *Service) Handler`
  - `func RequirePermission(permission string) Evaluator` in `uiconfig` (DEVELOPER bypass and GUEST/unauthenticated denial, same as `RequireRole`).
  - `router.Dependencies.AWSHandler awsaccounts.Handler`
  - UI flags: `sidebar_nav_aws_accounts` (`RequirePermission("aws_account#read")`), `aws_view_accounts` (`aws_account#read`), `aws_manage_accounts` (`aws_account#manage`).

Handlers: get realm from `security.PrincipalFromGin(c)`; missing principal or empty realm → `core.NewUnauthorizedError("Authentication required")`. Status codes: GET onboarding/accounts 200, POST connections 201 with `ConnectionDTO`, POST checks 202 with `{"status":"accepted"}` (define `RecheckAcceptedDTO{Status string \`json:"status"\`}`), DELETE 204. Bad JSON → `core.NewBadRequestError("Invalid request body")`; bad `:id` UUID → `core.NewNotFoundError("AWS connection not found")`. `POST /api/aws/checks` accepts an empty body.

Routes (in `registerRoutes`, inside `protected`, only when `deps.AWSHandler != nil`, matching the optional-`RealmResolver` pattern so existing tests stay valid):
- `GET /api/aws/onboarding` — `RequirePermission("aws_account#manage")`
- `GET /api/aws/accounts` — `RequirePermission("aws_account#read")`
- `POST /api/aws/connections` — `aws_account#manage`
- `POST /api/aws/checks` — `aws_account#manage`
- `DELETE /api/aws/connections/:id` — `aws_account#manage`

`cmd/main.go`: after `queries`, call `cfg.ParseAWSOnboardingConfig()` (`log.Fatalf` on error); `awsconfig.LoadDefaultConfig(ctx)` (`log.Fatalf` on error or empty `Region`); build `NewService(NewPgStore(pool), NewChecker(store, NewSDKAssumer(awsCfg)), awsOnboardingCfg)` and pass `AWSHandler`.

- [ ] **Step 1: Write failing tests:**
  - `uiconfig_test.go` `TestRequirePermission`: principal with `Permissions: ["aws_account#read"]` → true for read, false for manage; DEVELOPER → true; unauthenticated → false; `EvaluateAll` contains `sidebar_nav_aws_accounts`, `aws_view_accounts`, `aws_manage_accounts`.
  - `http_test.go` (service over fake store/runner, principal set with `security.SetPrincipalInGin`):
    - `TestHandler_CreateConnection`: valid → 201 body has `root_account_id`; malformed JSON → 400 with `code` field; invalid account ID → 400; taken → 409.
    - `TestHandler_RealmFromPrincipalOnly`: body containing `"realm":"other"` is ignored; row created under principal realm.
    - `TestHandler_NoPrincipal`: → 401.
    - `TestHandler_Recheck`: empty body → 202; claimed → 409.
    - `TestHandler_DeleteConnection`: bad UUID → 404; ok → 204.
  - `router_test.go` `TestRouterWiring_AWSRoutesRequirePermission`: with a stub authenticator principal lacking permissions and a stub `AWSHandler`, `GET /api/aws/accounts` → 403; with `aws_account#read` → 200 (stub handler writes 200).
- [ ] **Step 2: Run** `go test -race ./internal/... -run 'TestRequirePermission|TestHandler_|TestRouterWiring_AWS' -v` — Expected: FAIL.
- [ ] **Step 3: Implement** evaluator, flags, handlers, routes, main wiring.
- [ ] **Step 4: Run** full backend verification `go vet ./... && go test -race ./...` — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "feat(aws): expose onboarding API and UI flags"`.

### Task 8: Frontend data layer and connect flow

**Files:**
- Create: `frontend/src/types/aws.types.ts`, `frontend/src/api/aws.ts`, `frontend/src/lib/aws-accounts.ts`, `frontend/src/lib/aws-accounts.test.ts`, `frontend/src/app/(protected)/aws-accounts/connect/page.tsx`, `frontend/src/components/aws/connect-single.tsx`, `frontend/src/components/aws/connect-organization.tsx`, `frontend/src/components/aws/copy-field.tsx`
- Modify: `frontend/src/types/index.ts`, `frontend/src/routes.ts`, `frontend/src/types/ui-config.types.ts`, `frontend/src/components/app-sidebar.tsx`
- Add shadcn components via CLI: `npx shadcn@latest add card badge table tabs` (do not edit generated files)

**Interfaces:**
- Consumes: API from Task 7 (JSON converted to camelCase by `src/api/fetch.ts`).
- Produces:
  - Zod schemas + types: `awsOnboardingSchema`/`AwsOnboarding` (`externalId`, `templateUrl`, `quickCreateUrl`, `scannerPrincipalArn`, `roleName`, `stackSetCommands`), `probeResultSchema`, `regionResultSchema`, `permissionResultSchema`, `accountCoverageSchema`, `awsConnectionSchema`/`AwsConnection`, `awsAccountSchema`/`AwsAccount` (`verdict` enum `ready|partial|not_connected|suspended|unknown|checking`), `awsAccountsResponseSchema`/`AwsAccountsResponse`, `createAwsConnectionPayloadSchema`/`CreateAwsConnectionPayload` (`kind`, `rootAccountId`), `recheckAwsPayloadSchema`/`RecheckAwsPayload` (`accountId?`).
  - Routes: `AWS_ACCOUNTS_PAGE_ROUTE = "/aws-accounts"`, `AWS_CONNECT_PAGE_ROUTE = "/aws-accounts/connect"`, `API_AWS_ONBOARDING_ROUTE`, `API_AWS_ACCOUNTS_ROUTE`, `API_AWS_CONNECTIONS_ROUTE`, `API_AWS_CHECKS_ROUTE`, `API_AWS_CONNECTION_BY_ID_ROUTE(id)`.
  - Hooks in `api/aws.ts`: `useGetAwsOnboarding`, `useGetAwsAccounts` (query key `["aws-accounts"]`), `useCreateAwsConnection` (invalidates `["aws-accounts"]`, redirects to `AWS_ACCOUNTS_PAGE_ROUTE`), `useRecheckAws`, `useDeleteAwsConnection`.
  - `lib/aws-accounts.ts` (no `@/` imports so `node --test` runs it): `normalizeAccountId(raw: string): string | null`, `isAnyChecking(accounts: { verdict: string }[]): boolean`.
  - UI keys added to `knownUIConfigKeySchema`: `sidebar_nav_aws_accounts`, `aws_view_accounts`, `aws_manage_accounts`.

- [ ] **Step 1: Write failing test** `aws-accounts.test.ts`: `normalizeAccountId(" 1234-5678-9012 ") === "123456789012"`; returns `null` for `"12345678901"`, `"1234567890123"`, `"12345678901a"`, `""`; `isAnyChecking([{verdict:"ready"},{verdict:"checking"}]) === true`, `[]` → false.
- [ ] **Step 2: Run** `cd frontend && npm test` — Expected: FAIL.
- [ ] **Step 3: Implement** the helper, types, routes, hooks, UI keys, and sidebar item (`title: "AWS Accounts"`, icon `CloudIcon`, `configKey: "sidebar_nav_aws_accounts"`).
- [ ] **Step 4: Implement the connect page**, wrapped in `<ConfigGuard componentKey="aws_manage_accounts">`, `Tabs` "Single account" / "Organization":
  - Single: Step 1 card "Launch the stack" — `Launch stack in AWS` button (`<a href={quickCreateUrl} target="_blank" rel="noopener noreferrer">`), external ID in `CopyField`, note "Tick 'I acknowledge that AWS CloudFormation might create IAM resources with custom names' before creating." Step 2 card — account ID `Input`, submit disabled until `normalizeAccountId` is non-null; submits `{ kind: "single", rootAccountId }`.
  - Organization: Step 1 same quick-create in the **management account**; Step 2 "Deploy the StackSet to member accounts" — each `stackSetCommands` entry in a `CopyField`, text "Replace <root-ou-id> with your organization root ID (r-xxxx). Run in the management account."; Step 3 management account ID input, submits `{ kind: "organization", rootAccountId }`.
  - Show the trusted principal: "This role trusts `<scannerPrincipalArn>` only."
  - API errors surface via the existing mutation toast; 409 message shown as is.
- [ ] **Step 5: Run** `cd frontend && npm test && npx tsc --noEmit && npm run lint` — Expected: PASS.
- [ ] **Step 6: Commit** `git commit -m "feat(frontend): add AWS connect flow"`.

### Task 9: Frontend coverage screen

**Files:**
- Create: `frontend/src/app/(protected)/aws-accounts/page.tsx`, `frontend/src/components/aws/coverage-table.tsx`, `frontend/src/components/aws/coverage-detail.tsx`, `frontend/src/components/aws/cost-services-strip.tsx`
- Modify: `frontend/src/lib/aws-accounts.ts`, `frontend/src/lib/aws-accounts.test.ts`

**Interfaces:**
- Consumes: Task 8 hooks, types, `isAnyChecking`.
- Produces: `summarizeRegions(regions: { status: string }[]): { ok: number; enabled: number; scpBlocked: number; failing: number }` and `fixHint(status: string): string | null` in `lib/aws-accounts.ts`.

Fix hints (exact copy): `not_deployed_or_untrusted` → `Deploy or redeploy the KumoLensReadOnly stack with this workspace's external ID.`; `denied_by_scp` → `Blocked by a service control policy — expected if intentional.`; `denied` → `The role cannot read this region. Redeploy the latest stack.`; `missing` → `Redeploy the latest stack to add this permission.`; `not_enrolled` → `Enable this service in the management account.`; `error` → `Unexpected AWS error. Recheck; contact support if it persists.`; others → `null`.

- [ ] **Step 1: Write failing tests**: `summarizeRegions` over `[ok, ok, denied_by_scp, error]` → `{ ok: 2, enabled: 4, scpBlocked: 1, failing: 1 }`; `fixHint("missing")` equals the exact copy; `fixHint("ok") === null`.
- [ ] **Step 2: Run** `cd frontend && npm test` — Expected: FAIL.
- [ ] **Step 3: Implement** helpers.
- [ ] **Step 4: Implement the page**, wrapped in `<ConfigGuard componentKey="aws_view_accounts">`:
  - `useGetAwsAccounts` with `refetchInterval: (q) => isAnyChecking(q.state.data?.accounts ?? []) ? 3000 : false`.
  - Empty state (no connections): text "No AWS accounts connected yet." + button to `AWS_CONNECT_PAGE_ROUTE` (shown only with `aws_manage_accounts`).
  - One section per connection: header with kind, root account ID, `CostServicesStrip` (badge per cost service: green `ok`, amber `not_enrolled`/`missing`/`error`, grey `unknown`, with fix hint tooltip), and `Remove connection` (manage only; confirmed through a `Popover` with Confirm/Cancel buttons).
  - `CoverageTable` columns: Account (name + ID), Role, Regions (`ok/enabled`, plus `N blocked by SCP` in muted text, failing count in amber), Permissions (`✓` or `⚠ N missing: <first action>`), Status badge (verdict: ready green, partial amber, not_connected red, suspended/unknown grey, checking spinner; `interrupted` adds "interrupted" text), Last checked (relative time), `Recheck` button per row (manage only, sends `{ accountId }`).
  - Row click expands `CoverageDetail`: per-region and per-permission lists with status and `fixHint`.
  - Top-right: `Recheck all` (manage only) and `Connect AWS` link. A 409 from recheck shows its message via toast.
- [ ] **Step 5: Run** full frontend verification `cd frontend && npm test && npx tsc --noEmit && npm run lint && npm run build` — Expected: PASS.
- [ ] **Step 6: Manual check** with the backend running against a real or sandbox AWS account: connect single account → page shows `checking` then `ready`/`partial`; recheck twice quickly → second shows the 409 toast.
- [ ] **Step 7: Commit** `git commit -m "feat(frontend): add AWS coverage screen"`.

---

## Out of band (not code)

- Publish the rendered template per environment to a public versioned S3 URL and set `AWS_ONBOARDING_TEMPLATE_URL`.
- Create the scanner IAM role/user in the Kumolens AWS account with only `sts:AssumeRole` on `arn:aws:iam::*:role/KumoLensReadOnly`; set `AWS_SCANNER_PRINCIPAL_ARN`.
- In Keycloak, create UMA resource `aws_account` with scopes `read`, `manage`; grant `manage` to ADMIN and `read` to all members.
