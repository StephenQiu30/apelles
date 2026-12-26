// Package postgres owns the process's PostgreSQL connections.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Database exposes two clients sharing one connection budget.
type Database struct {
	Pool   *pgxpool.Pool
	GORM   *gorm.DB
	bridge *sql.DB
}

// Open connects to the single initialized PostgreSQL database.
func Open(ctx context.Context, dsn string) (*Database, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("DATABASE_URL is required")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		// A parse error can contain credentials from the connection string.
		return nil, errors.New("invalid DATABASE_URL")
	}

	if _, err := pool.Exec(ctx, `SELECT
        (SELECT ROW(id, email, nickname, password_hash, email_verified, status, roles, version, created_at, updated_at) FROM accounts LIMIT 0),
        (SELECT ROW(id, user_id, expires_at, revoked, version, created_at) FROM sessions LIMIT 0),
        'workspace_members'::regclass, (SELECT public_id FROM studio_ips LIMIT 0),
        (SELECT can_approve_canon FROM studio_ip_members LIMIT 0),
        'studio_canons'::regclass, 'studio_canon_versions'::regclass, 'studio_canon_approvals'::regclass,
        'studio_asset_versions'::regclass, 'studio_asset_uploads'::regclass, 'studio_asset_policies'::regclass,
        (SELECT withdrawal_cursor FROM studio_asset_policy_audit LIMIT 0),
        'studio_works'::regclass, 'studio_script_versions'::regclass, 'studio_storyboard_versions'::regclass,
        (SELECT notes FROM studio_renders LIMIT 0), (SELECT public_ip_name FROM studio_releases LIMIT 0),
        'studio_release_events'::regclass, 'studio_remix_submissions'::regclass,
        'production_evidence_indexes'::regclass, 'knowledge_question_runs'::regclass`); err != nil {
		pool.Close()
		if ctx.Err() != nil {
			return nil, fmt.Errorf("open PostgreSQL: %w", ctx.Err())
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			switch pgErr.Code {
			case "42P01", "42703": // undefined table or column
				return nil, errors.New("incomplete PostgreSQL schema (apply backend/schema.sql to an empty database)")
			default:
				return nil, fmt.Errorf("verify PostgreSQL database: SQLSTATE %s", pgErr.Code)
			}
		}
		return nil, errors.New("cannot connect to PostgreSQL")
	}
	return FromPool(pool)
}

// FromPool takes ownership of an existing pool, including on initialization failure.
func FromPool(pool *pgxpool.Pool) (*Database, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	// pgx's bridge sets MaxIdleConns to zero so idle SQL clients can't starve pgx.
	bridge := stdlib.OpenDBFromPool(pool)
	orm, err := gorm.Open(gormpostgres.New(gormpostgres.Config{Conn: bridge}), &gorm.Config{
		DisableAutomaticPing: true,           // Open already checked connectivity and the schema.
		Logger:               logger.Discard, // SQL parameters may contain credentials.
	})
	if err != nil {
		bridge.Close()
		pool.Close()
		return nil, fmt.Errorf("initialize GORM: %w", err)
	}
	return &Database{Pool: pool, GORM: orm, bridge: bridge}, nil
}

// Close releases the SQL bridge before its underlying pool.
func (db *Database) Close() {
	db.bridge.Close()
	db.Pool.Close()
}
