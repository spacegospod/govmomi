// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package identity

import (
	"context"
	"net/http"

	"github.com/vmware/govmomi/vapi/rest"
)

const (
	providersPath = "/api/vcenter/identity/providers"

	FederationTypeVMwareSSO = "VMWARE_SSO_FEDERATION"
)

type Manager struct {
	*rest.Client
}

func NewManager(client *rest.Client) *Manager {
	return &Manager{
		Client: client,
	}
}

type OIDCSummary struct {
	AuthEndpoint         string              `json:"auth_endpoint,omitempty"`
	TokenEndpoint        string              `json:"token_endpoint,omitempty"`
	DiscoveryEndpoint    string              `json:"discovery_endpoint,omitempty"`
	LogoutEndpoint       string              `json:"logout_endpoint,omitempty"`
	ClientID             string              `json:"client_id,omitempty"`
	AuthenticationHeader string              `json:"authentication_header,omitempty"`
	AuthQueryParams      map[string][]string `json:"auth_query_params,omitempty"`
}

type ProviderSummary struct {
	Provider       string       `json:"provider"`
	Name           string       `json:"name,omitempty"`
	ConfigTag      string       `json:"config_tag,omitempty"`
	FederationType string       `json:"federation_type,omitempty"`
	IsDefault      bool         `json:"is_default"`
	DomainNames    []string     `json:"domain_names,omitempty"`
	OIDC           *OIDCSummary `json:"oidc,omitempty"`
}

func (m *Manager) ListProviders(ctx context.Context) ([]ProviderSummary, error) {
	req := m.Resource(providersPath).Request(http.MethodGet)
	var res []ProviderSummary
	return res, m.Do(ctx, req, &res)
}

func DefaultVCFProvider(providers []ProviderSummary) *ProviderSummary {
	for i := range providers {
		p := &providers[i]
		if p.IsDefault && p.FederationType == FederationTypeVMwareSSO {
			return p
		}
	}
	return nil
}
