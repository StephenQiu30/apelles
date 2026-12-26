package payments

import (
	"errors"
	"net/http"
	"strings"

	authhttp "github.com/StephenQiu30/apelles/backend/internal/commerce/adapter/http/auth"
	ordersapp "github.com/StephenQiu30/apelles/backend/internal/commerce/application/orders"
	paymentsapp "github.com/StephenQiu30/apelles/backend/internal/commerce/application/payments"
	ordersdomain "github.com/StephenQiu30/apelles/backend/internal/commerce/domain/orders"
	paymentsdomain "github.com/StephenQiu30/apelles/backend/internal/commerce/domain/payments"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

// Handler manages payment attempt HTTP endpoints.
type Handler struct {
	paymentStore paymentsapp.Store
	orderStore   ordersapp.Store
	resolver     authhttp.Resolver
}

// NewHandler creates a payments Handler.
func NewHandler(paymentStore paymentsapp.Store, orderStore ordersapp.Store, resolver authhttp.Resolver) *Handler {
	return &Handler{
		paymentStore: paymentStore,
		orderStore:   orderStore,
		resolver:     resolver,
	}
}

// CreatePaymentAttempt initiates a payment attempt on an existing order.
// @Summary Create payment attempt
// @Security SessionCookie
// @Tags Commerce
// @Accept json
// @Produce json
// @Param id path string true "Order ID"
// @Param request body CreatePaymentAttemptRequest true "Payment attempt payload"
// @Success 201 {object} PaymentAttemptResponse
// @Failure 400,401,403,404,409,413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceCreatePaymentAttempt
// @Router /api/commerce/orders/{id}/payment-attempts [post]
func (h *Handler) CreatePaymentAttempt(c *gin.Context) {
	principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
	if !ok {
		return
	}

	orderID := c.Param("id")
	var req CreatePaymentAttemptRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	order, err := h.orderStore.GetOrder(c.Request.Context(), orderID)
	if err != nil {
		if errors.Is(err, ordersdomain.ErrOrderNotFound) {
			httpapi.Fail(c, http.StatusNotFound, ordersdomain.ErrOrderNotFound.Error(), "")
			return
		}
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		return
	}

	if order.UserID != principal.UserID && !principal.IsAdmin() {
		httpapi.Fail(c, http.StatusForbidden, authhttp.ErrForbidden.Error(), "")
		return
	}

	if order.Status != ordersdomain.StatusPendingPayment {
		httpapi.Fail(c, http.StatusConflict, paymentsdomain.ErrOrderNotPending.Error(), "")
		return
	}

	att, err := h.paymentStore.CreatePaymentAttempt(c.Request.Context(), orderID, req.Channel, order.AmountMinor, order.Currency)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		return
	}

	resp := attemptToResponse(att)
	resp.PaymentAction = "mock_gateway_redirect_url"
	c.JSON(http.StatusCreated, resp)
}

// ConfirmPaymentWebhook processes payment callback facts from a channel with HMAC-SHA256 verification.
// @Summary Handle payment callback confirmation
// @Description Enforces HMAC-SHA256 signature verification, amount/currency matching, and out-of-order conflict rejection.
// @Tags Commerce
// @Accept json
// @Produce json
// @Param X-Webhook-Signature header string false "Optional HMAC-SHA256 hex signature"
// @Param request body WebhookConfirmationRequest true "Payment callback fact"
// @Success 200 {object} PaymentAttemptResponse
// @Failure 400,404,409,413,422,500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceHandlePaymentWebhook
// @Router /api/commerce/payments/webhook [post]
func (h *Handler) ConfirmPaymentWebhook(c *gin.Context) {
	var req WebhookConfirmationRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	sig := strings.TrimSpace(req.Signature)
	if sig == "" {
		sig = strings.TrimSpace(c.GetHeader("X-Webhook-Signature"))
	}

	att, err := h.paymentStore.ConfirmPayment(
		c.Request.Context(),
		req.OrderID,
		req.Channel,
		req.ChannelOrderID,
		req.AmountMinor,
		req.Currency,
		sig,
	)
	if err != nil {
		switch {
		case errors.Is(err, paymentsdomain.ErrInvalidPaymentFacts):
			httpapi.Fail(c, http.StatusUnprocessableEntity, paymentsdomain.ErrInvalidPaymentFacts.Error(), "")
		case errors.Is(err, ordersdomain.ErrOrderNotFound):
			httpapi.Fail(c, http.StatusNotFound, ordersdomain.ErrOrderNotFound.Error(), "")
		case errors.Is(err, paymentsdomain.ErrOrderStateConflict):
			httpapi.Fail(c, http.StatusConflict, paymentsdomain.ErrOrderStateConflict.Error(), "")
		default:
			httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		}
		return
	}

	c.JSON(http.StatusOK, attemptToResponse(att))
}

