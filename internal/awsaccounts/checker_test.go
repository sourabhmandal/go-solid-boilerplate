package awsaccounts

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/aws/smithy-go"

	"go-backend-template/internal/repository"
)

type testAPIError struct {
	code    string
	message string
}

func (e testAPIError) Error() string                 { return e.code + ": " + e.message }
func (e testAPIError) ErrorCode() string             { return e.code }
func (e testAPIError) ErrorMessage() string          { return e.message }
func (e testAPIError) ErrorFault() smithy.ErrorFault { return smithy.FaultClient }

func mustCreateConnAndAccount(t *testing.T, st *fakeStore, realm, kind, rootID string) (*repository.AwsConnection, *repository.AwsAccount) {
	t.Helper()
	conn, err := st.CreateAWSConnection(context.Background(), &repository.CreateAWSConnectionParams{
		Realm:         realm,
		Kind:          kind,
		RootAccountID: rootID,
	})
	if err != nil {
		t.Fatalf("CreateAWSConnection: %v", err)
	}
	if err := st.UpsertAWSAccount(context.Background(), &repository.UpsertAWSAccountParams{
		Realm:        realm,
		ConnectionID: conn.ID,
		AccountID:    rootID,
	}); err != nil {
		t.Fatalf("UpsertAWSAccount: %v", err)
	}
	acc, err := st.GetAWSAccountByAccountID(context.Background(), &repository.GetAWSAccountByAccountIDParams{
		Realm:     realm,
		AccountID: rootID,
	})
	if err != nil {
		t.Fatalf("GetAWSAccountByAccountID: %v", err)
	}
	return conn, acc
}

func decodeAccountCoverage(t *testing.T, raw []byte) AccountCoverage {
	t.Helper()
	var cov AccountCoverage
	if err := json.Unmarshal(raw, &cov); err != nil {
		t.Fatalf("unmarshal account coverage: %v", err)
	}
	return cov
}

func decodeConnCoverage(t *testing.T, raw []byte) ConnectionCoverage {
	t.Helper()
	var cov ConnectionCoverage
	if err := json.Unmarshal(raw, &cov); err != nil {
		t.Fatalf("unmarshal connection coverage: %v", err)
	}
	return cov
}

func TestRunConnection_SingleAccountReady(t *testing.T) {
	st := newFakeStore()
	conn, acc := mustCreateConnAndAccount(t, st, "realm-1", "single", "111111111111")
	assumer := newFakeAssumer()

	checker := NewChecker(st, assumer)
	checker.RunConnection(context.Background(), "realm-1", "ext-1", conn, "")

	gotAcc, _ := st.GetAWSAccountByAccountID(context.Background(), &repository.GetAWSAccountByAccountIDParams{
		Realm:     "realm-1",
		AccountID: acc.AccountID,
	})
	if gotAcc.CheckStatus != "done" {
		t.Fatalf("check_status = %q, want done", gotAcc.CheckStatus)
	}
	cov := decodeAccountCoverage(t, gotAcc.Coverage)
	if cov.Verdict != VerdictReady {
		t.Fatalf("verdict = %q, want ready", cov.Verdict)
	}
	if len(cov.Permissions) != len(AccountPermissionChecks) {
		t.Fatalf("permissions len = %d, want %d", len(cov.Permissions), len(AccountPermissionChecks))
	}
	for _, p := range cov.Permissions {
		if p.Status != StatusOK {
			t.Fatalf("permission %s status = %q, want ok", p.Key, p.Status)
		}
	}

	gotConn, _ := st.GetAWSConnection(context.Background(), &repository.GetAWSConnectionParams{Realm: "realm-1", ID: conn.ID})
	connCov := decodeConnCoverage(t, gotConn.Coverage)
	if len(connCov.CostServices) != len(CostServiceChecks) {
		t.Fatalf("cost_services len = %d, want %d", len(connCov.CostServices), len(CostServiceChecks))
	}
	for _, cs := range connCov.CostServices {
		if cs.Status != StatusOK {
			t.Fatalf("cost service %s status = %q, want ok", cs.Key, cs.Status)
		}
	}
	if !slices.Contains(st.releasedCalls, conn.ID) {
		t.Fatalf("expected ReleaseAWSConnection to be called")
	}
}

