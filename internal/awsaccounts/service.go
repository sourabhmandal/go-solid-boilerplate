package awsaccounts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"go-backend-template/internal/config"
	"go-backend-template/internal/core"
	"go-backend-template/internal/repository"
)

const (
	claimStaleDuration = 15 * time.Minute
	checkRunTimeout    = 14 * time.Minute
)

var accountIDPattern = regexp.MustCompile(`^[0-9]{12}$`)

// ConnectionRunner executes a background check for a claimed AWS connection.
type ConnectionRunner interface {
	RunConnection(ctx context.Context, realm, externalID string, conn *repository.AwsConnection, onlyAccountID string)
}

// Service implements AWS onboarding, connection management, and coverage listing.
type Service struct {
	store         Store
	runner        ConnectionRunner
	cfg           config.AWSOnboardingConfig
	newExternalID func() (string, error)
	runAsync      func(func())
}

// NewService creates a new AWS onboarding Service.
func NewService(store Store, runner ConnectionRunner, cfg config.AWSOnboardingConfig) *Service {
	return &Service{
		store:         store,
		runner:        runner,
		cfg:           cfg,
		newExternalID: generateExternalID,
		runAsync:      func(fn func()) { go fn() },
	}
}

func generateExternalID() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate external id: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// GetOnboarding ensures the workspace has a stable external ID and returns CloudFormation onboarding details.
func (s *Service) GetOnboarding(ctx context.Context, realm string) (*OnboardingResponseDTO, *core.AppError) {
	ws, appErr := s.ensureWorkspace(ctx, realm)
	if appErr != nil {
		return nil, appErr
	}

	quickCreateURL := fmt.Sprintf(
		"https://console.aws.amazon.com/cloudformation/home?region=us-east-1#/stacks/quickcreate?templateURL=%s&stackName=%s&param_ExternalId=%s",
		url.QueryEscape(s.cfg.TemplateURL),
		roleName,
		ws.ExternalID,
	)

	stackSetCommands := []string{
		fmt.Sprintf(
			"aws cloudformation create-stack-set --stack-set-name %s --template-url %s --parameters ParameterKey=ExternalId,ParameterValue=%s --capabilities CAPABILITY_NAMED_IAM --permission-model SERVICE_MANAGED --auto-deployment Enabled=true,RetainStacksOnAccountRemoval=false",
			roleName,
			s.cfg.TemplateURL,
			ws.ExternalID,
		),
		fmt.Sprintf(
			"aws cloudformation create-stack-instances --stack-set-name %s --deployment-targets OrganizationalUnitIds=<root-ou-id> --regions us-east-1",
			roleName,
		),
	}

	return &OnboardingResponseDTO{
		ExternalID:          ws.ExternalID,
		TemplateURL:         s.cfg.TemplateURL,
		QuickCreateURL:      quickCreateURL,
		ScannerPrincipalARN: s.cfg.ScannerPrincipalARN,
		RoleName:            roleName,
		StackSetCommands:    stackSetCommands,
	}, nil
}

// ListAccounts returns all AWS connections and accounts for the given realm.
func (s *Service) ListAccounts(ctx context.Context, realm string) (*AccountsResponseDTO, *core.AppError) {
	conns, err := s.store.ListAWSConnections(ctx, realm)
	if err != nil {
		slog.Error("failed to list aws connections", "realm", realm, "error", err)
		return nil, core.NewInternalError("Failed to list AWS connections")
	}

	accs, err := s.store.ListAWSAccounts(ctx, realm)
	if err != nil {
		slog.Error("failed to list aws accounts", "realm", realm, "error", err)
		return nil, core.NewInternalError("Failed to list AWS accounts")
	}

	now := time.Now().UTC()
	connChecking := make(map[uuid.UUID]bool, len(conns))
	connDTOs := make([]ConnectionDTO, 0, len(conns))
	for _, c := range conns {
		checking := isConnectionChecking(c.CheckStartedAt, now)
		connChecking[c.ID] = checking
		connDTOs = append(connDTOs, toConnectionDTO(c, checking))
	}

	accDTOs := make([]AccountDTO, 0, len(accs))
	for _, a := range accs {
		accDTOs = append(accDTOs, toAccountDTO(a, connChecking[a.ConnectionID]))
	}

	return &AccountsResponseDTO{
		Connections: connDTOs,
		Accounts:    accDTOs,
	}, nil
}

