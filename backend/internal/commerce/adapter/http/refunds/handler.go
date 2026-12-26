package refunds

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	authhttp "github.com/StephenQiu30/apelles/backend/internal/commerce/adapter/http/auth"
	ordersapp "github.com/StephenQiu30/apelles/backend/internal/commerce/application/orders"
	refundsapp "github.com/StephenQiu30/apelles/backend/internal/commerce/application/refunds"
	ordersdomain "github.com/StephenQiu30/apelles/backend/internal/commerce/domain/orders"
	refundsdomain "github.com/StephenQiu30/apelles/backend/internal/commerce/domain/refunds"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

// Handler manages refund HTTP endpoints.
type Handler struct {
	store         refundsapp.Store
	orderStore    ordersapp.Store
	resolver      authhttp.Resolver
	webhookSecret string
}

// NewHandler creates a refunds Handler.
func NewHandler(store refundsapp.Store, orderStore ordersapp.Store, resolver authhttp.Resolver, webhookSecret string) *Handler {
	return &Handler{
		store:         store,
		orderStore:    orderStore,
		resolver:      resolver,
		webhookSecret: webhookSecret,
	}
}

// ApplyRefund submits a 7x24h or out-of-window exception refund request for a paid order.
// @Summary Apply for order refund
// @Description Allows full refund within 7x24h of actual course availability, or out-of-window exception manual review.
// @Security SessionCookie
// @Tags Commerce
// @Accept json
// @Produce json
// @Param id path string true "Order ID"
// @Param request body ApplyRefundRequest true "Refund application payload"
// @Success 201 {object} RefundResponse
// @Failure 400,401,403,404,413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceApplyRefund
// @Router /api/commerce/orders/{id}/refunds [post]
func (h *Handler) ApplyRefund(c *gin.Context) {
	principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
	if !ok {
		return
	}

	orderID := c.Param("id")
	var req ApplyRefundRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	app, err := h.store.ApplyRefund(c.Request.Context(), principal.UserID, orderID, req.Reason, req.ExceptionType)
	if err != nil {
		switch {
		case errors.Is(err, ordersdomain.ErrOrderNotFound):
			httpapi.Fail(c, http.StatusNotFound, ordersdomain.ErrOrderNotFound.Error(), "")
		case errors.Is(err, refundsdomain.ErrPermissionDenied):
			httpapi.Fail(c, http.StatusForbidden, refundsdomain.ErrPermissionDenied.Error(), "")
		case errors.Is(err, refundsdomain.ErrDeliveryEvidenceUnavailable):
			httpapi.Fail(c, http.StatusServiceUnavailable, refundsdomain.ErrDeliveryEvidenceUnavailable.Error(), "")
		case errors.Is(err, refundsdomain.ErrRefundWindowExpired):
			httpapi.Fail(c, http.StatusBadRequest, refundsdomain.ErrRefundWindowExpired.Error(), "")
		case errors.Is(err, refundsdomain.ErrOrderNotEligible):
			httpapi.Fail(c, http.StatusBadRequest, refundsdomain.ErrOrderNotEligible.Error(), "")
		case errors.Is(err, refundsdomain.ErrInvalidExceptionType):
			httpapi.Fail(c, http.StatusBadRequest, refundsdomain.ErrInvalidExceptionType.Error(), "")
		default:
			httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		}
		return
	}

	c.JSON(http.StatusCreated, refundToResponse(app))
}

// ListOrderRefunds lists refund applications for a specific order owned by the user or viewed by admin.
// @Summary List refund applications for an order
// @Security SessionCookie
// @Tags Commerce
// @Produce json
// @Param id path string true "Order ID"
// @Success 200 {array} RefundResponse
// @Failure 401,403,404,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceListOrderRefunds
// @Router /api/commerce/orders/{id}/refunds [get]
func (h *Handler) ListOrderRefunds(c *gin.Context) {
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
		httpapi.Fail(c, http.StatusForbidden, refundsdomain.ErrPermissionDenied.Error(), "")
		return
	}

	items, err := h.store.ListRefundsByOrder(c.Request.Context(), orderID)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		return
	}

	resp := make([]RefundResponse, 0, len(items))
	for _, r := range items {
		resp = append(resp, refundToResponse(r))
	}
	c.JSON(http.StatusOK, resp)
}

