package orders

import (
	"errors"
	"net/http"
	"strconv"

	authhttp "github.com/StephenQiu30/apelles/backend/internal/commerce/adapter/http/auth"
	ordersapp "github.com/StephenQiu30/apelles/backend/internal/commerce/application/orders"
	ordersdomain "github.com/StephenQiu30/apelles/backend/internal/commerce/domain/orders"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

// Handler manages order and pricing endpoints.
type Handler struct {
	store    ordersapp.Store
	resolver authhttp.Resolver
}

// NewHandler creates an orders Handler.
func NewHandler(store ordersapp.Store, resolver authhttp.Resolver) *Handler {
	return &Handler{
		store:    store,
		resolver: resolver,
	}
}

// SetCoursePrice sets or updates the commercial price for a course.
// @Summary Set course purchase price (Admin)
// @Security SessionCookie
// @Tags Commerce
// @Accept json
// @Produce json
// @Param id path string true "Course ID"
// @Param request body SetPriceRequest true "Price details"
// @Success 200 {object} PriceResponse
// @Failure 400,401,403,409,413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceSetCoursePrice
// @Router /api/commerce/courses/{id}/price [post]
func (h *Handler) SetCoursePrice(c *gin.Context) {
	principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
	if !ok {
		return
	}
	if !principal.IsAdmin() {
		httpapi.Fail(c, http.StatusForbidden, authhttp.ErrForbidden.Error(), "")
		return
	}

	courseID := c.Param("id")
	var req SetPriceRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	price, err := h.store.SetCoursePrice(c.Request.Context(), courseID, *req.AmountMinor, req.Currency, req.ExpectedVersion)
	if err != nil {
		switch {
		case errors.Is(err, ordersdomain.ErrVersionConflict):
			httpapi.Fail(c, http.StatusConflict, ordersdomain.ErrVersionConflict.Error(), "")
		case errors.Is(err, ordersdomain.ErrInvalidAmount):
			httpapi.Fail(c, http.StatusBadRequest, ordersdomain.ErrInvalidAmount.Error(), "")
		case errors.Is(err, ordersdomain.ErrUnsupportedCurrency):
			httpapi.Fail(c, http.StatusBadRequest, ordersdomain.ErrUnsupportedCurrency.Error(), "")
		default:
			httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		}
		return
	}

	c.JSON(http.StatusOK, PriceResponse{
		CourseID:    price.CourseID,
		AmountMinor: price.AmountMinor,
		Currency:    price.Currency,
		Version:     price.Version,
		UpdatedAt:   price.UpdatedAt,
	})
}

// GetCoursePrice gets the current price of a course.
// @Summary Get course price
// @Tags Commerce
// @Produce json
// @Param id path string true "Course ID"
// @Success 200 {object} PriceResponse
// @Failure 404,500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceGetCoursePrice
// @Router /api/commerce/courses/{id}/price [get]
func (h *Handler) GetCoursePrice(c *gin.Context) {
	courseID := c.Param("id")
	price, err := h.store.GetCoursePrice(c.Request.Context(), courseID)
	if err != nil {
		if errors.Is(err, ordersdomain.ErrPriceNotFound) {
			httpapi.Fail(c, http.StatusNotFound, ordersdomain.ErrPriceNotFound.Error(), "")
			return
		}
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		return
	}

	c.JSON(http.StatusOK, PriceResponse{
		CourseID:    price.CourseID,
		AmountMinor: price.AmountMinor,
		Currency:    price.Currency,
		Version:     price.Version,
		UpdatedAt:   price.UpdatedAt,
	})
}

// CreateOrder initiates a course purchase transaction.
// @Summary Create course order
// @Security SessionCookie
// @Tags Commerce
// @Accept json
// @Produce json
// @Param request body CreateOrderRequest true "Order creation payload"
// @Success 201 {object} OrderResponse
// @Failure 400,401,403,404,409,413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceCreateOrder
// @Router /api/commerce/orders [post]
func (h *Handler) CreateOrder(c *gin.Context) {
	principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
	if !ok {
		return
	}
	if !principal.EmailVerified {
		httpapi.Fail(c, http.StatusForbidden, authhttp.ErrEmailNotVerified.Error(), "")
		return
	}

	var req CreateOrderRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	order, err := h.store.CreateOrder(c.Request.Context(), principal.UserID, req.CourseID, req.IdempotencyKey)
	if err != nil {
		switch {
		case errors.Is(err, ordersdomain.ErrAlreadyEntitled):
			httpapi.Fail(c, http.StatusConflict, ordersdomain.ErrAlreadyEntitled.Error(), "")
		case errors.Is(err, ordersdomain.ErrIdempotencyMismatch):
			httpapi.Fail(c, http.StatusConflict, ordersdomain.ErrIdempotencyMismatch.Error(), "")
		case errors.Is(err, ordersdomain.ErrCourseNotForSale):
			httpapi.Fail(c, http.StatusConflict, ordersdomain.ErrCourseNotForSale.Error(), "")
		case errors.Is(err, ordersdomain.ErrCourseNotFound):
			httpapi.Fail(c, http.StatusNotFound, ordersdomain.ErrCourseNotFound.Error(), "")
		case errors.Is(err, ordersdomain.ErrPriceNotFound):
			httpapi.Fail(c, http.StatusNotFound, ordersdomain.ErrPriceNotFound.Error(), "")
		case errors.Is(err, ordersdomain.ErrFreeCourseOrderNotAllowed):
			httpapi.Fail(c, http.StatusBadRequest, ordersdomain.ErrFreeCourseOrderNotAllowed.Error(), "")
		case errors.Is(err, ordersdomain.ErrUpstreamUnavailable):
			httpapi.Fail(c, http.StatusServiceUnavailable, ordersdomain.ErrUpstreamUnavailable.Error(), "")
		default:
			httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		}
		return
	}

	c.JSON(http.StatusCreated, orderToResponse(order))
}

// GetOrder fetches order transaction details.
// @Summary Get order details
// @Security SessionCookie
// @Tags Commerce
// @Produce json
// @Param id path string true "Order ID"
// @Success 200 {object} OrderResponse
// @Failure 401,403,404,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceGetOrder
// @Router /api/commerce/orders/{id} [get]
func (h *Handler) GetOrder(c *gin.Context) {
	principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
	if !ok {
		return
	}

	orderID := c.Param("id")
	order, err := h.store.GetOrder(c.Request.Context(), orderID)
	if err != nil {
		if errors.Is(err, ordersdomain.ErrOrderNotFound) {
			httpapi.Fail(c, http.StatusNotFound, ordersdomain.ErrOrderNotFound.Error(), "")
			return
		}
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		return
	}

	if order.UserID != principal.UserID && !principal.IsAdmin() {
		httpapi.Fail(c, http.StatusForbidden, ordersdomain.ErrPermissionDenied.Error(), "")
		return
	}

	c.JSON(http.StatusOK, orderToResponse(order))
}

// ListOrders lists orders belonging to the authenticated user.
// @Summary List current user orders
// @Security SessionCookie
// @Tags Commerce
// @Produce json
// @Param page query int false "Page number"
// @Param limit query int false "Page size"
// @Success 200 {object} OrderListResponse
// @Failure 401,403,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceListOrders
// @Router /api/commerce/orders [get]
func (h *Handler) ListOrders(c *gin.Context) {
	principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
	if !ok {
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

	items, total, err := h.store.ListOrders(c.Request.Context(), principal.UserID, page, limit)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		return
	}

	respList := make([]OrderResponse, 0, len(items))
	for _, o := range items {
		respList = append(respList, orderToResponse(o))
	}

	c.JSON(http.StatusOK, OrderListResponse{
		Items: respList,
		Total: total,
		Page:  page,
		Limit: limit,
	})
}

// CancelOrder cancels a pending_payment order owned by the authenticated user.
// @Summary Cancel pending payment order
// @Security SessionCookie
// @Tags Commerce
// @Produce json
// @Param id path string true "Order ID"
// @Success 200 {object} OrderResponse
// @Failure 401,403,404,409,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID commerceCancelOrder
// @Router /api/commerce/orders/{id}/cancel [post]
func (h *Handler) CancelOrder(c *gin.Context) {
	principal, ok := authhttp.ResolvePrincipal(c, h.resolver)
	if !ok {
		return
	}

	orderID := c.Param("id")
	order, err := h.store.CancelOrder(c.Request.Context(), principal.UserID, orderID)
	if err != nil {
		switch {
		case errors.Is(err, ordersdomain.ErrOrderNotFound):
			httpapi.Fail(c, http.StatusNotFound, ordersdomain.ErrOrderNotFound.Error(), "")
		case errors.Is(err, ordersdomain.ErrPermissionDenied):
			httpapi.Fail(c, http.StatusForbidden, ordersdomain.ErrPermissionDenied.Error(), "")
		case errors.Is(err, ordersdomain.ErrOrderNotPending):
			httpapi.Fail(c, http.StatusConflict, ordersdomain.ErrOrderNotPending.Error(), "")
		default:
			httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		}
		return
	}

	c.JSON(http.StatusOK, orderToResponse(order))
}

func orderToResponse(o *ordersdomain.Order) OrderResponse {
	return OrderResponse{
		ID:             o.ID,
		UserID:         o.UserID,
		CourseID:       o.CourseID,
		CourseTitle:    o.CourseTitle,
		AmountMinor:    o.AmountMinor,
		Currency:       o.Currency,
		Status:         string(o.Status),
		IdempotencyKey: o.IdempotencyKey,
		PolicyVersion:  o.PolicyVersion,
		PaidAt:         o.PaidAt,
		CreatedAt:      o.CreatedAt,
		UpdatedAt:      o.UpdatedAt,
	}
}
