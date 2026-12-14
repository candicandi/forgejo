// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"fmt"
	"net/http"
	"net/url"

	"forgejo.org/models/auth"
	"forgejo.org/models/db"
	"forgejo.org/models/scim"
	"forgejo.org/modules/base"
	"forgejo.org/modules/log"
	"forgejo.org/modules/setting"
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

// PostNewSCIMClient create a new SCIMClient and generate a token if necessary
func PostNewSCIMClient(ctx *context.Context) {
	form := *web.GetForm(ctx).(*forms.SCIMClientForm)
	ctx.Data["Title"] = ctx.Tr("admin.scim")
	ctx.Data["PageIsAdminSCIMClients"] = true
	ctx.Data["SCIMClientName"] = form.Name
	ctx.Data["IsActive"] = form.IsActive
	scimClient, err := scim_service.NewSCIMClient(&scim_service.ClientOpts{
		Name:     form.Name,
		IsActive: form.IsActive,
	})
	if err != nil {
		switch {
		case db.IsErrNameCharsNotAllowed(err):
			ctx.Data["Err_Name"] = true
			ctx.RenderWithErr(ctx.Tr("user.form.name_chars_not_allowed", err.(db.ErrNameCharsNotAllowed).Name), tplSCIMClientNew, &form)
			return
		default:
			ctx.ServerError("scim_service.NewSCIMClient", err)
			return
		}
	}
	var token *auth.AccessToken
	if form.GenerateToken {
		token = &auth.AccessToken{}
	}
	if err := scim_service.CreateSCIMClient(ctx, scimClient, token); err != nil {
		ctx.ServerError("scim_service.CreateSCIMClient", err)
		return
	}
	if form.GenerateToken {
		ctx.Flash.Success(ctx.Tr("settings.generate_token_success"))
		ctx.Flash.Info(token.Token)
		ctx.Redirect(setting.AppSubURL + "/admin/scim")
		return
	}
	log.Trace("SCIMClient created by admin(%s): %s", ctx.Doer.Name, form.Name)
	ctx.Flash.Success(ctx.Tr("admin.scim.new_success", form.Name))
	ctx.Redirect(setting.AppSubURL + "/admin/scim")
}

func GetEditSCIMClient(ctx *context.Context) {
	ctx.Data["Title"] = ctx.Tr("admin.scim")
	ctx.Data["PageIsAdminSCIMClients"] = true
	client, err := scim_service.GetSCIMClientByID(ctx, ctx.ParamsInt64("clientId"))
	if err != nil {
		ctx.ServerError("scim_service.GetSCIMClientByID", err)
		return
	}
	ctx.Data["SCIMClientName"] = client.Name
	ctx.Data["IsActive"] = client.IsActive
	ctx.HTML(http.StatusOK, tplSCIMClientEdit)
}

func PostEditSCIMClient(ctx *context.Context) {
	form := *web.GetForm(ctx).(*forms.SCIMClientForm)
	ctx.Data["Title"] = ctx.Tr("admin.scim")
	ctx.Data["PageIsAdminSCIMClients"] = true
	client, err := scim_service.GetSCIMClientByID(ctx, ctx.ParamsInt64("clientId"))
	if err != nil {
		ctx.ServerError("scim_service.GetSCIMClientByID", err)
		return
	}
	var token *auth.AccessToken
	if form.GenerateToken {
		token = &auth.AccessToken{}
	}
	client.Name = form.Name
	client.IsActive = form.IsActive
	err = scim_service.UpdateSCIMClient(ctx, client, token)
	if err != nil {
		ctx.ServerError("scim_service.UpdateSCIMClient", err)
		return
	}
	if form.GenerateToken {
		// TODO Token validation? && checks if token already exists?
		ctx.Flash.Success(ctx.Tr("settings.generate_token_success"))
		ctx.Flash.Info(token.Token)
		ctx.Redirect(setting.AppSubURL + "/admin/scim")
		return
	}
	log.Trace("SCIMClient updated by admin(%s): %s", ctx.Doer.Name, form.Name)
	ctx.Flash.Success(ctx.Tr("admin.scim.updated_success", form.Name))
	ctx.Redirect(setting.AppSubURL + "/admin/scim")
}

// DeleteSCIMClient response for deleting a scim client
func DeleteSCIMClient(ctx *context.Context) {
	client, err := scim_service.GetSCIMClientByID(ctx, ctx.ParamsInt64("clientId"))
	if err != nil {
		ctx.ServerError("scim_service.GetSCIMClientByID", err)
		return
	}
	if err = scim_service.DeleteSCIMClient(ctx, client); err != nil {
		ctx.Flash.Error(fmt.Sprintf("scim_service.DeleteSCIMClientByID: %v", err))
		ctx.JSONRedirect(setting.AppSubURL + "/admin/scim/" + url.PathEscape(ctx.Params("clientId")))
		return
	}
	log.Trace("SCIM client deleted by admin(%s): %d", ctx.Doer.Name, client.ID)
	ctx.Flash.Success(ctx.Tr("admin.scim.deletion_success"))
	ctx.JSONRedirect(setting.AppSubURL + "/admin/scim")
}
