// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package repo

import (
	"net/http"

	issues_model "forgejo.org/models/issues"
	"forgejo.org/services/context"
)

const tplIssueViewAutorefresh = "repo/issue/view_autorefresh"

// GetIssueVersion returns an opaque version of the issue, which changes whenever
// something shown on the issue page changes. It lets the issue page cheaply
// check whether it is outdated.
func GetIssueVersion(ctx *context.Context) {
	issue, err := issues_model.GetIssueByIndex(ctx, ctx.Repo.Repository.ID, ctx.ParamsInt64(":index"))
	if err != nil {
		ctx.NotFoundOrServerError("GetIssueByIndex", issues_model.IsErrIssueNotExist, err)
		return
	}
	issue.Repo = ctx.Repo.Repository
	checkIssueRights(ctx, issue)
	if ctx.Written() {
		return
	}

	version, err := issues_model.GetIssueVersion(ctx, issue)
	if err != nil {
		ctx.ServerError("GetIssueVersion", err)
		return
	}

	ctx.Resp.Header().Set("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, map[string]string{"version": version})
}
