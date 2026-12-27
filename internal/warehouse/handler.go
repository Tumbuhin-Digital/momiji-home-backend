package warehouse

import (
	"github.com/gofiber/fiber/v2"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/platform/server/middleware"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/shared/apierror"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/shared/response"
)

type Handler struct {
	service   Service
	jwtSecret string
}

func NewHandler(service Service, jwtSecret string) *Handler {
	return &Handler{service: service, jwtSecret: jwtSecret}
}

func (h *Handler) SetupRoutes(router fiber.Router) {
	group := router.Group("/settings/warehouses")
	group.Use(middleware.Auth(h.jwtSecret))
	group.Use(middleware.RBAC("admin"))
	group.Get("/", h.ListWarehouses)
	group.Get("/locations", h.ListLocations)
	group.Put("/default", h.SetDefaultWarehouse)
	group.Patch("/:code", h.UpdateWarehouse)
}

// ListWarehouses godoc
// @Summary List configured warehouses
// @Tags Settings
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Envelope{data=WarehouseListResponse}
// @Router /settings/warehouses [get]
func (h *Handler) ListWarehouses(c *fiber.Ctx) error {
	res, err := h.service.List(c.Context())
	if err != nil {
		return response.Error(c, err)
	}
	return response.Success(c, fiber.StatusOK, "Warehouses retrieved", res)
}

// ListLocations godoc
// @Summary List Shopify locations a warehouse can be connected to
// @Tags Settings
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Envelope{data=LocationListResponse}
// @Router /settings/warehouses/locations [get]
func (h *Handler) ListLocations(c *fiber.Ctx) error {
	res, err := h.service.ListLocations(c.Context())
	if err != nil {
		return response.Error(c, err)
	}
	return response.Success(c, fiber.StatusOK, "Shopify locations retrieved", res)
}

// SetDefaultWarehouse godoc
// @Summary Set the warehouse new pre-orders or ship-ready orders ship from
// @Tags Settings
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body SetDefaultWarehouseRequest true "Default warehouse payload"
// @Success 200 {object} response.Envelope{data=WarehouseListResponse}
// @Router /settings/warehouses/default [put]
func (h *Handler) SetDefaultWarehouse(c *fiber.Ctx) error {
	var req SetDefaultWarehouseRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Error(c, apierror.ErrBadRequest)
	}

	res, err := h.service.SetDefault(c.Context(), req.Segment, req.Code)
	if err != nil {
		return response.Error(c, err)
	}
	return response.Success(c, fiber.StatusOK, "Default warehouse updated successfully", res)
}

// UpdateWarehouse godoc
// @Summary Update warehouse address by code
// @Tags Settings
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param code path string true "Warehouse code (east|west)"
// @Param body body UpdateWarehouseRequest true "Warehouse payload"
// @Success 200 {object} response.Envelope{data=WarehouseDTO}
// @Router /settings/warehouses/{code} [patch]
func (h *Handler) UpdateWarehouse(c *fiber.Ctx) error {
	code := c.Params("code")
	if code != CodeEast && code != CodeWest {
		return response.Error(c, apierror.New(400, "invalid_request", "warehouse code must be east or west"))
	}

	var req UpdateWarehouseRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Error(c, apierror.ErrBadRequest)
	}

	updated, err := h.service.Update(c.Context(), code, req)
	if err != nil {
		return response.Error(c, err)
	}
	return response.Success(c, fiber.StatusOK, "Warehouse updated successfully", updated)
}