// CreateConnection validates and creates a new AWS connection, then triggers an initial background check.
func (s *Service) CreateConnection(ctx context.Context, realm string, req CreateConnectionRequestDTO) (*ConnectionDTO, *core.AppError) {
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind != "single" && kind != "organization" {
		return nil, core.NewValidationError("kind must be 'single' or 'organization'")
	}

	rootAccountID, ok := normalizeAccountID(req.RootAccountID)
	if !ok {
		return nil, core.NewValidationError("root_account_id must be a 12-digit AWS account ID")
	}

	ws, appErr := s.ensureWorkspace(ctx, realm)
	if appErr != nil {
		return nil, appErr
	}

	taken, err := s.store.IsAWSAccountIDTaken(ctx, &repository.IsAWSAccountIDTakenParams{
		Realm:     realm,
		AccountID: rootAccountID,
	})
	if err != nil {
		slog.Error("failed to check if aws account id is taken", "realm", realm, "account_id", rootAccountID, "error", err)
		return nil, core.NewInternalError("Failed to check AWS account availability")
	}
	if taken != nil && *taken {
		return nil, core.NewConflictError("AWS account already connected")
	}

	conn, err := s.store.CreateAWSConnection(ctx, &repository.CreateAWSConnectionParams{
		Realm:         realm,
		Kind:          kind,
		RootAccountID: rootAccountID,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return nil, core.NewConflictError("AWS account already connected")
		}
		slog.Error("failed to create aws connection", "realm", realm, "kind", kind, "root_account_id", rootAccountID, "error", err)
		return nil, core.NewInternalError("Failed to create AWS connection")
	}

	if kind == "single" {
		if err := s.store.UpsertAWSAccount(ctx, &repository.UpsertAWSAccountParams{
			Realm:        realm,
			ConnectionID: conn.ID,
			AccountID:    rootAccountID,
		}); err != nil {
			slog.Error("failed to upsert single aws account", "realm", realm, "connection_id", conn.ID, "account_id", rootAccountID, "error", err)
			return nil, core.NewInternalError("Failed to create AWS account record")
		}
	}

	claimedIDs, err := s.store.ClaimAWSConnections(ctx, &repository.ClaimAWSConnectionsParams{
		Realm:         realm,
		ConnectionIds: []uuid.UUID{conn.ID},
	})
	if err != nil {
		slog.Error("failed to claim new aws connection", "realm", realm, "connection_id", conn.ID, "error", err)
		return nil, core.NewInternalError("Failed to start AWS connection check")
	}

	checking := len(claimedIDs) > 0
	if checking {
		s.launchRun(realm, ws.ExternalID, conn, "")
	}

	dto := toConnectionDTO(conn, checking)
	return &dto, nil
}

// Recheck claims one or all connections in the realm and triggers background checks.
func (s *Service) Recheck(ctx context.Context, realm string, req RecheckRequestDTO) *core.AppError {
	var targetConnIDs []uuid.UUID
	var onlyAccountID string

	if strings.TrimSpace(req.AccountID) != "" {
		normalized, ok := normalizeAccountID(req.AccountID)
		if !ok {
			return core.NewValidationError("account_id must be a 12-digit AWS account ID")
		}
		acc, err := s.store.GetAWSAccountByAccountID(ctx, &repository.GetAWSAccountByAccountIDParams{
			Realm:     realm,
			AccountID: normalized,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return core.NewNotFoundError("AWS account not found")
			}
			slog.Error("failed to get aws account for recheck", "realm", realm, "account_id", normalized, "error", err)
			return core.NewInternalError("Failed to look up AWS account")
		}
		targetConnIDs = []uuid.UUID{acc.ConnectionID}
		onlyAccountID = normalized
	}

	conns, err := s.store.ListAWSConnections(ctx, realm)
	if err != nil {
		slog.Error("failed to list aws connections for recheck", "realm", realm, "error", err)
		return core.NewInternalError("Failed to list AWS connections")
	}
	if len(conns) == 0 {
		return core.NewNotFoundError("No AWS connections")
	}

	if len(targetConnIDs) == 0 {
		targetConnIDs = make([]uuid.UUID, 0, len(conns))
		for _, c := range conns {
			targetConnIDs = append(targetConnIDs, c.ID)
		}
	}

	claimedIDs, err := s.store.ClaimAWSConnections(ctx, &repository.ClaimAWSConnectionsParams{
		Realm:         realm,
		ConnectionIds: targetConnIDs,
	})
	if err != nil {
		slog.Error("failed to claim aws connections for recheck", "realm", realm, "error", err)
		return core.NewInternalError("Failed to claim AWS connections")
	}
	if len(claimedIDs) == 0 {
		return core.NewConflictError("A check is already running")
	}

	ws, err := s.store.GetAWSWorkspace(ctx, realm)
	if err != nil {
		slog.Error("failed to get aws workspace for recheck", "realm", realm, "error", err)
		return core.NewInternalError("Failed to load AWS workspace")
	}

	connByID := make(map[uuid.UUID]*repository.AwsConnection, len(conns))
	for _, c := range conns {
		connByID[c.ID] = c
	}

	for _, id := range claimedIDs {
		conn, ok := connByID[id]
		if !ok {
			continue
		}
		s.launchRun(realm, ws.ExternalID, conn, onlyAccountID)
	}

	return nil
}

