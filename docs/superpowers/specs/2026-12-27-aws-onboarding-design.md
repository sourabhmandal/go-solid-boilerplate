# AWS Onboarding — Design

Feature 1 of the MVP (`docs/superpowers/specs/mvp.md`): connect a customer's AWS accounts to their Kumolens workspace with a read-only cross-account role, and show a coverage screen of what works and what is missing.

## Intent

A customer admin should go from "signed up" to "Kumolens can see all our accounts" in about ten minutes, without a call with us. Every later feature (inventory, detectors, ownership, fixes) depends on these roles existing and being verified. The scanner stays read-only; trust with the customer's security team is the product, so the stack must be easy to read and defend.

## Goals

- One CloudFormation template creates a read-only role (`KumoLensReadOnly`) trusted only by the Kumolens scanner identity, gated by a per-workspace external ID.
- Two connection modes:
  - **Single account:** admin deploys the stack via a one-click quick-create link and enters the 12-digit account ID.
  - **Organization:** admin deploys the stack in the management account and a service-managed StackSet (auto-deploy on) to member accounts, then enters the management account ID. Kumolens lists the organization's accounts through the management-account role.
- A coverage screen: per account — role reachable, regions working out of enabled regions, required permissions present — with a plain reason and fix for anything missing.
- Recheck on demand (whole workspace or a single account). New org accounts appear on the next recheck.
- Remove an account or a connection from Kumolens.

## Non-goals

- Scanning, inventory, cost data (CUR 2.0 Data Export setup), detectors — the next feature. Onboarding ends at a green coverage screen.
- Automatic stack-to-Kumolens callback (SNS custom resource). Rejected; see Approaches.
- AWS Marketplace listing, scheduled/periodic rechecks, external ID rotation, multiple roles per account, write permissions of any kind.

## Anti-goals

- The stack must not create anything besides the IAM role and its policies (no Lambda, no SNS, no outbound calls).
- The role must not grant data-plane reads (S3 objects, secret values, DynamoDB items).
- Coverage must never show green when a check was skipped or errored; unknown is shown as unknown.
- One workspace must never be able to use another workspace's role (enforced by external ID, not by our DB alone).

## Constraints

- Tenancy: a workspace is a Keycloak realm. All new rows are scoped by `realm` from the authenticated principal (`internal/security/principal.go`), never from client input.
- Backend conventions from `AGENTS.md`: Gin, pgx/sqlc, golang-migrate, `*core.AppError` errors, `snake_case` DTOs, UMA permissions on routes, UI flags in `internal/uiconfig/`. Config strictly from env, no defaults.
- Frontend: Next.js per `frontend/AGENTS.md` (Zod types, shadcn/ui).
- AWS facts that shape the design:
  - StackSets with service-managed permissions do not deploy to the management account, so org mode needs the single stack there too.
  - StackSets cannot be launched from a quick-create link; org setup is guided instructions with copyable console steps / CLI commands.
  - SCPs can deny regions or actions even when the role allows them; this must surface as "blocked by SCP" where the error says so.
  - Compute Optimizer and Cost Optimization Hub require opt-in; "not enrolled" is a distinct state from "permission missing".

## Approaches

1. **Picked — fixed role name, Kumolens discovers.** Role is always `KumoLensReadOnly`, so its ARN derives from the account ID. Single account: admin pastes the account ID. Org: admin pastes the management account ID; Kumolens calls `organizations:ListAccounts` through that role and tries the role in each member. Nothing runs on our side except an AWS identity that assumes roles; nothing in the stack calls us. Costs one paste step, and new accounts show up on recheck rather than instantly.
2. **Rejected — stack reports back** via an SNS-backed CloudFormation custom resource to a Kumolens topic. Automatic registration, but we must run SNS/SQS infrastructure and answer CloudFormation callbacks, our downtime hangs customer stacks, reviewers ask why a read-only stack phones home, and we would still verify by assuming the role.
3. **Not used — AWS Marketplace / "Sign in with AWS".** Marketplace is a purchasing channel and still needs a role afterwards. AWS has no OAuth-style consent for third parties to read an account; cross-account role + external ID is the standard mechanism.

## Decided design

### The CloudFormation template

