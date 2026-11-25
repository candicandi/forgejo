// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package auth

import (
	"net/http"
	"testing"

	"forgejo.org/modules/web"
	"forgejo.org/services/contexttest"
	"forgejo.org/services/forms"

	"github.com/stretchr/testify/assert"
)

func TestLinkAccountWithoutSession(t *testing.T) {
	ctx, resp := contexttest.MockContext(t, "/user/link_account")
	LinkAccount(ctx)
	assert.Equal(t, http.StatusFound, resp.Code)
	assert.Equal(t, "/user/login", resp.Header().Get("location"))
}

func TestLinkAccountPostSignInWithoutSession(t *testing.T) {
	ctx, resp := contexttest.MockContext(t, "POST /user/link_account_signin")
	web.SetForm(ctx, &forms.SignInForm{})
	LinkAccountPostSignIn(ctx)
	assert.Equal(t, http.StatusFound, resp.Code)
	assert.Equal(t, "/user/login", resp.Header().Get("location"))
}

func TestLinkAccountPostRegisterWithoutSession(t *testing.T) {
	ctx, resp := contexttest.MockContext(t, "POST /user/link_account_signup")
	web.SetForm(ctx, &forms.RegisterForm{})
	LinkAccountPostRegister(ctx)
	assert.Equal(t, http.StatusFound, resp.Code)
	assert.Equal(t, "/user/login", resp.Header().Get("location"))
}
