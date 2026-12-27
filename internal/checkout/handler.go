package checkout

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/cart"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/order"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/platform/server/middleware"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/product"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/shared/apierror"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/shared/response"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/shared/validator"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/shipping"
)

type Handler struct {
	cartService     cart.CartService
	checkoutService CheckoutService
	orderService    order.OrderService
	productService  product.ProductService
	jwtSecret       string
}

func NewCheckoutHandler(cartService cart.CartService, checkoutService CheckoutService, orderService order.OrderService, productService product.ProductService, jwtSecret string) *Handler {
	return &Handler{
		cartService:     cartService,
		checkoutService: checkoutService,
		orderService:    orderService,
		productService:  productService,
		jwtSecret:       jwtSecret,
	}
}

func (h *Handler) SetupRoutes(router fiber.Router) {
	// Shipping routes (authenticated)
	shipping := router.Group("/shipping")
	shipping.Use(middleware.OptionalAuth(h.jwtSecret))
	shipping.Post("/rates", h.GetShippingRates)
	shipping.Post("/validate-address", h.ValidateAddress)

	// Checkout routes (authenticated)
	checkout := router.Group("/checkout")
	checkout.Use(middleware.OptionalAuth(h.jwtSecret))
	checkout.Post("/summary", h.GetCheckoutSummary)
	checkout.Post("/", h.InitiateCheckout)
	checkout.Post("/release", h.ReleaseCheckout)
	checkout.Post("/refresh-cart", h.RefreshCart)
	checkout.Get("/confirm", h.GetCheckoutConfirm)

	// Admin manual order (registered here to avoid order↔checkout import cycle)
	adminOrders := router.Group("/orders", middleware.Auth(h.jwtSecret), middleware.RBAC("admin"))
	adminOrders.Post("/manual", h.CreateManualOrder)
	adminOrders.Post("/manual/invoice/send", h.SendManualOrderInvoice)
	adminOrders.Put("/drafts/items", h.UpdateDraftOrderItems)
}

func (h *Handler) extractIdentity(c *fiber.Ctx) (userID *string, sessionID *string) {
	if uid, ok := c.Locals("user_id").(string); ok && uid != "" {
		userID = &uid
	}
	if sid, ok := c.Locals("session_id").(string); ok && sid != "" {
		sessionID = &sid
	}
	return
}

// GetShippingRates godoc
// @Summary List live shipping rates via ShipStation
// @Tags Shipping
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body ShippingRatesRequest true "Shipping Rates Request"
// @Success 200 {object} response.Envelope{data=[]ShippingRateDTO}
// @Router /shipping/rates [post]
func (h *Handler) GetShippingRates(c *fiber.Ctx) error {
	uid, sid := h.extractIdentity(c)

	var req ShippingRatesRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Error(c, apierror.New(400, "invalid_request", "invalid request body"))
	}

	if req.Zip == "" {
		return response.Error(c, apierror.New(400, "invalid_request", "zip code is required"))
	}
	if req.Country == "" {
		req.Country = "US"
	}

	// Only admins (manual orders, draft edits) may rate from a warehouse other than the default.
	role, _ := c.Locals("role").(string)
	isAdmin := role == "admin"
	if !isAdmin {
		req.Origin = ""
	}

	rates, err := h.checkoutService.GetShippingRates(c.Context(), uid, sid, req)
	if err != nil {
		return response.Error(c, err)
	}
	if !isAdmin {
		for i := range rates {
			rates[i].Origins = nil
		}
	}
	return response.Success(c, fiber.StatusOK, "Shipping rates retrieved", rates)
}

// RefreshCart godoc
// @Summary Match the cart's ship-ready and pre-order split to current stock
// @Tags Checkout
// @Produce json
// @Security BearerAuth
// @Security SessionAuth
// @Success 200 {object} response.Envelope{data=map[string]interface{}}
// @Router /checkout/refresh-cart [post]
func (h *Handler) RefreshCart(c *fiber.Ctx) error {
	uid, sid := h.extractIdentity(c)
	change, err := h.checkoutService.RefreshCart(c.Context(), uid, sid)
	if err != nil {
		return response.Error(c, err)
	}
	return response.Success(c, fiber.StatusOK, "Cart refreshed", fiber.Map{"change": change})
}

