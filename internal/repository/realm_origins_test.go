package repository

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRealmOriginsReadOnlyQuerierAndSchemaParity(t *testing.T) {
	var q Querier = (*Queries)(nil)
	_ = q

	row := ListActiveRealmOriginsRow{
		Origin: "https://app1.example.com",
		Realm:  "tenant-a",
	}
	if row.Origin == "" || row.Realm == "" {
		t.Fatal("expected ListActiveRealmOriginsRow fields Origin and Realm")
	}

	querierType := reflect.TypeOf((*Querier)(nil)).Elem()
	foundList := false
	for i := 0; i < querierType.NumMethod(); i++ {
		name := querierType.Method(i).Name
		if strings.Contains(strings.ToLower(name), "audit") {
			t.Fatalf("expected audit_logs queries to be removed from Querier, found %s", name)
		}
		if name == "ListActiveRealmOrigins" {
			foundList = true
		}
		if strings.Contains(name, "RealmOrigin") &&
			(strings.HasPrefix(name, "Create") ||
				strings.HasPrefix(name, "Insert") ||
				strings.HasPrefix(name, "Update") ||
				strings.HasPrefix(name, "Upsert") ||
				strings.HasPrefix(name, "Delete")) {
			t.Fatalf("expected realm_origins to have no write methods on Querier, found %s", name)
		}
	}
	if !foundList {
		t.Fatal("expected Querier to expose ListActiveRealmOrigins")
	}

	// Verify ListActiveRealmOrigins signature matches (context.Context) ([]*ListActiveRealmOriginsRow, error)
	var fn func(context.Context) ([]*ListActiveRealmOriginsRow, error) = (*Queries)(nil).ListActiveRealmOrigins
	_ = fn

	repoRoot := filepath.Join("..", "..")
	migrationSQL, err := os.ReadFile(filepath.Join(repoRoot, "pkg", "schema", "migrations", "000001_init.up.sql"))
	if err != nil {
		t.Fatalf("failed to read 000001_init.up.sql: %v", err)
	}
	schemaSQL, err := os.ReadFile(filepath.Join(repoRoot, "pkg", "schema", "schema.sql"))
	if err != nil {
		t.Fatalf("failed to read schema.sql: %v", err)
	}
	if strings.Contains(strings.ToLower(string(migrationSQL)), "audit_logs") {
		t.Error("expected 000001_init.up.sql not to contain audit_logs")
	}
	if strings.Contains(strings.ToLower(string(schemaSQL)), "audit_logs") {
		t.Error("expected pkg/schema/schema.sql not to contain audit_logs")
	}
	if _, err := os.Stat(filepath.Join(repoRoot, "pkg", "schema", "migrations", "000002_realm_origins.up.sql")); !os.IsNotExist(err) {
		t.Error("expected 000002_realm_origins.up.sql to be consolidated into 000001_init.up.sql")
	}
	if _, err := os.Stat(filepath.Join(repoRoot, "pkg", "schema", "queries", "audit_logs.sql")); !os.IsNotExist(err) {
		t.Error("expected pkg/schema/queries/audit_logs.sql to be removed")
	}
	if _, err := os.Stat("audit_logs.sql.go"); !os.IsNotExist(err) {
		t.Error("expected internal/repository/audit_logs.sql.go to be removed")
	}

	for _, forbiddenFragment := range []string{
		"prevent_realm_origins_mutation",
		"trg_realm_origins_readonly",
		"app.allow_realm_origins_write",
	} {
		if strings.Contains(string(migrationSQL), forbiddenFragment) {
			t.Errorf("expected migration 000001_init.up.sql not to contain DB write-block trigger %q", forbiddenFragment)
		}
		if strings.Contains(string(schemaSQL), forbiddenFragment) {
			t.Errorf("expected pkg/schema/schema.sql not to contain DB write-block trigger %q", forbiddenFragment)
		}
	}

	for _, requiredFragment := range []string{
		"CREATE TABLE IF NOT EXISTS realm_origins",
		"ck_realm_origins_origin_format",
		"ck_realm_origins_realm_nonempty",
		"ix_realm_origins_active_realm",
	} {
		if !strings.Contains(string(migrationSQL), requiredFragment) {
			t.Errorf("migration 000001_init.up.sql missing %q", requiredFragment)
		}
		if !strings.Contains(string(schemaSQL), requiredFragment) {
			t.Errorf("pkg/schema/schema.sql missing %q", requiredFragment)
		}
	}
}
