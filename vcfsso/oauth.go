// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vcfsso

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/vmware/govmomi/vim25/soap"
)

const (
	DefaultTenant = "CUSTOMER"

	grantTypeAPIToken = "urn:custom:vcf:params:oauth:grant-type:api-token"
)

type configuration struct {
	Issuer                  string `json:"issuer,omitempty"`
	TokenEndpoint           string `json:"token_endpoint"`
	IWAAuthenticateEndpoint string `json:"iwa_authenticate_endpoint,omitempty"`
}

type oauthToken struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token,omitempty"`
	TokenType   string `json:"token_type,omitempty"`
	Scope       string `json:"scope,omitempty"`
	ExpiresIn   int    `json:"expires_in,omitempty"`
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
	if err := do(ctx, c, req, &config); err != nil {
		return nil, err
	}
	if config.TokenEndpoint == "" {
		return nil, fmt.Errorf("%s: no token_endpoint in discovery document", discoveryURL)
	}
	return &config, nil
}

func exchangeApiToken(ctx context.Context, c *soap.Client, tokenEndpoint, apiToken string) (*oauthToken, error) {
	form := url.Values{
		"grant_type": {grantTypeAPIToken},
		"api_token":  {apiToken},
	}

	req, err := http.NewRequest(http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	var token oauthToken
	if err := do(ctx, c, req, &token); err != nil {
		return nil, err
	}
	if token.AccessToken == "" {
		return nil, fmt.Errorf("%s: no access_token in response", tokenEndpoint)
	}

	expanded, err := expandAccessToken(ctx, c, token.AccessToken)
	if err != nil {
		return nil, fmt.Errorf("expanding access token: %w", err)
	}
	token.AccessToken = expanded
	return &token, nil
}

type overflowClaims struct {
	Issuer   string `json:"iss"`
	Overflow string `json:"ovl"`
}

func expandAccessToken(ctx context.Context, c *soap.Client, accessToken string) (string, error) {
	claims, err := parseClaims(accessToken)
	if err != nil {
		return "", err
	}
	if claims.Overflow == "" {
		return accessToken, nil
	}

	u, err := getOverflowURL(claims)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	var res struct {
		Token string `json:"token"`
	}
	if err := do(ctx, c, req, &res); err != nil {
		return "", err
	}
	if res.Token == "" {
		return "", fmt.Errorf("%s: no token in response", u.Redacted())
	}
	return res.Token, nil
}

func parseClaims(jwt string) (*overflowClaims, error) {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return nil, errors.New("access token is not a JWT")
	}

	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil, fmt.Errorf("decoding access token claims: %w", err)
	}

	var claims overflowClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, fmt.Errorf("decoding access token claims: %w", err)
	}
	return &claims, nil
}

func getOverflowURL(claims *overflowClaims) (*url.URL, error) {
	u, err := url.Parse(claims.Overflow)
	if err != nil {
		return nil, fmt.Errorf("invalid ovl claim: %w", err)
	}

	issuer, err := url.Parse(claims.Issuer)
	if err != nil || claims.Issuer == "" {
		return nil, fmt.Errorf("invalid iss claim %q", claims.Issuer)
	}

	overflowPort, issuerPort := u.Port(), issuer.Port()
	if overflowPort == "" {
		overflowPort = "443"
	}
	if issuerPort == "" {
		issuerPort = "443"
	}

	sameHost := strings.EqualFold(u.Hostname(), issuer.Hostname()) && overflowPort == issuerPort
	if u.Scheme != "https" || !sameHost {
		return nil, fmt.Errorf("ovl claim %q is not an https URL on issuer host %q", claims.Overflow, issuer.Host)
	}

	u.RawQuery = "format=jwt"
	return u, nil
}

func do(ctx context.Context, c *soap.Client, req *http.Request, dst any) error {
	return c.Do(ctx, req, func(res *http.Response) error {
		if res.StatusCode == http.StatusOK {
			return json.NewDecoder(res.Body).Decode(dst)
		}

		body, _ := io.ReadAll(io.LimitReader(res.Body, 1024))

		oauthErr := Error{StatusCode: res.StatusCode}
		if json.Unmarshal(body, &oauthErr) == nil && oauthErr.Code != "" {
			return &oauthErr
		}

		u := *req.URL
		u.RawQuery = ""
		return fmt.Errorf("%s %s: %s: %s", req.Method, u.Redacted(), res.Status, bytes.TrimSpace(body))
	})
}
