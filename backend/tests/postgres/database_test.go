package postgres_test

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	sessionspg "github.com/StephenQiu30/apelles/backend/internal/identity/adapter/postgres/sessions"
	sessionsapp "github.com/StephenQiu30/apelles/backend/internal/identity/application/sessions"
	sessionsdomain "github.com/StephenQiu30/apelles/backend/internal/identity/domain/sessions"
	"github.com/StephenQiu30/apelles/backend/internal/infra/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
	"gorm.io/gorm"
)

func TestInvalidDatabaseURL(t *testing.T) {
	for _, dsn := range []string{"", "  ", "postgres://user:private@localhost:invalid/db"} {
		if db, err := postgres.Open(t.Context(), dsn); err == nil {
			db.Close()
			t.Fatal("invalid database URL accepted")
		} else if strings.Contains(err.Error(), "private") {
			t.Fatal("database error exposed credentials")
		}
	}
}

func TestDatabaseConnectionFailure(t *testing.T) {
	if _, err := postgres.FromPool(nil); err == nil {
		t.Fatal("nil pool accepted")
	}
	// The socket does not exist. Startup should not suggest schema changes or print the DSN.
	dsn := "host=" + t.TempDir() + " user=private_user password=private_password dbname=private_db sslmode=disable"
	if db, err := postgres.Open(t.Context(), dsn); err == nil {
		db.Close()
		t.Fatal("missing socket accepted")
	} else if strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "schema.sql") {
		t.Fatalf("unexpected connection error: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := postgres.Open(ctx, dsn); !errors.Is(err, context.Canceled) {
		t.Fatalf("connection did not honor cancellation: %v", err)
	}
}

func TestSharedPoolAndSessionTransactions(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	db, err := postgres.FromPool(pool)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sqlDB, err := db.GORM.DB()
	if err != nil {
		t.Fatal(err)
	}
	user := rand.Text()
	if _, err := pool.Exec(ctx, "INSERT INTO accounts(id, email, password_hash) VALUES ($1,$2,'unused')", user, user+"@example.invalid"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := pool.Exec(t.Context(), "DELETE FROM accounts WHERE id = $1", user); err != nil {
			t.Error(err)
		}
	}()

	// A second connection, even from another pool, would have a different PID.
	var sqlPID, pgxPID int
	if err := db.GORM.WithContext(ctx).Raw("SELECT pg_backend_pid()").Scan(&sqlPID).Error; err != nil {
		t.Fatal(err)
	}
	if sqlDB.Stats().Idle != 0 || pool.Stat().AcquiredConns() != 0 {
		t.Fatal("the bridge retained a connection")
	}
	if err := pool.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pgxPID); err != nil || pgxPID != sqlPID {
		t.Fatalf("GORM and pgx did not reuse the connection: %v", err)
	}

	var rolledBack string
	rollback := errors.New("cancel login")
	err = db.GORM.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		rolledBack, _, err = sessionspg.NewPostgresStore(tx).CreateSession(ctx, user, 1, time.Hour)
		if err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	store := sessionspg.NewPostgresStore(db.GORM)
	if _, err := store.GetSession(ctx, rolledBack); !errors.Is(err, sessionsdomain.ErrSessionNotFound) {
		t.Fatalf("rolled back session: %v", err)
	}
	token, session, err := store.CreateSession(ctx, user, 1, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if session.ID != sessionsapp.HashToken(token) || session.ID == token {
		t.Fatal("session ID must be the token digest")
	}
	if stored, err := store.GetSession(ctx, token); err != nil || stored.UserID != user {
		t.Fatalf("active session: %v", err)
	}
	expired, _, err := store.CreateSession(ctx, user, 1, -time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetSession(ctx, expired); !errors.Is(err, sessionsdomain.ErrSessionExpired) {
		t.Fatalf("expired session: %v", err)
	}
	for range 2 {
		if err := store.RevokeSession(ctx, token); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.RevokeSession(ctx, expired); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetSession(ctx, token); !errors.Is(err, sessionsdomain.ErrSessionRevoked) {
		t.Fatalf("revoked session: %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM sessions WHERE user_id = $1 AND revoked AND version = 2", user).Scan(&count); err != nil || count != 2 {
		t.Fatalf("revocations should advance each version once, got %d: %v", count, err)
	}
}