// GetCheckoutSummary godoc
// @Summary Get checkout summary
// @Tags Checkout
// @Accept json
// @Produce json
// @Security BearerAuth
// @Security SessionAuth
// @Param request body CheckoutSummaryRequest true "Checkout Summary Request"
// @Success 200 {object} response.Envelope{data=CheckoutSummaryResponse}
// @Router /checkout/summary [post]
func (h *Handler) GetCheckoutSummary(c *fiber.Ctx) error {
	var req CheckoutSummaryRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Error(c, err)
	}
	if err := validator.ValidateStruct(&req); err != nil {
		return response.Error(c, err)
	}

	uid, sid := h.extractIdentity(c)

	cartRes, err := h.cartService.GetCartResponse(c.Context(), uid, sid)
	if err != nil {
		return response.Error(c, err)
	}

	shippingCost := 0.0
	estimatedArrival := ""
	shippingPreorder := 0.0

	country := req.Country
	if country == "" {
		country = "US"
	}

	var shipReadyLookupErr *ShippingLookupError
	var preOrderLookupErr *ShippingLookupError

	if req.Zip != "" {
		if len(cartRes.ShipReady) > 0 {
			ratesReq := summaryRatesRequest(req, country, "ship_ready")
			rates, rateErr := h.checkoutService.GetShippingRates(c.Context(), uid, sid, ratesReq)
			if rateErr != nil {
				slog.WarnContext(c.Context(), "checkout summary: ship ready rate lookup failed", slog.Any("error", rateErr))
				shipReadyLookupErr = shippingLookupError(rateErr)
			} else if len(rates) > 0 {
				matched := h.matchSummaryRate(rates, req.ShippingMethod)
				if matched != nil {
					if cost, err := strconv.ParseFloat(matched.Cost, 64); err == nil {
						shippingCost = cost
					}
					if matched.DeliveryDays != nil {
						estimatedArrival = fmt.Sprintf("%d Days", *matched.DeliveryDays)
					}
				}
			} else {
				slog.WarnContext(c.Context(), "checkout summary: no ship ready rates returned")
			}
		}

		if len(cartRes.PreOrder) > 0 {
			ratesReq := summaryRatesRequest(req, country, "pre_order")
			rates, rateErr := h.checkoutService.GetShippingRates(c.Context(), uid, sid, ratesReq)
			if rateErr != nil {
				slog.WarnContext(c.Context(), "checkout summary: pre-order rate lookup failed", slog.Any("error", rateErr))
				preOrderLookupErr = shippingLookupError(rateErr)
			} else if len(rates) > 0 {
				matched := h.matchSummaryRate(rates, req.ShippingMethod)
				if matched != nil {
					if cost, err := strconv.ParseFloat(matched.Cost, 64); err == nil {
						shippingPreorder = cost
					}
				}
			} else {
				slog.WarnContext(c.Context(), "checkout summary: no pre-order rates returned")
			}
		}
	}

	var totalShipReady, preorderDeposit, preorderBalance float64
	fmt.Sscanf(cartRes.Summary.TotalShipReady, "%f", &totalShipReady)
	fmt.Sscanf(cartRes.Summary.TotalDeposit, "%f", &preorderDeposit)
	fmt.Sscanf(cartRes.Summary.TotalBalanceDue, "%f", &preorderBalance)

	res := &CheckoutSummaryResponse{}
	res.ShipReady.Items = cartRes.ShipReady
	res.ShipReady.Subtotal = cartRes.Summary.TotalShipReady

	res.PreOrder.Items = cartRes.PreOrder
	res.PreOrder.DepositSubtotal = cartRes.Summary.TotalDeposit
	res.PreOrder.BalanceSubtotal = cartRes.Summary.TotalBalanceDue

	res.Shipping.Method = req.ShippingMethod
	res.Shipping.Cost = fmt.Sprintf("%.2f", shippingCost)
	res.Shipping.EstimatedArrival = estimatedArrival
	res.Shipping.ShipReadyError = shipReadyLookupErr
	res.Shipping.PreOrderError = preOrderLookupErr

	shippingPreorderDeposit, shippingPreorderBalance := shipping.SplitHalf(shippingPreorder)

	dueNowTotal := totalShipReady + shippingCost + preorderDeposit + shippingPreorderDeposit
	res.DueNow.ShipReadyTotal = cartRes.Summary.TotalShipReady
	res.DueNow.Shipping = fmt.Sprintf("%.2f", shippingCost)
	res.DueNow.PreorderDeposit = cartRes.Summary.TotalDeposit
	res.DueNow.ShippingPreorderDeposit = fmt.Sprintf("%.2f", shippingPreorderDeposit)
	res.DueNow.Total = fmt.Sprintf("%.2f", dueNowTotal)

	dueAugustTotal := preorderBalance + shippingPreorderBalance
	res.DueAugust.PreorderBalance = cartRes.Summary.TotalBalanceDue
	res.DueAugust.ShippingPreorder = fmt.Sprintf("%.2f", shippingPreorderBalance)
	res.DueAugust.Total = fmt.Sprintf("%.2f", dueAugustTotal)

	res.Currency = "USD"

	return response.Success(c, fiber.StatusOK, "Checkout summary retrieved", res)
}

