package repository

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAWSOnboardingQuerierParity(t *testing.T) {
	var q Querier = (*Queries)(nil)
	_ = q

	var (
		_ AwsWorkspace
		_ AwsConnection
		_ AwsAccount
	)

	expectedMethods := []string{
		"EnsureAWSWorkspace",
		"GetAWSWorkspace",
		"IsAWSAccountIDTaken",
		"CreateAWSConnection",
		"GetAWSConnection",
		"ListAWSConnections",
		"ListAWSAccounts",
		"ListAWSAccountsByConnection",
		"GetAWSAccountByAccountID",
		"UpsertAWSAccount",
		"DeleteAWSAccountsNotListed",
		"ClaimAWSConnections",
		"ReleaseAWSConnection",
		"MarkAWSAccountsChecking",
		"SaveAWSAccountResult",
		"SaveAWSConnectionCoverage",
		"DeleteAWSConnection",
	}

	querierType := reflect.TypeOf((*Querier)(nil)).Elem()
	for _, method := range expectedMethods {
		if _, ok := querierType.MethodByName(method); !ok {
			t.Errorf("expected Querier to expose method %s", method)
		}
	}

	repoRoot := filepath.Join("..", "..")
	migrationUpSQL, err := os.ReadFile(filepath.Join(repoRoot, "pkg", "schema", "migrations", "000002_aws_onboarding.up.sql"))
	if err != nil {
		t.Fatalf("failed to read 000002_aws_onboarding.up.sql: %v", err)
	}
	migrationDownSQL, err := os.ReadFile(filepath.Join(repoRoot, "pkg", "schema", "migrations", "000002_aws_onboarding.down.sql"))
	if err != nil {
		t.Fatalf("failed to read 000002_aws_onboarding.down.sql: %v", err)
	}
	schemaSQL, err := os.ReadFile(filepath.Join(repoRoot, "pkg", "schema", "schema.sql"))
	if err != nil {
		t.Fatalf("failed to read schema.sql: %v", err)
	}
	queriesSQL, err := os.ReadFile(filepath.Join(repoRoot, "pkg", "schema", "queries", "aws_onboarding.sql"))
	if err != nil {
		t.Fatalf("failed to read pkg/schema/queries/aws_onboarding.sql: %v", err)
	}

	for _, requiredFragment := range []string{
		"CREATE TABLE IF NOT EXISTS aws_workspaces",
		"CREATE TABLE IF NOT EXISTS aws_connections",
		"CREATE TABLE IF NOT EXISTS aws_accounts",
		"ix_aws_accounts_connection_id",
	} {
		if !strings.Contains(string(migrationUpSQL), requiredFragment) {
			t.Errorf("000002_aws_onboarding.up.sql missing %q", requiredFragment)
		}
		if !strings.Contains(string(schemaSQL), requiredFragment) {
			t.Errorf("pkg/schema/schema.sql missing %q", requiredFragment)
		}
	}

	downText := string(migrationDownSQL)
	idxAccounts := strings.Index(downText, "DROP TABLE IF EXISTS aws_accounts")
	idxConnections := strings.Index(downText, "DROP TABLE IF EXISTS aws_connections")
	idxWorkspaces := strings.Index(downText, "DROP TABLE IF EXISTS aws_workspaces")
	if idxAccounts < 0 || idxConnections < 0 || idxWorkspaces < 0 {
		t.Fatalf("000002_aws_onboarding.down.sql missing DROP TABLE statements: %s", downText)
	}
	if !(idxAccounts < idxConnections && idxConnections < idxWorkspaces) {
		t.Errorf("000002_aws_onboarding.down.sql must drop tables in reverse dependency order")
	}

	if !strings.Contains(string(queriesSQL), "INTERVAL '15 minutes'") {
		t.Errorf("pkg/schema/queries/aws_onboarding.sql missing INTERVAL '15 minutes'")
	}
}
