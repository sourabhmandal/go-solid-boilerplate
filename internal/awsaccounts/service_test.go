package awsaccounts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"go-backend-template/internal/config"
	"go-backend-template/internal/repository"
)

type fakeRunnerCall struct {
	realm         string
	externalID    string
	connectionID  uuid.UUID
	onlyAccountID string
}

type fakeRunner struct {
	calls []fakeRunnerCall
}

func (r *fakeRunner) RunConnection(_ context.Context, realm, externalID string, conn *repository.AwsConnection, onlyAccountID string) {
	r.calls = append(r.calls, fakeRunnerCall{
		realm:         realm,
		externalID:    externalID,
		connectionID:  conn.ID,
		onlyAccountID: onlyAccountID,
	})
}

func newTestService(store Store, runner ConnectionRunner) *Service {
	svc := NewService(store, runner, config.AWSOnboardingConfig{
		ScannerPrincipalARN: "arn:aws:iam::111122223333:role/KumoLensScanner",
		TemplateURL:         "https://s3.amazonaws.com/kumolens-cfn/kumolens-readonly-role.yaml",
	})
	svc.newExternalID = func() (string, error) {
		return "0123456789abcdef0123456789abcdef01234567", nil
	}
	svc.runAsync = func(fn func()) {
		fn()
	}
	return svc
}

func TestGetOnboarding_StableExternalIDAndURLs(t *testing.T) {
	store := newFakeStore()
	runner := &fakeRunner{}
	svc := newTestService(store, runner)

	first, appErr := svc.GetOnboarding(context.Background(), "acme")
	if appErr != nil {
		t.Fatalf("unexpected error on first call: %v", appErr)
	}

	// Change generator to prove second call returns persisted external ID.
	svc.newExternalID = func() (string, error) {
		return "ffffffffffffffffffffffffffffffffffffffff", nil
	}
	second, appErr := svc.GetOnboarding(context.Background(), "acme")
	if appErr != nil {
		t.Fatalf("unexpected error on second call: %v", appErr)
	}

	if first.ExternalID != second.ExternalID {
		t.Fatalf("expected stable external ID %q, got %q", first.ExternalID, second.ExternalID)
	}
	if first.RoleName != "KumoLensReadOnly" {
		t.Fatalf("expected RoleName KumoLensReadOnly, got %q", first.RoleName)
	}

	expectedQuickCreate := "https://console.aws.amazon.com/cloudformation/home?region=us-east-1#/stacks/quickcreate?templateURL=" +
		url.QueryEscape("https://s3.amazonaws.com/kumolens-cfn/kumolens-readonly-role.yaml") +
		"&stackName=KumoLensReadOnly&param_ExternalId=" + first.ExternalID
	if first.QuickCreateURL != expectedQuickCreate {
		t.Fatalf("expected QuickCreateURL %q, got %q", expectedQuickCreate, first.QuickCreateURL)
	}

	if len(first.StackSetCommands) != 2 {
		t.Fatalf("expected 2 stack_set_commands, got %d", len(first.StackSetCommands))
	}
	if !strings.Contains(first.StackSetCommands[0], first.ExternalID) {
		t.Fatalf("expected first stack-set command to contain external ID %q, got %q", first.ExternalID, first.StackSetCommands[0])
	}
	if !strings.Contains(first.StackSetCommands[1], "<root-ou-id>") {
		t.Fatalf("expected second stack-set command to contain <root-ou-id>, got %q", first.StackSetCommands[1])
	}
}