func summaryRatesRequest(req CheckoutSummaryRequest, country, segment string) ShippingRatesRequest {
	return ShippingRatesRequest{
		Name:     req.Name,
		Phone:    req.Phone,
		Address1: req.Address1,
		City:     req.City,
		State:    req.State,
		Zip:      req.Zip,
		Country:  country,
		Segment:  segment,
	}
}

func shippingLookupError(err error) *ShippingLookupError {
	var appErr *apierror.AppError
	if errors.As(err, &appErr) && appErr != nil {
		details, _ := appErr.Details.(map[string]string)
		return &ShippingLookupError{
			Code:    appErr.Code,
			Message: appErr.Message,
			Details: details,
		}
	}
	return &ShippingLookupError{
		Code:    shipping.CodeCarrierUnavailable,
		Message: "ShipStation is unavailable. Try again.",
	}
}

func addressValidationEnvelope(errs map[string]string) (code, message string) {
	type fieldCode struct {
		key  string
		code string
	}
	order := []fieldCode{
		{key: "zip", code: shipping.CodeAddressZipInvalid},
		{key: "city", code: shipping.CodeAddressCityMismatch},
		{key: "state", code: shipping.CodeAddressStateMismatch},
	}
	var codes []string
	var messages []string
	for _, item := range order {
		if msg := strings.TrimSpace(errs[item.key]); msg != "" {
			codes = append(codes, item.code)
			messages = append(messages, msg)
		}
	}
	if len(messages) == 0 {
		return "validation_error", "Address validation failed"
	}
	if len(codes) == 1 {
		return codes[0], messages[0]
	}
	return "validation_error", strings.Join(messages, " ")
}

func (h *Handler) matchSummaryRate(rates []ShippingRateDTO, shippingMethod string) *ShippingRateDTO {
	if shippingMethod != "" {
		for i := range rates {
			if rates[i].ServiceCode == shippingMethod {
				return &rates[i]
			}
		}
	}
	if len(rates) > 0 {
		return &rates[0]
	}
	return nil
}

// InitiateCheckout godoc
// @Summary Initiate Shopify checkout
// @Tags Checkout
// @Accept json
// @Produce json
// @Security BearerAuth
// @Security SessionAuth
// @Param request body InitiateCheckoutRequest true "Initiate Checkout Request"
// @Success 200 {object} response.Envelope{data=InitiateCheckoutResponse}
// @Router /checkout [post]
func (h *Handler) InitiateCheckout(c *fiber.Ctx) error {
	var req InitiateCheckoutRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Error(c, err)
	}
	if err := validator.ValidateStruct(&req); err != nil {
		return response.Error(c, err)
	}

	uid, sid := h.extractIdentity(c)

	// Guest must provide email if not logged in
	if uid == nil && req.Email == "" {
		return response.Error(c, apierror.New(400, "validation_error", "email is required for guest checkout"))
	}

	res, err := h.checkoutService.InitiateCheckout(c.Context(), uid, sid, req)
	if err != nil {
		return response.Error(c, err)
	}
	return response.Success(c, fiber.StatusOK, "Checkout initiated", res)
}

// CreateManualOrder godoc
// @Summary Create a manual order invoice (admin)
// @Tags Order
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body ManualOrderRequest true "Manual Order Request"
// @Success 201 {object} response.Envelope{data=ManualOrderResponse}
// @Router /orders/manual [post]
func (h *Handler) CreateManualOrder(c *fiber.Ctx) error {
	var req ManualOrderRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Error(c, apierror.New(400, "invalid_request", "invalid request body"))
	}
	if err := validator.ValidateStruct(&req); err != nil {
		return response.Error(c, err)
	}

	res, err := h.checkoutService.CreateManualOrder(c.Context(), req)
	if err != nil {
		return response.Error(c, err)
	}

	return response.Success(c, fiber.StatusCreated, "Manual order invoice created successfully", res)
}

// SendManualOrderInvoice godoc
// @Summary Send a manual order invoice email (admin)
// @Tags Order
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body SendManualOrderInvoiceRequest true "Send Invoice Request"
// @Success 200 {object} response.Envelope{data=SendManualOrderInvoiceResponse}
// @Router /orders/manual/invoice/send [post]
func (h *Handler) SendManualOrderInvoice(c *fiber.Ctx) error {
	var req SendManualOrderInvoiceRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Error(c, apierror.New(400, "invalid_request", "invalid request body"))
	}
	if err := validator.ValidateStruct(&req); err != nil {
		return response.Error(c, err)
	}

	res, err := h.checkoutService.SendManualOrderInvoice(c.Context(), req)
	if err != nil {
		return response.Error(c, err)
	}
	return response.Success(c, fiber.StatusOK, "Shopify invoice email sent", res)
}

