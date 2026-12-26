package httpapi

import (
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

// ErrorResponse is the public error contract. Only pass safe messages to clients.
type ErrorResponse struct {
	Error             string `json:"error" example:"invalid_request"`
	Message           string `json:"message,omitempty" example:"Invalid input provided"`
	RequestID         string `json:"requestId,omitempty" example:"req_123456"`
	RetryAfterSeconds int    `json:"retryAfterSeconds,omitempty" example:"60"`
} // @name server.ErrorResponse

// NewError builds the public fields for adapters that retain extra contract fields.
func NewError(c *gin.Context, code, message string) ErrorResponse {
	return ErrorResponse{Error: code, Message: message, RequestID: RequestID(c.Request.Context())}
}

// Fail aborts the remaining handlers without exposing a Go error.
func Fail(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, NewError(c, code, message))
}

// RateLimited keeps the retry header and the JSON response in sync.
func RateLimited(c *gin.Context, retryAfter time.Duration) {
	seconds := max(1, int(math.Ceil(retryAfter.Seconds())))
	c.Header("Retry-After", strconv.Itoa(seconds))
	body := NewError(c, "rate_limited", "Too many requests, please try again later")
	body.RetryAfterSeconds = seconds
	c.AbortWithStatusJSON(http.StatusTooManyRequests, body)
}