func TestCreateConnection_NormalizesAndValidatesAccountID(t *testing.T) {
	store := newFakeStore()
	runner := &fakeRunner{}
	svc := newTestService(store, runner)

	conn, appErr := svc.CreateConnection(context.Background(), "acme", CreateConnectionRequestDTO{
		Kind:          "single",
		RootAccountID: " 1234-5678-9012 ",
	})
	if appErr != nil {
		t.Fatalf("unexpected error: %v", appErr)
	}
	if conn.RootAccountID != "123456789012" {
		t.Fatalf("expected normalized account ID 123456789012, got %q", conn.RootAccountID)
	}

	invalidIDs := []string{"12345678901", "1234567890123", "12345678901a", ""}
	for _, id := range invalidIDs {
		_, err := svc.CreateConnection(context.Background(), "acme", CreateConnectionRequestDTO{
			Kind:          "single",
			RootAccountID: id,
		})
		if err == nil || err.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 validation error for %q, got %v", id, err)
		}
	}

	orgConn, appErr := svc.CreateConnection(context.Background(), "acme", CreateConnectionRequestDTO{
		Kind:          "Organization",
		RootAccountID: "222233334444",
	})
	if appErr != nil {
		t.Fatalf("expected Organization kind to be accepted, got %v", appErr)
	}
	if orgConn.Kind != "organization" {
		t.Fatalf("expected normalized kind organization, got %q", orgConn.Kind)
	}

	_, err := svc.CreateConnection(context.Background(), "acme", CreateConnectionRequestDTO{
		Kind:          "payer",
		RootAccountID: "333344445555",
	})
	if err == nil || err.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 validation error for invalid kind, got %v", err)
	}
}

func TestCreateConnection_ConflictWhenAccountTaken(t *testing.T) {
	store := newFakeStore()
	runner := &fakeRunner{}
	svc := newTestService(store, runner)

	_, appErr := svc.CreateConnection(context.Background(), "acme", CreateConnectionRequestDTO{
		Kind:          "single",
		RootAccountID: "123456789012",
	})
	if appErr != nil {
		t.Fatalf("unexpected error: %v", appErr)
	}

	_, err := svc.CreateConnection(context.Background(), "acme", CreateConnectionRequestDTO{
		Kind:          "single",
		RootAccountID: "123456789012",
	})
	if err == nil || err.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 conflict for duplicate single account, got %v", err)
	}

	_, err = svc.CreateConnection(context.Background(), "acme", CreateConnectionRequestDTO{
		Kind:          "organization",
		RootAccountID: "123456789012",
	})
	if err == nil || err.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 conflict for organization with taken root account, got %v", err)
	}
}

func TestCreateConnection_SingleCreatesAccountAndRuns(t *testing.T) {
	store := newFakeStore()
	runner := &fakeRunner{}
	svc := newTestService(store, runner)

	conn, appErr := svc.CreateConnection(context.Background(), "acme", CreateConnectionRequestDTO{
		Kind:          "single",
		RootAccountID: "123456789012",
	})
	if appErr != nil {
		t.Fatalf("unexpected error: %v", appErr)
	}

	accs, err := store.ListAWSAccountsByConnection(context.Background(), conn.ID)
	if err != nil {
		t.Fatalf("unexpected store error: %v", err)
	}
	if len(accs) != 1 || accs[0].AccountID != "123456789012" {
		t.Fatalf("expected 1 account row for 123456789012, got %+v", accs)
	}

	if len(runner.calls) != 1 {
		t.Fatalf("expected 1 runner call, got %d", len(runner.calls))
	}
	if runner.calls[0].onlyAccountID != "" {
		t.Fatalf("expected empty account filter, got %q", runner.calls[0].onlyAccountID)
	}
	if runner.calls[0].connectionID != conn.ID {
		t.Fatalf("expected runner call for connection %s, got %s", conn.ID, runner.calls[0].connectionID)
	}
}

func TestRecheck_ConflictWhenClaimed(t *testing.T) {
	store := newFakeStore()
	runner := &fakeRunner{}
	svc := newTestService(store, runner)

	conn, appErr := svc.CreateConnection(context.Background(), "acme", CreateConnectionRequestDTO{
		Kind:          "single",
		RootAccountID: "123456789012",
	})
	if appErr != nil {
		t.Fatalf("unexpected error: %v", appErr)
	}
	runner.calls = nil

	// Mark connection as actively claimed.
	store.mu.Lock()
	store.connections[conn.ID].CheckStartedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	store.mu.Unlock()

	err := svc.Recheck(context.Background(), "acme", RecheckRequestDTO{})
	if err == nil || err.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 conflict when already claimed, got %v", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("expected runner not to be called, got %d calls", len(runner.calls))
	}
}

