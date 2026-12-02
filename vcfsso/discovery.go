// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vcfsso

import (
	"context"
	"errors"

	"github.com/vmware/govmomi/vapi/rest"
	"github.com/vmware/govmomi/vapi/vcenter/identity"
	"github.com/vmware/govmomi/vim25/soap"
)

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

func defaultIdentityProvider(providers []identity.ProviderSummary) *identity.ProviderSummary {
	for i := range providers {
		p := &providers[i]
		if p.IsDefault && p.FederationType == identity.FederationTypeVMwareSSO {
			return p
		}
	}
	return nil
}
