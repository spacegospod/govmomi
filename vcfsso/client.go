// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vcfsso

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/vmware/govmomi/session"
	"github.com/vmware/govmomi/ssoadmin"
	"github.com/vmware/govmomi/sts"
	"github.com/vmware/govmomi/vapi/rest"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/soap"
)

const expiryMargin = 30 * time.Second

type Client struct {
	apiToken       string
	identityBroker string
	tenant         string
	now            func() time.Time

	mu            sync.Mutex
	tokenEndpoint string
	access        *oauthToken
	accessExpiry  time.Time
	saml          string
	samlExpiry    time.Time
}

func NewClient(apiToken string) *Client {
	return &Client{apiToken: apiToken, now: time.Now}
}

func NewClientWithIdentityBroker(apiToken, host, tenant string) *Client {
	c := NewClient(apiToken)
	c.identityBroker = host
	c.tenant = tenant
	return c
}

func (c *Client) LoginVIM(ctx context.Context, vc *vim25.Client) error {
	return c.login(ctx, vc.Client, func(signer *sts.Signer) error {
		header := soap.Header{Security: signer}
		return session.NewManager(vc).LoginByToken(vc.WithHeader(ctx, header))
	})
}

func (c *Client) LoginREST(ctx context.Context, rc *rest.Client) error {
	return c.login(ctx, rc.Client, func(signer *sts.Signer) error {
		return rc.LoginByToken(rc.WithSigner(ctx, signer))
	})
}

func (c *Client) LoginSSOAdmin(ctx context.Context, sc *ssoadmin.Client) error {
	return c.login(ctx, sc.Client, func(signer *sts.Signer) error {
		header := soap.Header{Security: signer}
		return sc.Login(sc.WithHeader(ctx, header))
	})
}

func (c *Client) login(ctx context.Context, sc *soap.Client, login func(*sts.Signer) error) error {
	signer, err := c.createSigner(ctx, sc)
	if err != nil {
		return err
	}
	if err := login(signer); err != nil {
		c.clearCache()
		return err
	}
	return nil
}

func (c *Client) createSigner(ctx context.Context, sc *soap.Client) (*sts.Signer, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.saml != "" && c.now().Before(c.samlExpiry) {
		return &sts.Signer{Token: c.saml}, nil
	}

	rc := &rest.Client{Client: sc.NewServiceClient(rest.Path, "")}

	access, err := c.getAccessToken(ctx, sc, rc)
	if err != nil {
		return nil, err
	}

	issued := c.now()
	saml, expiresIn, err := exchangeForSAML(ctx, rc, access)
	if err != nil {
		return nil, fmt.Errorf("saml exchange: %w", err)
	}
	c.saml, c.samlExpiry = saml, getExpirationTime(issued, expiresIn)
	return &sts.Signer{Token: saml}, nil
}

func (c *Client) getAccessToken(ctx context.Context, sc *soap.Client, rc *rest.Client) (*oauthToken, error) {
	if c.access != nil && c.now().Before(c.accessExpiry) {
		return c.access, nil
	}

	if c.tokenEndpoint == "" {
		endpoint, err := discoverTokenEndpoint(ctx, sc, rc, c.identityBroker, c.tenant)
		if err != nil {
			return nil, fmt.Errorf("discover: %w", err)
		}
		c.tokenEndpoint = endpoint
	}

	issued := c.now()
	token, err := exchangeApiToken(ctx, sc, c.tokenEndpoint, c.apiToken)
	if err != nil {
		return nil, fmt.Errorf("api token: %w", err)
	}
	c.access, c.accessExpiry = token, getExpirationTime(issued, token.ExpiresIn)
	return token, nil
}

func (c *Client) clearCache() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.access, c.accessExpiry = nil, time.Time{}
	c.saml, c.samlExpiry = "", time.Time{}
}

func getExpirationTime(issued time.Time, expiresIn int) time.Time {
	lifetime := time.Duration(expiresIn) * time.Second
	if lifetime <= expiryMargin {
		return time.Time{}
	}
	return issued.Add(lifetime - expiryMargin)
}
