package awsaccounts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudtrail"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/computeoptimizer"
	cotypes "github.com/aws/aws-sdk-go-v2/service/computeoptimizer/types"
	"github.com/aws/aws-sdk-go-v2/service/costexplorer"
	cetypes "github.com/aws/aws-sdk-go-v2/service/costexplorer/types"
	"github.com/aws/aws-sdk-go-v2/service/costoptimizationhub"
	cohtypes "github.com/aws/aws-sdk-go-v2/service/costoptimizationhub/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/organizations"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"
)

const (
	roleName           = "KumoLensReadOnly"
	awsCallTimeout     = 15 * time.Second
	controlPlaneRegion = "us-east-1"
	maxSessionNameLen  = 64
	assumeDurationSecs = 3600
)

// OrgAccount represents an AWS account discovered from AWS Organizations.
type OrgAccount struct {
	AccountID string
	Name      string
	Status    string
}

// Assumer assumes the read-only cross-account role in a target AWS account.
type Assumer interface {
	Assume(ctx context.Context, accountID, externalID, sessionName string) (AccountSession, error)
}

// AccountSession executes read-only verification probes using assumed-role credentials.
type AccountSession interface {
	EnabledRegions(ctx context.Context) ([]string, error)
	ProbeRegion(ctx context.Context, region string) error
	ProbePermission(ctx context.Context, region string, check PermissionCheck) error
	ProbeCostService(ctx context.Context, check PermissionCheck) (enrolled bool, err error)
	ListOrgAccounts(ctx context.Context) ([]OrgAccount, error)
}

type sdkAssumer struct {
	base aws.Config
}

type sdkSession struct {
	cfg aws.Config
}

// NewSDKAssumer creates an Assumer backed by the AWS SDK for Go v2.
func NewSDKAssumer(base aws.Config) Assumer {
	return &sdkAssumer{base: base}
}

// RoleARN returns the expected KumoLensReadOnly role ARN for an AWS account ID.
func RoleARN(accountID string) string {
	return fmt.Sprintf("arn:aws:iam::%s:role/%s", accountID, roleName)
}

// SessionName builds an STS-valid role session name for a workspace realm.
func SessionName(realm string) string {
	var b strings.Builder
	b.WriteString("kumolens-")
	for i := 0; i < len(realm); i++ {
		if isValidSessionChar(realm[i]) {
			b.WriteByte(realm[i])
		}
	}
	s := b.String()
	if len(s) > maxSessionNameLen {
		return s[:maxSessionNameLen]
	}
	return s
}

func isValidSessionChar(c byte) bool {
	if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
		return true
	}
	switch c {
	case '+', '=', ',', '.', '@', '_', '-':
		return true
	default:
		return false
	}
}

// Assume exchanges the scanner's base credentials for a short-lived session in accountID.
func (a *sdkAssumer) Assume(ctx context.Context, accountID, externalID, sessionName string) (AccountSession, error) {
	callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
	defer cancel()

	out, err := sts.NewFromConfig(a.base).AssumeRole(callCtx, &sts.AssumeRoleInput{
		RoleArn:         aws.String(RoleARN(accountID)),
		ExternalId:      aws.String(externalID),
		RoleSessionName: aws.String(sessionName),
		DurationSeconds: aws.Int32(assumeDurationSecs),
	})
	if err != nil {
		return nil, err
	}
	if out.Credentials == nil {
		return nil, fmt.Errorf("sts AssumeRole returned nil credentials for account %s", accountID)
	}

	cfg := a.base
	cfg.Credentials = credentials.NewStaticCredentialsProvider(
		aws.ToString(out.Credentials.AccessKeyId),
		aws.ToString(out.Credentials.SecretAccessKey),
		aws.ToString(out.Credentials.SessionToken),
	)
	return &sdkSession{cfg: cfg}, nil
}

