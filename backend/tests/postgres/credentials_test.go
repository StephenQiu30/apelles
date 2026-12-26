package postgres_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	accountspg "github.com/StephenQiu30/apelles/backend/internal/identity/adapter/postgres/accounts"
	sessionspg "github.com/StephenQiu30/apelles/backend/internal/identity/adapter/postgres/sessions"
	accountsapp "github.com/StephenQiu30/apelles/backend/internal/identity/application/accounts"
	accountsdomain "github.com/StephenQiu30/apelles/backend/internal/identity/domain/accounts"
	sessionsdomain "github.com/StephenQiu30/apelles/backend/internal/identity/domain/sessions"
	"github.com/StephenQiu30/apelles/backend/internal/infra/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Use connection-local copies to inject a revocation failure without touching
// the shared schema. Both database clients must use that same connection.
func TestAccountChangeAndRevocationCommitTogether(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	cfg.ConnConfig.RuntimeParams["search_path"] = "pg_temp"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	db, err := postgres.FromPool(pool)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TEMP TABLE accounts (LIKE public.accounts INCLUDING ALL);
		CREATE TEMP TABLE sessions (LIKE public.sessions INCLUDING ALL);
		CREATE TEMP TABLE one_time_tokens (LIKE public.one_time_tokens INCLUDING ALL);
		INSERT INTO accounts (id, email, password_hash) VALUES ('acct', 'user@example.org', 'unchanged');
		ALTER TABLE pg_temp.sessions ADD CONSTRAINT block_revoke CHECK (NOT revoked)`)
	exec("INSERT INTO one_time_tokens(token_hash,purpose,target,expires_at) VALUES ($1,'password_reset','user@example.org',now()+interval '1 hour')", accountsapp.HashToken("reset"))
	users := accountspg.NewPostgresStore(pool)
	tokens := sessionspg.NewPostgresStore(db.GORM)
	token, _, err := tokens.CreateSession(ctx, "acct", 1, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.ResetPasswordWithToken(ctx, "reset", "another-password"); err == nil {
		t.Fatal("password reset committed despite a failed revocation")
	}
	if _, err := users.SetAccountStatus(ctx, "acct", accountsdomain.StatusSuspended, 1); err == nil {
		t.Fatal("suspension committed despite a failed revocation")
	}
	account, err := users.GetAccountByID(ctx, "acct")
	if err != nil || account.Version != 1 || account.Status != accountsdomain.StatusActive || account.PasswordHash != "unchanged" {
		t.Fatalf("account change did not roll back: %v", err)
	}
	if _, err := tokens.GetSession(ctx, token); err != nil {
		t.Fatalf("session was changed by a rolled back operation: %v", err)
	}

	exec("ALTER TABLE pg_temp.sessions DROP CONSTRAINT block_revoke")
	corrected, err := users.ResetPasswordWithToken(ctx, "reset", "another-password")
	if err != nil {
		t.Fatalf("reset token must also roll back: %v", err)
	}
	if _, err := tokens.GetSession(ctx, token); !errors.Is(err, sessionsdomain.ErrSessionRevoked) {
		t.Fatalf("old session after password reset: %v", err)
	}
	if _, _, err := tokens.CreateSession(ctx, "acct", 1, time.Hour); !errors.Is(err, sessionsdomain.ErrInvalidSession) {
		t.Fatalf("stale login after password reset: %v", err)
	}
	token, _, err = tokens.CreateSession(ctx, "acct", corrected.Version, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.SetAccountStatus(ctx, "acct", accountsdomain.StatusSuspended, corrected.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.GetSession(ctx, token); !errors.Is(err, sessionsdomain.ErrSessionRevoked) {
		t.Fatalf("old session after suspension: %v", err)
	}
}