// DeleteConnection deletes an AWS connection belonging to the given realm.
func (s *Service) DeleteConnection(ctx context.Context, realm string, id uuid.UUID) *core.AppError {
	_, err := s.store.DeleteAWSConnection(ctx, &repository.DeleteAWSConnectionParams{
		ID:    id,
		Realm: realm,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return core.NewNotFoundError("AWS connection not found")
		}
		slog.Error("failed to delete aws connection", "realm", realm, "connection_id", id, "error", err)
		return core.NewInternalError("Failed to delete AWS connection")
	}
	return nil
}

func (s *Service) ensureWorkspace(ctx context.Context, realm string) (*repository.EnsureAWSWorkspaceRow, *core.AppError) {
	extID, err := s.newExternalID()
	if err != nil {
		slog.Error("failed to generate external id", "realm", realm, "error", err)
		return nil, core.NewInternalError("Failed to generate AWS external ID")
	}

	ws, err := s.store.EnsureAWSWorkspace(ctx, &repository.EnsureAWSWorkspaceParams{
		Realm:      realm,
		ExternalID: extID,
	})
	if err != nil {
		slog.Error("failed to ensure aws workspace", "realm", realm, "error", err)
		return nil, core.NewInternalError("Failed to initialize AWS workspace")
	}
	return ws, nil
}

func (s *Service) launchRun(realm, externalID string, conn *repository.AwsConnection, onlyAccountID string) {
	s.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), checkRunTimeout)
		defer cancel()
		s.runner.RunConnection(ctx, realm, externalID, conn, onlyAccountID)
	})
}

func normalizeAccountID(raw string) (string, bool) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	cleaned = strings.ReplaceAll(cleaned, "-", "")
	if !accountIDPattern.MatchString(cleaned) {
		return "", false
	}
	return cleaned, true
}

func isConnectionChecking(startedAt pgtype.Timestamptz, now time.Time) bool {
	if !startedAt.Valid {
		return false
	}
	return now.Sub(startedAt.Time) < claimStaleDuration
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func toConnectionDTO(c *repository.AwsConnection, checking bool) ConnectionDTO {
	var costServices []PermissionResult
	if len(c.Coverage) > 0 && string(c.Coverage) != "null" {
		var cov ConnectionCoverage
		if err := json.Unmarshal(c.Coverage, &cov); err != nil {
			slog.Warn("failed to unmarshal connection coverage", "connection_id", c.ID, "error", err)
		} else {
			costServices = cov.CostServices
		}
	}
	if costServices == nil {
		costServices = []PermissionResult{}
	}

	return ConnectionDTO{
		ID:            c.ID,
		Kind:          c.Kind,
		RootAccountID: c.RootAccountID,
		Checking:      checking,
		CostServices:  costServices,
		CreatedAt:     c.CreatedAt.Time,
	}
}

func toAccountDTO(a *repository.AwsAccount, connChecking bool) AccountDTO {
	var coverage *AccountCoverage
	if len(a.Coverage) > 0 {
		var parsed AccountCoverage
		if err := json.Unmarshal(a.Coverage, &parsed); err == nil {
			coverage = &parsed
		}
	}

	verdict := VerdictUnknown
	interrupted := false

	switch a.CheckStatus {
	case "checking":
		if connChecking {
			verdict = VerdictChecking
		} else {
			verdict = VerdictUnknown
			interrupted = true
		}
	case "pending", "failed":
		if coverage != nil && coverage.Verdict != "" {
			verdict = coverage.Verdict
		} else {
			verdict = VerdictUnknown
		}
	default:
		if coverage != nil && coverage.Verdict != "" {
			verdict = coverage.Verdict
		}
	}

	var lastCheckedAt *time.Time
	if a.LastCheckedAt.Valid {
		t := a.LastCheckedAt.Time
		lastCheckedAt = &t
	}

	return AccountDTO{
		ID:            a.ID,
		ConnectionID:  a.ConnectionID,
		AccountID:     a.AccountID,
		AccountName:   a.AccountName,
		OrgStatus:     a.OrgStatus,
		Verdict:       verdict,
		LastCheckedAt: lastCheckedAt,
		Interrupted:   interrupted,
		Coverage:      coverage,
	}
}