func (s *sdkSession) forRegion(region string) aws.Config {
	cfg := s.cfg
	cfg.Region = region
	return cfg
}

// EnabledRegions returns the sorted list of regions enabled for the account.
func (s *sdkSession) EnabledRegions(ctx context.Context) ([]string, error) {
	callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
	defer cancel()

	out, err := ec2.NewFromConfig(s.forRegion(controlPlaneRegion)).DescribeRegions(callCtx, &ec2.DescribeRegionsInput{
		AllRegions: aws.Bool(false),
	})
	if err != nil {
		return nil, err
	}

	regions := make([]string, 0, len(out.Regions))
	for _, r := range out.Regions {
		if name := aws.ToString(r.RegionName); name != "" {
			regions = append(regions, name)
		}
	}
	slices.Sort(regions)
	return regions, nil
}

// ProbeRegion verifies regional read access using a minimal EC2 DescribeVolumes call.
func (s *sdkSession) ProbeRegion(ctx context.Context, region string) error {
	callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
	defer cancel()

	_, err := ec2.NewFromConfig(s.forRegion(region)).DescribeVolumes(callCtx, &ec2.DescribeVolumesInput{
		MaxResults: aws.Int32(5),
	})
	return err
}

// ProbePermission executes a minimal read-only call for the given permission check key.
func (s *sdkSession) ProbePermission(ctx context.Context, region string, check PermissionCheck) error {
	cfg := s.forRegion(region)

	switch check.Key {
	case "ec2_volumes":
		callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
		defer cancel()
		_, err := ec2.NewFromConfig(cfg).DescribeVolumes(callCtx, &ec2.DescribeVolumesInput{
			MaxResults: aws.Int32(5),
		})
		return err
	case "ec2_snapshots":
		callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
		defer cancel()
		_, err := ec2.NewFromConfig(cfg).DescribeSnapshots(callCtx, &ec2.DescribeSnapshotsInput{
			OwnerIds:   []string{"self"},
			MaxResults: aws.Int32(5),
		})
		return err
	case "ec2_instances":
		callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
		defer cancel()
		_, err := ec2.NewFromConfig(cfg).DescribeInstances(callCtx, &ec2.DescribeInstancesInput{
			MaxResults: aws.Int32(5),
		})
		return err
	case "ec2_nat_gateways":
		callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
		defer cancel()
		_, err := ec2.NewFromConfig(cfg).DescribeNatGateways(callCtx, &ec2.DescribeNatGatewaysInput{
			MaxResults: aws.Int32(5),
		})
		return err
	case "ec2_addresses":
		callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
		defer cancel()
		_, err := ec2.NewFromConfig(cfg).DescribeAddresses(callCtx, &ec2.DescribeAddressesInput{})
		return err
	case "rds_instances":
		callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
		defer cancel()
		_, err := rds.NewFromConfig(cfg).DescribeDBInstances(callCtx, &rds.DescribeDBInstancesInput{
			MaxRecords: aws.Int32(20),
		})
		return err
	case "elbv2_load_balancers":
		callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
		defer cancel()
		_, err := elasticloadbalancingv2.NewFromConfig(cfg).DescribeLoadBalancers(callCtx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
			PageSize: aws.Int32(1),
		})
		return err
	case "logs_log_groups":
		callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
		defer cancel()
		_, err := cloudwatchlogs.NewFromConfig(cfg).DescribeLogGroups(callCtx, &cloudwatchlogs.DescribeLogGroupsInput{
			Limit: aws.Int32(1),
		})
		return err
	case "cloudwatch_metrics":
		callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
		defer cancel()
		end := time.Now().UTC()
		start := end.Add(-5 * time.Minute)
		_, err := cloudwatch.NewFromConfig(cfg).GetMetricData(callCtx, &cloudwatch.GetMetricDataInput{
			StartTime: aws.Time(start),
			EndTime:   aws.Time(end),
			MetricDataQueries: []cwtypes.MetricDataQuery{
				{
					Id: aws.String("m1"),
					MetricStat: &cwtypes.MetricStat{
						Metric: &cwtypes.Metric{
							Namespace:  aws.String("AWS/EC2"),
							MetricName: aws.String("CPUUtilization"),
						},
						Period: aws.Int32(300),
						Stat:   aws.String("Average"),
					},
				},
			},
		})
		return err
	case "cloudtrail_events":
		callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
		defer cancel()
		_, err := cloudtrail.NewFromConfig(cfg).LookupEvents(callCtx, &cloudtrail.LookupEventsInput{
			MaxResults: aws.Int32(1),
		})
		return err
	default:
		return fmt.Errorf("unknown permission check key %q", check.Key)
	}
}

