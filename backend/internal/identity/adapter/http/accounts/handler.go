package accounts

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/identity/adapter/http/auth"
	accountsapp "github.com/StephenQiu30/apelles/backend/internal/identity/application/accounts"
	accountsdomain "github.com/StephenQiu30/apelles/backend/internal/identity/domain/accounts"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

// Options configures optional security and delivery behavior for accounts Handler.
type Options struct {
	DevExposeTokens bool
	Mailer          accountsapp.Mailer
	AuthLimiter     *RateLimiter
	MailLimiter     *RateLimiter
}

// Handler handles account registration, profile updates, email verification, and password reset.
type Handler struct {
	accounts        accountsapp.Store
	devExposeTokens bool
	mailer          accountsapp.Mailer
	authLimiter     *RateLimiter
	mailLimiter     *RateLimiter
}

// NewHandler initializes an accounts Handler with secure defaults.
func NewHandler(accounts accountsapp.Store) *Handler {
	return NewHandlerWithOptions(accounts, Options{})
}

// NewHandlerWithOptions initializes an accounts Handler with explicit options.
func NewHandlerWithOptions(accounts accountsapp.Store, opts Options) *Handler {
	return &Handler{
		accounts:        accounts,
		devExposeTokens: opts.DevExposeTokens,
		mailer:          opts.Mailer,
		authLimiter:     opts.AuthLimiter,
		mailLimiter:     opts.MailLimiter,
	}
}

func (h *Handler) dispatchMail(ctx context.Context, recipient, subject string, purpose accountsdomain.TokenPurpose, rawToken, body string) error {
	if h.mailer == nil {
		_ = h.accounts.UpdateMailTaskStatus(ctx, recipient, purpose, rawToken, "sent")
		return nil
	}
	if err := h.mailer.Send(ctx, accountsapp.MailMessage{
		To:      recipient,
		Subject: subject,
		Body:    body,
	}); err != nil {
		_ = h.accounts.UpdateMailTaskStatus(ctx, recipient, purpose, rawToken, "failed")
		return err
	}
	_ = h.accounts.UpdateMailTaskStatus(ctx, recipient, purpose, rawToken, "sent")
	return nil
}

// Register godoc
// @Summary Register a new account
// @Description Registers a new user account with email, password, and optional nickname, creating an unverified account and dispatching a verification email.
// @Tags accounts
// @Accept json
// @Produce json
// @Param body body RegisterRequest true "Registration parameters"
// @Success 200 {object} RegisterResponse
// @Failure 400,429,503 {object} ErrorResponse
// @Failure 413,500 {object} httpapi.ErrorResponse
// @Header 429 {integer} Retry-After "Seconds before retry"
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/identity/accounts [post]
// @ID identityRegister
func (h *Handler) Register(c *gin.Context) {
	if allowed, retryAfter := h.authLimiter.Allow("register:" + c.ClientIP()); !allowed {
		httpapi.RateLimited(c, retryAfter)
		return
	}

	var req RegisterRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	acc, token, err := h.accounts.CreateAccount(c.Request.Context(), req.Email, req.Password, req.Nickname)
	if err != nil {
		if errors.Is(err, accountsdomain.ErrDuplicateEmail) {
			// Uniform response to avoid email enumeration.
			c.JSON(http.StatusOK, RegisterResponse{
				Accepted: true,
				NextStep: "verify_email",
			})
			return
		}
		if errors.Is(err, accountsdomain.ErrInvalidNickname) {
			httpapi.Fail(c, http.StatusBadRequest, "invalid_nickname", "Nickname must be between 1 and 64 characters")
			return
		}
		if errors.Is(err, accountsdomain.ErrInvalidPassword) {
			httpapi.Fail(c, http.StatusBadRequest, "invalid_password", "Password exceeds the supported length")
			return
		}
		httpapi.Fail(c, http.StatusServiceUnavailable, "identity_unavailable", "Could not register account")
		return
	}

	mailBody := fmt.Sprintf("Welcome to apelles. Use this verification token to verify your email: %s", token)
	if err := h.dispatchMail(c.Request.Context(), acc.Email, "Verify your email", accountsdomain.PurposeEmailVerification, token, mailBody); err != nil {
		httpapi.Fail(c, http.StatusServiceUnavailable, "mail_delivery_failed", "Account created, but verification email could not be delivered. Please retry sending verification.")
		return
	}

	resp := RegisterResponse{
		Accepted: true,
		NextStep: "verify_email",
	}
	if h.devExposeTokens {
		resp.VerificationToken = token
	}
	c.JSON(http.StatusOK, resp)
}

