package checkout

import (
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/cart"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/preorderbatch"
)

type CheckoutSummaryRequest struct {
	ShippingMethod string `json:"shipping_method,omitempty"`
	AddressID      int    `json:"address_id,omitempty"`
	Name           string `json:"name,omitempty"`
	Phone          string `json:"phone,omitempty"`
	Address1       string `json:"address1,omitempty"`
	City           string `json:"city,omitempty"`
	State          string `json:"state,omitempty"`
	Zip            string `json:"zip,omitempty"`
	Country        string `json:"country,omitempty"`
}

// ShippingLookupError is a classified rate failure for one checkout segment.
type ShippingLookupError struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Details map[string]string `json:"details,omitempty"`
}

type CheckoutSummaryResponse struct {
	ShipReady struct {
		Items    []cart.CartItem `json:"items"`
		Subtotal string          `json:"subtotal"`
	} `json:"ship_ready"`
	PreOrder struct {
		Items           []cart.CartItem `json:"items"`
		DepositSubtotal string          `json:"deposit_subtotal"`
		BalanceSubtotal string          `json:"balance_subtotal"`
	} `json:"pre_order"`
	Shipping struct {
		Method           string               `json:"method"`
		Cost             string               `json:"cost"`
		EstimatedArrival string               `json:"estimated_arrival"`
		ShipReadyError   *ShippingLookupError `json:"ship_ready_error,omitempty"`
		PreOrderError    *ShippingLookupError `json:"preorder_error,omitempty"`
	} `json:"shipping"`
	DueNow struct {
		ShipReadyTotal          string `json:"ship_ready_total"`
		Shipping                string `json:"shipping"`
		PreorderDeposit         string `json:"preorder_deposit"`
		ShippingPreorderDeposit string `json:"shipping_preorder_deposit"`
		Total                   string `json:"total"`
	} `json:"due_now"`
	DueAugust struct {
		PreorderBalance  string `json:"preorder_balance"`
		ShippingPreorder string `json:"shipping_preorder"`
		Total            string `json:"total"`
	} `json:"due_august"`
	Currency string `json:"currency"`
}

type InitiateCheckoutRequest struct {
	ShippingMethod       string `json:"shipping_method,omitempty"`
	AddressID            int    `json:"address_id,omitempty"`
	Email                string `json:"email,omitempty"`
	FirstName            string `json:"first_name,omitempty"`
	LastName             string `json:"last_name,omitempty"`
	Company              string `json:"company,omitempty"`
	Address1             string `json:"address1,omitempty"`
	City                 string `json:"city,omitempty"`
	State                string `json:"state,omitempty"`
	Zip                  string `json:"zip,omitempty"`
	Country              string `json:"country,omitempty"`
	Phone                string `json:"phone,omitempty"`
	SameAsShipping       bool   `json:"same_as_shipping"`
	BillingFirstName     string `json:"billing_first_name,omitempty"`
	BillingLastName      string `json:"billing_last_name,omitempty"`
	BillingCompany       string `json:"billing_company,omitempty"`
	BillingAddress1      string `json:"billing_address1,omitempty"`
	BillingCity          string `json:"billing_city,omitempty"`
	BillingState         string `json:"billing_state,omitempty"`
	BillingZip           string `json:"billing_zip,omitempty"`
	BillingCountry       string `json:"billing_country,omitempty"`
	BillingPhone         string `json:"billing_phone,omitempty"`
	Origin               string `json:"origin,omitempty"` // ignored: customer pre-orders ship from the default warehouse
	AcceptBatchDepletion bool   `json:"accept_batch_depletion"`
	ShipTogether         bool   `json:"ship_together"`
}

type InitiateCheckoutResponse struct {
	CheckoutUrl       string                             `json:"checkout_url"`
	CheckoutReference string                             `json:"checkout_reference"`
	ExpiresAt         string                             `json:"expires_at,omitempty"`
	BatchDepletion    *preorderbatch.BatchDepletionEvent `json:"batch_depletion,omitempty"`
}

type ReleaseCheckoutRequest struct {
	CheckoutReference *string `json:"checkout_reference,omitempty"`
}

type ShippingRateLineItem struct {
	VariantID string `json:"variant_id" validate:"required"`
	Quantity  int    `json:"quantity" validate:"required,min=1"`
}

