// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package issueevents

import (
	"testing"

	"forgejo.org/models/db"
	"forgejo.org/models/unittest"
	"forgejo.org/modules/eventsource"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func receivedIssueUpdated(t *testing.T, ch <-chan *eventsource.Event) *IssueUpdatedEvent {
	t.Helper()
	select {
	case event := <-ch:
		require.Equal(t, EventName, event.Name)
		data, ok := event.Data.(IssueUpdatedEvent)
		require.True(t, ok)
		return &data
	default:
		return nil
	}
}

func TestSendIssueUpdated(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	manager := eventsource.GetManager()
	register := func(uid int64) <-chan *eventsource.Event {
		ch := manager.Register(uid)
		t.Cleanup(func() { manager.Unregister(uid, ch) })
		return ch
	}
	owner := register(2)    // owner of repo1 (public) and repo2 (private)
	stranger := register(4) // no access to repo2

	t.Run("public repository", func(t *testing.T) {
		require.NoError(t, SendIssueUpdated(db.DefaultContext, 1))

		if event := receivedIssueUpdated(t, owner); assert.NotNil(t, event) {
			assert.EqualValues(t, 1, event.IssueID)
		}
		if event := receivedIssueUpdated(t, stranger); assert.NotNil(t, event) {
			assert.EqualValues(t, 1, event.IssueID)
		}
	})

	t.Run("private repository", func(t *testing.T) {
		require.NoError(t, SendIssueUpdated(db.DefaultContext, 4))

		if event := receivedIssueUpdated(t, owner); assert.NotNil(t, event) {
			assert.EqualValues(t, 4, event.IssueID)
		}
		assert.Nil(t, receivedIssueUpdated(t, stranger))
	})

	t.Run("unknown issue", func(t *testing.T) {
		require.NoError(t, SendIssueUpdated(db.DefaultContext, 99999))
		assert.Nil(t, receivedIssueUpdated(t, owner))
	})
}