// UpdateMe godoc
// @Summary Update current user profile
// @Description Updates the currently authenticated user's nickname and increments account version.
// @Security SessionCookie
// @Tags accounts
// @Accept json
// @Produce json
// @Param body body UpdateMeRequest true "Profile update payload"
// @Success 200 {object} ProfileResponse
// @Failure 400,401,403 {object} ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/identity/me [patch]
// @ID identityUpdateMe
func (h *Handler) UpdateMe(c *gin.Context) {
	userID := auth.Account(c).ID
	var req UpdateMeRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	acc, err := h.accounts.UpdateNickname(c.Request.Context(), userID, req.Nickname)
	if err != nil {
		if errors.Is(err, accountsdomain.ErrInvalidNickname) {
			httpapi.Fail(c, http.StatusBadRequest, "invalid_nickname", "Nickname must be between 1 and 64 non-whitespace characters")
			return
		}
		if errors.Is(err, accountsdomain.ErrAccountSuspended) {
			httpapi.Fail(c, http.StatusForbidden, "account_suspended", "Account has been suspended")
			return
		}
		if errors.Is(err, accountsdomain.ErrAccountNotFound) {
			httpapi.Fail(c, http.StatusUnauthorized, "account_not_found", "Account not found")
			return
		}
		httpapi.Fail(c, http.StatusInternalServerError, "update_failed", "Failed to update profile")
		return
	}

	c.JSON(http.StatusOK, ProfileResponse{
		ID:            acc.ID,
		UserID:        acc.ID,
		Email:         acc.Email,
		Nickname:      acc.Nickname,
		EmailVerified: acc.EmailVerified,
		Status:        acc.Status,
		AccountStatus: acc.Status,
		Roles:         acc.Roles,
		Version:       acc.Version,
	})
}

// VerifyEmail godoc
// @Summary Verify email with token
// @Description Consumes a single-use verification token to mark the user email as verified.
// @Tags accounts
// @Accept json
// @Produce json
// @Param body body VerifyEmailRequest true "Verification token"
// @Success 200 {object} VerifyEmailResponse
// @Failure 400 {object} ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/identity/email-verifications [post]
// @ID identityVerifyEmail
func (h *Handler) VerifyEmail(c *gin.Context) {
	var req VerifyEmailRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	acc, err := h.accounts.VerifyEmailWithToken(c.Request.Context(), req.Token)
	if err != nil {
		if errors.Is(err, accountsdomain.ErrTokenExpired) {
			httpapi.Fail(c, http.StatusBadRequest, "token_expired", "Verification token has expired")
			return
		}
		if errors.Is(err, accountsdomain.ErrTokenConsumed) {
			httpapi.Fail(c, http.StatusBadRequest, "token_consumed", "Verification token has already been used")
			return
		}
		if errors.Is(err, accountsdomain.ErrTokenNotFound) || errors.Is(err, accountsdomain.ErrTokenPurposeMismatch) || errors.Is(err, accountsdomain.ErrAccountNotFound) {
			httpapi.Fail(c, http.StatusBadRequest, "invalid_token", "Invalid verification token")
			return
		}
		httpapi.Fail(c, http.StatusServiceUnavailable, "identity_unavailable", "Account service temporarily unavailable")
		return
	}

	c.JSON(http.StatusOK, VerifyEmailResponse{
		EmailVerified: acc.EmailVerified,
	})
}

// ResendEmailVerification godoc
// @Summary Resend verification email
// @Description Re-sends a verification email for the currently authenticated unverified account.
// @Security SessionCookie
// @Tags accounts
// @Produce json
// @Success 200 {object} ResendVerificationResponse
// @Failure 400,401,403,429,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header 429 {integer} Retry-After "Seconds before retry"
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/identity/email-verification-requests [post]
// @ID identityResendEmailVerification
func (h *Handler) ResendEmailVerification(c *gin.Context) {
	acc := auth.Account(c)
	if acc.EmailVerified {
		c.JSON(http.StatusOK, ResendVerificationResponse{
			Accepted: true,
			NextStep: "already_verified",
		})
		return
	}

	if allowed, retryAfter := h.mailLimiter.Allow("resend:" + acc.ID); !allowed {
		httpapi.RateLimited(c, retryAfter)
		return
	}

	rawToken, err := h.accounts.CreateVerificationToken(c.Request.Context(), acc.Email, 24*time.Hour)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "send_failed", "Failed to dispatch verification email")
		return
	}

	mailBody := fmt.Sprintf("Use this verification token to verify your apelles email: %s", rawToken)
	if err := h.dispatchMail(c.Request.Context(), acc.Email, "Verify your email", accountsdomain.PurposeEmailVerification, rawToken, mailBody); err != nil {
		httpapi.Fail(c, http.StatusServiceUnavailable, "mail_delivery_failed", "Failed to deliver verification email. Please retry later.")
		return
	}

	resp := ResendVerificationResponse{
		Accepted: true,
		NextStep: "verify_email",
	}
	if h.devExposeTokens {
		resp.VerificationToken = rawToken
	}
	c.JSON(http.StatusOK, resp)
}