func TestRunConnection_RoleFailureMarksRestUnknown(t *testing.T) {
	st := newFakeStore()
	conn, acc := mustCreateConnAndAccount(t, st, "realm-1", "single", "111111111111")
	assumer := newFakeAssumer()
	assumer.errs["111111111111"] = testAPIError{code: "AccessDenied", message: "not authorized"}

	checker := NewChecker(st, assumer)
	checker.RunConnection(context.Background(), "realm-1", "ext-1", conn, "")

	gotAcc, _ := st.GetAWSAccountByAccountID(context.Background(), &repository.GetAWSAccountByAccountIDParams{
		Realm:     "realm-1",
		AccountID: acc.AccountID,
	})
	cov := decodeAccountCoverage(t, gotAcc.Coverage)
	if cov.Verdict != VerdictNotConnected {
		t.Fatalf("verdict = %q, want not_connected", cov.Verdict)
	}
	if cov.Role.Status != StatusNotDeployed {
		t.Fatalf("role status = %q, want not_deployed_or_untrusted", cov.Role.Status)
	}
	if len(cov.Regions) != 0 || len(cov.Permissions) != 0 {
		t.Fatalf("expected empty regions and permissions, got %d regions / %d perms", len(cov.Regions), len(cov.Permissions))
	}
	if !slices.Contains(st.releasedCalls, conn.ID) {
		t.Fatalf("expected ReleaseAWSConnection to be called")
	}
}

func TestRunConnection_SCPRegionStillReady(t *testing.T) {
	st := newFakeStore()
	conn, acc := mustCreateConnAndAccount(t, st, "realm-1", "single", "111111111111")
	sess := newFakeSession()
	sess.regionErrs["us-west-2"] = testAPIError{code: "AccessDenied", message: "explicit deny in a service control policy"}
	assumer := newFakeAssumer()
	assumer.sessions["111111111111"] = sess

	checker := NewChecker(st, assumer)
	checker.RunConnection(context.Background(), "realm-1", "ext-1", conn, "")

	gotAcc, _ := st.GetAWSAccountByAccountID(context.Background(), &repository.GetAWSAccountByAccountIDParams{
		Realm:     "realm-1",
		AccountID: acc.AccountID,
	})
	cov := decodeAccountCoverage(t, gotAcc.Coverage)
	if cov.Verdict != VerdictReady {
		t.Fatalf("verdict = %q, want ready", cov.Verdict)
	}
	var found bool
	for _, r := range cov.Regions {
		if r.Region == "us-west-2" {
			found = true
			if r.Status != StatusDeniedBySCP {
				t.Fatalf("us-west-2 status = %q, want denied_by_scp", r.Status)
			}
		}
	}
	if !found {
		t.Fatalf("us-west-2 missing from regions")
	}
}

func TestRunConnection_PermissionRegionFallsBack(t *testing.T) {
	st := newFakeStore()
	conn, _ := mustCreateConnAndAccount(t, st, "realm-1", "single", "111111111111")
	sess := newFakeSession()
	sess.regions = []string{"us-east-1", "eu-west-1"}
	sess.regionErrs["us-east-1"] = testAPIError{code: "AccessDenied", message: "explicit deny in a service control policy"}
	assumer := newFakeAssumer()
	assumer.sessions["111111111111"] = sess

	checker := NewChecker(st, assumer)
	checker.RunConnection(context.Background(), "realm-1", "ext-1", conn, "")

	if len(sess.permRegionsProbed) == 0 {
		t.Fatalf("expected permissions to be probed")
	}
	for _, r := range sess.permRegionsProbed {
		if r != "eu-west-1" {
			t.Fatalf("permission probed in %q, want eu-west-1", r)
		}
	}
}

