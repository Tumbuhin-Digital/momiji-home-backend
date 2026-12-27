package cart

import "github.com/tumbuhindigi-sys/momiji-home-backend/internal/preorderbatch"

type GuestSessionResponse struct {
	SessionID string `json:"session_id"`
	ExpiresAt string `json:"expires_at"`
}

type CartResponse struct {
	SessionID string         `json:"session_id,omitempty"`
	ShipReady []CartItem     `json:"ship_ready"`
	PreOrder  []CartItem     `json:"pre_order"`
	Summary   CartSummaryDTO `json:"summary"`
}

type CartItem struct {
	ID                string  `json:"id"`
	VariantID         string  `json:"variant_id"`
	Title             string  `json:"title"`
	SKU               string  `json:"sku,omitempty"`
	ImageSrc          string  `json:"image_src"`
	Quantity          int     `json:"quantity"`
	InventoryQuantity int     `json:"inventory_quantity"`
	UnitPrice         string  `json:"unit_price"`
	RetailPrice       string  `json:"retail_price,omitempty"`
	DepositAmount     string  `json:"deposit_amount,omitempty"`
	BalanceDue        string  `json:"balance_due,omitempty"`
	Subtotal          string  `json:"subtotal"`
	Weight            float64 `json:"weight,omitempty"`
	WeightUnit        string  `json:"weight_unit,omitempty"`
	Length            float64 `json:"length,omitempty"`
	Width             float64 `json:"width,omitempty"`
	Height             float64 `json:"height,omitempty"`
	IsLtl              bool    `json:"is_ltl"`
	PreorderBatchLabel string  `json:"preorder_batch_label,omitempty"`
}

type CartSummaryDTO struct {
	TotalShipReady  string `json:"total_ship_ready,omitempty"`
	TotalPreOrder   string `json:"total_pre_order,omitempty"`
	TotalDeposit    string `json:"total_deposit,omitempty"`
	TotalBalanceDue string `json:"total_balance_due,omitempty"`
	TotalChargedNow string `json:"total_charged_now"`
	Currency        string `json:"currency"`
}

type CartItemRequest struct {
	VariantID string `json:"variant_id" validate:"required"`
	Quantity  int    `json:"quantity" validate:"required,min=1"`
}

type UpdateCartItemRequest struct {
	Quantity int `json:"quantity" validate:"min=0"`
}

type MergeCartRequest struct {
	GuestSessionID string `json:"guest_session_id" validate:"required"`
}

type SetVariantQuantityRequest struct {
	VariantID            string `json:"variant_id" validate:"required"`
	TotalQuantity        int    `json:"total_quantity" validate:"min=0"`
	AcceptBatchDepletion bool   `json:"accept_batch_depletion"`
	ValidateBatch        bool   `json:"validate_batch"`
}

type SetVariantQuantityResponse struct {
	BatchDepletion *preorderbatch.BatchDepletionEvent `json:"batch_depletion,omitempty"`
}

// ShipReadyInventoryDepletionEvent is returned when live inventory forces cart re-split.
type ShipReadyInventoryDepletionEvent struct {
	VariantID       string `json:"variant_id"`
	ProductTitle    string `json:"product_title"`
	ImageURL        string `json:"image_url"`
	SKU             string `json:"sku"`
	Available       int    `json:"available"`
	MovedToPreorder int    `json:"moved_to_preorder"`
	// MovedToShipReady counts pre-order units that are in stock now and are paid in full.
	MovedToShipReady int `json:"moved_to_ship_ready"`
	OldShipReady     int `json:"old_ship_ready"`
	NewShipReady     int `json:"new_ship_ready"`
	// Variants lists every changed product; the fields above describe the first one.
	Variants []ShipReadyInventoryDepletionEvent `json:"variants,omitempty"`
}

type ReconcileShipReadyResult struct {
	Changed  bool                               `json:"changed"`
	Variants []ShipReadyInventoryDepletionEvent `json:"variants,omitempty"`
}
