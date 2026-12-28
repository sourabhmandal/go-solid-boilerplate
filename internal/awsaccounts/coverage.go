package awsaccounts

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/smithy-go"
)

// Status represents the outcome of a single AWS probe check.
type Status string

const (
	StatusOK          Status = "ok"
	StatusNotDeployed Status = "not_deployed_or_untrusted"
	StatusDeniedBySCP Status = "denied_by_scp"
	StatusDenied      Status = "denied"
	StatusMissing     Status = "missing"
	StatusNotEnrolled Status = "not_enrolled"
	StatusError       Status = "error"
	StatusUnknown     Status = "unknown"
)

// Verdict represents the overall verification status of an AWS account.
type Verdict string

const (
	VerdictReady        Verdict = "ready"
	VerdictPartial      Verdict = "partial"
	VerdictNotConnected Verdict = "not_connected"
	VerdictSuspended    Verdict = "suspended"
	VerdictUnknown      Verdict = "unknown"
	// VerdictChecking is an API-only transient state and is never persisted in coverage JSON.
	VerdictChecking Verdict = "checking"
)

// ProbeResult captures the status and optional explanation for an AWS probe.
type ProbeResult struct {
	Status  Status `json:"status"`
	Message string `json:"message,omitempty"`
}

// RegionResult holds the probe outcome for a single AWS region.
type RegionResult struct {
	Region string `json:"region"`
	ProbeResult
}

// PermissionResult holds the probe outcome for a single IAM permission or service check.
type PermissionResult struct {
	Key    string `json:"key"`
	Action string `json:"action"`
	ProbeResult
}

// AccountCoverage stores the full verification state for an AWS account.
type AccountCoverage struct {
	Role        ProbeResult        `json:"role"`
	Regions     []RegionResult     `json:"regions"`
	Permissions []PermissionResult `json:"permissions"`
	Verdict     Verdict            `json:"verdict"`
}

// ConnectionCoverage stores connection-level cost service checks and check timestamp.
type ConnectionCoverage struct {
	Role         *ProbeResult       `json:"role,omitempty"`
	CostServices []PermissionResult `json:"cost_services"`
	CheckedAt    time.Time          `json:"checked_at"`
}

// PermissionCheck defines a named IAM capability probe.
type PermissionCheck struct {
	Key    string
	Action string
}

// AccountPermissionChecks lists the ordered per-account permission probes.
var AccountPermissionChecks = []PermissionCheck{
	{Key: "ec2_volumes", Action: "ec2:DescribeVolumes"},
	{Key: "ec2_snapshots", Action: "ec2:DescribeSnapshots"},
	{Key: "ec2_instances", Action: "ec2:DescribeInstances"},
	{Key: "ec2_nat_gateways", Action: "ec2:DescribeNatGateways"},
	{Key: "ec2_addresses", Action: "ec2:DescribeAddresses"},
	{Key: "rds_instances", Action: "rds:DescribeDBInstances"},
	{Key: "elbv2_load_balancers", Action: "elasticloadbalancing:DescribeLoadBalancers"},
	{Key: "logs_log_groups", Action: "logs:DescribeLogGroups"},
	{Key: "cloudwatch_metrics", Action: "cloudwatch:GetMetricData"},
	{Key: "cloudtrail_events", Action: "cloudtrail:LookupEvents"},
}

// CostServiceChecks lists the ordered connection-level cost service probes.
var CostServiceChecks = []PermissionCheck{
	{Key: "cost_explorer", Action: "ce:GetCostAndUsage"},
	{Key: "compute_optimizer", Action: "compute-optimizer:GetEnrollmentStatus"},
	{Key: "cost_optimization_hub", Action: "cost-optimization-hub:ListEnrollmentStatuses"},
}

// ComputeVerdict derives the overall account verdict from its probe results.
func ComputeVerdict(c AccountCoverage) Verdict {
	if c.Verdict == VerdictSuspended {
		return VerdictSuspended
	}
	if c.Role.Status != StatusOK {
		return VerdictNotConnected
	}
	if len(c.Regions) == 0 {
		return VerdictPartial
	}
	for _, r := range c.Regions {
		// Regions blocked by an SCP reflect intentional customer guardrails rather than missing setup.
		if r.Status != StatusOK && r.Status != StatusDeniedBySCP {
			return VerdictPartial
		}
	}
	for _, p := range c.Permissions {
		if p.Status != StatusOK {
			return VerdictPartial
		}
	}
	return VerdictReady
}

// ClassifyAssumeRoleError maps an STS AssumeRole error into a role ProbeResult.
func ClassifyAssumeRoleError(err error) ProbeResult {
	if err == nil {
		return ProbeResult{Status: StatusOK}
	}
	if isDenied, _ := classifyDenied(err); isDenied {
		return ProbeResult{
			Status:  StatusNotDeployed,
			Message: "Role KumoLensReadOnly not found, not trusting Kumolens, or external ID mismatch. Deploy or redeploy the stack with this workspace's external ID.",
		}
	}
	return ProbeResult{Status: StatusError, Message: err.Error()}
}

// ClassifyRegionError maps a per-region probe error into a region ProbeResult.
func ClassifyRegionError(err error) ProbeResult {
	if err == nil {
		return ProbeResult{Status: StatusOK}
	}
	isDenied, isSCP := classifyDenied(err)
	if isDenied {
		if isSCP {
			return ProbeResult{
				Status:  StatusDeniedBySCP,
				Message: "Region blocked by a service control policy — expected if intentional.",
			}
		}
		return ProbeResult{
			Status:  StatusDenied,
			Message: "Access denied in this region. Check IAM permissions or SCPs.",
		}
	}
	return ProbeResult{Status: StatusError, Message: err.Error()}
}

// ClassifyPermissionError maps a capability probe error into a permission ProbeResult.
func ClassifyPermissionError(err error, action string) ProbeResult {
	if err == nil {
		return ProbeResult{Status: StatusOK}
	}
	isDenied, isSCP := classifyDenied(err)
	if isDenied {
		if isSCP {
			return ProbeResult{
				Status:  StatusMissing,
				Message: fmt.Sprintf("Permission %s is blocked by a service control policy.", action),
			}
		}
		return ProbeResult{
			Status:  StatusMissing,
			Message: fmt.Sprintf("Missing permission %s. Redeploy the latest stack.", action),
		}
	}
	return ProbeResult{Status: StatusError, Message: err.Error()}
}

func classifyDenied(err error) (isDenied bool, isSCP bool) {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return false, false
	}

	switch apiErr.ErrorCode() {
	case "AccessDenied",
		"AccessDeniedException",
		"UnauthorizedOperation",
		"UnauthorizedException",
		"AuthorizationError":
		msg := apiErr.ErrorMessage()
		if msg == "" {
			msg = apiErr.Error()
		}
		isSCP = strings.Contains(strings.ToLower(msg), "service control policy")
		return true, isSCP
	default:
		return false, false
	}
}