- Location: `deploy/cloudformation/kumolens-readonly-role.yaml` in this repo; published to a public, versioned S3 URL in the Kumolens AWS account (publishing is a manual/CI step outside the app).
- Parameters: `ExternalId` (required, no default). The scanner principal ARN is baked into the published template, not a parameter, so customers cannot point it elsewhere by mistake. *(Call)* The repo copy holds a literal placeholder token (`__KUMOLENS_SCANNER_PRINCIPAL_ARN__`); the publish step substitutes it per environment (dev/staging/prod each get their own template URL). The backend does not download or verify the template.
- A small Make target (e.g. `make cfn-render ARN=... OUT=...`) renders the template for publishing/local use; `cfn-lint` (if available) validates it.
- Resources: one `AWS::IAM::Role` named `KumoLensReadOnly`:
  - Trust policy: `Principal.AWS = <Kumolens scanner principal ARN>`, `Condition.StringEquals.sts:ExternalId = !Ref ExternalId`.
  - Managed policy: `arn:aws:iam::aws:policy/job-function/ViewOnlyAccess`.
  - Inline policy adding the reads ViewOnlyAccess lacks for the MVP detectors and cost context: CloudWatch metric reads (`GetMetricData`, `GetMetricStatistics`, `ListMetrics`), Cost Explorer reads (`ce:Get*`, `ce:Describe*`, `ce:List*`), Compute Optimizer reads, Cost Optimization Hub reads, `cloudtrail:LookupEvents`, Organizations `List*`/`Describe*`, `ec2:DescribeRegions`, `logs:DescribeLogGroups`. Builder drops any action ViewOnlyAccess already covers; no write or data-read actions.
  - `MaxSessionDuration: 3600`.
- Output: `RoleArn`.
- The same template is used for the single stack and the StackSet.

### Kumolens scanner identity

- The backend obtains its own AWS credentials through the AWS SDK for Go v2 standard credential chain (env vars / instance or task role); this is the infrastructure's choice, not app config.
- New required env vars (no defaults, fail fast at startup):
  - `AWS_SCANNER_PRINCIPAL_ARN` — shown to admins in instructions (so they can see who the role trusts). Display only.
  - `AWS_ONBOARDING_TEMPLATE_URL` — the published S3 template URL used in quick-create links and StackSet instructions.
- Every customer call: `sts:AssumeRole` on `arn:aws:iam::<account>:role/KumoLensReadOnly` with the workspace external ID, session name `kumolens-<realm>`, 1h duration.

### External ID

- One per workspace (realm), created on first visit to onboarding: 32+ random chars from `crypto/rand`, stored in Postgres, unique. Not secret in the cryptographic sense but only shown to users with the manage permission.
- Never rotated in the MVP.

### Data (Postgres, new migration)

- Workspace AWS settings: `realm` (PK), `external_id` (unique), timestamps.
- Connections: id, `realm`, `kind` (`single` | `organization`), `root_account_id` (the single account or the management account), unique on (`realm`, `root_account_id`).
- Accounts: id, `realm`, `connection_id` (FK, cascade delete), `account_id` (12 digits, check constraint), `account_name` (from Organizations when known), `org_status` (e.g. ACTIVE/SUSPENDED when from Organizations), `check_status` (`pending` | `checking` | `done` | `failed`), `last_checked_at`, `coverage` (JSONB: latest result, see below). Unique on (`realm`, `account_id`).
- Connections also store `check_started_at` (null when idle) and connection-level `coverage` JSONB (cost services, see below).
- Only the latest check result is kept; no history in the MVP.
- Two workspaces can enter the same account ID; only the one whose external ID matches can assume the role. No global uniqueness.
- *(Call)* **Overlapping connections:** an account belongs to the connection that added it first.
  - Org sync skips account IDs already owned by a single-account connection in the same realm (they stay under that connection and are checked there).
  - Adding a single account that is already in the realm (via org or single) returns 409 "account already connected".
  - Adding an org whose management account is already a single connection returns 409; the admin removes the single connection first.
  - Deleting a connection deletes only the accounts it owns.

### Coverage check (per account)

1. **Role:** `AssumeRole`. Outcomes: `ok`, `not_deployed_or_untrusted` (AccessDenied — stack missing, wrong external ID, or old stack), `error` (anything else, with message). If not ok, stop; regions and permissions are `unknown`.
2. **Regions:** `ec2:DescribeRegions` (all regions, with opt-in status) gives enabled regions. In each enabled region, one cheap probe (`ec2:DescribeVolumes`, `MaxResults` small). Per region: `ok`, `denied_by_scp` (error message references a service control policy), `denied`, `error`.
3. **Permissions:** a fixed, ordered list of probe calls, one per required capability, run in `us-east-1` (or the first `ok` region for regional services): EC2 volumes/snapshots/instances/NAT gateways/addresses, RDS instances, ELBv2 load balancers, CloudWatch Logs log groups, CloudWatch `GetMetricData`, CloudTrail `LookupEvents`. Per item: `ok`, `missing` (AccessDenied, show the IAM action), `error`.
4. Store result JSON: `{role, regions: [{region, status, message}], permissions: [{key, action, status, message}], status}` where `status` is the account verdict below.

