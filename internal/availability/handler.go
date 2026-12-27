package availability

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/platform/server/middleware"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/shared/apierror"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/shared/response"
)

type StockLevelsResponse struct {
	Mode Mode `json:"mode"`
	// Active is true when statuses follow stock, so admins only choose automatic or inactive.
	Active bool `json:"active"`
	// Variants holds the tracked variants, keyed by Shopify variant ID.
	Variants map[string]VariantStockDTO `json:"variants"`
}

type VariantStockDTO struct {
	Shopify    int    `json:"shopify"`
	Reserved   int    `json:"reserved"`
	Free       int    `json:"free"`
	Status     string `json:"status"` // the status this stock leads to
	Warehouses Levels `json:"warehouses"`
}

// Handler serves the stock breakdown. It is kept off the product endpoints because those are
// public and must not tell how many units are on order.
type Handler struct {
	service   *Service
	jwtSecret string
}

func NewHandler(service *Service, jwtSecret string) *Handler {
	return &Handler{service: service, jwtSecret: jwtSecret}
}

func (h *Handler) SetupRoutes(router fiber.Router) {
	router.Get("/stock-levels", middleware.Auth(h.jwtSecret), middleware.RBAC("admin"), h.GetStockLevels)
}

// GetStockLevels godoc
// @Summary Stock per variant and warehouse: in Shopify, on pre-order, free to sell
// @Tags Admin/Product
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Envelope{data=StockLevelsResponse}
// @Router /stock-levels [get]
func (h *Handler) GetStockLevels(c *fiber.Ctx) error {
	res := StockLevelsResponse{Mode: h.service.Mode(), Active: h.service.Active(c.Context()), Variants: map[string]VariantStockDTO{}}
	if res.Mode == ModeOff {
		return response.Success(c, fiber.StatusOK, "Stock levels retrieved", res)
	}
	rows, err := h.service.store.ListVariants(c.Context(), nil)
	if err != nil {
		return response.Error(c, apierror.ErrInternal)
	}
	for _, row := range rows {
		var levels Levels
		if !row.InventoryTracked || len(row.StockLevels) == 0 || json.Unmarshal(row.StockLevels, &levels) != nil {
			continue
		}
		dto := VariantStockDTO{Free: levels.Free(), Status: levels.status(), Warehouses: levels}
		for _, w := range levels {
			dto.Shopify += w.Shopify
			dto.Reserved += w.Reserved
		}
		res.Variants[row.ShopifyVariantID] = dto
	}
	return response.Success(c, fiber.StatusOK, "Stock levels retrieved", res)
}