// ListPaymentAttempts returns all payment attempts for an order.
// @Summary List payment attempts for order
// @Security SessionCookie
// @Tags Commerce
// @Produce json
// @Param id path string true "Order ID"
// @Success 200 {array} PaymentAttemptResponse
// @Failure 401,403,404,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceListPaymentAttempts
// @Router /api/commerce/orders/{id}/payment-attempts [get]
func (h *Handler) ListPaymentAttempts(c *gin.Context) {
	principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
	if !ok {
		return
	}

	orderID := c.Param("id")
	order, err := h.orderStore.GetOrder(c.Request.Context(), orderID)
	if err != nil {
		if errors.Is(err, ordersdomain.ErrOrderNotFound) {
			httpapi.Fail(c, http.StatusNotFound, ordersdomain.ErrOrderNotFound.Error(), "")
			return
		}
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		return
	}

	if order.UserID != principal.UserID && !principal.IsAdmin() {
		httpapi.Fail(c, http.StatusForbidden, authhttp.ErrForbidden.Error(), "")
		return
	}

	attempts, err := h.paymentStore.ListAttemptsByOrder(c.Request.Context(), orderID)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		return
	}

	resp := make([]PaymentAttemptResponse, 0, len(attempts))
	for _, a := range attempts {
		resp = append(resp, attemptToResponse(a))
	}

	c.JSON(http.StatusOK, resp)
}

// GetPaymentStatus actively queries payment status and reconciles unknown attempts.
// @Summary Query and recover order payment status
// @Security SessionCookie
// @Tags Commerce
// @Produce json
// @Param id path string true "Order ID"
// @Success 200 {object} PaymentStatusResponse
// @Failure 401,403,404,409,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceGetPaymentStatus
// @Router /api/commerce/orders/{id}/payment-status [get]
func (h *Handler) GetPaymentStatus(c *gin.Context) {
	principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
	if !ok {
		return
	}

	orderID := c.Param("id")
	order, err := h.orderStore.GetOrder(c.Request.Context(), orderID)
	if err != nil {
		if errors.Is(err, ordersdomain.ErrOrderNotFound) {
			httpapi.Fail(c, http.StatusNotFound, ordersdomain.ErrOrderNotFound.Error(), "")
			return
		}
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		return
	}

	if order.UserID != principal.UserID && !principal.IsAdmin() {
		httpapi.Fail(c, http.StatusForbidden, authhttp.ErrForbidden.Error(), "")
		return
	}

	report, err := h.paymentStore.QueryPaymentStatus(c.Request.Context(), orderID)
	if err != nil {
		switch {
		case errors.Is(err, ordersdomain.ErrOrderNotFound):
			httpapi.Fail(c, http.StatusNotFound, ordersdomain.ErrOrderNotFound.Error(), "")
		case errors.Is(err, paymentsdomain.ErrOrderStateConflict):
			httpapi.Fail(c, http.StatusConflict, paymentsdomain.ErrOrderStateConflict.Error(), "")
		case errors.Is(err, paymentsdomain.ErrInvalidPaymentFacts):
			httpapi.Fail(c, http.StatusUnprocessableEntity, paymentsdomain.ErrInvalidPaymentFacts.Error(), "")
		default:
			httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		}
		return
	}

	var latestResp *PaymentAttemptResponse
	if report.LatestAttempt != nil {
		r := attemptToResponse(report.LatestAttempt)
		latestResp = &r
	}

	c.JSON(http.StatusOK, PaymentStatusResponse{
		OrderID:       report.OrderID,
		OrderStatus:   report.OrderStatus,
		PaymentStatus: report.PaymentStatus,
		LatestAttempt: latestResp,
		Recovered:     report.Recovered,
		Message:       report.Message,
		CheckedAt:     report.CheckedAt,
	})
}

func attemptToResponse(a *paymentsdomain.PaymentAttempt) PaymentAttemptResponse {
	return PaymentAttemptResponse{
		ID:             a.ID,
		OrderID:        a.OrderID,
		Channel:        a.Channel,
		ChannelOrderID: a.ChannelOrderID,
		AmountMinor:    a.AmountMinor,
		Currency:       a.Currency,
		Status:         string(a.Status),
		CreatedAt:      a.CreatedAt,
	}
}