// GetRefund returns the status and progress of a refund application (owner or admin only).
// @Summary Get refund application details
// @Security SessionCookie
// @Tags Commerce
// @Produce json
// @Param id path string true "Refund ID"
// @Success 200 {object} RefundResponse
// @Failure 401,403,404,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceGetRefund
// @Router /api/commerce/refunds/{id} [get]
func (h *Handler) GetRefund(c *gin.Context) {
	principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
	if !ok {
		return
	}

	refID := c.Param("id")
	app, err := h.store.GetRefund(c.Request.Context(), refID)
	if err != nil {
		if errors.Is(err, refundsdomain.ErrRefundNotFound) {
			httpapi.Fail(c, http.StatusNotFound, refundsdomain.ErrRefundNotFound.Error(), "")
			return
		}
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		return
	}

	if app.UserID != principal.UserID && !principal.IsAdmin() {
		httpapi.Fail(c, http.StatusForbidden, refundsdomain.ErrPermissionDenied.Error(), "")
		return
	}

	c.JSON(http.StatusOK, refundToResponse(app))
}

// CancelRefund allows the applicant to withdraw a pending_review refund application.
// @Summary Withdraw pending refund application
// @Security SessionCookie
// @Tags Commerce
// @Accept json
// @Produce json
// @Param id path string true "Refund ID"
// @Param request body CancelRefundRequest false "Optional optimistic version"
// @Success 200 {object} RefundResponse
// @Failure 400,401,403,404,409,413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceCancelRefund
// @Router /api/commerce/refunds/{id}/cancel [post]
func (h *Handler) CancelRefund(c *gin.Context) {
	principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
	if !ok {
		return
	}

	var req CancelRefundRequest
	if !httpapi.BindOptionalJSON(c, &req) {
		return
	}

	refID := c.Param("id")
	app, err := h.store.CancelRefund(c.Request.Context(), principal.UserID, refID, req.ExpectedVersion)
	if err != nil {
		switch {
		case errors.Is(err, refundsdomain.ErrRefundNotFound):
			httpapi.Fail(c, http.StatusNotFound, refundsdomain.ErrRefundNotFound.Error(), "")
		case errors.Is(err, refundsdomain.ErrPermissionDenied):
			httpapi.Fail(c, http.StatusForbidden, refundsdomain.ErrPermissionDenied.Error(), "")
		case errors.Is(err, refundsdomain.ErrRefundNotPending):
			httpapi.Fail(c, http.StatusConflict, refundsdomain.ErrRefundNotPending.Error(), "")
		case errors.Is(err, refundsdomain.ErrVersionConflict):
			httpapi.Fail(c, http.StatusConflict, refundsdomain.ErrVersionConflict.Error(), "")
		default:
			httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		}
		return
	}

	c.JSON(http.StatusOK, refundToResponse(app))
}

// ReviewRefund executes admin approval or rejection of a pending_review refund.
// @Summary Review refund application (Admin)
// @Description Approving moves refund to approved/submitting while keeping entitlement active until channel confirmation succeeds.
// @Security SessionCookie
// @Tags Commerce
// @Accept json
// @Produce json
// @Param id path string true "Refund ID"
// @Param request body ReviewRefundRequest true "Review decision"
// @Success 200 {object} RefundResponse
// @Failure 400,401,403,404,409,413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceReviewRefund
// @Router /api/commerce/refunds/{id}/review [post]
func (h *Handler) ReviewRefund(c *gin.Context) {
	principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
	if !ok {
		return
	}
	if !principal.IsAdmin() {
		httpapi.Fail(c, http.StatusForbidden, refundsdomain.ErrPermissionDenied.Error(), "")
		return
	}

	refID := c.Param("id")
	var req ReviewRefundRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	if req.Decision != "approved" && req.Decision != "rejected" {
		httpapi.Fail(c, http.StatusBadRequest, refundsdomain.ErrInvalidReviewDecision.Error(), "")
		return
	}

	app, err := h.store.ReviewRefund(c.Request.Context(), principal.UserID, refID, req.Decision, req.Reason, req.ExpectedVersion)
	if err != nil {
		switch {
		case errors.Is(err, refundsdomain.ErrRefundNotFound):
			httpapi.Fail(c, http.StatusNotFound, refundsdomain.ErrRefundNotFound.Error(), "")
		case errors.Is(err, refundsdomain.ErrVersionConflict):
			httpapi.Fail(c, http.StatusConflict, refundsdomain.ErrVersionConflict.Error(), "")
		case errors.Is(err, refundsdomain.ErrRefundNotPending):
			httpapi.Fail(c, http.StatusConflict, refundsdomain.ErrRefundNotPending.Error(), "")
		case errors.Is(err, refundsdomain.ErrInvalidReviewDecision):
			httpapi.Fail(c, http.StatusBadRequest, refundsdomain.ErrInvalidReviewDecision.Error(), "")
		default:
			httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		}
		return
	}

	c.JSON(http.StatusOK, refundToResponse(app))
}

