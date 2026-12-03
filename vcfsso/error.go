// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vcfsso

type Error struct {
	StatusCode  int    `json:"-"`
	Code        string `json:"error"`
	Description string `json:"error_description,omitempty"`
	URI         string `json:"error_uri,omitempty"`
}

func (e *Error) Error() string {
	msg := "failed to issue OAuth2 access token."
	if e.Description != "" {
		msg += " " + e.Description
	}
	if e.Code != "" {
		msg += " Error code: " + e.Code
	}
	if e.URI != "" {
		msg += " More information about this error can be seen at: " + e.URI
	}
	return msg
}