func TestRunConnection_OrgSyncPaginatesAndSkipsSuspended(t *testing.T) {
	st := newFakeStore()
	conn, _ := mustCreateConnAndAccount(t, st, "realm-1", "organization", "999999999999")

	// Pre-seed a stale account that is no longer in the org.
	if err := st.UpsertAWSAccount(context.Background(), &repository.UpsertAWSAccountParams{
		Realm:        "realm-1",
		ConnectionID: conn.ID,
		AccountID:    "000000000000",
	}); err != nil {
		t.Fatalf("seed stale account: %v", err)
	}

	orgAccounts := make([]OrgAccount, 0, 25)
	for i := 1; i <= 25; i++ {
		status := "ACTIVE"
		if i == 13 {
			status = "SUSPENDED"
		}
		orgAccounts = append(orgAccounts, OrgAccount{
			AccountID: fmt.Sprintf("1000000000%02d", i),
			Name:      fmt.Sprintf("Account %d", i),
			Status:    status,
		})
	}
	rootSess := newFakeSession()
	rootSess.orgAccounts = orgAccounts
	assumer := newFakeAssumer()
	assumer.sessions["999999999999"] = rootSess

	checker := NewChecker(st, assumer)
	checker.RunConnection(context.Background(), "realm-1", "ext-1", conn, "")

	accounts, _ := st.ListAWSAccountsByConnection(context.Background(), conn.ID)
	if len(accounts) != 25 {
		t.Fatalf("accounts len = %d, want 25", len(accounts))
	}
	if _, err := st.GetAWSAccountByAccountID(context.Background(), &repository.GetAWSAccountByAccountIDParams{
		Realm:     "realm-1",
		AccountID: "000000000000",
	}); err == nil {
		t.Fatalf("expected stale account 000000000000 to be deleted")
	}

	suspAcc, err := st.GetAWSAccountByAccountID(context.Background(), &repository.GetAWSAccountByAccountIDParams{
		Realm:     "realm-1",
		AccountID: "100000000013",
	})
	if err != nil {
		t.Fatalf("GetAWSAccountByAccountID suspended: %v", err)
	}
	cov := decodeAccountCoverage(t, suspAcc.Coverage)
	if cov.Verdict != VerdictSuspended {
		t.Fatalf("suspended verdict = %q, want suspended", cov.Verdict)
	}
	if cov.Role.Status != StatusUnknown {
		t.Fatalf("suspended role status = %q, want unknown", cov.Role.Status)
	}
	if slices.Contains(assumer.assumed, "100000000013") {
		t.Fatalf("suspended account should never be assumed")
	}
}

func TestRunConnection_OrgSkipsAccountOwnedBySingle(t *testing.T) {
	st := newFakeStore()
	singleConn, singleAcc := mustCreateConnAndAccount(t, st, "realm-1", "single", "222222222222")
	orgConn, _ := mustCreateConnAndAccount(t, st, "realm-1", "organization", "999999999999")

	rootSess := newFakeSession()
	rootSess.orgAccounts = []OrgAccount{
		{AccountID: "999999999999", Name: "Root", Status: "ACTIVE"},
		{AccountID: "222222222222", Name: "OwnedSingle", Status: "ACTIVE"},
	}
	assumer := newFakeAssumer()
	assumer.sessions["999999999999"] = rootSess

	checker := NewChecker(st, assumer)
	checker.RunConnection(context.Background(), "realm-1", "ext-1", orgConn, "")

	gotSingle, _ := st.GetAWSAccountByAccountID(context.Background(), &repository.GetAWSAccountByAccountIDParams{
		Realm:     "realm-1",
		AccountID: singleAcc.AccountID,
	})
	if gotSingle.ConnectionID != singleConn.ID {
		t.Fatalf("single account connection_id changed to %s, want %s", gotSingle.ConnectionID, singleConn.ID)
	}
	if gotSingle.CheckStatus != "pending" {
		t.Fatalf("single account check_status = %q, want pending (untouched)", gotSingle.CheckStatus)
	}
}

