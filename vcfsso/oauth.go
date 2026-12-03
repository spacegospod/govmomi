// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vcfsso

import (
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

type oauthToken struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token,omitempty"`
	TokenType   string `json:"token_type,omitempty"`
	Scope       string `json:"scope,omitempty"`
	ExpiresIn   int    `json:"expires_in,omitempty"`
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
	err = c.Do(ctx, req, func(res *http.Response) error {
		if res.StatusCode != http.StatusOK {
			body, err := io.ReadAll(res.Body)
			if err != nil {
				return err
			}
			oauthErr := Error{StatusCode: res.StatusCode}
			if err := json.Unmarshal(body, &oauthErr); err != nil {
				return fmt.Errorf("unexpected error format - HTTP code: [%d] body: '%s'", res.StatusCode, body)
			}
			return &oauthErr
		}
		return json.NewDecoder(res.Body).Decode(&token)
	})
	if err != nil {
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

	var expanded struct {
		Token string `json:"token"`
	}
	err = c.Do(ctx, req, func(res *http.Response) error {
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("response status code does not indicate success: %s", res.Status)
		}
		return json.NewDecoder(res.Body).Decode(&expanded)
	})
	if err != nil {
		return "", err
	}
	if expanded.Token == "" {
		return "", fmt.Errorf("%s: no token in response", u.Redacted())
	}
	return expanded.Token, nil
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

	u.RawQuery = "format=jwt"
	return u, nil
}
