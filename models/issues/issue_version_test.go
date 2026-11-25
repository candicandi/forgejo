// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package issues_test

import (
	"testing"

	"forgejo.org/models/db"
	issues_model "forgejo.org/models/issues"
	repo_model "forgejo.org/models/repo"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetIssueVersion(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := db.DefaultContext

	issue := unittest.AssertExistsAndLoadBean(t, &issues_model.Issue{ID: 1})
	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: issue.RepoID})
	doer := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})

	version := func() string {
		t.Helper()
		v, err := issues_model.GetIssueVersion(ctx, issue)
		require.NoError(t, err)
		require.NotEmpty(t, v)
		return v
	}

	initial := version()
	assert.Equal(t, initial, version(), "version must be stable")

	// a new comment
	comment, err := issues_model.CreateComment(ctx, &issues_model.CreateCommentOptions{
		Type:    issues_model.CommentTypeComment,
		Doer:    doer,
		Repo:    repo,
		Issue:   issue,
		Content: "Hello",
	})
	require.NoError(t, err)
	afterComment := version()
	assert.NotEqual(t, initial, afterComment)

	// an edited comment, even within the same second
	comment.Content = "Hello again"
	require.NoError(t, issues_model.UpdateComment(ctx, comment, comment.ContentVersion, doer))
	afterEdit := version()
	assert.NotEqual(t, afterComment, afterEdit)

	// a reaction
	_, err = issues_model.CreateReaction(ctx, &issues_model.ReactionOptions{Type: "heart", DoerID: doer.ID, IssueID: issue.ID})
	require.NoError(t, err)
	afterReaction := version()
	assert.NotEqual(t, afterEdit, afterReaction)

	// a removed reaction
	_, err = issues_model.DeleteIssueReaction(ctx, doer.ID, issue.ID, "heart")
	require.NoError(t, err)
	assert.NotEqual(t, afterReaction, version())

	// another issue has a different version
	other := unittest.AssertExistsAndLoadBean(t, &issues_model.Issue{ID: 2})
	otherVersion, err := issues_model.GetIssueVersion(ctx, other)
	require.NoError(t, err)
	assert.NotEqual(t, version(), otherVersion)
}

func TestGetIssueVersionPull(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := db.DefaultContext

	pull := unittest.AssertExistsAndLoadBean(t, &issues_model.PullRequest{ID: 1})
	issue := unittest.AssertExistsAndLoadBean(t, &issues_model.Issue{ID: pull.IssueID})

	before, err := issues_model.GetIssueVersion(ctx, issue)
	require.NoError(t, err)

	pull.Status = issues_model.PullRequestStatusConflict
	require.NoError(t, pull.UpdateCols(ctx, "status"))

	after, err := issues_model.GetIssueVersion(ctx, issue)
	require.NoError(t, err)
	assert.NotEqual(t, before, after)
}
