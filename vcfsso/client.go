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

	maxErrorBody = 1024
)

type Client struct {
	soap *soap.Client
}

func NewClient(c *soap.Client) *Client {
	return &Client{soap: c}
}

type Configuration struct {
	Issuer                  string `json:"issuer,omitempty"`
	TokenEndpoint           string `json:"token_endpoint"`
	IWAAuthenticateEndpoint string `json:"iwa_authenticate_endpoint,omitempty"`
}

type Token struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token,omitempty"`
	TokenType   string `json:"token_type,omitempty"`
	Scope       string `json:"scope,omitempty"`
	ExpiresIn   int    `json:"expires_in,omitempty"`
}

type Error struct {
	StatusCode  int    `json:"-"`
	Code        string `json:"error"`
	Description string `json:"error_description,omitempty"`
	URI         string `json:"error_uri,omitempty"`
}

func (e *Error) Error() string {
	msg := fmt.Sprintf("oauth2 error (HTTP %d): %s", e.StatusCode, e.Code)
	if e.Description != "" {
		msg += ": " + e.Description
	}
	if e.URI != "" {
		msg += " (" + e.URI + ")"
	}
	return msg
}

func DiscoveryURL(host, tenant string) *url.URL {
	if tenant == "" {
		tenant = DefaultTenant
	}
	return &url.URL{
		Scheme: "https",
		Host:   host,
		Path:   "/acs/t/" + tenant + "/.well-known/openid-configuration",
	}
}

func (c *Client) Discover(ctx context.Context, discoveryURL *url.URL) (*Configuration, error) {
	req, err := http.NewRequest(http.MethodGet, discoveryURL.String(), nil)
	if err != nil {
		return nil, err
	}

	var config Configuration
	if err := c.do(ctx, req, &config); err != nil {
		return nil, err
	}
	if config.TokenEndpoint == "" {
		return nil, fmt.Errorf("%s: no token_endpoint in discovery document", discoveryURL)
	}
	return &config, nil
}

func (c *Client) IssueAPIToken(ctx context.Context, tokenEndpoint, apiToken string) (*Token, error) {
	form := url.Values{
		"grant_type": {grantTypeAPIToken},
		"api_token":  {apiToken},
	}

	req, err := http.NewRequest(http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	var token Token
	if err := c.do(ctx, req, &token); err != nil {
		return nil, err
	}
	if token.AccessToken == "" {
		return nil, fmt.Errorf("%s: no access_token in response", tokenEndpoint)
	}
	return &token, nil
}

type overflowClaims struct {
	Issuer   string `json:"iss"`
	Overflow string `json:"ovl"`
}

func (c *Client) Expand(ctx context.Context, accessToken string) (string, error) {
	claims, err := parseClaims(accessToken)
	if err != nil {
		return "", err
	}
	if claims.Overflow == "" {
		return accessToken, nil
	}

	u, err := overflowURL(claims)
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
	if err := c.do(ctx, req, &res); err != nil {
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

func overflowURL(claims *overflowClaims) (*url.URL, error) {
	u, err := url.Parse(claims.Overflow)
	if err != nil {
		return nil, fmt.Errorf("invalid ovl claim: %w", err)
	}

	issuer, err := url.Parse(claims.Issuer)
	if err != nil || claims.Issuer == "" {
		return nil, fmt.Errorf("invalid iss claim %q", claims.Issuer)
	}

	if u.Scheme != "https" || !sameHost(u, issuer) {
		return nil, fmt.Errorf("ovl claim %q is not an https URL on issuer host %q", claims.Overflow, issuer.Host)
	}

	u.RawQuery = "format=jwt"
	return u, nil
}

func sameHost(a, b *url.URL) bool {
	return strings.EqualFold(a.Hostname(), b.Hostname()) && portOrDefault(a) == portOrDefault(b)
}

func portOrDefault(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	return "443"
}

func (c *Client) do(ctx context.Context, req *http.Request, dst any) error {
	return c.soap.Do(ctx, req, func(res *http.Response) error {
		if res.StatusCode == http.StatusOK {
			return json.NewDecoder(res.Body).Decode(dst)
		}
		return responseError(req, res)
	})
}

func responseError(req *http.Request, res *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(res.Body, maxErrorBody))

	oauthErr := Error{StatusCode: res.StatusCode}
	if json.Unmarshal(body, &oauthErr) == nil && oauthErr.Code != "" {
		return &oauthErr
	}

	u := *req.URL
	u.RawQuery = ""
	return fmt.Errorf("%s %s: %s: %s", req.Method, u.Redacted(), res.Status, bytes.TrimSpace(body))
}
