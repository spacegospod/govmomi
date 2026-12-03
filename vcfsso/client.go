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

const maxRefreshOffset = 15 * time.Minute

type Client struct {
	apiToken       string
	identityBroker string
	tenant         string
	now            func() time.Time

	mu            sync.Mutex
	tokenEndpoint string
	access        *oauthToken
	refreshAt     time.Time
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
	rc := &rest.Client{Client: sc.NewServiceClient(rest.Path, "")}

	access, err := c.getAccessToken(ctx, sc, rc)
	if err != nil {
		return err
	}

	saml, _, err := exchangeForSAML(ctx, rc, access)
	if err != nil {
		return fmt.Errorf("saml exchange: %w", err)
	}
	return login(&sts.Signer{Token: saml})
}

func (c *Client) getAccessToken(ctx context.Context, sc *soap.Client, rc *rest.Client) (*oauthToken, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.access != nil && c.now().Before(c.refreshAt) {
		return c.access, nil
	}

	token, err := c.issueAccessToken(ctx, sc, rc)
	if err != nil {
		if c.access != nil {
			return c.access, nil
		}
		return nil, err
	}

	if token.ExpiresIn > 0 {
		c.access, c.refreshAt = token, getRefreshTime(c.now(), token.ExpiresIn)
	} else {
		c.access, c.refreshAt = nil, time.Time{}
	}
	return token, nil
}

func (c *Client) issueAccessToken(ctx context.Context, sc *soap.Client, rc *rest.Client) (*oauthToken, error) {
	if c.tokenEndpoint == "" {
		endpoint, err := discoverTokenEndpoint(ctx, sc, rc, c.identityBroker, c.tenant)
		if err != nil {
			return nil, fmt.Errorf("discover: %w", err)
		}
		c.tokenEndpoint = endpoint
	}

	token, err := exchangeApiToken(ctx, sc, c.tokenEndpoint, c.apiToken)
	if err != nil {
		return nil, fmt.Errorf("api token: %w", err)
	}
	return token, nil
}

func getRefreshTime(received time.Time, expiresIn int) time.Time {
	lifetime := time.Duration(expiresIn) * time.Second
	offset := min(maxRefreshOffset, lifetime/2)
	return received.Add(lifetime - offset)
}