// RequestPasswordReset godoc
// @Summary Request password reset
// @Description Requests a password reset link sent to the registered email.
// @Tags accounts
// @Accept json
// @Produce json
// @Param body body PasswordResetRequest true "Email for password reset"
// @Success 200 {object} PasswordResetResponse
// @Failure 400,429,503 {object} ErrorResponse
// @Failure 413,500 {object} httpapi.ErrorResponse
// @Header 429 {integer} Retry-After "Seconds before retry"
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/identity/password-reset-requests [post]
// @ID identityRequestPasswordReset
func (h *Handler) RequestPasswordReset(c *gin.Context) {
	if allowed, retryAfter := h.mailLimiter.Allow("pwdreset:" + c.ClientIP()); !allowed {
		httpapi.RateLimited(c, retryAfter)
		return
	}

	var req PasswordResetRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	token, err := h.accounts.CreatePasswordResetToken(c.Request.Context(), req.Email, 1*time.Hour)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "reset_request_failed", "Failed to process password reset request")
		return
	}

	if token != "" {
		normEmail := accountsdomain.NormalizeEmail(req.Email)
		mailBody := fmt.Sprintf("Use this token to reset your apelles password: %s", token)
		if err := h.dispatchMail(c.Request.Context(), normEmail, "Reset your password", accountsdomain.PurposePasswordReset, token, mailBody); err != nil {
			httpapi.Fail(c, http.StatusServiceUnavailable, "mail_delivery_failed", "Failed to deliver password reset email. Please retry later.")
			return
		}
	}

	// Always return accepted to prevent email enumeration.
	resp := PasswordResetResponse{
		Accepted: true,
	}
	if h.devExposeTokens && token != "" {
		resp.ResetToken = token
	}
	c.JSON(http.StatusOK, resp)
}

// ResetPassword godoc
// @Summary Reset password
// @Description Updates password using a valid reset token and invalidates existing user sessions.
// @Tags accounts
// @Accept json
// @Produce json
// @Param body body ResetPasswordRequest true "Reset token and new password"
// @Success 200 {object} ResetPasswordResponse
// @Failure 400 {object} ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/identity/password-resets [post]
// @ID identityResetPassword
func (h *Handler) ResetPassword(c *gin.Context) {
	var req ResetPasswordRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	_, err := h.accounts.ResetPasswordWithToken(c.Request.Context(), req.Token, req.NewPassword)
	if err != nil {
		if errors.Is(err, accountsdomain.ErrInvalidPassword) {
			httpapi.Fail(c, http.StatusBadRequest, "invalid_password", "Password exceeds the supported length")
			return
		}
		if errors.Is(err, accountsdomain.ErrTokenExpired) {
			httpapi.Fail(c, http.StatusBadRequest, "token_expired", "Reset token has expired")
			return
		}
		if errors.Is(err, accountsdomain.ErrTokenConsumed) {
			httpapi.Fail(c, http.StatusBadRequest, "token_consumed", "Reset token has already been used")
			return
		}
		if errors.Is(err, accountsdomain.ErrTokenNotFound) || errors.Is(err, accountsdomain.ErrTokenPurposeMismatch) || errors.Is(err, accountsdomain.ErrAccountNotFound) {
			httpapi.Fail(c, http.StatusBadRequest, "invalid_token", "Invalid reset token")
			return
		}
		httpapi.Fail(c, http.StatusServiceUnavailable, "identity_unavailable", "Account service temporarily unavailable")
		return
	}

	c.JSON(http.StatusOK, ResetPasswordResponse{
		Updated: true,
	})
}