// ConfirmChannelRefund confirms the payment channel execution result of an approved refund.
// @Summary Confirm refund channel execution result (Channel callback or Admin)
// @Description Updates channelState (success/failed/unknown). Only on success is the order entitlement revoked and order marked refunded.
// @Tags Commerce
// @Accept json
// @Produce json
// @Param id path string true "Refund ID"
// @Param X-Webhook-Signature header string false "Optional HMAC-SHA256 hex signature"
// @Param request body ChannelConfirmRefundRequest true "Channel refund result"
// @Success 200 {object} RefundResponse
// @Failure 400,401,403,404,409,413,500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceConfirmRefundChannel
// @Router /api/commerce/refunds/{id}/channel-confirm [post]
func (h *Handler) ConfirmChannelRefund(c *gin.Context) {
	refID := c.Param("id")
	var req ChannelConfirmRefundRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	sig := strings.TrimSpace(req.Signature)
	if sig == "" {
		sig = strings.TrimSpace(c.GetHeader("X-Webhook-Signature"))
	}
	authorized := sig != "" && refundsapp.VerifyChannelConfirmSignature(h.webhookSecret, refID, req.ChannelRefundID, req.Status, sig)
	if !authorized {
		principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
		if !ok {
			return
		}
		if !principal.IsAdmin() {
			httpapi.Fail(c, http.StatusForbidden, refundsdomain.ErrPermissionDenied.Error(), "")
			return
		}
	}

	status := refundsdomain.ChannelState(strings.TrimSpace(req.Status))
	if status != refundsdomain.ChannelSuccess && status != refundsdomain.ChannelFailed && status != refundsdomain.ChannelUnknown {
		httpapi.Fail(c, http.StatusBadRequest, refundsdomain.ErrInvalidChannelState.Error(), "")
		return
	}

	app, err := h.store.ConfirmChannelRefund(c.Request.Context(), refID, status, req.ChannelRefundID, req.FailureReason, req.ExpectedVersion)
	if err != nil {
		switch {
		case errors.Is(err, refundsdomain.ErrRefundNotFound):
			httpapi.Fail(c, http.StatusNotFound, refundsdomain.ErrRefundNotFound.Error(), "")
		case errors.Is(err, refundsdomain.ErrRefundNotApproved):
			httpapi.Fail(c, http.StatusConflict, refundsdomain.ErrRefundNotApproved.Error(), "")
		case errors.Is(err, refundsdomain.ErrRefundTerminalState):
			httpapi.Fail(c, http.StatusConflict, refundsdomain.ErrRefundTerminalState.Error(), "")
		case errors.Is(err, refundsdomain.ErrVersionConflict):
			httpapi.Fail(c, http.StatusConflict, refundsdomain.ErrVersionConflict.Error(), "")
		case errors.Is(err, refundsdomain.ErrInvalidChannelState):
			httpapi.Fail(c, http.StatusBadRequest, refundsdomain.ErrInvalidChannelState.Error(), "")
		default:
			httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		}
		return
	}

	c.JSON(http.StatusOK, refundToResponse(app))
}

// ListRefunds returns paginated refund applications for admin review.
// @Summary List refund applications (Admin)
// @Security SessionCookie
// @Tags Commerce
// @Produce json
// @Param page query int false "Page number"
// @Param limit query int false "Page size"
// @Success 200 {object} RefundListResponse
// @Failure 401,403,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceListRefunds
// @Router /api/commerce/refunds [get]
func (h *Handler) ListRefunds(c *gin.Context) {
	principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
	if !ok {
		return
	}
	if !principal.IsAdmin() {
		httpapi.Fail(c, http.StatusForbidden, refundsdomain.ErrPermissionDenied.Error(), "")
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit < 1 || limit > 100 {
		limit = 20
	}

	items, total, err := h.store.ListRefunds(c.Request.Context(), page, limit)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		return
	}

	resp := make([]RefundResponse, 0, len(items))
	for _, r := range items {
		resp = append(resp, refundToResponse(r))
	}

	c.JSON(http.StatusOK, RefundListResponse{
		Items: resp,
		Total: total,
		Page:  page,
		Limit: limit,
	})
}

func refundToResponse(r *refundsdomain.RefundApplication) RefundResponse {
	return RefundResponse{
		ID:                   r.ID,
		OrderID:              r.OrderID,
		UserID:               r.UserID,
		Reason:               r.Reason,
		ExceptionType:        r.ExceptionType,
		IsOutOfWindow:        r.IsOutOfWindow,
		AmountMinor:          r.AmountMinor,
		ApplicationState:     string(r.ApplicationState),
		ChannelState:         string(r.ChannelState),
		ChannelRefundID:      r.ChannelRefundID,
		ChannelFailureReason: r.ChannelFailureReason,
		ReviewerID:           r.ReviewerID,
		ReviewedAt:           r.ReviewedAt,
		RejectionReason:      r.RejectionReason,
		Version:              r.Version,
		FirstAvailableAt:     r.FirstAvailableAt,
		Deadline:             r.Deadline,
		CreatedAt:            r.CreatedAt,
		UpdatedAt:            r.UpdatedAt,
	}
}
