// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vcfsso

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/vmware/govmomi/vapi/rest"
	"github.com/vmware/govmomi/vapi/vcenter/identity"
	"github.com/vmware/govmomi/vim25/soap"
)

type configuration struct {
	Issuer                  string `json:"issuer,omitempty"`
	TokenEndpoint           string `json:"token_endpoint"`
	IWAAuthenticateEndpoint string `json:"iwa_authenticate_endpoint,omitempty"`
}

func discoverTokenEndpoint(ctx context.Context, sc *soap.Client, rc *rest.Client, identityBroker, tenant string) (string, error) {
	if identityBroker != "" {
		conf, err := discoverIdentityProvider(ctx, sc, buildDiscoveryURL(identityBroker, tenant))
		if err != nil {
			return "", err
		}
		return conf.TokenEndpoint, nil
	}

	providers, err := identity.NewManager(rc).ListProviders(ctx)
	if err != nil {
		return "", err
	}
	p := defaultIdentityProvider(providers)
	if p == nil || p.OIDC == nil || p.OIDC.TokenEndpoint == "" {
		return "", errors.New("vCenter has no default VCF SSO identity provider")
	}
	return p.OIDC.TokenEndpoint, nil
}

func buildDiscoveryURL(host, tenant string) *url.URL {
	if tenant == "" {
		tenant = DefaultTenant
	}
	return &url.URL{
		Scheme: "https",
		Host:   host,
		Path:   "/acs/t/" + tenant + "/.well-known/openid-configuration",
	}
}

func discoverIdentityProvider(ctx context.Context, c *soap.Client, discoveryURL *url.URL) (*configuration, error) {
	req, err := http.NewRequest(http.MethodGet, discoveryURL.String(), nil)
	if err != nil {
		return nil, err
	}

	var config configuration
	err = c.Do(ctx, req, func(res *http.Response) error {
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("response status code does not indicate success: %s", res.Status)
		}
		return json.NewDecoder(res.Body).Decode(&config)
	})
	if err != nil {
		return nil, err
	}
	if config.TokenEndpoint == "" {
		return nil, fmt.Errorf("%s: no token_endpoint in discovery document", discoveryURL)
	}
	return &config, nil
}

func defaultIdentityProvider(providers []identity.ProviderSummary) *identity.ProviderSummary {
	for i := range providers {
		p := &providers[i]
		if p.IsDefault && p.FederationType == identity.FederationTypeVMwareSSO {
			return p
		}
	}
	return nil
}
