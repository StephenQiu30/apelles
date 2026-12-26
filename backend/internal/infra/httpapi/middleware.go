// Package httpapi provides transport behavior shared by the Gin adapters.
package httpapi

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

type requestIDKey struct{}

// RequestID returns the server-generated identifier for this HTTP request.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// Identify assigns a fresh ID independently of client headers and business keys.
func Identify(c *gin.Context) {
	id := rand.Text()
	c.Header("X-Request-ID", id)
	c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), requestIDKey{}, id))
	c.Next()
}

// SameOrigin rejects unsafe browser requests from another origin. Non-browser
// clients still have to pass the route's session or service checks.
func SameOrigin() gin.HandlerFunc {
	protection := http.NewCrossOriginProtection()
	return func(c *gin.Context) {
		if protection.Check(c.Request) != nil {
			Fail(c, http.StatusForbidden, "origin_forbidden", "Cross-origin request denied")
			return
		}
		c.Next()
	}
}

// Recover never logs bodies, credentials, raw URLs or recovered values.
func Recover(c *gin.Context) {
	defer func() {
		if recovered := recover(); recovered != nil {
			c.Abort()
			ctx := c.Request.Context()
			slog.ErrorContext(ctx, "HTTP handler panic", "requestId", RequestID(ctx), "route", c.FullPath())
			if !c.Writer.Written() {
				Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
			}
		}
	}()
	c.Next()
	if status := c.Writer.Status(); status >= 500 {
		ctx := c.Request.Context()
		slog.ErrorContext(ctx, "HTTP request failed", "requestId", RequestID(ctx), "route", c.FullPath(), "status", status)
	}
}
