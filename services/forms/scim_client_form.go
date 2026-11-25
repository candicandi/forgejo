// Copyright 2014 The Gogs Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package forms

import (
	"net/http"

	"forgejo.org/modules/web/middleware"
	"forgejo.org/services/context"

	"code.forgejo.org/go-chi/binding"
)

// SCIMClientForm for creating a SCIMClient
type SCIMClientForm struct {
	ID            int64
	Name          string `binding:"Required;MaxSize(255)"`
	IsActive      bool
	GenerateToken bool
}

// Validate validates fields
func (f *SCIMClientForm) Validate(req *http.Request, errs binding.Errors) binding.Errors {
	ctx := context.GetValidateContext(req)
	return middleware.Validate(errs, ctx.Data, f, ctx.Locale)
}