// UpdateDraftOrderItems godoc
// @Summary Replace the products on a website draft order and recalculate shipping (admin)
// @Tags Order
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body UpdateDraftOrderItemsRequest true "Draft items"
// @Success 200 {object} response.Envelope{data=UpdateDraftOrderItemsResponse}
// @Router /orders/drafts/items [put]
func (h *Handler) UpdateDraftOrderItems(c *fiber.Ctx) error {
	var req UpdateDraftOrderItemsRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Error(c, apierror.New(400, "invalid_request", "invalid request body"))
	}
	if err := validator.ValidateStruct(&req); err != nil {
		return response.Error(c, err)
	}

	res, err := h.checkoutService.UpdateDraftOrderItems(c.Context(), req)
	if err != nil {
		return response.Error(c, err)
	}
	return response.Success(c, fiber.StatusOK, "Draft order updated", res)
}

// ReleaseCheckout godoc
// @Summary Release stock locks for abandoned or expired checkout
// @Tags Checkout
// @Accept json
// @Produce json
// @Security BearerAuth
// @Security SessionAuth
// @Param request body ReleaseCheckoutRequest false "Release Checkout Request"
// @Success 200 {object} response.Envelope
// @Router /checkout/release [post]
func (h *Handler) ReleaseCheckout(c *fiber.Ctx) error {
	uid, sid := h.extractIdentity(c)
	if uid == nil && sid == nil {
		return response.Error(c, apierror.New(401, "unauthorized", "session or authentication required"))
	}

	var req ReleaseCheckoutRequest
	if len(c.Body()) > 0 {
		if err := c.BodyParser(&req); err != nil {
			return response.Error(c, apierror.New(400, "invalid_request", "invalid request body"))
		}
	}

	if err := h.checkoutService.ReleaseCheckout(c.Context(), uid, sid, req.CheckoutReference); err != nil {
		return response.Error(c, err)
	}

	return response.Success(c, fiber.StatusOK, "Stock locks released", nil)
}

