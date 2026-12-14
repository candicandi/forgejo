// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package issue

import (
	"context"
	"testing"

	"forgejo.org/models/db"
	issues_model "forgejo.org/models/issues"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/remoteissue"
	"forgejo.org/modules/test"
	"forgejo.org/modules/timeutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type remoteReferenceFetcher func(context.Context, string) (*remoteissue.Reference, error)

func (f remoteReferenceFetcher) Fetch(ctx context.Context, rawURL string) (*remoteissue.Reference, error) {
	return f(ctx, rawURL)
}

func TestUpdateRemoteIssueReferences(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := db.DefaultContext
	user := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 1})
	issue := unittest.AssertExistsAndLoadBean(t, &issues_model.Issue{ID: 1})
	for _, rawURL := range []string{"https://codeberg.org/a/b/issues/1", "https://codeberg.org/a/b/issues/2", "https://github.com/a/b/issues/3"} {
		ref := &issues_model.RemoteIssueReference{URL: rawURL, Relation: "blocking", Title: "Old title", State: "open", CheckedUnix: 1, AttemptedUnix: 1}
		require.NoError(t, issues_model.CreateRemoteIssueReference(ctx, user, issue, ref))
	}
	calls := 0
	defer test.MockVariableValue(&remoteissue.DefaultClient, remoteissue.Fetcher(remoteReferenceFetcher(func(ctx context.Context, rawURL string) (*remoteissue.Reference, error) {
		calls++
		if calls == 1 {
			return &remoteissue.Reference{Title: "Closed upstream", State: "closed"}, nil
		}
		return nil, remoteissue.ErrRateLimited
	})))()
	require.NoError(t, UpdateRemoteIssueReferences(ctx, user, 2))
	assert.Equal(t, 2, calls, "honor batch bound")
	refs, err := issues_model.GetRemoteIssueReferences(ctx, issue.ID, db.ListOptionsAll)
	require.NoError(t, err)
	require.Len(t, refs, 3)
	assert.Equal(t, "closed", refs[0].State)
	assert.Greater(t, refs[0].CheckedUnix, timeutil.TimeStamp(1))
	assert.Equal(t, timeutil.TimeStamp(1), refs[1].AttemptedUnix, "rate-limited row remains due")
	assert.Equal(t, timeutil.TimeStamp(1), refs[2].AttemptedUnix, "unselected row remains due")
	unittest.AssertCount(t, &issues_model.Comment{IssueID: issue.ID, Type: issues_model.CommentTypeRemoteReferenceClosed}, 1)
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	require.Error(t, UpdateRemoteIssueReferences(ctx, user, 100))
	assert.Equal(t, 2, calls)
}