func TestRecheck_AccountFromOtherRealmNotFound(t *testing.T) {
	store := newFakeStore()
	runner := &fakeRunner{}
	svc := newTestService(store, runner)

	_, appErr := svc.CreateConnection(context.Background(), "b", CreateConnectionRequestDTO{
		Kind:          "single",
		RootAccountID: "123456789012",
	})
	if appErr != nil {
		t.Fatalf("unexpected error: %v", appErr)
	}

	err := svc.Recheck(context.Background(), "a", RecheckRequestDTO{AccountID: "123456789012"})
	if err == nil || err.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 not found for account in other realm, got %v", err)
	}
}

func TestRecheck_AllConnections(t *testing.T) {
	store := newFakeStore()
	runner := &fakeRunner{}
	svc := newTestService(store, runner)

	conn1, appErr := svc.CreateConnection(context.Background(), "acme", CreateConnectionRequestDTO{
		Kind:          "single",
		RootAccountID: "111111111111",
	})
	if appErr != nil {
		t.Fatalf("unexpected error: %v", appErr)
	}
	conn2, appErr := svc.CreateConnection(context.Background(), "acme", CreateConnectionRequestDTO{
		Kind:          "single",
		RootAccountID: "222222222222",
	})
	if appErr != nil {
		t.Fatalf("unexpected error: %v", appErr)
	}
	_ = store.ReleaseAWSConnection(context.Background(), conn1.ID, store.connections[conn1.ID].CheckStartedAt)
	_ = store.ReleaseAWSConnection(context.Background(), conn2.ID, store.connections[conn2.ID].CheckStartedAt)
	runner.calls = nil

	if err := svc.Recheck(context.Background(), "acme", RecheckRequestDTO{}); err != nil {
		t.Fatalf("unexpected recheck error: %v", err)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("expected 2 runner calls, got %d", len(runner.calls))
	}
}

func TestDeleteConnection_OtherRealmNotFound(t *testing.T) {
	store := newFakeStore()
	runner := &fakeRunner{}
	svc := newTestService(store, runner)

	conn, appErr := svc.CreateConnection(context.Background(), "b", CreateConnectionRequestDTO{
		Kind:          "single",
		RootAccountID: "123456789012",
	})
	if appErr != nil {
		t.Fatalf("unexpected error: %v", appErr)
	}

	err := svc.DeleteConnection(context.Background(), "a", conn.ID)
	if err == nil || err.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 not found when deleting other realm connection, got %v", err)
	}

	store.mu.Lock()
	_, stillExists := store.connections[conn.ID]
	store.mu.Unlock()
	if !stillExists {
		t.Fatalf("expected connection %s to still exist", conn.ID)
	}
}

