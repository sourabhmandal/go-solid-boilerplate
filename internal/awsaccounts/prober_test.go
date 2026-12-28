package awsaccounts

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/smithy-go/encoding/cbor"
)

type httpClientFunc func(*http.Request) (*http.Response, error)

func (f httpClientFunc) Do(req *http.Request) (*http.Response, error) {
	return f(req)
}

func newTestBaseConfig(fn httpClientFunc) aws.Config {
	return aws.Config{
		Region:           "us-west-2",
		Credentials:      credentials.NewStaticCredentialsProvider("AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", ""),
		HTTPClient:       fn,
		RetryMaxAttempts: 1,
	}
}

func makeResponse(status int, contentType string, body []byte) *http.Response {
	hdr := make(http.Header)
	if contentType != "" {
		hdr.Set("Content-Type", contentType)
	}
	return &http.Response{
		StatusCode: status,
		Header:     hdr,
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
}

func TestRoleARN(t *testing.T) {
	got := RoleARN("123456789012")
	want := "arn:aws:iam::123456789012:role/KumoLensReadOnly"
	if got != want {
		t.Fatalf("RoleARN() = %q, want %q", got, want)
	}
}

func TestSessionName(t *testing.T) {
	tests := []struct {
		name  string
		realm string
		want  string
	}{
		{
			name:  "valid realm",
			realm: "tenant-a",
			want:  "kumolens-tenant-a",
		},
		{
			name:  "strips disallowed characters",
			realm: "bad realm/é",
			want:  "kumolens-badrealm",
		},
		{
			name:  "truncates to 64 characters",
			realm: strings.Repeat("a", 100),
			want:  "kumolens-" + strings.Repeat("a", 55),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SessionName(tc.realm)
			if got != tc.want {
				t.Fatalf("SessionName(%q) = %q (len=%d), want %q (len=%d)", tc.realm, got, len(got), tc.want, len(tc.want))
			}
			if len(got) > 64 {
				t.Fatalf("SessionName(%q) length = %d, want <= 64", tc.realm, len(got))
			}
		})
	}
}

func TestProbePermission_UnknownKeyErrors(t *testing.T) {
	sess := &sdkSession{cfg: aws.Config{}}
	err := sess.ProbePermission(context.Background(), "us-east-1", PermissionCheck{
		Key:    "nope",
		Action: "ec2:Nope",
	})
	if err == nil {
		t.Fatal("ProbePermission() expected error for unknown key, got nil")
	}
	if !strings.Contains(err.Error(), "nope") {
		t.Fatalf("ProbePermission() error = %q, want substring %q", err.Error(), "nope")
	}
}

func TestSDKAssumer_Assume(t *testing.T) {
	var seenForm url.Values
	assumer := NewSDKAssumer(newTestBaseConfig(func(req *http.Request) (*http.Response, error) {
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		seenForm, err = url.ParseQuery(string(raw))
		if err != nil {
			t.Fatalf("parse form: %v", err)
		}
		return makeResponse(http.StatusOK, "text/xml", []byte(`
			<AssumeRoleResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/">
				<AssumeRoleResult>
					<Credentials>
						<AccessKeyId>ASIATEMPKEY</AccessKeyId>
						<SecretAccessKey>tempsecret</SecretAccessKey>
						<SessionToken>temptoken</SessionToken>
						<Expiration>2026-12-28T12:00:00Z</Expiration>
					</Credentials>
				</AssumeRoleResult>
			</AssumeRoleResponse>`)), nil
	}))

	sess, err := assumer.Assume(context.Background(), "123456789012", "ext-id-123", "kumolens-acme")
	if err != nil {
		t.Fatalf("Assume() error = %v", err)
	}
	if seenForm.Get("Action") != "AssumeRole" {
		t.Fatalf("Action = %q, want AssumeRole", seenForm.Get("Action"))
	}
	if seenForm.Get("RoleArn") != "arn:aws:iam::123456789012:role/KumoLensReadOnly" {
		t.Fatalf("RoleArn = %q", seenForm.Get("RoleArn"))
	}
	if seenForm.Get("ExternalId") != "ext-id-123" {
		t.Fatalf("ExternalId = %q", seenForm.Get("ExternalId"))
	}
	if seenForm.Get("RoleSessionName") != "kumolens-acme" {
		t.Fatalf("RoleSessionName = %q", seenForm.Get("RoleSessionName"))
	}
	if seenForm.Get("DurationSeconds") != "3600" {
		t.Fatalf("DurationSeconds = %q", seenForm.Get("DurationSeconds"))
	}

	creds, err := sess.(*sdkSession).cfg.Credentials.Retrieve(context.Background())
	if err != nil {
		t.Fatalf("Retrieve() error = %v", err)
	}
	if creds.AccessKeyID != "ASIATEMPKEY" || creds.SecretAccessKey != "tempsecret" || creds.SessionToken != "temptoken" {
		t.Fatalf("unexpected assumed credentials: %+v", creds)
	}
}