*(Call)* **Cost services are checked once per connection, not per account**, against the root account (the single account, or the management account for orgs), because Cost Explorer, Compute Optimizer and Cost Optimization Hub are enabled and read org-wide from the management account: Cost Explorer `GetCostAndUsage`, Compute Optimizer enrollment status, Cost Optimization Hub enrollment. Per item: `ok`, `missing`, `not_enrolled`, `error`. Stored in the connection's `coverage` JSONB and shown as a strip above that connection's accounts.

*(Call)* **Verdicts** (account `status`):
- `ready` (green): role `ok`, every permission `ok`, and every enabled region `ok` or `denied_by_scp`. SCP-blocked regions are treated as the customer's intent, shown as "N regions blocked by SCP" in grey, not a warning.
- `partial` (amber): role `ok` but any permission `missing`/`error` or any region `denied`/`error`.
- `not_connected` (red): role not `ok`.
- `suspended` (grey): org account status SUSPENDED; not probed.
- `unknown` (grey): never checked or check `failed`.
- Connection-level cost services `not_enrolled`/`missing` show amber on the connection strip but do not change account verdicts.
- The next feature (scanning) will scan `ready` and `partial` accounts, skipping what is denied; this design only records verdicts.

Organization connections: first assume the management-account role, call `organizations:ListAccounts` (paginated), upsert accounts (name, status), mark accounts no longer listed as removed (delete), skip probing `SUSPENDED` accounts (shown as suspended), then check each active account.

Execution: a recheck runs in-process in a background goroutine with bounded concurrency (accounts and regions). The API returns immediately (202); the frontend polls the accounts endpoint while any connection has a check in progress.

*(Call)* **Safe with multiple backend instances:** the lock is in the database, not in memory. A recheck claims each target connection with one atomic `UPDATE ... SET check_started_at = now() WHERE realm = $1 AND id = ANY($2) AND (check_started_at IS NULL OR check_started_at < now() - interval '15 minutes') RETURNING id`; if no connection is claimed, return 409 "check already running". On finish (success or failure) `check_started_at` is cleared. A claim older than 15 minutes counts as abandoned (crashed instance) and can be reclaimed; accounts left `checking` under an abandoned claim are shown `unknown` with "interrupted". No startup reset. A single-account recheck claims that account's connection.

### API (all under `RequireAuth`, realm from principal)

- `GET /api/aws/onboarding` — external ID (created if absent), quick-create URL, template URL, scanner principal ARN, StackSet CLI snippet. Permission `aws_account#manage`.
- `GET /api/aws/accounts` — connections + accounts + latest coverage. Permission `aws_account#read`.
- `POST /api/aws/connections` — `{kind, root_account_id}`; validates 12 digits, dedupes; creates the connection and triggers a check. `aws_account#manage`.
- `POST /api/aws/checks` — recheck whole workspace, or `{account_id}` for one. `aws_account#manage`.
- `DELETE /api/aws/connections/:id`. `aws_account#manage`. *(Call)* Individual org member accounts cannot be removed in the MVP; only whole connections.
- UI flags in `internal/uiconfig/`: `aws.view_accounts`, `aws.manage_accounts`; sidebar `nav_aws_accounts`.

### Screens

- **Connect AWS** — choose single account or organization.
  - Single: step 1 "Launch stack" (quick-create button, external ID shown), step 2 "Enter account ID", submit → coverage.
  - Organization: step 1 deploy stack in management account (quick-create), step 2 deploy StackSet (console steps + copyable CLI with template URL, external ID, auto-deployment on, target root OU), step 3 enter management account ID.
- **Coverage** — table, one row per account:

```
Account            Role                Regions (ok/enabled)        Permissions
prod-core 1234…    ✓                   17/17                        ✓
data      5678…    ✓                   15/17  2 blocked by SCP      ⚠ 1 missing: ce:GetCostAndUsage
sandbox   9012…    ✗ role not found    —                            —
old-dev   3456…    suspended           —                            —
```

  Row expands to per-region and per-permission detail with a fix hint ("deploy/redeploy the stack", "check external ID", "SCP blocks this region — expected if intentional", "enable Compute Optimizer"). Buttons: Recheck all, Recheck row, Remove connection (on the connection header). Last-checked time shown.

## Left to the builder

- Exact table/column names, JSONB shape details, sqlc queries.
- Concurrency limits and per-call timeouts.
- Exact probe call per permission and how SCP denials are recognised from error text.
- Keycloak UMA resource/scope setup for `aws_account#read|manage` and which default roles get them (suggest ADMIN: manage; all members: read).
- Frontend component structure and polling interval.
- Tests: unit tests for coverage classification using a faked AWS client interface; handler tests for validation, realm scoping, permission denial, 409 on concurrent recheck.
