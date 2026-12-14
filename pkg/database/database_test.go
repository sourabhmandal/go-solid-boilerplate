package database

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestRegisterUUIDTypes_EncodesWithUnknownOID(t *testing.T) {
	id1 := uuid.MustParse("91ee607d-febf-4689-bcbc-560a377e9fb9")
	id2 := uuid.MustParse("11111111-2222-3333-4444-555555555555")

	unregistered := pgtype.NewMap()
	if _, err := unregistered.Encode(0, pgtype.TextFormatCode, []uuid.UUID{id1}, nil); err == nil {
		t.Fatal("expected encoding []uuid.UUID with OID 0 to fail before registration")
	}

	m := pgtype.NewMap()
	registerUUIDTypes(m)

	buf, err := m.Encode(0, pgtype.TextFormatCode, []uuid.UUID{id1, id2}, nil)
	if err != nil {
		t.Fatalf("unexpected error encoding []uuid.UUID: %v", err)
	}
	want := "{" + id1.String() + "," + id2.String() + "}"
	if string(buf) != want {
		t.Fatalf("got %q, want %q", string(buf), want)
	}
}

func TestBuildPoolConfig(t *testing.T) {
	connStr := "postgres://user:pass@localhost:5432/appdb?sslmode=disable"

	cfg, err := buildPoolConfig(connStr, PoolConfig{
		MaxConns:        10,
		MinConns:        1,
		MaxConnIdleTime: 5 * time.Minute,
		MaxConnLifetime: 30 * time.Minute,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.MaxConns != 10 || cfg.MinConns != 1 || cfg.ConnConfig.DefaultQueryExecMode != pgx.QueryExecModeExec {
		t.Fatalf("unexpected pool config: max=%d min=%d mode=%v", cfg.MaxConns, cfg.MinConns, cfg.ConnConfig.DefaultQueryExecMode)
	}

	if _, err := buildPoolConfig(connStr, PoolConfig{MaxConns: 0, MinConns: 0, MaxConnIdleTime: 5 * time.Minute, MaxConnLifetime: 30 * time.Minute}); err == nil {
		t.Fatal("expected error for zero max conns")
	}
}
