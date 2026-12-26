package sessions

import (
	"context"
	"errors"
	"time"

	sessionsapp "github.com/StephenQiu30/apelles/backend/internal/identity/application/sessions"
	accountsdomain "github.com/StephenQiu30/apelles/backend/internal/identity/domain/accounts"
	sessionsdomain "github.com/StephenQiu30/apelles/backend/internal/identity/domain/sessions"
	"github.com/jackc/pgx/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PostgresStore implements session persistence using a database or transaction.
type PostgresStore struct {
	db *gorm.DB
}

// NewPostgresStore creates a PostgreSQL-backed session store.
func NewPostgresStore(db *gorm.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

var _ sessionsapp.Store = (*PostgresStore)(nil)

// CreateSession generates a random opaque session token, stores its SHA-256 hash, and returns the raw token.
func (s *PostgresStore) CreateSession(ctx context.Context, userID string, accountVersion int, ttl time.Duration) (string, *sessionsdomain.Session, error) {
	rawToken := sessionsapp.GenerateRandomToken(32)
	sID := sessionsapp.HashToken(rawToken)
	now := time.Now().UTC()
	sess := &sessionsdomain.Session{
		ID:        sID,
		UserID:    userID,
		ExpiresAt: now.Add(ttl),
		Revoked:   false,
		Version:   1,
		CreatedAt: now,
	}

	// Don't issue a session from a password check that raced a reset or suspension.
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var account struct{ ID string }
		err := tx.Table("accounts").Select("id").Clauses(clause.Locking{Strength: "SHARE"}).
			Where("id = ? AND version = ? AND status = ?", userID, accountVersion, accountsdomain.StatusActive).
			Take(&account).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return sessionsdomain.ErrInvalidSession
		}
		if err != nil {
			return err
		}
		return tx.Table("sessions").Create(sess).Error
	})
	if err != nil {
		return "", nil, err
	}
	return rawToken, sess, nil
}

// GetSession retrieves an active session by raw token, rejecting revoked or expired sessions.
func (s *PostgresStore) GetSession(ctx context.Context, rawToken string) (*sessionsdomain.Session, error) {
	sID := sessionsapp.HashToken(rawToken)
	var sess sessionsdomain.Session
	err := s.db.WithContext(ctx).Table("sessions").Where("id = ?", sID).Take(&sess).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, sessionsdomain.ErrSessionNotFound
		}
		return nil, err
	}
	if sess.Revoked {
		return nil, sessionsdomain.ErrSessionRevoked
	}
	if !time.Now().Before(sess.ExpiresAt) {
		return nil, sessionsdomain.ErrSessionExpired
	}
	return &sess, nil
}

// RevokeSession marks a single session revoked idempotently.
func (s *PostgresStore) RevokeSession(ctx context.Context, rawToken string) error {
	return s.db.WithContext(ctx).Table("sessions").
		Where("id = ? AND revoked = FALSE", sessionsapp.HashToken(rawToken)).
		Updates(map[string]any{"revoked": true, "version": gorm.Expr("version + 1")}).Error
}

// RevokeAllForUser joins the caller's pgx account transaction.
func RevokeAllForUser(ctx context.Context, tx pgx.Tx, userID string) error {
	_, err := tx.Exec(ctx, `UPDATE sessions SET revoked = TRUE, version = version + 1
		WHERE user_id = $1 AND revoked = FALSE`, userID)
	return err
}
