// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"net/http"

	"forgejo.org/models/scim"
	"forgejo.org/modules/base"
	"forgejo.org/modules/web"
	"forgejo.org/services/context"
	"forgejo.org/services/forms"
	scim_service "forgejo.org/services/scim"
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

	clients, total, err := scim_service.ListSCIMClientsByOptions(ctx, &scim.FindSCIMClientsOptions{})
	if err != nil {
		ctx.ServerError("scim_service.ListSCIMClientsByOptions", err)
		return
	}
	ctx.Data["SCIMClients"] = clients
	ctx.Data["Total"] = total

	ctx.HTML(http.StatusOK, tplSCIMClients)
}

// GetNewSCIMClient show the create new SCIM client page
func GetNewSCIMClient(ctx *context.Context) {
	ctx.Data["Title"] = ctx.Tr("admin.scim")
	ctx.Data["PageIsAdminSCIMClients"] = true

	ctx.HTML(http.StatusOK, tplSCIMClientNew)
}

// Authentications show authentication config page
func PostNewSCIMClient(ctx *context.Context) {
	form := *web.GetForm(ctx).(*forms.SCIMClientForm)
	ctx.Data["Title"] = ctx.Tr("admin.scim")
	ctx.Data["PageIsAdminSCIMClients"] = true

	ctx.Data["SCIMClientName"] = form.Name

	scimClient := scim_service.NewSCIMClient(form.Name)

	// TODO Check if token should be generated
	if err := scim_service.CreateSCIMClient(ctx, scimClient); err != nil {
		ctx.ServerError("scim_service.CreateSCIMClient", err)
		return
	}

	ctx.HTML(http.StatusOK, tplSCIMClients)
}

func GetEditSCIMClient(ctx *context.Context) {
	form := *web.GetForm(ctx).(*forms.SCIMClientForm)
	ctx.Data["Title"] = ctx.Tr("admin.scim")
	ctx.Data["PageIsAdminSCIMClients"] = true
	ctx.Data["SCIMClientName"] = form.Name
	ctx.Data["SCIMClientActive"] = form.IsActive

}
