package awsaccounts

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/smithy-go"
)

func TestComputeVerdict(t *testing.T) {
	allOKPerms := []PermissionResult{
		{Key: "ec2_volumes", Action: "ec2:DescribeVolumes", ProbeResult: ProbeResult{Status: StatusOK}},
		{Key: "rds_instances", Action: "rds:DescribeDBInstances", ProbeResult: ProbeResult{Status: StatusOK}},
	}
	okRegions := []RegionResult{
		{Region: "us-east-1", ProbeResult: ProbeResult{Status: StatusOK}},
		{Region: "us-west-2", ProbeResult: ProbeResult{Status: StatusOK}},
	}

	tests := []struct {
		name     string
		coverage AccountCoverage
		want     Verdict
	}{
		{
			name: "role not ok returns not_connected",
			coverage: AccountCoverage{
				Role:        ProbeResult{Status: StatusNotDeployed, Message: "missing"},
				Regions:     okRegions,
				Permissions: allOKPerms,
			},
			want: VerdictNotConnected,
		},
		{
			name: "role error returns not_connected",
			coverage: AccountCoverage{
				Role: ProbeResult{Status: StatusError, Message: "network timeout"},
			},
			want: VerdictNotConnected,
		},
		{
			name: "role unknown returns not_connected",
			coverage: AccountCoverage{
				Role: ProbeResult{Status: StatusUnknown},
			},
			want: VerdictNotConnected,
		},
		{
			name: "role ok all perms ok and regions ok or denied_by_scp returns ready",
			coverage: AccountCoverage{
				Role: ProbeResult{Status: StatusOK},
				Regions: []RegionResult{
					{Region: "us-east-1", ProbeResult: ProbeResult{Status: StatusOK}},
					{Region: "ap-south-1", ProbeResult: ProbeResult{Status: StatusDeniedBySCP, Message: "blocked"}},
				},
				Permissions: allOKPerms,
			},
			want: VerdictReady,
		},
		{
			name: "any permission missing returns partial",
			coverage: AccountCoverage{
				Role:    ProbeResult{Status: StatusOK},
				Regions: okRegions,
				Permissions: []PermissionResult{
					{Key: "ec2_volumes", Action: "ec2:DescribeVolumes", ProbeResult: ProbeResult{Status: StatusOK}},
					{Key: "rds_instances", Action: "rds:DescribeDBInstances", ProbeResult: ProbeResult{Status: StatusMissing}},
				},
			},
			want: VerdictPartial,
		},
		{
			name: "any permission error returns partial",
			coverage: AccountCoverage{
				Role:    ProbeResult{Status: StatusOK},
				Regions: okRegions,
				Permissions: []PermissionResult{
					{Key: "ec2_volumes", Action: "ec2:DescribeVolumes", ProbeResult: ProbeResult{Status: StatusError, Message: "timeout"}},
				},
			},
			want: VerdictPartial,
		},
		{
			name: "any region denied returns partial",
			coverage: AccountCoverage{
				Role: ProbeResult{Status: StatusOK},
				Regions: []RegionResult{
					{Region: "us-east-1", ProbeResult: ProbeResult{Status: StatusOK}},
					{Region: "eu-west-1", ProbeResult: ProbeResult{Status: StatusDenied}},
				},
				Permissions: allOKPerms,
			},
			want: VerdictPartial,
		},
		{
			name: "any region error returns partial",
			coverage: AccountCoverage{
				Role: ProbeResult{Status: StatusOK},
				Regions: []RegionResult{
					{Region: "us-east-1", ProbeResult: ProbeResult{Status: StatusOK}},
					{Region: "eu-west-1", ProbeResult: ProbeResult{Status: StatusError, Message: "timeout"}},
				},
				Permissions: allOKPerms,
			},
			want: VerdictPartial,
		},
		{
			name: "role ok with zero regions returns partial",
			coverage: AccountCoverage{
				Role:        ProbeResult{Status: StatusOK},
				Regions:     nil,
				Permissions: allOKPerms,
			},
			want: VerdictPartial,
		},
		{
			name: "already suspended stays suspended",
			coverage: AccountCoverage{
				Role:    ProbeResult{Status: StatusUnknown},
				Verdict: VerdictSuspended,
			},
			want: VerdictSuspended,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ComputeVerdict(tc.coverage)
			if got != tc.want {
				t.Fatalf("ComputeVerdict() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestClassifyAssumeRoleError(t *testing.T) {
	const expectedDeniedMsg = "Role KumoLensReadOnly not found, not trusting Kumolens, or external ID mismatch. Deploy or redeploy the stack with this workspace's external ID."

	tests := []struct {
		name       string
		err        error
		wantStatus Status
		wantMsg    string
	}{
		{
			name:       "nil error is ok",
			err:        nil,
			wantStatus: StatusOK,
			wantMsg:    "",
		},
		{
			name:       "AccessDenied returns not_deployed_or_untrusted",
			err:        &smithy.GenericAPIError{Code: "AccessDenied", Message: "User is not authorized to perform: sts:AssumeRole"},
			wantStatus: StatusNotDeployed,
			wantMsg:    expectedDeniedMsg,
		},
		{
			name:       "wrapped AccessDenied returns not_deployed_or_untrusted",
			err:        fmt.Errorf("assume role failed: %w", &smithy.GenericAPIError{Code: "AccessDenied", Message: "not authorized"}),
			wantStatus: StatusNotDeployed,
			wantMsg:    expectedDeniedMsg,
		},
		{
			name:       "other API error returns error",
			err:        &smithy.GenericAPIError{Code: "RegionDisabledException", Message: "STS is not activated in this region"},
			wantStatus: StatusError,
			wantMsg:    "RegionDisabledException",
		},
		{
			name:       "generic non-API error returns error",
			err:        errors.New("dial tcp: connection refused"),
			wantStatus: StatusError,
			wantMsg:    "dial tcp: connection refused",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyAssumeRoleError(tc.err)
			if got.Status != tc.wantStatus {
				t.Fatalf("ClassifyAssumeRoleError().Status = %q, want %q", got.Status, tc.wantStatus)
			}
			if tc.wantMsg != "" && !strings.Contains(got.Message, tc.wantMsg) {
				t.Fatalf("ClassifyAssumeRoleError().Message = %q, want substring %q", got.Message, tc.wantMsg)
			}
			if tc.wantMsg == "" && got.Message != "" {
				t.Fatalf("ClassifyAssumeRoleError().Message = %q, want empty", got.Message)
			}
		})
	}
}

func TestClassifyRegionError(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus Status
	}{
		{
			name:       "nil error is ok",
			err:        nil,
			wantStatus: StatusOK,
		},
		{
			name: "UnauthorizedOperation with SCP message returns denied_by_scp",
			err: &smithy.GenericAPIError{
				Code:    "UnauthorizedOperation",
				Message: "You are not authorized to perform this operation with an explicit deny in a service control policy",
			},
			wantStatus: StatusDeniedBySCP,
		},
		{
			name: "case-insensitive SCP message returns denied_by_scp",
			err: &smithy.GenericAPIError{
				Code:    "AccessDeniedException",
				Message: "Explicit deny in a Service Control Policy",
			},
			wantStatus: StatusDeniedBySCP,
		},
		{
			name: "UnauthorizedOperation without SCP returns denied",
			err: &smithy.GenericAPIError{
				Code:    "UnauthorizedOperation",
				Message: "You are not authorized to perform this operation.",
			},
			wantStatus: StatusDenied,
		},
		{
			name: "wrapped UnauthorizedOperation still classified",
			err: fmt.Errorf("x: %w", &smithy.GenericAPIError{
				Code:    "UnauthorizedOperation",
				Message: "Explicit deny in a service control policy",
			}),
			wantStatus: StatusDeniedBySCP,
		},
		{
			name:       "non-API error returns error",
			err:        errors.New("context deadline exceeded"),
			wantStatus: StatusError,
		},
		{
			name:       "other API error returns error",
			err:        &smithy.GenericAPIError{Code: "RequestLimitExceeded", Message: "throttled"},
			wantStatus: StatusError,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyRegionError(tc.err)
			if got.Status != tc.wantStatus {
				t.Fatalf("ClassifyRegionError().Status = %q, want %q", got.Status, tc.wantStatus)
			}
			if tc.wantStatus == StatusError && !strings.Contains(got.Message, tc.err.Error()) {
				t.Fatalf("ClassifyRegionError().Message = %q, want %q", got.Message, tc.err.Error())
			}
		})
	}
}

func TestClassifyPermissionError(t *testing.T) {
	const action = "ec2:DescribeVolumes"

	tests := []struct {
		name           string
		err            error
		wantStatus     Status
		wantMsgSubstr  string
		wantExactEmpty bool
	}{
		{
			name:           "nil error is ok",
			err:            nil,
			wantStatus:     StatusOK,
			wantExactEmpty: true,
		},
		{
			name:          "AccessDeniedException returns missing with redeploy hint",
			err:           &smithy.GenericAPIError{Code: "AccessDeniedException", Message: "User is not authorized"},
			wantStatus:    StatusMissing,
			wantMsgSubstr: "Missing permission ec2:DescribeVolumes. Redeploy the latest stack.",
		},
		{
			name:          "UnauthorizedException returns missing",
			err:           &smithy.GenericAPIError{Code: "UnauthorizedException", Message: "not authorized"},
			wantStatus:    StatusMissing,
			wantMsgSubstr: "Missing permission ec2:DescribeVolumes. Redeploy the latest stack.",
		},
		{
			name:          "AuthorizationError returns missing",
			err:           &smithy.GenericAPIError{Code: "AuthorizationError", Message: "not authorized"},
			wantStatus:    StatusMissing,
			wantMsgSubstr: "Missing permission ec2:DescribeVolumes. Redeploy the latest stack.",
		},
		{
			name: "SCP denial returns missing with SCP message",
			err: &smithy.GenericAPIError{
				Code:    "AccessDenied",
				Message: "Explicit deny in a service control policy",
			},
			wantStatus:    StatusMissing,
			wantMsgSubstr: "blocked by a service control policy",
		},
		{
			name:          "non-API error returns error",
			err:           errors.New("i/o timeout"),
			wantStatus:    StatusError,
			wantMsgSubstr: "i/o timeout",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyPermissionError(tc.err, action)
			if got.Status != tc.wantStatus {
				t.Fatalf("ClassifyPermissionError().Status = %q, want %q", got.Status, tc.wantStatus)
			}
			if tc.wantExactEmpty && got.Message != "" {
				t.Fatalf("ClassifyPermissionError().Message = %q, want empty", got.Message)
			}
			if tc.wantMsgSubstr != "" && !strings.Contains(got.Message, tc.wantMsgSubstr) {
				t.Fatalf("ClassifyPermissionError().Message = %q, want substring %q", got.Message, tc.wantMsgSubstr)
			}
		})
	}
}

