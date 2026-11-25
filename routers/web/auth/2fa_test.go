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

func Test2FARedirect(t *testing.T) {
	ctx, resp := contexttest.MockContext(t, "/user/two_factor")
	TwoFactor(ctx)
	assert.Equal(t, http.StatusFound, resp.Code)
	assert.Equal(t, "/user/login", resp.Header().Get("location"))
}

func Test2FAPostWithoutSession(t *testing.T) {
	ctx, resp := contexttest.MockContext(t, "POST /user/two_factor")
	web.SetForm(ctx, &forms.TwoFactorAuthForm{})
	TwoFactorPost(ctx)
	assert.Equal(t, http.StatusFound, resp.Code)
	assert.Equal(t, "/user/login", resp.Header().Get("location"))
}

func Test2FAScratchWithoutSession(t *testing.T) {
	ctx, resp := contexttest.MockContext(t, "/user/two_factor/scratch")
	TwoFactorScratch(ctx)
	assert.Equal(t, http.StatusFound, resp.Code)
	assert.Equal(t, "/user/login", resp.Header().Get("location"))
}

func Test2FAScratchPostWithoutSession(t *testing.T) {
	ctx, resp := contexttest.MockContext(t, "POST /user/two_factor/scratch")
	web.SetForm(ctx, &forms.TwoFactorScratchAuthForm{})
	TwoFactorScratchPost(ctx)
	assert.Equal(t, http.StatusFound, resp.Code)
	assert.Equal(t, "/user/login", resp.Header().Get("location"))
}
