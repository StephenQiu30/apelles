package accounts

import (
	"context"
	"errors"

	accountsdomain "github.com/StephenQiu30/apelles/backend/internal/identity/domain/accounts"
	"golang.org/x/crypto/bcrypt"
)

// HashPassword uses the same password policy for registration, reset and bootstrap.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if errors.Is(err, bcrypt.ErrPasswordTooLong) {
		return "", accountsdomain.ErrInvalidPassword
	}
	return string(hash), err
}

// Authenticate checks credentials before disclosing account status.
func Authenticate(ctx context.Context, users Store, email, password string) (*accountsdomain.Account, error) {
	account, err := users.GetAccountByEmail(ctx, email)
	if errors.Is(err, accountsdomain.ErrAccountNotFound) {
		return nil, accountsdomain.ErrInvalidPassword
	}
	if err != nil {
		return nil, err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(password)); err != nil {
		return nil, accountsdomain.ErrInvalidPassword
	}
	if account.Status != accountsdomain.StatusActive {
		return nil, accountsdomain.ErrAccountSuspended
	}
	return account, nil
}