func TestListAccounts_InterruptedAndChecking(t *testing.T) {
	store := newFakeStore()
	runner := &fakeRunner{}
	svc := newTestService(store, runner)

	_, _ = store.EnsureAWSWorkspace(context.Background(), &repository.EnsureAWSWorkspaceParams{
		Realm:      "acme",
		ExternalID: "ext-1",
	})

	staleID := uuid.New()
	freshID := uuid.New()
	now := time.Now().UTC()

	covBytes, _ := json.Marshal(AccountCoverage{Verdict: VerdictReady})
	connCovBytes, _ := json.Marshal(ConnectionCoverage{
		CostServices: []PermissionResult{{Key: "ce", Action: "ce:GetCostAndUsage", ProbeResult: ProbeResult{Status: StatusOK}}},
		CheckedAt:    now,
	})

	store.mu.Lock()
	store.connections[staleID] = &repository.AwsConnection{
		ID:             staleID,
		Realm:          "acme",
		Kind:           "single",
		RootAccountID:  "111111111111",
		Coverage:       connCovBytes,
		CheckStartedAt: pgtype.Timestamptz{Time: now.Add(-16 * time.Minute), Valid: true},
		CreatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
	}
	store.connections[freshID] = &repository.AwsConnection{
		ID:             freshID,
		Realm:          "acme",
		Kind:           "single",
		RootAccountID:  "222222222222",
		CheckStartedAt: pgtype.Timestamptz{Time: now.Add(-2 * time.Minute), Valid: true},
		CreatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
	}

	accStale := uuid.New()
	accFresh := uuid.New()
	accCovered := uuid.New()
	store.accounts[accStale] = &repository.AwsAccount{
		ID:           accStale,
		Realm:        "acme",
		ConnectionID: staleID,
		AccountID:    "111111111111",
		CheckStatus:  "checking",
	}
	store.accounts[accFresh] = &repository.AwsAccount{
		ID:           accFresh,
		Realm:        "acme",
		ConnectionID: freshID,
		AccountID:    "222222222222",
		CheckStatus:  "checking",
	}
	store.accounts[accCovered] = &repository.AwsAccount{
		ID:           accCovered,
		Realm:        "acme",
		ConnectionID: staleID,
		AccountID:    "333333333333",
		CheckStatus:  "done",
		Coverage:     covBytes,
	}
	store.mu.Unlock()

	resp, appErr := svc.ListAccounts(context.Background(), "acme")
	if appErr != nil {
		t.Fatalf("unexpected error: %v", appErr)
	}

	byAccID := make(map[string]AccountDTO, len(resp.Accounts))
	for _, a := range resp.Accounts {
		byAccID[a.AccountID] = a
	}

	if got := byAccID["111111111111"]; got.Verdict != VerdictUnknown || !got.Interrupted {
		t.Fatalf("expected stale checking account to have verdict=unknown interrupted=true, got verdict=%q interrupted=%v", got.Verdict, got.Interrupted)
	}
	if got := byAccID["222222222222"]; got.Verdict != VerdictChecking || got.Interrupted {
		t.Fatalf("expected fresh checking account to have verdict=checking interrupted=false, got verdict=%q interrupted=%v", got.Verdict, got.Interrupted)
	}
	if got := byAccID["333333333333"]; got.Verdict != VerdictReady || got.Interrupted {
		t.Fatalf("expected covered account to have verdict=ready interrupted=false, got verdict=%q interrupted=%v", got.Verdict, got.Interrupted)
	}

	var foundStaleConn bool
	for _, c := range resp.Connections {
		if c.ID == staleID {
			foundStaleConn = true
			if len(c.CostServices) != 1 || c.CostServices[0].Key != "ce" || c.CostServices[0].Status != StatusOK {
				t.Fatalf("expected cost_services [{ce ok}], got %+v", c.CostServices)
			}
		}
	}
	if !foundStaleConn {
		t.Fatalf("expected stale connection %s in response", staleID)
	}
}

func TestRecheck_SingleAccountForwarded(t *testing.T) {
	store := newFakeStore()
	runner := &fakeRunner{}
	svc := newTestService(store, runner)

	conn, appErr := svc.CreateConnection(context.Background(), "acme", CreateConnectionRequestDTO{
		Kind:          "single",
		RootAccountID: "123456789012",
	})
	if appErr != nil {
		t.Fatalf("unexpected error: %v", appErr)
	}
	_ = store.ReleaseAWSConnection(context.Background(), conn.ID, store.connections[conn.ID].CheckStartedAt)
	runner.calls = nil

	if err := svc.Recheck(context.Background(), "acme", RecheckRequestDTO{AccountID: "1234-5678-9012"}); err != nil {
		t.Fatalf("unexpected recheck error: %v", err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("expected 1 runner call, got %d", len(runner.calls))
	}
	if runner.calls[0].onlyAccountID != "123456789012" {
		t.Fatalf("expected onlyAccountID 123456789012, got %q", runner.calls[0].onlyAccountID)
	}
}

func TestRecheck_NoConnectionsNotFound(t *testing.T) {
	store := newFakeStore()
	runner := &fakeRunner{}
	svc := newTestService(store, runner)

	err := svc.Recheck(context.Background(), "acme", RecheckRequestDTO{})
	if err == nil || err.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 not found when no connections exist, got %v", err)
	}
}
