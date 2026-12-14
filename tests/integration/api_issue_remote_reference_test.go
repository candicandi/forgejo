// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package integration

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	auth_model "forgejo.org/models/auth"
	"forgejo.org/models/db"
	issues_model "forgejo.org/models/issues"
	repo_model "forgejo.org/models/repo"
	"forgejo.org/models/unit"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/remoteissue"
	api "forgejo.org/modules/structs"
	"forgejo.org/modules/test"
	repo_service "forgejo.org/services/repository"
	"forgejo.org/tests"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPIIssueRemoteReferencePermissions(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{OwnerID: owner.ID, Name: "repo1"})
	issue := unittest.AssertExistsAndLoadBean(t, &issues_model.Issue{RepoID: repo.ID, Index: 1})
	session := loginUser(t, owner.Name)
	token := getTokenForLoggedInUser(t, session, auth_model.AccessTokenScopeWriteIssue)
	readToken := getTokenForLoggedInUser(t, session, auth_model.AccessTokenScopeReadIssue)
	endpoint := fmt.Sprintf("/api/v1/repos/%s/%s/issues/%d/remote-references", owner.Name, repo.Name, issue.Index)
	form := api.CreateRemoteIssueReferenceOption{URL: "https://github.com/a/b/issues/1", Relation: "blocking"}
	calls := 0
	var fetchError error
	defer test.MockVariableValue(&remoteissue.DefaultClient, remoteissue.Fetcher(remoteIssueFetcher(func(ctx context.Context, rawURL string) (*remoteissue.Reference, error) {
		calls++
		return &remoteissue.Reference{Title: "Remote issue", State: "open"}, fetchError
	})))()
	// Dependencies are disabled on repo1.
	MakeRequest(t, NewRequest(t, "GET", endpoint), http.StatusNotFound)
	MakeRequest(t, NewRequestWithJSON(t, "POST", endpoint, form).AddTokenAuth(token), http.StatusNotFound)
	assert.Zero(t, calls)
	require.NoError(t, repo_service.UpdateRepositoryUnits(db.DefaultContext, repo, []repo_model.RepoUnit{{
		RepoID: repo.ID, Type: unit.TypeIssues, Config: &repo_model.IssuesConfig{EnableDependencies: true},
	}}, nil))
	MakeRequest(t, NewRequestWithJSON(t, "POST", endpoint, form).AddTokenAuth(readToken), http.StatusForbidden)
	assert.Zero(t, calls)
	fetchError = remoteissue.ErrRateLimited
	MakeRequest(t, NewRequestWithJSON(t, "POST", endpoint, form).AddTokenAuth(token), http.StatusTooManyRequests)
	fetchError = errors.New("upstream not found")
	MakeRequest(t, NewRequestWithJSON(t, "POST", endpoint, form).AddTokenAuth(token), http.StatusBadGateway)
	unittest.AssertCount(t, &issues_model.RemoteIssueReference{IssueID: issue.ID}, 0)
	fetchError = nil
	resp := MakeRequest(t, NewRequestWithJSON(t, "POST", endpoint, form).AddTokenAuth(token), http.StatusCreated)
	var ref api.RemoteIssueReference
	DecodeJSON(t, resp, &ref)

	// Archived repositories permit cached reads but no reference mutations.
	_, err := db.GetEngine(db.DefaultContext).ID(repo.ID).Cols("is_archived").Update(&repo_model.Repository{IsArchived: true})
	require.NoError(t, err)
	MakeRequest(t, NewRequest(t, "GET", endpoint), http.StatusOK)
	before := calls
	MakeRequest(t, NewRequestWithJSON(t, "POST", endpoint, form).AddTokenAuth(token), http.StatusLocked)
	MakeRequest(t, NewRequest(t, "DELETE", fmt.Sprintf("%s/%d", endpoint, ref.ID)).AddTokenAuth(token), http.StatusLocked)
	assert.Equal(t, before, calls)
}

func TestAPIPullRemoteReferences(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1})
	require.NoError(t, repo_service.UpdateRepositoryUnits(db.DefaultContext, repo, []repo_model.RepoUnit{{
		RepoID: repo.ID, Type: unit.TypeIssues, Config: &repo_model.IssuesConfig{EnableDependencies: true},
	}}, nil))
	pull := unittest.AssertExistsAndLoadBean(t, &issues_model.Issue{RepoID: repo.ID, Index: 2})
	require.True(t, pull.IsPull)
	token := getUserToken(t, owner.Name, auth_model.AccessTokenScopeWriteIssue)
	endpoint := fmt.Sprintf("/api/v1/repos/%s/%s/issues/%d/remote-references", owner.Name, repo.Name, pull.Index)
	defer test.MockVariableValue(&remoteissue.DefaultClient, remoteissue.Fetcher(remoteIssueFetcher(func(ctx context.Context, rawURL string) (*remoteissue.Reference, error) {
		return &remoteissue.Reference{Title: "Upstream PR", State: "merged", IsPull: true}, nil
	})))()
	resp := MakeRequest(t, NewRequestWithJSON(t, "POST", endpoint, api.CreateRemoteIssueReferenceOption{
		URL: "https://codeberg.org/forgejo/forgejo/pulls/1", Relation: "blocked_by",
	}).AddTokenAuth(token), http.StatusCreated)
	var ref api.RemoteIssueReference
	DecodeJSON(t, resp, &ref)
	assert.Equal(t, "merged", ref.State)
	MakeRequest(t, NewRequest(t, "GET", fmt.Sprintf("/user2/repo1/pulls/%d", pull.Index)), http.StatusOK)
	MakeRequest(t, NewRequest(t, "DELETE", fmt.Sprintf("%s/%d", endpoint, ref.ID)).AddTokenAuth(token), http.StatusNoContent)
}