func TestSDKAssumer_AssumeError(t *testing.T) {
	assumer := NewSDKAssumer(newTestBaseConfig(func(req *http.Request) (*http.Response, error) {
		return makeResponse(http.StatusForbidden, "text/xml", []byte(`
			<ErrorResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/">
				<Error>
					<Code>AccessDenied</Code>
					<Message>Not authorized to perform sts:AssumeRole</Message>
				</Error>
			</ErrorResponse>`)), nil
	}))

	_, err := assumer.Assume(context.Background(), "123456789012", "bad-ext", "kumolens-acme")
	if err == nil {
		t.Fatal("Assume() expected error, got nil")
	}
	res := ClassifyAssumeRoleError(err)
	if res.Status != StatusNotDeployed {
		t.Fatalf("ClassifyAssumeRoleError() = %q, want %q", res.Status, StatusNotDeployed)
	}
}

func TestSDKSession_EnabledRegions(t *testing.T) {
	var seenHost string
	var seenForm url.Values
	sess := &sdkSession{
		cfg: newTestBaseConfig(func(req *http.Request) (*http.Response, error) {
			seenHost = req.URL.Host
			raw, _ := io.ReadAll(req.Body)
			seenForm, _ = url.ParseQuery(string(raw))
			return makeResponse(http.StatusOK, "text/xml", []byte(`
				<DescribeRegionsResponse xmlns="http://ec2.amazonaws.com/doc/2016-11-15/">
					<regionInfo>
						<item><regionName>us-west-2</regionName></item>
						<item><regionName>ap-south-1</regionName></item>
						<item><regionName>us-east-1</regionName></item>
					</regionInfo>
				</DescribeRegionsResponse>`)), nil
		}),
	}

	regions, err := sess.EnabledRegions(context.Background())
	if err != nil {
		t.Fatalf("EnabledRegions() error = %v", err)
	}
	if !strings.Contains(seenHost, "us-east-1") {
		t.Fatalf("host = %q, want us-east-1", seenHost)
	}
	if seenForm.Get("Action") != "DescribeRegions" {
		t.Fatalf("Action = %q, want DescribeRegions", seenForm.Get("Action"))
	}
	if seenForm.Get("AllRegions") != "false" {
		t.Fatalf("AllRegions = %q, want false", seenForm.Get("AllRegions"))
	}
	want := []string{"ap-south-1", "us-east-1", "us-west-2"}
	if !slices.Equal(regions, want) {
		t.Fatalf("EnabledRegions() = %v, want %v", regions, want)
	}
}

func TestSDKSession_ProbeRegion(t *testing.T) {
	var seenHost string
	var seenForm url.Values
	sess := &sdkSession{
		cfg: newTestBaseConfig(func(req *http.Request) (*http.Response, error) {
			seenHost = req.URL.Host
			raw, _ := io.ReadAll(req.Body)
			seenForm, _ = url.ParseQuery(string(raw))
			return makeResponse(http.StatusOK, "text/xml", []byte(`
				<DescribeVolumesResponse xmlns="http://ec2.amazonaws.com/doc/2016-11-15/">
					<volumeSet/>
				</DescribeVolumesResponse>`)), nil
		}),
	}

	if err := sess.ProbeRegion(context.Background(), "eu-central-1"); err != nil {
		t.Fatalf("ProbeRegion() error = %v", err)
	}
	if !strings.Contains(seenHost, "eu-central-1") {
		t.Fatalf("host = %q, want eu-central-1", seenHost)
	}
	if seenForm.Get("Action") != "DescribeVolumes" || seenForm.Get("MaxResults") != "5" {
		t.Fatalf("unexpected form: %v", seenForm)
	}
}

