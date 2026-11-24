// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"net/http"

	"forgejo.org/modules/base"
	"forgejo.org/services/context"
)

const (
	tplSCIMClients    base.TplName = "admin/scim/list"
	tplSCIMClientNew  base.TplName = "admin/scim/new"
	tplSCIMClientEdit base.TplName = "admin/scim/edit"
)

// Authentications show authentication config page
func ListSCIMClients(ctx *context.Context) {
	ctx.Data["Title"] = ctx.Tr("admin.scim")
	ctx.Data["PageIsAdminSCIMClients"] = true

	// TODO for this, we need the DB model
	// var err error
	// ctx.Data["SCIMClients"], ctx.Data["Total"], err = db.FindAndCount[auth.Source](ctx, auth.FindSourcesOptions{})
	// if err != nil {
	// 	ctx.ServerError("auth.Sources", err)
	// 	return
	// }

	ctx.HTML(http.StatusOK, tplSCIMClients)
}

// Authentications show authentication config page
func NewSCIMClientGET(ctx *context.Context) {
	ctx.Data["Title"] = ctx.Tr("admin.scim")
	ctx.Data["PageIsAdminSCIMClients"] = true

	// TODO for this, we need the DB model
	// var err error
	// ctx.Data["SCIMClients"], ctx.Data["Total"], err = db.FindAndCount[auth.Source](ctx, auth.FindSourcesOptions{})
	// if err != nil {
	// 	ctx.ServerError("auth.Sources", err)
	// 	return
	// }

	ctx.HTML(http.StatusOK, tplSCIMClientNew)
}
