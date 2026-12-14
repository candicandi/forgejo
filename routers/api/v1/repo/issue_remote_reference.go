// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package repo

import (
	"errors"
	"net/http"

	"forgejo.org/models/db"
	issues_model "forgejo.org/models/issues"
	"forgejo.org/modules/remoteissue"
	api "forgejo.org/modules/structs"
	"forgejo.org/modules/util"
	"forgejo.org/modules/web"
	"forgejo.org/services/context"
	"forgejo.org/services/convert"
	issue_service "forgejo.org/services/issue"
)

func remoteReferenceIssue(ctx *context.APIContext, write bool) *issues_model.Issue {
	issue := ctx.LoadIssue("index")
	if ctx.Written() {
		return nil
	}
	if !ctx.Repo().Repository.IsDependenciesEnabled(ctx) || !ctx.Repo().CanReadIssuesOrPulls(issue.IsPull) || write && !ctx.Repo().CanWriteIssuesOrPulls(issue.IsPull) {
		ctx.NotFound()
		return nil
	}
	issue.Repo = ctx.Repo().Repository
	return issue
}

// ListRemoteIssueReferences lists cached remote dependencies without upstream requests.
func ListRemoteIssueReferences(ctx *context.APIContext) {
	// swagger:operation GET /repos/{owner}/{repo}/issues/{index}/remote-references issue issueListRemoteReferences
	// ---
	// summary: List an issue's remote references
	// produces:
	// - application/json
	// parameters:
	// - name: owner
	//   in: path
	//   type: string
	//   required: true
	// - name: repo
	//   in: path
	//   type: string
	//   required: true
	// - name: index
	//   in: path
	//   type: integer
	//   format: int64
	//   required: true
	// - name: page
	//   in: query
	//   type: integer
	// - name: limit
	//   in: query
	//   type: integer
	// responses:
	//   "200":
	//     "$ref": "#/responses/RemoteIssueReferenceList"
	//   "404":
	//     "$ref": "#/responses/notFound"

	issue := remoteReferenceIssue(ctx, false)
	if ctx.Written() {
		return
	}
	refs, err := issues_model.GetRemoteIssueReferences(ctx, issue.ID, db.ListOptions{
		Page: ctx.FormInt("page"), PageSize: convert.ToCorrectPageSize(ctx.FormInt("limit")),
	})
	if err != nil {
		ctx.ServerError("GetRemoteIssueReferences", err)
		return
	}
	result := make([]*api.RemoteIssueReference, 0, len(refs))
	for _, ref := range refs {
		result = append(result, convert.ToRemoteIssueReference(ref))
	}
	ctx.JSON(http.StatusOK, result)
}

// CreateRemoteIssueReference creates a cached external dependency.
func CreateRemoteIssueReference(ctx *context.APIContext) {
	// swagger:operation POST /repos/{owner}/{repo}/issues/{index}/remote-references issue issueCreateRemoteReference
	// ---
	// summary: Add a remote issue or pull request reference
	// consumes:
	// - application/json
	// produces:
	// - application/json
	// parameters:
	// - name: owner
	//   in: path
	//   type: string
	//   required: true
	// - name: repo
	//   in: path
	//   type: string
	//   required: true
	// - name: index
	//   in: path
	//   type: integer
	//   format: int64
	//   required: true
	// - name: body
	//   in: body
	//   required: true
	//   schema:
	//     "$ref": "#/definitions/CreateRemoteIssueReferenceOption"
	// responses:
	//   "201":
	//     "$ref": "#/responses/RemoteIssueReference"
	//   "400":
	//     "$ref": "#/responses/error"
	//   "404":
	//     "$ref": "#/responses/notFound"
	//   "409":
	//     description: The reference already exists
	//   "423":
	//     "$ref": "#/responses/repoArchivedError"
	//   "429":
	//     description: Remote issue request rate limit reached
	//   "502":
	//     description: The upstream issue could not be read

	issue := remoteReferenceIssue(ctx, true)
	if ctx.Written() {
		return
	}
	form := web.GetForm(ctx).(*api.CreateRemoteIssueReferenceOption)
	ref, err := issue_service.CreateRemoteIssueReference(ctx, ctx.Doer(), issue, form.URL, form.Relation)
	if err != nil {
		switch {
		case errors.Is(err, util.ErrInvalidArgument):
			ctx.Error(http.StatusBadRequest, "CreateRemoteIssueReference", err)
		case errors.Is(err, util.ErrAlreadyExist):
			ctx.Error(http.StatusConflict, "CreateRemoteIssueReference", err)
		case errors.Is(err, remoteissue.ErrRateLimited):
			ctx.Error(http.StatusTooManyRequests, "CreateRemoteIssueReference", err)
		case errors.Is(err, remoteissue.ErrUnavailable):
			ctx.Error(http.StatusBadGateway, "CreateRemoteIssueReference", err)
		default:
			ctx.ServerError("CreateRemoteIssueReference", err)
		}
		return
	}
	ctx.JSON(http.StatusCreated, convert.ToRemoteIssueReference(ref))
}

// DeleteRemoteIssueReference removes a reference belonging to this local issue.
func DeleteRemoteIssueReference(ctx *context.APIContext) {
	// swagger:operation DELETE /repos/{owner}/{repo}/issues/{index}/remote-references/{reference_id} issue issueDeleteRemoteReference
	// ---
	// summary: Remove a remote issue reference
	// produces:
	// - application/json
	// parameters:
	// - name: owner
	//   in: path
	//   type: string
	//   required: true
	// - name: repo
	//   in: path
	//   type: string
	//   required: true
	// - name: index
	//   in: path
	//   type: integer
	//   format: int64
	//   required: true
	// - name: reference_id
	//   in: path
	//   type: integer
	//   format: int64
	//   required: true
	// responses:
	//   "204":
	//     "$ref": "#/responses/empty"
	//   "404":
	//     "$ref": "#/responses/notFound"
	//   "423":
	//     "$ref": "#/responses/repoArchivedError"

	issue := remoteReferenceIssue(ctx, true)
	if ctx.Written() {
		return
	}
	if err := issues_model.DeleteRemoteIssueReference(ctx, ctx.Doer(), issue, ctx.ParamsInt64("reference_id")); err != nil {
		if errors.Is(err, util.ErrNotExist) {
			ctx.NotFound("DeleteRemoteIssueReference", err)
		} else {
			ctx.ServerError("DeleteRemoteIssueReference", err)
		}
		return
	}
	ctx.Status(http.StatusNoContent)
}
