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
	migrationSQL, err := os.ReadFile(filepath.Join(repoRoot, "pkg", "schema", "migrations", "000002_realm_origins.up.sql"))
	if err != nil {
		t.Fatalf("failed to read 000002_realm_origins.up.sql: %v", err)
	}
	schemaSQL, err := os.ReadFile(filepath.Join(repoRoot, "pkg", "schema", "schema.sql"))
	if err != nil {
		t.Fatalf("failed to read schema.sql: %v", err)
	}

	for _, requiredFragment := range []string{
		"CREATE TABLE IF NOT EXISTS realm_origins",
		"ck_realm_origins_origin_format",
		"ck_realm_origins_realm_nonempty",
		"ix_realm_origins_active_realm",
		"prevent_realm_origins_mutation()",
		"trg_realm_origins_readonly",
		"trg_realm_origins_readonly_truncate",
		"BEFORE TRUNCATE ON realm_origins",
		"app.allow_realm_origins_write",
	} {
		if !strings.Contains(string(migrationSQL), requiredFragment) {
			t.Errorf("migration 000002_realm_origins.up.sql missing %q", requiredFragment)
		}
		if !strings.Contains(string(schemaSQL), requiredFragment) {
			t.Errorf("pkg/schema/schema.sql missing %q", requiredFragment)
		}
	}
}