// GetCheckoutConfirm godoc
// @Summary Get checkout confirmation status
// @Tags Checkout
// @Produce json
// @Security BearerAuth
// @Param checkout_reference query string true "Checkout Reference UUID"
// @Success 200 {object} response.Envelope{data=map[string]interface{}}
// @Failure 404 {object} response.Envelope
// @Router /checkout/confirm [get]
func (h *Handler) GetCheckoutConfirm(c *fiber.Ctx) error {
	orderID := c.Query("checkout_reference")
	if orderID == "" {
		// Fallback for older frontend polling implementations
		orderID = c.Query("shopify_order_id")
	}
	if orderID == "" {
		return response.Error(c, apierror.New(400, "bad_request", "checkout_reference is required"))
	}

	// Fetch from OrderService
	orderRes, err := h.orderService.GetOrderByShopifyID(c.Context(), orderID)
	if err != nil {
		if err == apierror.ErrNotFound {
			return response.Error(c, apierror.New(404, "not_found", "Order not yet confirmed by webhook"))
		}
		return response.Error(c, err)
	}
	// Build items list (all line items, ship_ready + pre_order combined)
	var items []fiber.Map
	for _, it := range orderRes.LineItems.ShipReady {
		items = append(items, fiber.Map{
			"title":          it.Title,
			"quantity":       it.Quantity,
			"type":           "ship_ready",
			"item_status":    it.ItemStatus,
			"amount_charged": it.AmountCharged,
			"balance_due":    it.BalanceDue,
		})
	}
	for _, it := range orderRes.LineItems.PreOrder {
		items = append(items, fiber.Map{
			"title":          it.Title,
			"quantity":       it.Quantity,
			"type":           "pre_order",
			"item_status":    it.ItemStatus,
			"amount_charged": it.AmountCharged,
			"balance_due":    it.BalanceDue,
		})
	}
	if items == nil {
		items = []fiber.Map{}
	}

	customerEmail := ""
	if orderRes.Customer != nil {
		customerEmail = orderRes.Customer.Email
	}

	var shipReadyProductPaid, preOrderDepositPaid, totalChargedNow float64
	for _, it := range orderRes.LineItems.ShipReady {
		if it.AmountCharged != nil {
			var v float64
			fmt.Sscanf(*it.AmountCharged, "%f", &v)
			shipReadyProductPaid += v
		}
	}
	for _, it := range orderRes.LineItems.PreOrder {
		if it.AmountCharged != nil {
			var v float64
			fmt.Sscanf(*it.AmountCharged, "%f", &v)
			preOrderDepositPaid += v
		}
	}
	fmt.Sscanf(orderRes.TotalChargedNow, "%f", &totalChargedNow)

	preorderShippingEstimate := ""
	preorderShippingPrepaid := 0.0
	if orderRes.PreorderShipment != nil {
		if orderRes.PreorderShipment.EstimatedShipping != nil {
			preorderShippingEstimate = *orderRes.PreorderShipment.EstimatedShipping
		}
		if orderRes.PreorderShipment.PrepaidShipping != nil {
			fmt.Sscanf(*orderRes.PreorderShipment.PrepaidShipping, "%f", &preorderShippingPrepaid)
		}
	}

	// Ship-ready shipping is whatever is left after products, deposits, and the
	// pre-order shipping half that was also charged now.
	shipReadyShipping := totalChargedNow - shipReadyProductPaid - preOrderDepositPaid - preorderShippingPrepaid
	if shipReadyShipping < 0 {
		shipReadyShipping = 0
	}

	hasLtl := false
	allLtl := true
	itemCount := 0
	checkItems := func(items []order.OrderItemDetail) {
		for _, it := range items {
			itemCount++
			isItemLtl := false
			if it.VariantID != "" {
				variant, err := h.productService.GetVariantByID(c.Context(), it.VariantID)
				if err == nil && variant != nil && variant.IsLtl {
					isItemLtl = true
					hasLtl = true
				}
			}
			if !isItemLtl {
				allLtl = false
			}
		}
	}
	checkItems(orderRes.LineItems.ShipReady)
	checkItems(orderRes.LineItems.PreOrder)
	if itemCount == 0 {
		allLtl = false
	}

	// LTL-only orders never use auto carrier estimates — team calculates freight.
	if allLtl {
		preorderShippingEstimate = ""
		preorderShippingPrepaid = 0
	}

	// The estimate covers both payments; only the uncollected part is still owed.
	preorderShippingRemaining := ""
	if preorderShippingEstimate != "" {
		var estimate float64
		fmt.Sscanf(preorderShippingEstimate, "%f", &estimate)
		remaining := estimate - preorderShippingPrepaid
		if remaining < 0 {
			remaining = 0
		}
		preorderShippingRemaining = fmt.Sprintf("%.2f", remaining)
	}

	return response.Success(c, fiber.StatusOK, "Order confirmed", fiber.Map{
		"order_id":                    orderRes.ID,
		"order_number":                orderRes.OrderNumber,
		"order_date":                  orderRes.OrderDate,
		"customer_email":              customerEmail,
		"total_price":                 orderRes.TotalPrice,
		"total_charged_now":           orderRes.TotalChargedNow,
		"total_balance_due":           orderRes.TotalBalanceDue,
		"currency":                    orderRes.Currency,
		"financial_status":            orderRes.FinancialStatus,
		"ship_ready_shipping":         fmt.Sprintf("%.2f", shipReadyShipping),
		"preorder_shipping_estimate":  preorderShippingEstimate,
		"preorder_shipping_prepaid":   fmt.Sprintf("%.2f", preorderShippingPrepaid),
		"preorder_shipping_remaining": preorderShippingRemaining,
		"has_ltl":                     hasLtl,
		"all_ltl":                     allLtl,
		"items":                       items,
	})
}

// ValidateAddress godoc
// @Summary Validate shipping address
// @Tags Shipping
// @Accept json
// @Produce json
// @Security BearerAuth
// @Security SessionAuth
// @Param request body ValidateAddressRequest true "Validate Address Request"
// @Success 200 {object} response.Envelope
// @Failure 422 {object} response.Envelope
// @Router /shipping/validate-address [post]
func (h *Handler) ValidateAddress(c *fiber.Ctx) error {
	var req ValidateAddressRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Error(c, err)
	}
	if err := validator.ValidateStruct(&req); err != nil {
		return response.Error(c, err)
	}

	errs := h.checkoutService.ValidateAddress(c.Context(), req)
	if len(errs) > 0 {
		code, message := addressValidationEnvelope(errs)
		return c.Status(fiber.StatusUnprocessableEntity).JSON(response.Envelope{
			Status:  "error",
			Message: message,
			Error: &response.ErrorBlock{
				Code:    code,
				Details: errs,
			},
		})
	}

	return response.Success(c, fiber.StatusOK, "Address is valid", nil)
}