func TestSDKSession_ProbePermission_AllKeys(t *testing.T) {
	for _, check := range AccountPermissionChecks {
		t.Run(check.Key, func(t *testing.T) {
			var called bool
			sess := &sdkSession{
				cfg: newTestBaseConfig(func(req *http.Request) (*http.Response, error) {
					called = true
					raw, _ := io.ReadAll(req.Body)
					ct := req.Header.Get("Content-Type")
					target := req.Header.Get("X-Amz-Target")

					switch {
					case strings.Contains(req.URL.Path, "GetMetricData") || strings.Contains(ct, "cbor"):
						body := cbor.Encode(cbor.Map{"MetricDataResults": cbor.List{}})
						return makeResponse(http.StatusOK, "application/cbor", body), nil
					case target == "Logs_20140328.DescribeLogGroups":
						return makeResponse(http.StatusOK, "application/x-amz-json-1.1", []byte(`{"logGroups":[]}`)), nil
					case target == "CloudTrail_20131101.LookupEvents":
						return makeResponse(http.StatusOK, "application/x-amz-json-1.1", []byte(`{"Events":[]}`)), nil
					default:
						form, _ := url.ParseQuery(string(raw))
						action := form.Get("Action")
						if check.Key == "ec2_snapshots" && form.Get("Owner.1") != "self" {
							t.Fatalf("ec2_snapshots missing Owner.1=self: %v", form)
						}
						if check.Key == "rds_instances" {
							if form.Get("MaxRecords") != "20" {
								t.Fatalf("rds_instances MaxRecords = %q, want 20", form.Get("MaxRecords"))
							}
							return makeResponse(http.StatusOK, "text/xml", []byte(`<DescribeDBInstancesResponse xmlns="http://rds.amazonaws.com/doc/2014-10-31/"><DescribeDBInstancesResult><DBInstances/></DescribeDBInstancesResult></DescribeDBInstancesResponse>`)), nil
						}
						if check.Key == "elbv2_load_balancers" {
							if form.Get("PageSize") != "1" {
								t.Fatalf("elbv2_load_balancers PageSize = %q, want 1", form.Get("PageSize"))
							}
							return makeResponse(http.StatusOK, "text/xml", []byte(`<DescribeLoadBalancersResponse xmlns="http://elasticloadbalancing.amazonaws.com/doc/2015-12-01/"><DescribeLoadBalancersResult><LoadBalancers/></DescribeLoadBalancersResult></DescribeLoadBalancersResponse>`)), nil
						}
						return makeResponse(http.StatusOK, "text/xml", []byte("<"+action+"Response/>")), nil
					}
				}),
			}

			if err := sess.ProbePermission(context.Background(), "us-east-1", check); err != nil {
				t.Fatalf("ProbePermission(%q) error = %v", check.Key, err)
			}
			if !called {
				t.Fatalf("ProbePermission(%q) did not issue an AWS call", check.Key)
			}
		})
	}
}

