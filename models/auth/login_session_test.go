// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package auth_test

import (
	"strings"
	"testing"

	"forgejo.org/models/auth"
	"forgejo.org/models/db"
	"forgejo.org/models/unittest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoginSession(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	require.NoError(t, auth.CreateLoginSession(db.DefaultContext, 2, "session-a", "192.0.2.1", "Firefox"))
	require.NoError(t, auth.CreateLoginSession(db.DefaultContext, 2, "session-b", "2001:db8::1", strings.Repeat("a", 300)))
	require.NoError(t, auth.CreateLoginSession(db.DefaultContext, 3, "session-c", "192.0.2.3", ""))

	t.Run("List", func(t *testing.T) {
		sessions, err := auth.GetUserLoginSessions(db.DefaultContext, 2)
		require.NoError(t, err)
		require.Len(t, sessions, 2)

		// Most recent first.
		assert.Equal(t, "session-b", sessions[0].SessionID)
		assert.Equal(t, "2001:db8::1", sessions[0].IPAddress)
		assert.Len(t, sessions[0].UserAgent, 255)
		assert.Equal(t, "session-a", sessions[1].SessionID)
		assert.Equal(t, "Firefox", sessions[1].UserAgent)
		assert.NotZero(t, sessions[1].CreatedUnix)
	})

	t.Run("Get only returns sessions of the user", func(t *testing.T) {
		sessions, err := auth.GetUserLoginSessions(db.DefaultContext, 3)
		require.NoError(t, err)
		require.Len(t, sessions, 1)

		_, has, err := auth.GetUserLoginSession(db.DefaultContext, 2, sessions[0].ID)
		require.NoError(t, err)
		assert.False(t, has)

		s, has, err := auth.GetUserLoginSession(db.DefaultContext, 3, sessions[0].ID)
		require.NoError(t, err)
		require.True(t, has)
		assert.Equal(t, "session-c", s.SessionID)
	})

	t.Run("Delete", func(t *testing.T) {
		require.NoError(t, auth.DeleteLoginSessionBySessionID(db.DefaultContext, "session-a"))

		sessions, err := auth.GetUserLoginSessions(db.DefaultContext, 2)
		require.NoError(t, err)
		require.Len(t, sessions, 1)
		assert.Equal(t, "session-b", sessions[0].SessionID)

		require.NoError(t, auth.DeleteLoginSession(db.DefaultContext, sessions[0].ID))
		sessions, err = auth.GetUserLoginSessions(db.DefaultContext, 2)
		require.NoError(t, err)
		assert.Empty(t, sessions)

		// Sessions of other users are untouched.
		sessions, err = auth.GetUserLoginSessions(db.DefaultContext, 3)
		require.NoError(t, err)
		assert.Len(t, sessions, 1)
	})
}