type ShippingRatesRequest struct {
	Name      string                 `json:"name,omitempty"`
	Phone     string                 `json:"phone,omitempty"`
	Address1  string                 `json:"address1,omitempty"`
	City      string                 `json:"city,omitempty"`
	State     string                 `json:"state,omitempty"`
	Zip       string                 `json:"zip" validate:"required"`
	Country   string                 `json:"country" validate:"required"`
	Segment   string                 `json:"segment,omitempty"` // "ship_ready" | "pre_order"
	Origin    string                 `json:"origin,omitempty"`  // "east" | "west" (pre_order only, admin only; empty = default warehouse)
	LineItems []ShippingRateLineItem `json:"line_items,omitempty"`
}

type ManualOrderLineItem struct {
	VariantID string `json:"variant_id" validate:"required"`
	Quantity  int    `json:"quantity" validate:"required,min=1"`
}

type ManualOrderRequest struct {
	Email            string                `json:"email" validate:"required,email"`
	FirstName        string                `json:"first_name" validate:"required"`
	LastName         string                `json:"last_name" validate:"required"`
	Company          string                `json:"company,omitempty"`
	Phone            string                `json:"phone,omitempty"`
	Address1         string                `json:"address1" validate:"required"`
	City             string                `json:"city" validate:"required"`
	State            string                `json:"state" validate:"required"`
	Zip              string                `json:"zip" validate:"required"`
	Country          string                `json:"country" validate:"required"`
	SameAsShipping   bool                  `json:"same_as_shipping"`
	BillingFirstName string                `json:"billing_first_name,omitempty"`
	BillingLastName  string                `json:"billing_last_name,omitempty"`
	BillingCompany   string                `json:"billing_company,omitempty"`
	BillingAddress1  string                `json:"billing_address1,omitempty"`
	BillingCity      string                `json:"billing_city,omitempty"`
	BillingState     string                `json:"billing_state,omitempty"`
	BillingZip       string                `json:"billing_zip,omitempty"`
	BillingCountry   string                `json:"billing_country,omitempty"`
	BillingPhone     string                `json:"billing_phone,omitempty"`
	ShippingMethod   string                `json:"shipping_method,omitempty"`
	Origin           string                `json:"origin,omitempty"`
	ShipTogether     bool                  `json:"ship_together"`
	LineItems        []ManualOrderLineItem `json:"line_items" validate:"required,min=1,dive"`
}

type ManualOrderResponse struct {
	InvoiceURL        string `json:"invoice_url"`
	CheckoutReference string `json:"checkout_reference"`
	DraftOrderID      string `json:"draft_order_id"`
	InvoiceEmailSent  bool   `json:"invoice_email_sent"`
}

type SendManualOrderInvoiceRequest struct {
	DraftOrderID string `json:"draft_order_id" validate:"required"`
	Email        string `json:"email" validate:"required,email"`
}

type SendManualOrderInvoiceResponse struct {
	InvoiceEmailSent bool `json:"invoice_email_sent"`
}

type UpdateDraftOrderItemsRequest struct {
	DraftOrderID   string                `json:"draft_order_id" validate:"required"`
	ShippingMethod string                `json:"shipping_method,omitempty"`
	LineItems      []ManualOrderLineItem `json:"line_items" validate:"required,min=1,dive"`
}

type UpdateDraftOrderItemsResponse struct {
	DraftOrderID string `json:"draft_order_id"`
	InvoiceURL   string `json:"invoice_url"`
}

type ValidateAddressRequest struct {
	Country string `json:"country" validate:"required"`
	State   string `json:"state" validate:"required"`
	City    string `json:"city" validate:"required"`
	Zip     string `json:"zip" validate:"required"`
}

type ShippingRateDTO struct {
	ServiceCode  string `json:"service_code"`
	Label        string `json:"label"`
	BaseCost     string `json:"base_cost"`
	BufferAmount string `json:"buffer_amount"`
	Cost         string `json:"cost"`
	Currency     string `json:"currency"`
	DeliveryDays *int   `json:"delivery_days,omitempty"`
	// Shipments is how many shipments the cost covers; set for ship-ready rates.
	Shipments int `json:"shipments,omitempty"`
	// Origins are the warehouses those shipments leave from; only admins receive them.
	Origins []string `json:"origins,omitempty"`
}
