package shopify

import "context"

// Location is a place in Shopify that can hold stock.
type Location struct {
	ID        string
	Name      string
	IsPrimary bool
	Address1  string
	City      string
	State     string // two-letter code
	Zip       string
	Country   string // two-letter code
	Phone     string
}

// LocationLister reads the store's active locations.
type LocationLister interface {
	ListLocations(ctx context.Context) ([]Location, error)
}

// ListLocations includes locations of fulfillment services (third-party warehouses), which
// Shopify leaves out unless includeLegacy is set.
func (c *clientImpl) ListLocations(ctx context.Context) ([]Location, error) {
	query := `
		query Locations($after: String) {
		  locations(first: 100, after: $after, includeLegacy: true) {
		    nodes {
		      id
		      name
		      isPrimary
		      address { address1 city provinceCode zip countryCode phone }
		    }
		    pageInfo { hasNextPage endCursor }
		  }
		}`
	var out []Location
	var after *string
	for {
		var data struct {
			Locations struct {
				Nodes []struct {
					ID        string `json:"id"`
					Name      string `json:"name"`
					IsPrimary bool   `json:"isPrimary"`
					Address   struct {
						Address1     string `json:"address1"`
						City         string `json:"city"`
						ProvinceCode string `json:"provinceCode"`
						Zip          string `json:"zip"`
						CountryCode  string `json:"countryCode"`
						Phone        string `json:"phone"`
					} `json:"address"`
				} `json:"nodes"`
				PageInfo struct {
					HasNextPage bool    `json:"hasNextPage"`
					EndCursor   *string `json:"endCursor"`
				} `json:"pageInfo"`
			} `json:"locations"`
		}
		if err := c.runAdminGraphQL(ctx, "locations", query, map[string]interface{}{"after": after}, &data); err != nil {
			return nil, err
		}
		for _, n := range data.Locations.Nodes {
			out = append(out, Location{
				ID: n.ID, Name: n.Name, IsPrimary: n.IsPrimary,
				Address1: n.Address.Address1, City: n.Address.City, State: n.Address.ProvinceCode,
				Zip: n.Address.Zip, Country: n.Address.CountryCode, Phone: n.Address.Phone,
			})
		}
		if !data.Locations.PageInfo.HasNextPage || data.Locations.PageInfo.EndCursor == nil {
			return out, nil
		}
		after = data.Locations.PageInfo.EndCursor
	}
}
