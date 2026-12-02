// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vcfsso

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/vmware/govmomi/vapi/authentication"
	"github.com/vmware/govmomi/vapi/rest"
)

const (
	grantTypeTokenExchange = "urn:ietf:params:oauth:grant-type:token-exchange"
	tokenTypeSAML2         = "urn:ietf:params:oauth:token-type:saml2"
	tokenTypeAccessToken   = "urn:ietf:params:oauth:token-type:access_token"
	tokenTypeIDToken       = "urn:ietf:params:oauth:token-type:id_token"

	samlAssertionNamespace = "urn:oasis:names:tc:SAML:2.0:assertion"
	samlAssertionElement   = "Assertion"
)

func exchangeForSAML(ctx context.Context, rc *rest.Client, token *oauthToken) (string, int, error) {
	if token == nil || token.AccessToken == "" {
		return "", 0, errors.New("no access token to exchange")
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
		return "", 0, err
	}
	if info.IssuedTokenType != "" && info.IssuedTokenType != tokenTypeSAML2 {
		return "", 0, fmt.Errorf("token exchange issued %q, expected %q", info.IssuedTokenType, tokenTypeSAML2)
	}

	assertion, err := extractRootElement(info.AccessToken)
	if err != nil {
		return "", 0, err
	}
	return assertion, info.ExpiresIn, nil
}

// extractRootElement returns the root element's original bytes, as sts.Signer embeds the token verbatim and re-marshalling breaks its signature.
func extractRootElement(accessToken string) (string, error) {
	doc, err := base64.StdEncoding.DecodeString(accessToken)
	if err != nil {
		return "", fmt.Errorf("decoding base64: %w", err)
	}

	d := xml.NewDecoder(bytes.NewReader(doc))
	for {
		start := d.InputOffset()
		tok, err := d.Token()
		if err == io.EOF {
			return "", errors.New("no root element")
		}
		if err != nil {
			return "", err
		}
		if root, ok := tok.(xml.StartElement); ok {
			if root.Name.Space != samlAssertionNamespace || root.Name.Local != samlAssertionElement {
				return "", fmt.Errorf("root element is {%s}%s, expected a SAML 2.0 assertion", root.Name.Space, root.Name.Local)
			}
			if err := d.Skip(); err != nil {
				return "", err
			}
			return string(doc[start:d.InputOffset()]), nil
		}
	}
}
