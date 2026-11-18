// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package integration

import (
	"net/http"
	"strconv"
	"testing"

	"forgejo.org/models/auth"
	"forgejo.org/models/db"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/tests"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserSessions(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	user := unittest.AssertExistsAndLoadBean(t, &user_model.User{Name: "user2"})
	otherUser := unittest.AssertExistsAndLoadBean(t, &user_model.User{Name: "user4"})

	loginSessions := func(t *testing.T, user *user_model.User) []*auth.LoginSession {
		t.Helper()
		sessions, err := auth.GetUserLoginSessions(db.DefaultContext, user.ID)
		require.NoError(t, err)
		return sessions
	}
	revoke := func(session *TestSession, id int64, expectedStatus int) {
		session.MakeRequest(t, NewRequestWithValues(t, "POST", "/user/settings/security/sessions/revoke", map[string]string{
			"id": strconv.FormatInt(id, 10),
		}), expectedStatus)
	}
	assertSignedIn := func(t *testing.T, session *TestSession, signedIn bool) {
		t.Helper()
		if signedIn {
			session.MakeRequest(t, NewRequest(t, "GET", "/user/settings/security"), http.StatusOK)
		} else {
			session.MakeRequest(t, NewRequest(t, "GET", "/user/settings/security"), http.StatusSeeOther)
		}
	}

	first := loginUser(t, user.Name)
	second := loginUser(t, user.Name)
	otherUserSession := loginUser(t, otherUser.Name)

	sessions := loginSessions(t, user)
	require.Len(t, sessions, 2)
	secondID, firstID := sessions[0].ID, sessions[1].ID // most recent first

	t.Run("listed", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		doc := getHTMLDoc(t, first, "/user/settings/security", http.StatusOK)
		doc.AssertElement(t, "button[data-url$='/sessions/revoke_others']", true)
		doc.AssertElement(t, "button[data-url$='/sessions/revoke'][data-id='"+strconv.FormatInt(secondID, 10)+"']", true)
		// The current session cannot be revoked.
		doc.AssertElement(t, "button[data-url$='/sessions/revoke'][data-id='"+strconv.FormatInt(firstID, 10)+"']", false)
	})

	t.Run("current session cannot be revoked", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		revoke(first, firstID, http.StatusOK)
		assert.Len(t, loginSessions(t, user), 2)
		assertSignedIn(t, first, true)
	})

	t.Run("sessions of other users cannot be revoked", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		revoke(otherUserSession, secondID, http.StatusOK)
		assert.Len(t, loginSessions(t, user), 2)
		assertSignedIn(t, second, true)
	})

	t.Run("revoke", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		revoke(first, secondID, http.StatusOK)
		assert.Len(t, loginSessions(t, user), 1)
		assertSignedIn(t, second, false)
		assertSignedIn(t, first, true)
		assertSignedIn(t, otherUserSession, true)
	})

	t.Run("revoke others", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		third := loginUser(t, user.Name)
		fourth := loginUser(t, user.Name)
		require.Len(t, loginSessions(t, user), 3)

		third.MakeRequest(t, NewRequest(t, "POST", "/user/settings/security/sessions/revoke_others"), http.StatusOK)
		sessions := loginSessions(t, user)
		require.Len(t, sessions, 1)
		assertSignedIn(t, third, true)
		assertSignedIn(t, first, false)
		assertSignedIn(t, fourth, false)
		assertSignedIn(t, otherUserSession, true)
		assert.Len(t, loginSessions(t, otherUser), 1)

		t.Run("sign out forgets the session", func(t *testing.T) {
			third.MakeRequest(t, NewRequest(t, "POST", "/user/logout"), http.StatusSeeOther)
			assert.Empty(t, loginSessions(t, user))
		})
	})
}
