// Package http binds endpoints for the identity module.
package http

import (
	accesshttp "github.com/StephenQiu30/apelles/backend/internal/identity/adapter/http/access"
	accountshttp "github.com/StephenQiu30/apelles/backend/internal/identity/adapter/http/accounts"
	"github.com/StephenQiu30/apelles/backend/internal/identity/adapter/http/auth"
	sessionshttp "github.com/StephenQiu30/apelles/backend/internal/identity/adapter/http/sessions"
	"github.com/gin-gonic/gin"
)

// Routes holds the HTTP handlers for the identity module.
type Routes struct {
	RequireSession gin.HandlerFunc
	Accounts       *accountshttp.Handler
	Sessions       *sessionshttp.Handler
	Access         *accesshttp.Handler
}

// RegisterRoutes adds identity endpoints to the application router.
func (r Routes) RegisterRoutes(router gin.IRouter) {
	api := router.Group("/api/identity", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
	})
	api.POST("/accounts", r.Accounts.Register)
	api.POST("/email-verifications", r.Accounts.VerifyEmail)
	api.POST("/password-reset-requests", r.Accounts.RequestPasswordReset)
	api.POST("/password-resets", r.Accounts.ResetPassword)
	api.POST("/sessions", r.Sessions.Login)
	api.DELETE("/sessions/current", r.Sessions.Logout)

	signedIn := api.Group("", r.RequireSession)
	signedIn.GET("/me", r.Sessions.GetCurrentUser)
	signedIn.PATCH("/me", r.Accounts.UpdateMe)
	signedIn.POST("/email-verification-requests", r.Accounts.ResendEmailVerification)
	signedIn.POST("/instructor-invitations/accept", r.Access.AcceptInstructorInvitation)

	admin := signedIn.Group("", auth.RequireAdmin)
	admin.GET("/accounts", r.Access.ListAccounts)
	admin.GET("/instructor-invitations", r.Access.ListInstructorInvitations)
	admin.POST("/instructor-invitations", r.Access.InviteInstructor)
	admin.DELETE("/instructor-invitations/:inviteId", r.Access.CancelInstructorInvitation)
	admin.PATCH("/accounts/:userId/status", r.Access.SetAccountStatus)
	admin.DELETE("/accounts/:userId/instructor-role", r.Access.RevokeInstructor)
}
