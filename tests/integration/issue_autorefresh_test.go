// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package integration

import (
	"net/http"
	"testing"
	"time"

	"forgejo.org/modules/eventsource"
	"forgejo.org/services/issueevents"
	"forgejo.org/tests"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func getIssueVersion(t *testing.T, session *TestSession, issueURL string) string {
	t.Helper()
	req := NewRequest(t, "GET", issueURL+"/version")
	resp := session.MakeRequest(t, req, http.StatusOK)
	assert.Equal(t, "no-store", resp.Header().Get("Cache-Control"))
	var data map[string]string
	DecodeJSON(t, resp, &data)
	require.NotEmpty(t, data["version"])
	return data["version"]
}

func TestIssueAutorefresh(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	const issueURL = "/user2/repo1/issues/1"
	session := loginUser(t, "user2")

	t.Run("page has the current version", func(t *testing.T) {
		resp := session.MakeRequest(t, NewRequest(t, "GET", issueURL), http.StatusOK)
		content := NewHTMLParser(t, resp.Body).Find(".issue-content")
		version, _ := content.Attr("data-autorefresh-version")
		assert.Equal(t, getIssueVersion(t, session, issueURL), version)
		versionURL, _ := content.Attr("data-autorefresh-version-url")
		assert.Equal(t, issueURL+"/version", versionURL)
		issueID, _ := content.Attr("data-issue-id")
		assert.Equal(t, "1", issueID)
	})

	t.Run("anonymous page has no autorefresh", func(t *testing.T) {
		resp := MakeRequest(t, NewRequest(t, "GET", issueURL), http.StatusOK)
		_, has := NewHTMLParser(t, resp.Body).Find(".issue-content").Attr("data-autorefresh-version")
		assert.False(t, has)
	})

	t.Run("fragment", func(t *testing.T) {
		resp := session.MakeRequest(t, NewRequest(t, "GET", issueURL+"?autorefresh=true"), http.StatusOK)
		doc := NewHTMLParser(t, resp.Body)
		for _, id := range []string{"#issue-title-region", "#issue-timeline", "#issue-sidebar", "#issue-comment-form-item"} {
			assert.Equal(t, 1, doc.Find(id).Length(), id)
		}
		assert.Equal(t, 0, doc.Find("head").Children().Length(), "the fragment should not contain the page skeleton")
		assert.Equal(t, 0, doc.Find(".page-content").Length(), "the fragment should not contain the page skeleton")
	})

	t.Run("comment changes the version and sends an event", func(t *testing.T) {
		before := getIssueVersion(t, session, issueURL)

		// user5 has no special rights on the public repo1, but can read it
		manager := eventsource.GetManager()
		events := manager.Register(5)
		defer manager.Unregister(5, events)

		testIssueAddComment(t, loginUser(t, "user2"), issueURL, "autorefresh comment", "")

		assert.NotEqual(t, before, getIssueVersion(t, session, issueURL))

		select {
		case event := <-events:
			assert.Equal(t, issueevents.EventName, event.Name)
			assert.Equal(t, issueevents.IssueUpdatedEvent{IssueID: 1}, event.Data)
		case <-time.After(10 * time.Second):
			assert.Fail(t, "no issue-updated event received")
		}
	})

	t.Run("no access", func(t *testing.T) {
		// repo2 is private
		session := loginUser(t, "user4")
		session.MakeRequest(t, NewRequest(t, "GET", "/user2/repo2/issues/1/version"), http.StatusNotFound)
		MakeRequest(t, NewRequest(t, "GET", "/user2/repo2/issues/1/version"), http.StatusNotFound)
	})
}
