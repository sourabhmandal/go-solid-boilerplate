package awsaccounts

import (
	"time"

	"github.com/google/uuid"
)

// OnboardingResponseDTO contains the parameters and commands needed to deploy the KumoLensReadOnly role.
type OnboardingResponseDTO struct {
	ExternalID          string   `json:"external_id"`
	TemplateURL         string   `json:"template_url"`
	QuickCreateURL      string   `json:"quick_create_url"`
	ScannerPrincipalARN string   `json:"scanner_principal_arn"`
	RoleName            string   `json:"role_name"`
	StackSetCommands    []string `json:"stack_set_commands"`
}

// CreateConnectionRequestDTO is the request payload for connecting a single AWS account or an Organization.
type CreateConnectionRequestDTO struct {
	Kind          string `json:"kind" binding:"required"`
	RootAccountID string `json:"root_account_id" binding:"required"`
}

// RecheckRequestDTO is the optional request payload for triggering a recheck.
type RecheckRequestDTO struct {
	AccountID string `json:"account_id"`
}

// ConnectionDTO represents an AWS connection and its current check state.
type ConnectionDTO struct {
	ID            uuid.UUID          `json:"id"`
	Kind          string             `json:"kind"`
	RootAccountID string             `json:"root_account_id"`
	Checking      bool               `json:"checking"`
	Role          *ProbeResult       `json:"role,omitempty"`
	CostServices  []PermissionResult `json:"cost_services"`
	CreatedAt     time.Time          `json:"created_at"`
}

// AccountDTO represents a discovered or connected AWS account and its coverage verdict.
type AccountDTO struct {
	ID            uuid.UUID        `json:"id"`
	ConnectionID  uuid.UUID        `json:"connection_id"`
	AccountID     string           `json:"account_id"`
	AccountName   *string          `json:"account_name"`
	OrgStatus     *string          `json:"org_status"`
	Verdict       Verdict          `json:"verdict"`
	LastCheckedAt *time.Time       `json:"last_checked_at"`
	Interrupted   bool             `json:"interrupted"`
	Coverage      *AccountCoverage `json:"coverage"`
}

// AccountsResponseDTO is the response payload for listing AWS connections and accounts.
type AccountsResponseDTO struct {
	Connections []ConnectionDTO `json:"connections"`
	Accounts    []AccountDTO    `json:"accounts"`
}

// RecheckAcceptedDTO is the response payload when a recheck is accepted for background execution.
type RecheckAcceptedDTO struct {
	Status string `json:"status"`
}
