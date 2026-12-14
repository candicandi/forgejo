// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package repo

import (
	"errors"
	"net/http"

	issues_model "forgejo.org/models/issues"
	"forgejo.org/modules/remoteissue"
	"forgejo.org/modules/util"
	"forgejo.org/services/context"
	issue_service "forgejo.org/services/issue"
)

func remoteReferenceIssue(ctx *context.Context) *issues_model.Issue {
	issue, err := issues_model.GetIssueByIndex(ctx, ctx.Repo.Repository.ID, ctx.ParamsInt64("index"))
	if err != nil {
		if issues_model.IsErrIssueNotExist(err) {
			ctx.NotFound("GetIssueByIndex", err)
		} else {
			ctx.ServerError("GetIssueByIndex", err)
		}
		return nil
	}
	if !ctx.Repo.CanCreateIssueDependencies(ctx, ctx.Doer, issue.IsPull) {
		ctx.Error(http.StatusForbidden, "CanCreateIssueDependencies")
		return nil
	}
	issue.Repo = ctx.Repo.Repository
	return issue
}

// AddRemoteIssueReference adds a remote reference from the dependency sidebar.
func AddRemoteIssueReference(ctx *context.Context) {
	issue := remoteReferenceIssue(ctx)
	if ctx.Written() {
		return
	}
	_, err := issue_service.CreateRemoteIssueReference(ctx, ctx.Doer, issue, ctx.FormString("url"), ctx.FormString("relation"))
	if err != nil {
		switch {
		case errors.Is(err, util.ErrInvalidArgument):
			ctx.Flash.Error(ctx.Tr("repo.issues.remote_reference.invalid"))
		case errors.Is(err, util.ErrAlreadyExist):
			ctx.Flash.Error(ctx.Tr("repo.issues.remote_reference.exists"))
		case errors.Is(err, remoteissue.ErrRateLimited):
			ctx.Flash.Error(ctx.Tr("repo.issues.remote_reference.rate_limited"))
		case errors.Is(err, remoteissue.ErrUnavailable):
			ctx.Flash.Error(ctx.Tr("repo.issues.remote_reference.fetch_error"))
		default:
			ctx.ServerError("CreateRemoteIssueReference", err)
			return
		}
	}
	ctx.Redirect(issue.Link())
}

// DeleteRemoteIssueReference removes a remote reference owned by this issue.
func DeleteRemoteIssueReference(ctx *context.Context) {
	issue := remoteReferenceIssue(ctx)
	if ctx.Written() {
		return
	}
	if err := issues_model.DeleteRemoteIssueReference(ctx, ctx.Doer, issue, ctx.ParamsInt64("reference_id")); err != nil {
		if errors.Is(err, util.ErrNotExist) {
			ctx.NotFound("DeleteRemoteIssueReference", err)
		} else {
			ctx.ServerError("DeleteRemoteIssueReference", err)
		}
		return
	}
	ctx.Redirect(issue.Link())
}
