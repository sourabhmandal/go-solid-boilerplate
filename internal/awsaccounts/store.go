package awsaccounts

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-backend-template/internal/repository"
)

// ErrAccountTaken is returned when an AWS account ID is already connected to another connection in the realm.
var ErrAccountTaken = errors.New("aws account already connected")

// Store defines the persistence operations required by the AWS onboarding package.
type Store interface {
	EnsureAWSWorkspace(ctx context.Context, arg *repository.EnsureAWSWorkspaceParams) (*repository.EnsureAWSWorkspaceRow, error)
	GetAWSWorkspace(ctx context.Context, realm string) (*repository.AwsWorkspace, error)
	IsAWSAccountIDTaken(ctx context.Context, arg *repository.IsAWSAccountIDTakenParams) (*bool, error)
	CreateAWSConnection(ctx context.Context, arg *repository.CreateAWSConnectionParams) (*repository.AwsConnection, error)
	CreateSingleConnection(ctx context.Context, realm string, rootAccountID string) (*repository.AwsConnection, error)
	GetAWSConnection(ctx context.Context, arg *repository.GetAWSConnectionParams) (*repository.AwsConnection, error)
	ListAWSConnections(ctx context.Context, realm string) ([]*repository.AwsConnection, error)
	ListAWSAccounts(ctx context.Context, realm string) ([]*repository.AwsAccount, error)
	ListAWSAccountsByConnection(ctx context.Context, connectionID uuid.UUID) ([]*repository.AwsAccount, error)
	GetAWSAccountByAccountID(ctx context.Context, arg *repository.GetAWSAccountByAccountIDParams) (*repository.AwsAccount, error)
	UpsertAWSAccount(ctx context.Context, arg *repository.UpsertAWSAccountParams) error
	DeleteAWSAccountsNotListed(ctx context.Context, arg *repository.DeleteAWSAccountsNotListedParams) error
	ClaimAWSConnections(ctx context.Context, arg *repository.ClaimAWSConnectionsParams) ([]*repository.ClaimAWSConnectionsRow, error)
	ReleaseAWSConnection(ctx context.Context, id uuid.UUID, checkStartedAt pgtype.Timestamptz) error
	MarkAWSAccountsChecking(ctx context.Context, arg *repository.MarkAWSAccountsCheckingParams) error
	SaveAWSAccountResult(ctx context.Context, arg *repository.SaveAWSAccountResultParams) error
	SaveAWSConnectionCoverage(ctx context.Context, arg *repository.SaveAWSConnectionCoverageParams) error
	DeleteAWSConnection(ctx context.Context, arg *repository.DeleteAWSConnectionParams) (uuid.UUID, error)
	SyncOrgAccounts(ctx context.Context, realm string, connectionID uuid.UUID, accounts []OrgAccount) error
}

type pgStore struct {
	*repository.Queries
	pool *pgxpool.Pool
}

// NewPgStore creates a PostgreSQL-backed Store using the given connection pool.
func NewPgStore(pool *pgxpool.Pool) Store {
	return &pgStore{
		Queries: repository.New(pool),
		pool:    pool,
	}
}

// ReleaseAWSConnection releases the check claim for id only if check_started_at matches the fencing token.
func (s *pgStore) ReleaseAWSConnection(ctx context.Context, id uuid.UUID, checkStartedAt pgtype.Timestamptz) error {
	return s.Queries.ReleaseAWSConnection(ctx, &repository.ReleaseAWSConnectionParams{
		ID:             id,
		CheckStartedAt: checkStartedAt,
	})
}

// CreateSingleConnection atomically creates a single-account connection and its aws_accounts row.
func (s *pgStore) CreateSingleConnection(ctx context.Context, realm string, rootAccountID string) (*repository.AwsConnection, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := s.Queries.WithTx(tx)
	conn, err := qtx.CreateAWSConnection(ctx, &repository.CreateAWSConnectionParams{
		Realm:         realm,
		Kind:          "single",
		RootAccountID: rootAccountID,
	})
	if err != nil {
		return nil, err
	}

	tag, err := tx.Exec(ctx, `
		INSERT INTO aws_accounts (realm, connection_id, account_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (realm, account_id) DO NOTHING
	`, realm, conn.ID, rootAccountID)
	if err != nil {
		return nil, fmt.Errorf("insert single aws account: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrAccountTaken
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit single connection: %w", err)
	}
	return conn, nil
}

// SyncOrgAccounts upserts all discovered organization accounts and removes any stale ones in one transaction.
func (s *pgStore) SyncOrgAccounts(ctx context.Context, realm string, connectionID uuid.UUID, accounts []OrgAccount) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := s.Queries.WithTx(tx)
	accountIDs := make([]string, 0, len(accounts))
	for _, acc := range accounts {
		name := acc.Name
		status := acc.Status
		if err := qtx.UpsertAWSAccount(ctx, &repository.UpsertAWSAccountParams{
			Realm:        realm,
			ConnectionID: connectionID,
			AccountID:    acc.AccountID,
			AccountName:  &name,
			OrgStatus:    &status,
		}); err != nil {
			return fmt.Errorf("upsert aws account %s: %w", acc.AccountID, err)
		}
		accountIDs = append(accountIDs, acc.AccountID)
	}

	if err := qtx.DeleteAWSAccountsNotListed(ctx, &repository.DeleteAWSAccountsNotListedParams{
		ConnectionID: connectionID,
		AccountIds:   accountIDs,
	}); err != nil {
		return fmt.Errorf("delete unlisted aws accounts: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit sync org accounts: %w", err)
	}
	return nil
}
