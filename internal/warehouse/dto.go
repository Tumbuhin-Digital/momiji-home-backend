package warehouse

type WarehouseDTO struct {
	Code                   string  `json:"code"`
	Name                   string  `json:"name"`
	Phone                  string  `json:"phone"`
	Address1               string  `json:"address1"`
	City                   string  `json:"city"`
	State                  string  `json:"state"`
	Zip                    string  `json:"zip"`
	Country                string  `json:"country"`
	ShipstationWarehouseID *string `json:"shipstation_warehouse_id,omitempty"`
	GroundServiceCode      *string `json:"ground_service_code,omitempty"`
	ShopifyLocationID      *string `json:"shopify_location_id,omitempty"`
	IsDefault              bool    `json:"is_default"`
	IsShipReadyDefault     bool    `json:"is_ship_ready_default"`
}

type WarehouseListResponse struct {
	Warehouses []WarehouseDTO `json:"warehouses"`
}

type UpdateWarehouseRequest struct {
	Name                   string  `json:"name"`
	Phone                  string  `json:"phone"`
	Address1               string  `json:"address1"`
	City                   string  `json:"city"`
	State                  string  `json:"state"`
	Zip                    string  `json:"zip"`
	Country                string  `json:"country"`
	ShipstationWarehouseID *string `json:"shipstation_warehouse_id"`
	GroundServiceCode      *string `json:"ground_service_code"`
	// ShopifyLocationID: omitted = keep the current connection, "" = disconnect.
	ShopifyLocationID *string `json:"shopify_location_id"`
}

// LocationDTO is a Shopify location a warehouse can be connected to.
type LocationDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IsPrimary bool   `json:"is_primary"`
	Phone     string `json:"phone"`
	Address1  string `json:"address1"`
	City      string `json:"city"`
	State     string `json:"state"`
	Zip       string `json:"zip"`
	Country   string `json:"country"`
}

type LocationListResponse struct {
	Locations []LocationDTO `json:"locations"`
}

type SetDefaultWarehouseRequest struct {
	Code string `json:"code"`
	// Segment is "pre_order" (also when empty) or "ship_ready".
	Segment string `json:"segment,omitempty"`
}

func toDTO(w Warehouse) WarehouseDTO {
	return WarehouseDTO{
		Code:                   w.Code,
		Name:                   w.Name,
		Phone:                  w.Phone,
		Address1:               w.Address1,
		City:                   w.City,
		State:                  w.State,
		Zip:                    w.Zip,
		Country:                w.Country,
		ShipstationWarehouseID: w.ShipstationWarehouseID,
		GroundServiceCode:      w.GroundServiceCode,
		ShopifyLocationID:      w.ShopifyLocationID,
		IsDefault:              w.IsDefault,
		IsShipReadyDefault:     w.IsShipReadyDefault,
	}
}
