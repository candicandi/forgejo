// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package auth

import (
	"net/http"
	"testing"

	"forgejo.org/services/contexttest"

	"github.com/stretchr/testify/assert"
)

func TestWebAuthnWithoutSession(t *testing.T) {
	ctx, resp := contexttest.MockContext(t, "/user/webauthn")
	WebAuthn(ctx)
	assert.Equal(t, http.StatusFound, resp.Code)
	assert.Equal(t, "/user/login", resp.Header().Get("location"))
}

func TestWebAuthnLoginAssertionWithoutSession(t *testing.T) {
	ctx, resp := contexttest.MockContext(t, "GET /user/webauthn/assertion")
	WebAuthnLoginAssertion(ctx)
	assert.Equal(t, http.StatusFound, resp.Code)
	assert.Equal(t, "/user/login", resp.Header().Get("location"))
}

func TestWebAuthnLoginAssertionPostWithoutSession(t *testing.T) {
	ctx, resp := contexttest.MockContext(t, "POST /user/webauthn/assertion")
	WebAuthnLoginAssertionPost(ctx)
	assert.Equal(t, http.StatusFound, resp.Code)
	assert.Equal(t, "/user/login", resp.Header().Get("location"))
}
