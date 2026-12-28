package awsaccounts

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"go-backend-template/internal/repository"
)

const (
	accountConcurrency = 5
	regionConcurrency  = 8
	notEnrolledMessage = "Not enabled. Enable it in the management account to use its recommendations."
	noRegionMessage    = "No reachable region"
)

// Checker runs verification probes for an AWS connection and persists coverage results.
type Checker struct {
	store   Store
	assumer Assumer
}

// NewChecker creates a Checker with the given Store and Assumer.
func NewChecker(store Store, assumer Assumer) *Checker {
	return &Checker{
		store:   store,
		assumer: assumer,
	}
}

// RunConnection executes verification for a single or organization connection and always releases its DB claim.
func (c *Checker) RunConnection(ctx context.Context, realm, externalID string, conn *repository.AwsConnection, onlyAccountID string) {
	defer func() {
		if err := c.store.ReleaseAWSConnection(context.Background(), conn.ID, conn.CheckStartedAt); err != nil {
			slog.Error("awsaccounts: release connection claim failed", "connection_id", conn.ID, "error", err)
		}
	}()

	sessionName := SessionName(realm)

	var rootSession AccountSession
	var rootAssumeErr error

	if conn.Kind == "organization" {
		rootSession, rootAssumeErr = c.assumer.Assume(ctx, conn.RootAccountID, externalID, sessionName)
		if rootAssumeErr != nil {
			roleRes := ClassifyAssumeRoleError(rootAssumeErr)
			c.failConnectionAccounts(ctx, conn.ID, roleRes)
			c.saveUnknownCostServicesWithRole(ctx, conn.ID, &roleRes)
			return
		}

		orgAccounts, err := rootSession.ListOrgAccounts(ctx)
		if err != nil {
			slog.Error("awsaccounts: list org accounts failed", "connection_id", conn.ID, "error", err)
			c.saveUnknownCostServicesWithRole(ctx, conn.ID, &ProbeResult{Status: StatusError, Message: err.Error()})
			return
		}
		if err := c.store.SyncOrgAccounts(ctx, realm, conn.ID, orgAccounts); err != nil {
			slog.Error("awsaccounts: sync org accounts failed", "connection_id", conn.ID, "error", err)
			c.saveUnknownCostServicesWithRole(ctx, conn.ID, &ProbeResult{Status: StatusError, Message: err.Error()})
			return
		}
	} else {
		rootSession, rootAssumeErr = c.assumer.Assume(ctx, conn.RootAccountID, externalID, sessionName)
	}

	c.checkAndSaveCostServices(ctx, conn.ID, rootSession, rootAssumeErr)

	accounts, err := c.store.ListAWSAccountsByConnection(ctx, conn.ID)
	if err != nil {
		slog.Error("awsaccounts: list connection accounts failed", "connection_id", conn.ID, "error", err)
		return
	}

	var targets []*repository.AwsAccount
	for _, acc := range accounts {
		if onlyAccountID != "" && acc.AccountID != onlyAccountID {
			continue
		}
		targets = append(targets, acc)
	}
	if len(targets) == 0 {
		return
	}

	if err := c.store.MarkAWSAccountsChecking(ctx, &repository.MarkAWSAccountsCheckingParams{
		ConnectionID: conn.ID,
		AccountID:    onlyAccountID,
	}); err != nil {
		slog.Error("awsaccounts: mark accounts checking failed", "connection_id", conn.ID, "error", err)
	}

	sem := make(chan struct{}, accountConcurrency)
	var wg sync.WaitGroup
	for _, acc := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(account *repository.AwsAccount) {
			defer wg.Done()
			defer func() { <-sem }()
			c.checkAccount(ctx, externalID, sessionName, account)
		}(acc)
	}
	wg.Wait()
}

func (c *Checker) failConnectionAccounts(ctx context.Context, connectionID [16]byte, roleRes ProbeResult) {
	accounts, err := c.store.ListAWSAccountsByConnection(ctx, connectionID)
	if err != nil {
		slog.Error("awsaccounts: list accounts for failed org root", "connection_id", connectionID, "error", err)
		return
	}
	cov := AccountCoverage{
		Role:        roleRes,
		Regions:     []RegionResult{},
		Permissions: []PermissionResult{},
		Verdict:     VerdictNotConnected,
	}
	for _, acc := range accounts {
		c.saveAccountCoverage(ctx, acc.ID, "failed", cov)
	}
}

func (c *Checker) saveUnknownCostServices(ctx context.Context, connectionID [16]byte) {
	c.saveUnknownCostServicesWithRole(ctx, connectionID, nil)
}

func (c *Checker) saveUnknownCostServicesWithRole(ctx context.Context, connectionID [16]byte, role *ProbeResult) {
	results := make([]PermissionResult, 0, len(CostServiceChecks))
	for _, chk := range CostServiceChecks {
		results = append(results, PermissionResult{
			Key:         chk.Key,
			Action:      chk.Action,
			ProbeResult: ProbeResult{Status: StatusUnknown},
		})
	}
	c.saveCostServicesWithRole(ctx, connectionID, role, results)
}

func (c *Checker) checkAndSaveCostServices(ctx context.Context, connectionID [16]byte, rootSession AccountSession, rootAssumeErr error) {
	if rootAssumeErr != nil || rootSession == nil {
		c.saveUnknownCostServices(ctx, connectionID)
		return
	}
	results := make([]PermissionResult, 0, len(CostServiceChecks))
	for _, chk := range CostServiceChecks {
		enrolled, err := rootSession.ProbeCostService(ctx, chk)
		var pr ProbeResult
		switch {
		case err != nil:
			pr = ClassifyPermissionError(err, chk.Action)
		case enrolled:
			pr = ProbeResult{Status: StatusOK}
		default:
			pr = ProbeResult{Status: StatusNotEnrolled, Message: notEnrolledMessage}
		}
		results = append(results, PermissionResult{
			Key:         chk.Key,
			Action:      chk.Action,
			ProbeResult: pr,
		})
	}
	c.saveCostServices(ctx, connectionID, results)
}

