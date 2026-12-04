// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package integration

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"forgejo.org/models/db"
	repo_model "forgejo.org/models/repo"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/setting"
	"forgejo.org/tests"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func starRepo(t *testing.T, user, repo string) {
	session := loginUser(t, user)
	session.MakeRequest(t, NewRequest(t, "POST", fmt.Sprintf("/%s/action/star", repo)), http.StatusOK)
}

func TestExploreTrending(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	starRepo(t, "user5", "user2/repo1")

	// Star a private repository directly: it has no git data on disk in the test
	// environment, so going through the HTTP endpoint would fail
	privateRepo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 20})
	owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: privateRepo.OwnerID})
	require.NoError(t, db.Insert(t.Context(), &repo_model.Star{UID: owner.ID, RepoID: privateRepo.ID}))

	t.Run("Ranking", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		resp := MakeRequest(t, NewRequest(t, "GET", "/explore/trending"), http.StatusOK)
		doc := NewHTMLParser(t, resp.Body)

		// The freshly starred public repository must show up in the trending list
		assert.Equal(t, 1, doc.Find(".explore-trending .repo-card:has(a[href='/user2/repo1'])").Length())
	})

	t.Run("Visibility", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		resp := MakeRequest(t, NewRequest(t, "GET", "/explore/trending"), http.StatusOK)
		doc := NewHTMLParser(t, resp.Body)

		// A freshly starred private repository must never leak into the signed-out trending list
		assert.Equal(t, 0, doc.Find(".explore-trending .repo-card:has(a[href='/user15/big_test_private_2'])").Length())
	})
}

func TestExploreTrendingFallback(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	// The fixtures have no recent activity, so the trending list is empty and
	// the page falls back to recently updated repositories instead
	resp := MakeRequest(t, NewRequest(t, "GET", "/explore/trending"), http.StatusOK)
	doc := NewHTMLParser(t, resp.Body)

	assert.True(t, doc.Find(".explore-trending .repo-card").Length() > 0)
	assert.True(t, doc.Find(".explore-trending .trending-fallback").Length() > 0)
}

func TestExploreLandingPage(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	starRepo(t, "user5", "user2/repo1")

	t.Run("Overview", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		// /explore is the organized landing page, not a redirect to /explore/repos
		resp := MakeRequest(t, NewRequest(t, "GET", "/explore"), http.StatusOK)
		doc := NewHTMLParser(t, resp.Body)

		assert.Equal(t, 1, doc.Find(".explore-overview").Length())
		assert.True(t, doc.Find(".explore-overview:has(a[href='/user2/repo1'])").Length() > 0)
		assert.True(t, doc.Find(".explore-overview .see-all[href='/explore/trending']").Length() > 0)
	})

	t.Run("TrendingPageDisabled", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		savedDisabled := setting.Service.Explore.DisableTrendingPage
		setting.Service.Explore.DisableTrendingPage = true
		defer func() {
			setting.Service.Explore.DisableTrendingPage = savedDisabled
		}()

		// The trending page redirects to the repositories list when disabled
		req := NewRequest(t, "GET", "/explore/trending")
		resp := MakeRequest(t, req, http.StatusSeeOther)
		redirect, _ := url.Parse(resp.Header().Get("Location"))
		assert.Equal(t, "/explore/repos", redirect.Path)

		// The landing page hides its trending section and the navbar hides the tab
		resp = MakeRequest(t, NewRequest(t, "GET", "/explore"), http.StatusOK)
		doc := NewHTMLParser(t, resp.Body)
		assert.Equal(t, 0, doc.Find(".explore-overview .explore-overview-trending").Length())
		assert.Equal(t, 0, doc.Find(".secondary-nav .item[href='/explore/trending']").Length())
	})
}
