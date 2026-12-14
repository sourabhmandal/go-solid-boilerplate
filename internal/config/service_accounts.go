package config

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Nerzal/gocloak/v13"
)

// ServiceAccountCredential stores the OAuth2 client ID and secret for a realm's service account.
type ServiceAccountCredential struct {
	ClientID     string `json:"clientID"`
	ClientSecret string `json:"clientSecret"`
}

// ServiceAccountsFilePath resolves the path to internal/config/service-accounts.json.
func ServiceAccountsFilePath() string {
	if custom := strings.TrimSpace(os.Getenv("SERVICE_ACCOUNTS_FILE")); custom != "" {
		return custom
	}
	const relPath = "internal/config/service-accounts.json"
	if _, err := os.Stat(relPath); err == nil {
		return relPath
	}
	if _, err := os.Stat(filepath.Dir(relPath)); err == nil {
		return relPath
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		return filepath.Join(filepath.Dir(file), "service-accounts.json")
	}
	return relPath
}

// LoadServiceAccounts reads and parses service accounts from KEYCLOAK_SERVICE_ACCOUNTS env JSON
// or falls back to service-accounts.json, returning a map keyed by realm name.
func LoadServiceAccounts() (map[string]ServiceAccountCredential, error) {
	var data []byte
	var source string
	if rawEnv := strings.TrimSpace(os.Getenv("KEYCLOAK_SERVICE_ACCOUNTS")); rawEnv != "" {
		data = []byte(rawEnv)
		source = "KEYCLOAK_SERVICE_ACCOUNTS"
	} else {
		source = ServiceAccountsFilePath()
		var err error
		data, err = os.ReadFile(source)
		if err != nil {
			return nil, err
		}
	}
	var accounts map[string]ServiceAccountCredential
	if err := json.Unmarshal(data, &accounts); err != nil {
		return nil, fmt.Errorf("failed to unmarshal %s: %w", source, err)
	}
	return accounts, nil
}

// SaveServiceAccounts writes the realm service account credentials map to service-accounts.json.
func SaveServiceAccounts(accounts map[string]ServiceAccountCredential) error {
	path := ServiceAccountsFilePath()
	data, err := json.MarshalIndent(accounts, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal service accounts: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("failed to create directory for %s: %w", path, err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return nil
}

// FetchAndSaveServiceAccounts authenticates against Keycloak's master realm, discovers all
// available realms (excluding master), fetches each realm's KEYCLOAK_AUTHN_CLIENT_ID client secret,
// persists them to service-accounts.json, and updates cfg.ServiceAccounts.
func FetchAndSaveServiceAccounts(ctx context.Context, cfg *Config) error {
	if cfg == nil {
		return fmt.Errorf("config cannot be nil")
	}
	baseURL := NormalizeKeycloakBaseURL(cfg.KeycloakBaseURL)
	if baseURL == "" {
		return fmt.Errorf("KEYCLOAK_BASE_URL is required to fetch service accounts")
	}
	adminUser := strings.TrimSpace(cfg.KeycloakAdminUsername)
	adminPass := strings.TrimSpace(cfg.KeycloakAdminPassword)
	if adminUser == "" || adminPass == "" {
		return fmt.Errorf("KEYCLOAK_ADMIN_USERNAME and KEYCLOAK_ADMIN_PASSWORD are required to fetch service accounts")
	}
	clientID := strings.TrimSpace(cfg.KeycloakAuthnClientID)
	if clientID == "" {
		return fmt.Errorf("KEYCLOAK_AUTHN_CLIENT_ID is required to fetch service accounts")
	}

	client := gocloak.NewClient(baseURL)
	jwt, err := client.LoginAdmin(ctx, adminUser, adminPass, "master")
	if err != nil {
		return fmt.Errorf("failed to authenticate admin on master realm: %w", err)
	}
	if jwt == nil || strings.TrimSpace(jwt.AccessToken) == "" {
		return fmt.Errorf("empty access token returned from master realm admin login")
	}

	realms, err := client.GetRealms(ctx, jwt.AccessToken)
	if err != nil {
		return fmt.Errorf("failed to list realms from Keycloak: %w", err)
	}

	accounts := make(map[string]ServiceAccountCredential)

	for _, r := range realms {
		if r == nil || r.Realm == nil {
			continue
		}
		realmName := strings.TrimSpace(*r.Realm)
		if realmName == "" || strings.EqualFold(realmName, "master") {
			continue
		}

		clients, err := client.GetClients(ctx, jwt.AccessToken, realmName, gocloak.GetClientsParams{
			ClientID: gocloak.StringP(clientID),
		})
		if err != nil {
			return fmt.Errorf("failed to query client %q in realm %q: %w", clientID, realmName, err)
		}

		var internalClientID string
		for _, c := range clients {
			if c != nil && c.ClientID != nil && strings.EqualFold(strings.TrimSpace(*c.ClientID), clientID) && c.ID != nil {
				internalClientID = strings.TrimSpace(*c.ID)
				break
			}
		}
		if internalClientID == "" {
			log.Printf("Skipping realm %q: client %q not found", realmName, clientID)
			continue
		}

		credRep, err := client.GetClientSecret(ctx, jwt.AccessToken, realmName, internalClientID)
		if err != nil {
			return fmt.Errorf("failed to fetch client secret for %q in realm %q: %w", clientID, realmName, err)
		}
		if credRep == nil || credRep.Value == nil || strings.TrimSpace(*credRep.Value) == "" {
			log.Printf("Skipping realm %q: client %q has empty secret", realmName, clientID)
			continue
		}

		accounts[realmName] = ServiceAccountCredential{
			ClientID:     clientID,
			ClientSecret: strings.TrimSpace(*credRep.Value),
		}
	}

	if err := SaveServiceAccounts(accounts); err != nil {
		return err
	}
	cfg.ServiceAccounts = accounts
	log.Printf("Saved service account credentials for %d realm(s) to %s", len(accounts), ServiceAccountsFilePath())
	return nil
}