func TestSDKSession_ProbeCostService(t *testing.T) {
	t.Run("cost_explorer success", func(t *testing.T) {
		sess := &sdkSession{
			cfg: newTestBaseConfig(func(req *http.Request) (*http.Response, error) {
				if !strings.Contains(req.URL.Host, "us-east-1") {
					t.Fatalf("host = %q, want us-east-1", req.URL.Host)
				}
				return makeResponse(http.StatusOK, "application/x-amz-json-1.1", []byte(`{"ResultsByTime":[]}`)), nil
			}),
		}
		enrolled, err := sess.ProbeCostService(context.Background(), CostServiceChecks[0])
		if err != nil || !enrolled {
			t.Fatalf("got (%v, %v), want (true, nil)", enrolled, err)
		}
	})

	t.Run("cost_explorer DataUnavailableException counts as enrolled", func(t *testing.T) {
		sess := &sdkSession{
			cfg: newTestBaseConfig(func(req *http.Request) (*http.Response, error) {
				return makeResponse(http.StatusBadRequest, "application/x-amz-json-1.1", []byte(`{"__type":"DataUnavailableException","message":"no data yet"}`)), nil
			}),
		}
		enrolled, err := sess.ProbeCostService(context.Background(), CostServiceChecks[0])
		if err != nil || !enrolled {
			t.Fatalf("got (%v, %v), want (true, nil)", enrolled, err)
		}
	})

	t.Run("cost_explorer AccessDeniedException returns error", func(t *testing.T) {
		sess := &sdkSession{
			cfg: newTestBaseConfig(func(req *http.Request) (*http.Response, error) {
				return makeResponse(http.StatusBadRequest, "application/x-amz-json-1.1", []byte(`{"__type":"AccessDeniedException","message":"not authorized"}`)), nil
			}),
		}
		enrolled, err := sess.ProbeCostService(context.Background(), CostServiceChecks[0])
		if err == nil || enrolled {
			t.Fatalf("got (%v, %v), want (false, error)", enrolled, err)
		}
	})

	t.Run("compute_optimizer active vs inactive", func(t *testing.T) {
		for _, tc := range []struct {
			status string
			want   bool
		}{
			{status: "Active", want: true},
			{status: "Inactive", want: false},
		} {
			sess := &sdkSession{
				cfg: newTestBaseConfig(func(req *http.Request) (*http.Response, error) {
					body := cbor.Encode(cbor.Map{"status": cbor.String(tc.status)})
					return makeResponse(http.StatusOK, "application/cbor", body), nil
				}),
			}
			enrolled, err := sess.ProbeCostService(context.Background(), CostServiceChecks[1])
			if err != nil || enrolled != tc.want {
				t.Fatalf("status=%s: got (%v, %v), want (%v, nil)", tc.status, enrolled, err, tc.want)
			}
		}
	})

	t.Run("cost_optimization_hub paginates and checks Active", func(t *testing.T) {
		calls := 0
		sess := &sdkSession{
			cfg: newTestBaseConfig(func(req *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					return makeResponse(http.StatusOK, "application/json", []byte(`{"items":[{"accountId":"111111111111","status":"Inactive"}],"nextToken":"p2"}`)), nil
				}
				return makeResponse(http.StatusOK, "application/json", []byte(`{"items":[{"accountId":"222222222222","status":"Active"}]}`)), nil
			}),
		}
		enrolled, err := sess.ProbeCostService(context.Background(), CostServiceChecks[2])
		if err != nil || !enrolled {
			t.Fatalf("got (%v, %v), want (true, nil)", enrolled, err)
		}
		if calls != 2 {
			t.Fatalf("calls = %d, want 2", calls)
		}
	})

	t.Run("cost_optimization_hub all inactive", func(t *testing.T) {
		sess := &sdkSession{
			cfg: newTestBaseConfig(func(req *http.Request) (*http.Response, error) {
				return makeResponse(http.StatusOK, "application/json", []byte(`{"items":[{"accountId":"111111111111","status":"Inactive"}]}`)), nil
			}),
		}
		enrolled, err := sess.ProbeCostService(context.Background(), CostServiceChecks[2])
		if err != nil || enrolled {
			t.Fatalf("got (%v, %v), want (false, nil)", enrolled, err)
		}
	})

	t.Run("unknown key errors", func(t *testing.T) {
		sess := &sdkSession{cfg: aws.Config{}}
		enrolled, err := sess.ProbeCostService(context.Background(), PermissionCheck{Key: "bad_cost"})
		if err == nil || enrolled || !strings.Contains(err.Error(), "bad_cost") {
			t.Fatalf("got (%v, %v), want (false, error mentioning bad_cost)", enrolled, err)
		}
	})
}

func TestSDKSession_ListOrgAccounts_Paginates(t *testing.T) {
	calls := 0
	sess := &sdkSession{
		cfg: newTestBaseConfig(func(req *http.Request) (*http.Response, error) {
			calls++
			if !strings.Contains(req.URL.Host, "us-east-1") {
				t.Fatalf("host = %q, want us-east-1", req.URL.Host)
			}
			var payload map[string]any
			raw, _ := io.ReadAll(req.Body)
			_ = json.Unmarshal(raw, &payload)

			if calls == 1 {
				if _, hasToken := payload["NextToken"]; hasToken {
					t.Fatalf("first page unexpectedly sent NextToken: %v", payload)
				}
				return makeResponse(http.StatusOK, "application/x-amz-json-1.1", []byte(`{
					"Accounts": [
						{"Id": "111111111111", "Name": "mgmt", "Status": "ACTIVE"},
						{"Id": "222222222222", "Name": "prod", "Status": "ACTIVE"}
					],
					"NextToken": "page-2"
				}`)), nil
			}
			if payload["NextToken"] != "page-2" {
				t.Fatalf("second page NextToken = %v, want page-2", payload["NextToken"])
			}
			return makeResponse(http.StatusOK, "application/x-amz-json-1.1", []byte(`{
				"Accounts": [
					{"Id": "333333333333", "Name": "old-dev", "Status": "SUSPENDED"}
				]
			}`)), nil
		}),
	}

	got, err := sess.ListOrgAccounts(context.Background())
	if err != nil {
		t.Fatalf("ListOrgAccounts() error = %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	want := []OrgAccount{
		{AccountID: "111111111111", Name: "mgmt", Status: "ACTIVE"},
		{AccountID: "222222222222", Name: "prod", Status: "ACTIVE"},
		{AccountID: "333333333333", Name: "old-dev", Status: "SUSPENDED"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ListOrgAccounts() = %+v, want %+v", got, want)
	}
}
