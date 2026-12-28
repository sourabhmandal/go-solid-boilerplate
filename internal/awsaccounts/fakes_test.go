package awsaccounts

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-backend-template/internal/repository"
)

type fakeStore struct {
	mu          sync.Mutex
	workspaces  map[string]*repository.AwsWorkspace
	connections map[uuid.UUID]*repository.AwsConnection
	accounts    map[uuid.UUID]*repository.AwsAccount

	claimedCalls  int
	releasedCalls []uuid.UUID
	syncCalls     int
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		workspaces:  make(map[string]*repository.AwsWorkspace),
		connections: make(map[uuid.UUID]*repository.AwsConnection),
		accounts:    make(map[uuid.UUID]*repository.AwsAccount),
	}
}

func (s *fakeStore) EnsureAWSWorkspace(_ context.Context, arg *repository.EnsureAWSWorkspaceParams) (*repository.EnsureAWSWorkspaceRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ws, ok := s.workspaces[arg.Realm]; ok {
		return &repository.EnsureAWSWorkspaceRow{Realm: ws.Realm, ExternalID: ws.ExternalID}, nil
	}
	now := pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	s.workspaces[arg.Realm] = &repository.AwsWorkspace{
		Realm:      arg.Realm,
		ExternalID: arg.ExternalID,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	return &repository.EnsureAWSWorkspaceRow{Realm: arg.Realm, ExternalID: arg.ExternalID}, nil
}

func (s *fakeStore) GetAWSWorkspace(_ context.Context, realm string) (*repository.AwsWorkspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ws, ok := s.workspaces[realm]
	if !ok {
		return nil, pgx.ErrNoRows
	}
	cp := *ws
	return &cp, nil
}

func (s *fakeStore) IsAWSAccountIDTaken(_ context.Context, arg *repository.IsAWSAccountIDTakenParams) (*bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	taken := false
	for _, a := range s.accounts {
		if a.Realm == arg.Realm && a.AccountID == arg.AccountID {
			taken = true
			break
		}
	}
	if !taken {
		for _, c := range s.connections {
			if c.Realm == arg.Realm && c.RootAccountID == arg.AccountID {
				taken = true
				break
			}
		}
	}
	return &taken, nil
}

func (s *fakeStore) CreateSingleConnection(ctx context.Context, realm string, rootAccountID string) (*repository.AwsConnection, error) {
	s.mu.Lock()
	for _, a := range s.accounts {
		if a.Realm == realm && a.AccountID == rootAccountID {
			s.mu.Unlock()
			return nil, ErrAccountTaken
		}
	}
	s.mu.Unlock()

	conn, err := s.CreateAWSConnection(ctx, &repository.CreateAWSConnectionParams{
		Realm:         realm,
		Kind:          "single",
		RootAccountID: rootAccountID,
	})
	if err != nil {
		return nil, err
	}
	if err := s.UpsertAWSAccount(ctx, &repository.UpsertAWSAccountParams{
		Realm:        realm,
		ConnectionID: conn.ID,
		AccountID:    rootAccountID,
	}); err != nil {
		return nil, err
	}
	return conn, nil
}

func (s *fakeStore) CreateAWSConnection(_ context.Context, arg *repository.CreateAWSConnectionParams) (*repository.AwsConnection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	c := &repository.AwsConnection{
		ID:            uuid.New(),
		Realm:         arg.Realm,
		Kind:          arg.Kind,
		RootAccountID: arg.RootAccountID,
		Coverage:      []byte("{}"),
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	s.connections[c.ID] = c
	cp := *c
	return &cp, nil
}

func (s *fakeStore) GetAWSConnection(_ context.Context, arg *repository.GetAWSConnectionParams) (*repository.AwsConnection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.connections[arg.ID]
	if !ok || c.Realm != arg.Realm {
		return nil, pgx.ErrNoRows
	}
	cp := *c
	return &cp, nil
}

func (s *fakeStore) ListAWSConnections(_ context.Context, realm string) ([]*repository.AwsConnection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*repository.AwsConnection
	for _, c := range s.connections {
		if c.Realm == realm {
			cp := *c
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (s *fakeStore) ListAWSAccounts(_ context.Context, realm string) ([]*repository.AwsAccount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*repository.AwsAccount
	for _, a := range s.accounts {
		if a.Realm == realm {
			cp := *a
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (s *fakeStore) ListAWSAccountsByConnection(_ context.Context, connectionID uuid.UUID) ([]*repository.AwsAccount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*repository.AwsAccount
	for _, a := range s.accounts {
		if a.ConnectionID == connectionID {
			cp := *a
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (s *fakeStore) GetAWSAccountByAccountID(_ context.Context, arg *repository.GetAWSAccountByAccountIDParams) (*repository.AwsAccount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.accounts {
		if a.Realm == arg.Realm && a.AccountID == arg.AccountID {
			cp := *a
			return &cp, nil
		}
	}
	return nil, pgx.ErrNoRows
}

func (s *fakeStore) UpsertAWSAccount(_ context.Context, arg *repository.UpsertAWSAccountParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.upsertLocked(arg)
	return nil
}

func (s *fakeStore) upsertLocked(arg *repository.UpsertAWSAccountParams) {
	for _, a := range s.accounts {
		if a.Realm == arg.Realm && a.AccountID == arg.AccountID {
			// Skip update if owned by another connection (matches SQL WHERE aws_accounts.connection_id = EXCLUDED.connection_id).
			if a.ConnectionID != arg.ConnectionID {
				return
			}
			a.AccountName = arg.AccountName
			a.OrgStatus = arg.OrgStatus
			a.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
			return
		}
	}
	now := pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	id := uuid.New()
	s.accounts[id] = &repository.AwsAccount{
		ID:           id,
		Realm:        arg.Realm,
		ConnectionID: arg.ConnectionID,
		AccountID:    arg.AccountID,
		AccountName:  arg.AccountName,
		OrgStatus:    arg.OrgStatus,
		CheckStatus:  "pending",
		Coverage:     []byte("{}"),
		CreatedAt:    now,
		UpdatedAt:    now,
	}
}

func (s *fakeStore) DeleteAWSAccountsNotListed(_ context.Context, arg *repository.DeleteAWSAccountsNotListedParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleteNotListedLocked(arg.ConnectionID, arg.AccountIds)
	return nil
}

func (s *fakeStore) deleteNotListedLocked(connectionID uuid.UUID, accountIDs []string) {
	keep := make(map[string]struct{}, len(accountIDs))
	for _, id := range accountIDs {
		keep[id] = struct{}{}
	}
	for id, a := range s.accounts {
		if a.ConnectionID == connectionID {
			if _, ok := keep[a.AccountID]; !ok {
				delete(s.accounts, id)
			}
		}
	}
}

func (s *fakeStore) SyncOrgAccounts(_ context.Context, realm string, connectionID uuid.UUID, accounts []OrgAccount) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncCalls++
	ids := make([]string, 0, len(accounts))
	for _, acc := range accounts {
		name := acc.Name
		status := acc.Status
		s.upsertLocked(&repository.UpsertAWSAccountParams{
			Realm:        realm,
			ConnectionID: connectionID,
			AccountID:    acc.AccountID,
			AccountName:  &name,
			OrgStatus:    &status,
		})
		ids = append(ids, acc.AccountID)
	}
	s.deleteNotListedLocked(connectionID, ids)
	return nil
}

func (s *fakeStore) ClaimAWSConnections(_ context.Context, arg *repository.ClaimAWSConnectionsParams) ([]*repository.ClaimAWSConnectionsRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claimedCalls++
	now := time.Now().UTC()
	staleCutoff := now.Add(-15 * time.Minute)
	var claimed []*repository.ClaimAWSConnectionsRow
	for _, id := range arg.ConnectionIds {
		c, ok := s.connections[id]
		if !ok || c.Realm != arg.Realm {
			continue
		}
		if !c.CheckStartedAt.Valid || c.CheckStartedAt.Time.Before(staleCutoff) {
			c.CheckStartedAt = pgtype.Timestamptz{Time: now, Valid: true}
			claimed = append(claimed, &repository.ClaimAWSConnectionsRow{
				ID:             id,
				CheckStartedAt: c.CheckStartedAt,
			})
		}
	}
	return claimed, nil
}

func (s *fakeStore) ReleaseAWSConnection(_ context.Context, id uuid.UUID, checkStartedAt pgtype.Timestamptz) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.releasedCalls = append(s.releasedCalls, id)
	if c, ok := s.connections[id]; ok {
		if c.CheckStartedAt.Valid == checkStartedAt.Valid && (!c.CheckStartedAt.Valid || c.CheckStartedAt.Time.Equal(checkStartedAt.Time)) {
			c.CheckStartedAt = pgtype.Timestamptz{}
			c.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
		}
	}
	return nil
}

func (s *fakeStore) MarkAWSAccountsChecking(_ context.Context, arg *repository.MarkAWSAccountsCheckingParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.accounts {
		if a.ConnectionID == arg.ConnectionID && (arg.AccountID == "" || a.AccountID == arg.AccountID) {
			a.CheckStatus = "checking"
			a.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
		}
	}
	return nil
}

func (s *fakeStore) SaveAWSAccountResult(_ context.Context, arg *repository.SaveAWSAccountResultParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[arg.ID]
	if !ok {
		return fmt.Errorf("account %s not found", arg.ID)
	}
	now := pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	a.CheckStatus = arg.CheckStatus
	a.Coverage = append([]byte(nil), arg.Coverage...)
	a.LastCheckedAt = now
	a.UpdatedAt = now
	return nil
}

func (s *fakeStore) SaveAWSConnectionCoverage(_ context.Context, arg *repository.SaveAWSConnectionCoverageParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.connections[arg.ID]
	if !ok {
		return fmt.Errorf("connection %s not found", arg.ID)
	}
	c.Coverage = append([]byte(nil), arg.Coverage...)
	c.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	return nil
}

func (s *fakeStore) DeleteAWSConnection(_ context.Context, arg *repository.DeleteAWSConnectionParams) (uuid.UUID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.connections[arg.ID]
	if !ok || c.Realm != arg.Realm {
		return uuid.Nil, pgx.ErrNoRows
	}
	delete(s.connections, arg.ID)
	for id, a := range s.accounts {
		if a.ConnectionID == arg.ID {
			delete(s.accounts, id)
		}
	}
	return arg.ID, nil
}

type fakeAssumer struct {
	mu       sync.Mutex
	sessions map[string]*fakeSession
	errs     map[string]error
	assumed  []string
}

func newFakeAssumer() *fakeAssumer {
	return &fakeAssumer{
		sessions: make(map[string]*fakeSession),
		errs:     make(map[string]error),
	}
}

func (a *fakeAssumer) Assume(_ context.Context, accountID, _, _ string) (AccountSession, error) {
	a.mu.Lock()
	a.assumed = append(a.assumed, accountID)
	err := a.errs[accountID]
	sess := a.sessions[accountID]
	a.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return newFakeSession(), nil
	}
	return sess, nil
}

type fakeSession struct {
	mu                 sync.Mutex
	regions            []string
	regionsErr         error
	regionErrs         map[string]error
	permErrs           map[string]error
	costErrs           map[string]error
	costEnrolled       map[string]bool
	orgAccounts        []OrgAccount
	orgErr             error
	permRegionsProbed  []string
}

func newFakeSession() *fakeSession {
	return &fakeSession{
		regions:      []string{"us-east-1", "us-west-2"},
		regionErrs:   make(map[string]error),
		permErrs:     make(map[string]error),
		costErrs:     make(map[string]error),
		costEnrolled: map[string]bool{"cost_explorer": true, "compute_optimizer": true, "cost_optimization_hub": true},
	}
}

func (s *fakeSession) EnabledRegions(_ context.Context) ([]string, error) {
	if s.regionsErr != nil {
		return nil, s.regionsErr
	}
	return append([]string(nil), s.regions...), nil
}

func (s *fakeSession) ProbeRegion(_ context.Context, region string) error {
	return s.regionErrs[region]
}

func (s *fakeSession) ProbePermission(_ context.Context, region string, check PermissionCheck) error {
	s.mu.Lock()
	s.permRegionsProbed = append(s.permRegionsProbed, region)
	s.mu.Unlock()
	return s.permErrs[check.Key]
}

func (s *fakeSession) ProbeCostService(_ context.Context, check PermissionCheck) (bool, error) {
	if err := s.costErrs[check.Key]; err != nil {
		return false, err
	}
	enrolled, ok := s.costEnrolled[check.Key]
	if !ok {
		return true, nil
	}
	return enrolled, nil
}

func (s *fakeSession) ListOrgAccounts(_ context.Context) ([]OrgAccount, error) {
	if s.orgErr != nil {
		return nil, s.orgErr
	}
	return append([]OrgAccount(nil), s.orgAccounts...), nil
}
