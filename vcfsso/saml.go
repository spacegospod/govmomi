// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vcfsso

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/vmware/govmomi/vapi/authentication"
	"github.com/vmware/govmomi/vapi/rest"
)

const (
	grantTypeTokenExchange = "urn:ietf:params:oauth:grant-type:token-exchange"
	tokenTypeSAML2         = "urn:ietf:params:oauth:token-type:saml2"
	tokenTypeAccessToken   = "urn:ietf:params:oauth:token-type:access_token"
	tokenTypeIDToken       = "urn:ietf:params:oauth:token-type:id_token"
)

func ExchangeSAML(ctx context.Context, rc *rest.Client, token *Token) (string, error) {
	if token == nil || token.AccessToken == "" {
		return "", errors.New("no access token to exchange")
	}

	spec := authentication.TokenIssueSpec{
		GrantType:          grantTypeTokenExchange,
		RequestedTokenType: tokenTypeSAML2,
		SubjectToken:       token.AccessToken,
		SubjectTokenType:   tokenTypeAccessToken,
	}
	if token.IDToken != "" {
		spec.ActorToken = token.IDToken
		spec.ActorTokenType = tokenTypeIDToken
	}

	ctx = rc.WithHeader(ctx, http.Header{"Authorization": {"Bearer " + token.AccessToken}})

	info, err := authentication.NewManager(rc).Issue(ctx, spec)
	if err != nil {
		return "", err
	}
	if info.IssuedTokenType != "" && info.IssuedTokenType != tokenTypeSAML2 {
		return "", fmt.Errorf("token exchange issued %q, expected %q", info.IssuedTokenType, tokenTypeSAML2)
	}

	decoded, err := base64.StdEncoding.DecodeString(info.AccessToken)
	if err != nil {
		return "", fmt.Errorf("decoding SAML token: %w", err)
	}

	saml := stripXMLDeclaration(string(decoded))
	if saml == "" {
		return "", errors.New("token exchange returned an empty SAML token")
	}
	return saml, nil
}

func stripXMLDeclaration(doc string) string {
	doc = strings.TrimSpace(doc)
	if strings.HasPrefix(doc, "<?xml") {
		if end := strings.Index(doc, "?>"); end >= 0 {
			doc = strings.TrimSpace(doc[end+len("?>"):])
		}
	}
	return doc
}
