package client

import (
	"context"
	"net/http"
)

// OrganizationLocations are the locations the organization's services use unless
// a service chooses its own: the chosen ones, the reserves in rank order and the
// role per location.
type OrganizationLocations struct {
	DefaultProbes        []string          `json:"default_probes"`
	DefaultReserveProbes []string          `json:"default_reserve_probes"`
	DefaultProbeRoles    map[string]string `json:"default_probe_roles"`
	MaxLocations         int64             `json:"max_locations"`
}

// OrganizationLocationsInput is the write shape. The chosen locations are always
// sent; reserves and roles are left out when nil, which keeps the stored ones.
type OrganizationLocationsInput struct {
	DefaultProbes        []string           `json:"default_probes"`
	DefaultReserveProbes *[]string          `json:"default_reserve_probes,omitempty"`
	DefaultProbeRoles    *map[string]string `json:"default_probe_roles,omitempty"`
}

// GetOrganizationLocations reads the locations of the token's organization. The
// token needs the probes.view ability.
func (c *Client) GetOrganizationLocations(ctx context.Context) (*OrganizationLocations, error) {
	var env dataEnvelope[OrganizationLocations]
	if err := c.do(ctx, http.MethodGet, "/organization/locations", nil, &env); err != nil {
		return nil, err
	}
	return &env.Data, nil
}

// UpdateOrganizationLocations replaces the organization's locations. The token
// needs the probes.manage ability.
func (c *Client) UpdateOrganizationLocations(ctx context.Context, in OrganizationLocationsInput) (*OrganizationLocations, error) {
	var env dataEnvelope[OrganizationLocations]
	if err := c.do(ctx, http.MethodPut, "/organization/locations", in, &env); err != nil {
		return nil, err
	}
	return &env.Data, nil
}
