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
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/remoteissue"
	api "forgejo.org/modules/structs"
	"forgejo.org/modules/test"
	issue_service "forgejo.org/services/issue"
	"forgejo.org/tests"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type remoteIssueFetcher func(context.Context, string) (*remoteissue.Reference, error)

func (f remoteIssueFetcher) Fetch(ctx context.Context, rawURL string) (*remoteissue.Reference, error) {
	return f(ctx, rawURL)
}

func TestIssueRemoteReferences(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{OwnerID: owner.ID, Name: "repo256"})
	issue := createIssue(t, owner, repo, "Remote references", "Track external work")
	other := createIssue(t, owner, repo, "Other issue", "")
	session := loginUser(t, owner.Name)
	token := getTokenForLoggedInUser(t, session, auth_model.AccessTokenScopeWriteIssue)
	readerToken := getUserToken(t, "user4", auth_model.AccessTokenScopeWriteIssue)
	endpoint := fmt.Sprintf("/api/v1/repos/%s/%s/issues/%d/remote-references", owner.Name, repo.Name, issue.Index)
	webURL := fmt.Sprintf("/%s/%s/issues/%d", owner.Name, repo.Name, issue.Index)
	calls := 0
	state := "open"
	var fetchError error
	defer test.MockVariableValue(&remoteissue.DefaultClient, remoteissue.Fetcher(remoteIssueFetcher(func(ctx context.Context, rawURL string) (*remoteissue.Reference, error) {
		calls++
		return &remoteissue.Reference{URL: rawURL, Title: `Upstream <script>alert("title")</script>`, State: state, IsPull: true}, fetchError
	})))()
	form := api.CreateRemoteIssueReferenceOption{URL: "https://codeberg.org/forgejo/forgejo/pulls/42", Relation: "blocked_by"}

	// Permission checks must precede all outbound requests.
	MakeRequest(t, NewRequestWithJSON(t, "POST", endpoint, form).AddTokenAuth(readerToken), http.StatusNotFound)
	assert.Zero(t, calls)
	MakeRequest(t, NewRequestWithJSON(t, "POST", endpoint, api.CreateRemoteIssueReferenceOption{URL: "http://127.0.0.1/issues/1", Relation: "blocked_by"}).AddTokenAuth(token), http.StatusBadRequest)
	MakeRequest(t, NewRequestWithJSON(t, "POST", endpoint, api.CreateRemoteIssueReferenceOption{URL: form.URL, Relation: "unknown"}).AddTokenAuth(token), http.StatusBadRequest)
	assert.Zero(t, calls)

	resp := MakeRequest(t, NewRequestWithJSON(t, "POST", endpoint, form).AddTokenAuth(token), http.StatusCreated)
	var ref api.RemoteIssueReference
	DecodeJSON(t, resp, &ref)
	assert.Equal(t, "open", ref.State)
	assert.False(t, ref.CheckedAt.IsZero())
	MakeRequest(t, NewRequestWithJSON(t, "POST", endpoint, form).AddTokenAuth(token), http.StatusConflict)
	assert.Equal(t, 1, calls, "duplicate rejected before fetch")
	unittest.AssertCount(t, &issues_model.Comment{IssueID: issue.ID, Type: issues_model.CommentTypeAddRemoteReference}, 1)

	resp = MakeRequest(t, NewRequest(t, "GET", endpoint), http.StatusOK)
	var refs []api.RemoteIssueReference
	DecodeJSON(t, resp, &refs)
	require.Len(t, refs, 1)
	assert.Equal(t, ref.ID, refs[0].ID)
	resp = MakeRequest(t, NewRequest(t, "GET", webURL), http.StatusOK)
	assert.Contains(t, resp.Body.String(), "Blocked by (external)")
	assert.Contains(t, resp.Body.String(), "Upstream &lt;script&gt;")
	assert.NotContains(t, resp.Body.String(), `<script>alert("title")</script>`)

	wrongEndpoint := fmt.Sprintf("/api/v1/repos/%s/%s/issues/%d/remote-references/%d", owner.Name, repo.Name, other.Index, ref.ID)
	MakeRequest(t, NewRequest(t, "DELETE", wrongEndpoint).AddTokenAuth(token), http.StatusNotFound)
	MakeRequest(t, NewRequest(t, "DELETE", fmt.Sprintf("%s/%d", endpoint, ref.ID)).AddTokenAuth(readerToken), http.StatusNotFound)

	// A failed poll retains the last successful metadata and emits no close event.
	_, err := db.GetEngine(db.DefaultContext).ID(ref.ID).Cols("attempted_unix").Update(&issues_model.RemoteIssueReference{AttemptedUnix: 1})
	require.NoError(t, err)
	fetchError = errors.New("upstream unavailable")
	require.Error(t, issue_service.UpdateRemoteIssueReferences(db.DefaultContext, owner, 100))
	saved := unittest.AssertExistsAndLoadBean(t, &issues_model.RemoteIssueReference{ID: ref.ID})
	assert.Equal(t, "open", saved.State)
	assert.Equal(t, ref.CheckedAt.Unix(), int64(saved.CheckedUnix))
	unittest.AssertCount(t, &issues_model.Comment{IssueID: issue.ID, Type: issues_model.CommentTypeRemoteReferenceClosed}, 0)
	fetchError, state = nil, "merged"
	_, err = db.GetEngine(db.DefaultContext).ID(ref.ID).Cols("attempted_unix").Update(&issues_model.RemoteIssueReference{AttemptedUnix: 1})
	require.NoError(t, err)
	require.NoError(t, issue_service.UpdateRemoteIssueReferences(db.DefaultContext, owner, 100))
	require.NoError(t, issue_service.UpdateRemoteIssueReferences(db.DefaultContext, owner, 100))
	unittest.AssertCount(t, &issues_model.Comment{IssueID: issue.ID, Type: issues_model.CommentTypeRemoteReferenceClosed}, 1)
	resp = MakeRequest(t, NewRequest(t, "GET", webURL), http.StatusOK)
	assert.Contains(t, resp.Body.String(), "Merged")

	// The native sidebar form also supports the other dependency direction.
	crossOrigin := NewRequestWithValues(t, "POST", webURL+"/remote-references/add", map[string]string{"url": form.URL, "relation": "blocking"})
	crossOrigin.Header.Set("Sec-Fetch-Site", "cross-site")
	session.MakeRequest(t, crossOrigin, http.StatusForbidden)
	session.MakeRequest(t, NewRequestWithValues(t, "POST", webURL+"/remote-references/add", map[string]string{
		"url": "https://github.com/a/b/issues/12", "relation": "blocking",
	}), http.StatusSeeOther)
	unittest.AssertCount(t, &issues_model.RemoteIssueReference{IssueID: issue.ID, Relation: "blocking"}, 1)
	session.MakeRequest(t, NewRequest(t, "POST", fmt.Sprintf("%s/remote-references/%d/delete", webURL, ref.ID)), http.StatusSeeOther)
	unittest.AssertCount(t, &issues_model.RemoteIssueReference{ID: ref.ID}, 0)
	unittest.AssertCount(t, &issues_model.Comment{IssueID: issue.ID, Type: issues_model.CommentTypeRemoveRemoteReference}, 1)
	refsInDB, err := issues_model.GetRemoteIssueReferences(db.DefaultContext, issue.ID, db.ListOptionsAll)
	require.NoError(t, err)
	require.Len(t, refsInDB, 1)
	MakeRequest(t, NewRequest(t, "DELETE", fmt.Sprintf("%s/%d", endpoint, refsInDB[0].ID)).AddTokenAuth(token), http.StatusNoContent)
}
