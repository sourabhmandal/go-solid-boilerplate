a safe cleanup queue for AWS waste. The promise is "Connect your AWS accounts and get a ranked list of waste, with the owner, the proof, the risk and a ready-to-merge fix, then confirmation that the money was saved."

A broad "AI ops" MVP would run straight into AWS. Its Ops Agent (formerly DevOps Agent) now covers network diagnostics, AI workload operations, FinOps, Well-Architected recommendations, change risk analysis and staged mitigation plans. The FinOps part, still in preview, already investigates cost anomalies, answers cost questions and runs recurring reports. So don't lead with cost chat. My bet is that the opening is getting findings safely closed, which you should test with users. builder.aws.com ihacloud

MVP features

1. Onboarding

One CloudFormation stack creates a read-only cross-account role with an external ID. StackSets roll it out across an AWS Organization.
A coverage screen shows which accounts, regions and permissions are working or missing.
The first scan shows results without waiting for full billing history.

2. Inventory and cost context

Collect resources, tags and relationships across accounts and regions.
Pull cost data from Data Exports (CUR 2.0), metrics from CloudWatch and change history from CloudTrail.
Reuse Cost Optimization Hub and Compute Optimizer recommendations rather than rebuilding them.

3. Waste detectors (start with these)

Unattached EBS volumes and old, unreferenced snapshots.
gp2 volumes that can move to gp3, with IOPS and throughput checked.
Idle EC2 and RDS instances, especially in non-production.
Idle load balancers, NAT gateways and public IPv4 addresses.
CloudWatch log groups with no retention policy.

4. Ownership

Infer the owner from tags, the creator in CloudTrail (when history exists), IaC repo history and account mapping.
Show a confidence level and let users correct it. Corrections should stick.

5. Evidence and safety

Each finding shows monthly savings, usage over a stated window, dependencies, risk level and what could break.
Label each fix as reversible, recoverable from backup or irreversible.
"Unknown" is a valid verdict. Never call something safe just because one metric is quiet.

6. Fix workflow

Generate a Terraform pull request where the resource maps to code.
Otherwise, give a CLI runbook with pre-checks, backup and rollback steps.
A human approves every change. Your scanner role stays read-only.

7. Alerts people will care about

Send one weekly Slack digest of the top items per owner.
Interrupt only for a sharp, material spend jump.
Every item can be assigned, snoozed with a reason or marked intentional.

8. Verification

Confirm the resource changed, then check billing data for realised savings.
Flag drift if the waste comes back.
Keep an audit trail of who approved what.

9. AI layer

Use AI to explain evidence, draft pull requests and answer questions about findings.
Keep detection and savings maths deterministic, so results can be reproduced.
Treat tags, logs and resource names as untrusted input to the model.
What to leave out for now

Multicloud, vibe-coded infra deployment, autonomous remediation, server bottleneck monitoring and broad security scanning. Each needs its own trust and depth. Overprovisioned IAM access is a strong second module, because it can reuse ownership, evidence, approval and verification.