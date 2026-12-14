package database

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Database represents a service that interacts with a PostgreSQL database.
type Database interface {
	Health() map[string]string
	Close() error
}

type pgDatabase struct {
	pool *pgxpool.Pool
}

// registerUUIDTypes registers github.com/google/uuid types with pgx's type map so
// QueryExecModeExec (where parameter OIDs are unknown / OID 0) can encode UUID and
// UUID slice parameters into PostgreSQL text format.
func registerUUIDTypes(m *pgtype.Map) {
	m.RegisterDefaultPgType(uuid.UUID{}, "uuid")
	m.RegisterDefaultPgType((*uuid.UUID)(nil), "uuid")
	m.RegisterDefaultPgType([]uuid.UUID{}, "_uuid")
	m.RegisterDefaultPgType([]*uuid.UUID{}, "_uuid")
}

// PoolConfig defines required PostgreSQL connection pool limits.
type PoolConfig struct {
	MaxConns        int32
	MinConns        int32
	MaxConnIdleTime time.Duration
	MaxConnLifetime time.Duration
}

// Validate checks that all PoolConfig fields are explicitly set to valid values.
func (p PoolConfig) Validate() error {
	if p.MaxConns <= 0 {
		return fmt.Errorf("max conns must be > 0, got %d", p.MaxConns)
	}
	if p.MinConns < 0 {
		return fmt.Errorf("min conns must be >= 0, got %d", p.MinConns)
	}
	if p.MinConns > p.MaxConns {
		return fmt.Errorf("min conns (%d) cannot exceed max conns (%d)", p.MinConns, p.MaxConns)
	}
	if p.MaxConnIdleTime <= 0 {
		return fmt.Errorf("max conn idle time must be > 0, got %s", p.MaxConnIdleTime)
	}
	if p.MaxConnLifetime <= 0 {
		return fmt.Errorf("max conn lifetime must be > 0, got %s", p.MaxConnLifetime)
	}
	return nil
}

func buildPoolConfig(connStr string, poolCfg PoolConfig) (*pgxpool.Config, error) {
	if err := poolCfg.Validate(); err != nil {
		return nil, err
	}

	config, err := pgxpool.ParseConfig(connStr)
	if err != nil {
		return nil, fmt.Errorf("unable to parse database config: %w", err)
	}

	// PgBouncer transaction pooling safe execution mode.
	config.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	config.AfterConnect = func(_ context.Context, conn *pgx.Conn) error {
		registerUUIDTypes(conn.TypeMap())
		return nil
	}
	config.MaxConns = poolCfg.MaxConns
	config.MinConns = poolCfg.MinConns
	config.MaxConnLifetime = poolCfg.MaxConnLifetime
	config.MaxConnIdleTime = poolCfg.MaxConnIdleTime

	return config, nil
}

// NewDatabasePg initializes and returns a concurrent-safe PostgreSQL connection pool.
func NewDatabasePg(connStr string, poolCfg PoolConfig) (Database, *pgxpool.Pool) {
	config, err := buildPoolConfig(connStr, poolCfg)
	if err != nil {
		log.Fatalf("Invalid database pool config: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		log.Fatalf("Unable to connect to database: %v", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		log.Fatalf("Database ping failed on startup: %v", err)
	}

	return &pgDatabase{pool: pool}, pool
}

// Health checks the health of the database connection by pinging the pool.
func (s *pgDatabase) Health() map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	stats := make(map[string]string)
	if err := s.pool.Ping(ctx); err != nil {
		stats["status"] = "down"
		stats["error"] = fmt.Sprintf("db down: %v", err)
		return stats
	}

	poolStats := s.pool.Stat()
	stats["status"] = "up"
	stats["message"] = "It's healthy"
	stats["total_conns"] = fmt.Sprintf("%d", poolStats.TotalConns())
	stats["idle_conns"] = fmt.Sprintf("%d", poolStats.IdleConns())
	stats["acquired_conns"] = fmt.Sprintf("%d", poolStats.AcquiredConns())

	return stats
}

// Close closes the database connection pool.
func (s *pgDatabase) Close() error {
	log.Printf("Closing database connection pool...")
	if s.pool != nil {
		s.pool.Close()
	}
	return nil
}
