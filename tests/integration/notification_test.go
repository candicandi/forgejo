// Copyright 2024 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package integration

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	auth_model "forgejo.org/models/auth"
	"forgejo.org/models/db"
	org_model "forgejo.org/models/organization"
	repo_model "forgejo.org/models/repo"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/optional"
	"forgejo.org/modules/queue"
	"forgejo.org/modules/timeutil"
	"forgejo.org/tests"

	"github.com/stretchr/testify/require"
)

func TestNotification(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	user2 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	session := loginUser(t, user2.Name)

	req := NewRequest(t, "GET", "/notifications")
	resp := session.MakeRequest(t, req, http.StatusOK)
	htmlDoc := NewHTMLParser(t, resp.Body)

	// Unread and pinned notification.
	htmlDoc.AssertElement(t, ".notifications-link[href='/user2/repo1/pulls/3']", true)
	htmlDoc.AssertElement(t, ".notifications-link[href='/user2/repo1/issues/4']", true)
	htmlDoc.AssertElement(t, ".notifications-link[href='/user2/repo2/issues/1']", true)

	// Read notification.
	htmlDoc.AssertElement(t, ".notifications-link[href='/user2/repo2/pulls/2']", false)
}

func TestReleaseNotification(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	user2 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	user5 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 5})

	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1})

	sessionUser2 := loginUser(t, user2.Name)
	sessionUser5 := loginUser(t, user5.Name)

	tokenUser2 := getTokenForLoggedInUser(t, sessionUser2, auth_model.AccessTokenScopeWriteRepository)
	tokenUser5 := getTokenForLoggedInUser(t, sessionUser5, auth_model.AccessTokenScopeReadNotification, auth_model.AccessTokenScopeWriteRepository)

	// subscribe user5 to the releases on the repo
	req := NewRequest(t, "PUT", fmt.Sprintf("/api/v1/repos/%s/%s/subscription", repo.OwnerName, repo.Name)).
		AddTokenAuth(tokenUser5)
	MakeRequest(t, req, http.StatusOK)

	createNewReleaseUsingAPI(t, tokenUser2, user2, repo, "releaseName", "", "releaseTitle", "")

	queue.GetManager().FlushAll(t.Context(), 1*time.Second)

	// check the in-app notifications of user5
	req = NewRequest(t, "GET", "/notifications")
	resp := sessionUser5.MakeRequest(t, req, http.StatusOK)
	htmlDoc := NewHTMLParser(t, resp.Body)

	// there is a notification about the release
	htmlDoc.AssertElement(t, ".notifications-link[href='/user2/repo1/releases/tag/releaseName']", true)

	// visit the release page as the notified user
	req = NewRequest(t, "GET", "/user2/repo1/releases/tag/releaseName")
	sessionUser5.MakeRequest(t, req, http.StatusOK)

	// check the in-app notifications of user5 again
	req = NewRequest(t, "GET", "/notifications")
	resp = sessionUser5.MakeRequest(t, req, http.StatusOK)
	htmlDoc = NewHTMLParser(t, resp.Body)

	// there is no longer a notification about the release
	htmlDoc.AssertElement(t, ".notifications-link[href='/user2/repo1/releases/tag/releaseName']", false)
}

func TestTeamInviteNotification(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	user2 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	user10 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 10})
	ownersTeam := unittest.AssertExistsAndLoadBean(t, &org_model.Team{ID: 1})

	// create an invitation for user10 to org3
	invite, err := org_model.CreateTeamInviteForUser(t.Context(), user2, user10, ownersTeam)
	require.NoError(t, err)
	// create an invitation for a deleted org/team (which will no longer be possible if/once we change those to foreign keys)
	inviteWithDeletedOrg := &org_model.TeamInvite{
		Token:       "abcdefg",
		InviterID:   user2.ID,
		OrgID:       123456,
		TeamID:      789012,
		Email:       "some_email@example.com",
		InvitedID:   optional.Some(user10.ID),
		InvitedUser: user10,
		ExpiryUnix:  optional.None[timeutil.TimeStamp](),
	}
	err = db.Insert(t.Context(), inviteWithDeletedOrg)
	require.NoError(t, err)

	session := loginUser(t, "user10")
	doc := NewHTMLParser(t, session.MakeRequest(t, NewRequest(t, "GET", "/notifications"), http.StatusOK).Body)

	// the valid invitation is advertised on the org page
	doc.AssertElement(t, fmt.Sprintf("a[href^='/org/invite/%s']", invite.Token), true)
	// the invalid invitation is ignored
	doc.AssertElement(t, fmt.Sprintf("a[href^='/org/invite/%s']", inviteWithDeletedOrg.Token), false)
}