func TestPermissionCheckCatalogs(t *testing.T) {
	wantAccount := []PermissionCheck{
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

	if len(AccountPermissionChecks) != len(wantAccount) {
		t.Fatalf("len(AccountPermissionChecks) = %d, want %d", len(AccountPermissionChecks), len(wantAccount))
	}
	for i, want := range wantAccount {
		if AccountPermissionChecks[i] != want {
			t.Fatalf("AccountPermissionChecks[%d] = %+v, want %+v", i, AccountPermissionChecks[i], want)
		}
	}

	wantCost := []PermissionCheck{
		{Key: "cost_explorer", Action: "ce:GetCostAndUsage"},
		{Key: "compute_optimizer", Action: "compute-optimizer:GetEnrollmentStatus"},
		{Key: "cost_optimization_hub", Action: "cost-optimization-hub:ListEnrollmentStatuses"},
	}

	if len(CostServiceChecks) != len(wantCost) {
		t.Fatalf("len(CostServiceChecks) = %d, want %d", len(CostServiceChecks), len(wantCost))
	}
	for i, want := range wantCost {
		if CostServiceChecks[i] != want {
			t.Fatalf("CostServiceChecks[%d] = %+v, want %+v", i, CostServiceChecks[i], want)
		}
	}
}

func TestCoverageJSONFlattening(t *testing.T) {
	region := RegionResult{
		Region:      "us-east-1",
		ProbeResult: ProbeResult{Status: StatusOK},
	}
	rawRegion, err := json.Marshal(region)
	if err != nil {
		t.Fatalf("json.Marshal(region) error: %v", err)
	}
	if string(rawRegion) != `{"region":"us-east-1","status":"ok"}` {
		t.Fatalf("marshaled RegionResult = %s, want flattened JSON", rawRegion)
	}

	perm := PermissionResult{
		Key:         "ec2_volumes",
		Action:      "ec2:DescribeVolumes",
		ProbeResult: ProbeResult{Status: StatusMissing, Message: "missing"},
	}
	rawPerm, err := json.Marshal(perm)
	if err != nil {
		t.Fatalf("json.Marshal(perm) error: %v", err)
	}
	if string(rawPerm) != `{"key":"ec2_volumes","action":"ec2:DescribeVolumes","status":"missing","message":"missing"}` {
		t.Fatalf("marshaled PermissionResult = %s, want flattened JSON", rawPerm)
	}
}