func TestRunConnection_OnlyAccount(t *testing.T) {
	st := newFakeStore()
	conn, _ := mustCreateConnAndAccount(t, st, "realm-1", "organization", "999999999999")
	_ = st.UpsertAWSAccount(context.Background(), &repository.UpsertAWSAccountParams{
		Realm:        "realm-1",
		ConnectionID: conn.ID,
		AccountID:    "333333333333",
	})

	rootSess := newFakeSession()
	rootSess.orgAccounts = []OrgAccount{
		{AccountID: "999999999999", Name: "Root", Status: "ACTIVE"},
		{AccountID: "333333333333", Name: "Target", Status: "ACTIVE"},
	}
	assumer := newFakeAssumer()
	assumer.sessions["999999999999"] = rootSess

	checker := NewChecker(st, assumer)
	checker.RunConnection(context.Background(), "realm-1", "ext-1", conn, "333333333333")

	rootAcc, _ := st.GetAWSAccountByAccountID(context.Background(), &repository.GetAWSAccountByAccountIDParams{
		Realm:     "realm-1",
		AccountID: "999999999999",
	})
	if rootAcc.CheckStatus != "pending" {
		t.Fatalf("root account check_status = %q, want pending (untouched)", rootAcc.CheckStatus)
	}
	targetAcc, _ := st.GetAWSAccountByAccountID(context.Background(), &repository.GetAWSAccountByAccountIDParams{
		Realm:     "realm-1",
		AccountID: "333333333333",
	})
	if targetAcc.CheckStatus != "done" {
		t.Fatalf("target account check_status = %q, want done", targetAcc.CheckStatus)
	}
}

func TestRunConnection_CostServicesNotEnrolled(t *testing.T) {
	st := newFakeStore()
	conn, acc := mustCreateConnAndAccount(t, st, "realm-1", "single", "111111111111")
	sess := newFakeSession()
	sess.costEnrolled["compute_optimizer"] = false
	assumer := newFakeAssumer()
	assumer.sessions["111111111111"] = sess

	checker := NewChecker(st, assumer)
	checker.RunConnection(context.Background(), "realm-1", "ext-1", conn, "")

	gotAcc, _ := st.GetAWSAccountByAccountID(context.Background(), &repository.GetAWSAccountByAccountIDParams{
		Realm:     "realm-1",
		AccountID: acc.AccountID,
	})
	cov := decodeAccountCoverage(t, gotAcc.Coverage)
	if cov.Verdict != VerdictReady {
		t.Fatalf("account verdict = %q, want ready (unaffected by cost service)", cov.Verdict)
	}

	gotConn, _ := st.GetAWSConnection(context.Background(), &repository.GetAWSConnectionParams{Realm: "realm-1", ID: conn.ID})
	connCov := decodeConnCoverage(t, gotConn.Coverage)
	var found bool
	for _, cs := range connCov.CostServices {
		if cs.Key == "compute_optimizer" {
			found = true
			if cs.Status != StatusNotEnrolled {
				t.Fatalf("compute_optimizer status = %q, want not_enrolled", cs.Status)
			}
		}
	}
	if !found {
		t.Fatalf("compute_optimizer missing from cost_services")
	}
}

func TestRunConnection_OrgRootAssumeFails(t *testing.T) {
	st := newFakeStore()
	conn, acc := mustCreateConnAndAccount(t, st, "realm-1", "organization", "999999999999")
	assumer := newFakeAssumer()
	assumer.errs["999999999999"] = testAPIError{code: "AccessDenied", message: "not authorized"}

	checker := NewChecker(st, assumer)
	checker.RunConnection(context.Background(), "realm-1", "ext-1", conn, "")

	gotAcc, _ := st.GetAWSAccountByAccountID(context.Background(), &repository.GetAWSAccountByAccountIDParams{
		Realm:     "realm-1",
		AccountID: acc.AccountID,
	})
	if gotAcc.CheckStatus != "failed" {
		t.Fatalf("check_status = %q, want failed", gotAcc.CheckStatus)
	}
	cov := decodeAccountCoverage(t, gotAcc.Coverage)
	if cov.Verdict != VerdictNotConnected {
		t.Fatalf("verdict = %q, want not_connected", cov.Verdict)
	}
	if !slices.Contains(st.releasedCalls, conn.ID) {
		t.Fatalf("expected ReleaseAWSConnection to be called")
	}
}
