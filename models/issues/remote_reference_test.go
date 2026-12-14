// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package issues_test

import (
	"testing"

	"forgejo.org/models/db"
	issues_model "forgejo.org/models/issues"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/timeutil"
	"forgejo.org/modules/util"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRemoteIssueReference(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := db.DefaultContext
	user := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 1})
	issue := unittest.AssertExistsAndLoadBean(t, &issues_model.Issue{ID: 1})
	ref := &issues_model.RemoteIssueReference{
		IssueID: issue.ID, UserID: user.ID, Relation: "blocked_by",
		URL: "https://codeberg.org/forgejo/forgejo/issues/1", Title: "Remote issue", State: "open",
		CheckedUnix: timeutil.TimeStampNow(),
	}
	require.NoError(t, issues_model.CreateRemoteIssueReference(ctx, user, issue, ref))
	unittest.AssertCount(t, &issues_model.Comment{IssueID: issue.ID, Type: issues_model.CommentTypeAddRemoteReference}, 1)
	require.ErrorIs(t, issues_model.CreateRemoteIssueReference(ctx, user, issue, ref), util.ErrAlreadyExist)
	left, err := issues_model.IssueNoDependenciesLeft(ctx, issue)
	require.NoError(t, err)
	assert.False(t, left)

	// An unrelated issue cannot delete this row, including when it knows its ID.
	other := unittest.AssertExistsAndLoadBean(t, &issues_model.Issue{ID: 2})
	require.ErrorIs(t, issues_model.DeleteRemoteIssueReference(ctx, user, other, ref.ID), util.ErrNotExist)

	closed := *ref
	closed.State = "closed"
	require.NoError(t, issues_model.UpdateRemoteIssueReference(ctx, user, ref, &closed))
	// A stale poll cannot emit another close event or reopen the terminal row.
	require.NoError(t, issues_model.UpdateRemoteIssueReference(ctx, user, ref, &closed))
	closed.State = "open"
	require.NoError(t, issues_model.UpdateRemoteIssueReference(ctx, user, ref, &closed))
	unittest.AssertCount(t, &issues_model.Comment{IssueID: issue.ID, Type: issues_model.CommentTypeRemoteReferenceClosed}, 1)
	saved := unittest.AssertExistsAndLoadBean(t, &issues_model.RemoteIssueReference{ID: ref.ID})
	assert.Equal(t, "closed", saved.State)
	left, err = issues_model.IssueNoDependenciesLeft(ctx, issue)
	require.NoError(t, err)
	assert.True(t, left)
	require.NoError(t, issues_model.DeleteRemoteIssueReference(ctx, user, issue, ref.ID))
	require.ErrorIs(t, issues_model.DeleteRemoteIssueReference(ctx, user, issue, ref.ID), util.ErrNotExist)
	comment := unittest.AssertExistsAndLoadBean(t, &issues_model.Comment{IssueID: issue.ID, Type: issues_model.CommentTypeRemoveRemoteReference})
	snapshot, err := comment.RemoteIssueReference()
	require.NoError(t, err)
	assert.Equal(t, ref.URL, snapshot.URL)

	// An open reference in the other direction does not prevent local closure.
	ref.ID, ref.Relation, ref.State = 0, "blocking", "open"
	require.NoError(t, issues_model.CreateRemoteIssueReference(ctx, user, issue, ref))
	left, err = issues_model.IssueNoDependenciesLeft(ctx, issue)
	require.NoError(t, err)
	assert.True(t, left)
}
