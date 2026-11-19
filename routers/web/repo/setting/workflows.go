// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package setting

import (
	"net/http"

	"forgejo.org/modules/base"
	"forgejo.org/modules/log"
	"forgejo.org/modules/web"
	"forgejo.org/services/context"
	"forgejo.org/services/forms"
	repo_service "forgejo.org/services/repository"
)

const (
	tplRepoWorkflows base.TplName = "repo/settings/workflows"
)

// Workflows show a repository's workflows settings page
func Workflows(ctx *context.Context) {
	ctx.Data["Title"] = ctx.Tr("actions.workflows")
	ctx.Data["PageIsSharedSettingsWorkflows"] = true

	ctx.HTML(http.StatusOK, tplRepoWorkflows)
}

func WorkflowsPost(ctx *context.Context) {
	form := web.GetForm(ctx).(*forms.RepoWorkflowsSettingForm)
	if ctx.HasError() {
		ctx.Redirect(ctx.Repo.Repository.Link() + "/settings/actions/workflows")
		return
	}

	repo := ctx.Repo.Repository

	if repo.IsExposeWorkflowsEnabled != form.EnableExposeWorkflows {
		repo.IsExposeWorkflowsEnabled = form.EnableExposeWorkflows
		if err := repo_service.UpdateRepository(ctx, repo, false); err != nil {
			ctx.ServerError("UpdateRepository", err)
			return
		}
	}
	log.Trace("Workflow settings updated: %s/%s", ctx.Repo.Owner.Name, repo.Name)
	ctx.Flash.Success(ctx.Tr("repo.settings.update_workflows_success"))
	ctx.Redirect(ctx.Repo.RepoLink + "/settings/actions/workflows")
}