// ProbeCostService verifies permission and enrollment status for a billing/cost optimization service in us-east-1.
func (s *sdkSession) ProbeCostService(ctx context.Context, check PermissionCheck) (bool, error) {
	cfg := s.forRegion(controlPlaneRegion)

	switch check.Key {
	case "cost_explorer":
		callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
		defer cancel()

		now := time.Now().UTC()
		today := now.Format("2006-01-02")
		yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
		_, err := costexplorer.NewFromConfig(cfg).GetCostAndUsage(callCtx, &costexplorer.GetCostAndUsageInput{
			TimePeriod: &cetypes.DateInterval{
				Start: aws.String(yesterday),
				End:   aws.String(today),
			},
			Granularity: cetypes.GranularityDaily,
			Metrics:     []string{"UnblendedCost"},
		})
		if err != nil {
			if isCostExplorerDataUnavailable(err) {
				return true, nil
			}
			return false, err
		}
		return true, nil
	case "compute_optimizer":
		callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
		defer cancel()

		out, err := computeoptimizer.NewFromConfig(cfg).GetEnrollmentStatus(callCtx, &computeoptimizer.GetEnrollmentStatusInput{})
		if err != nil {
			return false, err
		}
		return out.Status == cotypes.StatusActive, nil
	case "cost_optimization_hub":
		client := costoptimizationhub.NewFromConfig(cfg)
		p := costoptimizationhub.NewListEnrollmentStatusesPaginator(client, &costoptimizationhub.ListEnrollmentStatusesInput{})
		for p.HasMorePages() {
			callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
			page, err := p.NextPage(callCtx)
			cancel()
			if err != nil {
				return false, err
			}
			for _, item := range page.Items {
				if item.Status == cohtypes.EnrollmentStatusActive {
					return true, nil
				}
			}
		}
		return false, nil
	default:
		return false, fmt.Errorf("unknown cost service check key %q", check.Key)
	}
}

func isCostExplorerDataUnavailable(err error) bool {
	var dataUnavail *cetypes.DataUnavailableException
	if errors.As(err, &dataUnavail) {
		return true
	}
	var apiErr smithy.APIError
	return errors.As(err, &apiErr) && apiErr.ErrorCode() == "DataUnavailableException"
}

// ListOrgAccounts paginates AWS Organizations ListAccounts and returns every account in the org.
func (s *sdkSession) ListOrgAccounts(ctx context.Context) ([]OrgAccount, error) {
	client := organizations.NewFromConfig(s.forRegion(controlPlaneRegion))
	p := organizations.NewListAccountsPaginator(client, &organizations.ListAccountsInput{})

	var accounts []OrgAccount
	for p.HasMorePages() {
		callCtx, cancel := context.WithTimeout(ctx, awsCallTimeout)
		page, err := p.NextPage(callCtx)
		cancel()
		if err != nil {
			return nil, err
		}
		for _, acct := range page.Accounts {
			accounts = append(accounts, OrgAccount{
				AccountID: aws.ToString(acct.Id),
				Name:      aws.ToString(acct.Name),
				Status:    string(acct.Status),
			})
		}
	}
	return accounts, nil
}
