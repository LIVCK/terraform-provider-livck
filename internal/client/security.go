package client

import (
	"context"
	"net/http"
)

// SecurityPolicy is the organization's sign-in requirement (read only: the API
// offers no write, the policy is changed in the console with a confirmation).
type SecurityPolicy struct {
	MfaLevel            string  `json:"mfa_level"`
	MfaEnforcedFrom     *string `json:"mfa_enforced_from"`
	IdleTimeoutMinutes  *int64  `json:"idle_timeout_minutes"`
	MembersNoncompliant int64   `json:"members_noncompliant"`
}

// GetSecurityPolicy reads the policy of the token's organization. The token
// needs the organization.members.view ability.
func (c *Client) GetSecurityPolicy(ctx context.Context) (*SecurityPolicy, error) {
	var env dataEnvelope[SecurityPolicy]
	if err := c.do(ctx, http.MethodGet, "/organization/security-policy", nil, &env); err != nil {
		return nil, err
	}
	return &env.Data, nil
}