func (c *Checker) saveCostServices(ctx context.Context, connectionID [16]byte, results []PermissionResult) {
	c.saveCostServicesWithRole(ctx, connectionID, nil, results)
}

func (c *Checker) saveCostServicesWithRole(ctx context.Context, connectionID [16]byte, role *ProbeResult, results []PermissionResult) {
	cov := ConnectionCoverage{
		Role:         role,
		CostServices: results,
		CheckedAt:    time.Now().UTC(),
	}
	raw, err := json.Marshal(cov)
	if err != nil {
		slog.Error("awsaccounts: marshal connection coverage failed", "connection_id", connectionID, "error", err)
		return
	}
	if err := c.store.SaveAWSConnectionCoverage(ctx, &repository.SaveAWSConnectionCoverageParams{
		ID:       connectionID,
		Coverage: raw,
	}); err != nil {
		slog.Error("awsaccounts: save connection coverage failed", "connection_id", connectionID, "error", err)
	}
}

func (c *Checker) checkAccount(ctx context.Context, externalID, sessionName string, acc *repository.AwsAccount) {
	if acc.OrgStatus != nil && *acc.OrgStatus == "SUSPENDED" {
		cov := AccountCoverage{
			Role:        ProbeResult{Status: StatusUnknown},
			Regions:     []RegionResult{},
			Permissions: []PermissionResult{},
			Verdict:     VerdictSuspended,
		}
		c.saveAccountCoverage(ctx, acc.ID, "done", cov)
		return
	}

	sess, err := c.assumer.Assume(ctx, acc.AccountID, externalID, sessionName)
	if err != nil {
		cov := AccountCoverage{
			Role:        ClassifyAssumeRoleError(err),
			Regions:     []RegionResult{},
			Permissions: []PermissionResult{},
		}
		cov.Verdict = ComputeVerdict(cov)
		c.saveAccountCoverage(ctx, acc.ID, "done", cov)
		return
	}

	regions, err := sess.EnabledRegions(ctx)
	if err != nil {
		cov := AccountCoverage{
			Role:        ProbeResult{Status: StatusOK},
			Regions:     []RegionResult{},
			Permissions: []PermissionResult{},
			Verdict:     VerdictUnknown,
		}
		c.saveAccountCoverage(ctx, acc.ID, "failed", cov)
		return
	}

	regionResults := c.probeRegions(ctx, sess, regions)
	permRegion := pickPermissionRegion(regionResults)
	permResults := c.probePermissions(ctx, sess, permRegion)

	cov := AccountCoverage{
		Role:        ProbeResult{Status: StatusOK},
		Regions:     regionResults,
		Permissions: permResults,
	}
	cov.Verdict = ComputeVerdict(cov)
	c.saveAccountCoverage(ctx, acc.ID, "done", cov)
}

func (c *Checker) probeRegions(ctx context.Context, sess AccountSession, regions []string) []RegionResult {
	results := make([]RegionResult, len(regions))
	sem := make(chan struct{}, regionConcurrency)
	var wg sync.WaitGroup
	for i, r := range regions {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, region string) {
			defer wg.Done()
			defer func() { <-sem }()
			err := sess.ProbeRegion(ctx, region)
			var pr ProbeResult
			if err != nil {
				pr = ClassifyRegionError(err)
			} else {
				pr = ProbeResult{Status: StatusOK}
			}
			results[idx] = RegionResult{
				Region:      region,
				ProbeResult: pr,
			}
		}(i, r)
	}
	wg.Wait()
	return results
}

func pickPermissionRegion(regions []RegionResult) string {
	var firstOK string
	for _, r := range regions {
		if r.Status == StatusOK {
			if r.Region == controlPlaneRegion {
				return r.Region
			}
			if firstOK == "" {
				firstOK = r.Region
			}
		}
	}
	return firstOK
}

func (c *Checker) probePermissions(ctx context.Context, sess AccountSession, region string) []PermissionResult {
	results := make([]PermissionResult, 0, len(AccountPermissionChecks))
	if region == "" {
		for _, chk := range AccountPermissionChecks {
			results = append(results, PermissionResult{
				Key:         chk.Key,
				Action:      chk.Action,
				ProbeResult: ProbeResult{Status: StatusUnknown, Message: noRegionMessage},
			})
		}
		return results
	}
	for _, chk := range AccountPermissionChecks {
		err := sess.ProbePermission(ctx, region, chk)
		var pr ProbeResult
		if err != nil {
			pr = ClassifyPermissionError(err, chk.Action)
		} else {
			pr = ProbeResult{Status: StatusOK}
		}
		results = append(results, PermissionResult{
			Key:         chk.Key,
			Action:      chk.Action,
			ProbeResult: pr,
		})
	}
	return results
}

func (c *Checker) saveAccountCoverage(ctx context.Context, accountID [16]byte, checkStatus string, cov AccountCoverage) {
	raw, err := json.Marshal(cov)
	if err != nil {
		slog.Error("awsaccounts: marshal account coverage failed", "account_id", accountID, "error", err)
		return
	}
	if err := c.store.SaveAWSAccountResult(ctx, &repository.SaveAWSAccountResultParams{
		ID:          accountID,
		CheckStatus: checkStatus,
		Coverage:    raw,
	}); err != nil {
		slog.Error("awsaccounts: save account result failed", "account_id", accountID, "error", err)
	}
}
