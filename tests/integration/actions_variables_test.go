// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package integration

import (
	"fmt"
	"net/http"
	"testing"

	actions_model "forgejo.org/models/actions"
	repo_model "forgejo.org/models/repo"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	app_context "forgejo.org/services/context"
	"forgejo.org/tests"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestActionsVariablesModification(t *testing.T) {
	defer unittest.OverrideFixtures("tests/integration/fixtures/TestActionVariablesModification")()
	defer tests.PrepareTestEnv(t)()

	user := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	userVariable := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionVariable{ID: 1001, OwnerID: user.ID})
	userURL := "/user/settings/actions/variables"
	org := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 3, Type: user_model.UserTypeOrganization})
	orgVariable := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionVariable{ID: 1002, OwnerID: org.ID})
	orgURL := "/org/" + org.Name + "/settings/actions/variables"
	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1, OwnerID: user.ID})
	repoVariable := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionVariable{ID: 1003, RepoID: repo.ID})
	repoURL := "/" + repo.FullName() + "/settings/actions/variables"
	admin := unittest.AssertExistsAndLoadBean(t, &user_model.User{IsAdmin: true})
	globalVariable := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionVariable{ID: 1004}, "owner_id = 0 AND repo_id = 0")
	adminURL := "/admin/actions/variables"

	adminSess := loginUser(t, admin.Name)
	sess := loginUser(t, user.Name)

	type errorJSON struct {
		Error string `json:"errorMessage"`
	}

	test := func(t *testing.T, fail bool, baseURL string, id int64) {
		defer tests.PrintCurrentTest(t, 1)()
		t.Helper()

		sess := sess
		if baseURL == adminURL {
			sess = adminSess
		}

		req := NewRequestWithValues(t, "POST", baseURL+fmt.Sprintf("/%d/edit", id), map[string]string{
			"name": "glados_quote",
			"data": "   \r\n\tI'm fine. Two plus two is...ten, in base four, I'm fine!   \r\n",
		})
		if fail {
			resp := sess.MakeRequest(t, req, http.StatusBadRequest)
			var error errorJSON
			DecodeJSON(t, resp, &error)
			assert.Equal(t, "Failed to find the variable.", error.Error)
		} else {
			sess.MakeRequest(t, req, http.StatusOK)
			flashCookie := sess.GetCookie(app_context.CookieNameFlash)
			assert.NotNil(t, flashCookie)
			assert.Equal(t, "success%3DThe%2Bvariable%2Bhas%2Bbeen%2Bedited.", flashCookie.Value)

			updatedVariable := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionVariable{ID: id})
			assert.Equal(t, "GLADOS_QUOTE", updatedVariable.Name)
			assert.Equal(t, "   \n\tI'm fine. Two plus two is...ten, in base four, I'm fine!   \n", updatedVariable.Data)
		}

		req = NewRequest(t, "POST", baseURL+fmt.Sprintf("/%d/delete", id))
		if fail {
			resp := sess.MakeRequest(t, req, http.StatusBadRequest)
			var error errorJSON
			DecodeJSON(t, resp, &error)
			assert.Equal(t, "Failed to find the variable.", error.Error)
		} else {
			sess.MakeRequest(t, req, http.StatusOK)
			flashCookie := sess.GetCookie(app_context.CookieNameFlash)
			assert.NotNil(t, flashCookie)
			assert.Equal(t, "success%3DThe%2Bvariable%2Bhas%2Bbeen%2Bremoved.", flashCookie.Value)
		}
	}

	t.Run("User variable", func(t *testing.T) {
		t.Run("Organisation", func(t *testing.T) {
			test(t, true, orgURL, userVariable.ID)
		})
		t.Run("Repository", func(t *testing.T) {
			test(t, true, repoURL, userVariable.ID)
		})
		t.Run("Admin", func(t *testing.T) {
			test(t, true, adminURL, userVariable.ID)
		})
		t.Run("User", func(t *testing.T) {
			test(t, false, userURL, userVariable.ID)
		})
	})

	t.Run("Organisation variable", func(t *testing.T) {
		t.Run("Repository", func(t *testing.T) {
			test(t, true, repoURL, orgVariable.ID)
		})
		t.Run("User", func(t *testing.T) {
			test(t, true, userURL, orgVariable.ID)
		})
		t.Run("Admin", func(t *testing.T) {
			test(t, true, adminURL, userVariable.ID)
		})
		t.Run("Organisation", func(t *testing.T) {
			test(t, false, orgURL, orgVariable.ID)
		})
	})

	t.Run("Repository variable", func(t *testing.T) {
		t.Run("Organisation", func(t *testing.T) {
			test(t, true, orgURL, repoVariable.ID)
		})
		t.Run("User", func(t *testing.T) {
			test(t, true, userURL, repoVariable.ID)
		})
		t.Run("Admin", func(t *testing.T) {
			test(t, true, adminURL, userVariable.ID)
		})
		t.Run("Repository", func(t *testing.T) {
			test(t, false, repoURL, repoVariable.ID)
		})
	})

	t.Run("Global variable", func(t *testing.T) {
		t.Run("Organisation", func(t *testing.T) {
			test(t, true, orgURL, globalVariable.ID)
		})
		t.Run("User", func(t *testing.T) {
			test(t, true, userURL, globalVariable.ID)
		})
		t.Run("Repository", func(t *testing.T) {
			test(t, true, repoURL, globalVariable.ID)
		})
		t.Run("Admin", func(t *testing.T) {
			test(t, false, adminURL, globalVariable.ID)
		})
	})
}

func TestActionsVariablesRepoListsInheritedVariables(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	user2 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	repo1 := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1, OwnerID: user2.ID})

	for _, v := range []struct {
		ownerID, repoID int64
		name            string
	}{
		{user2.ID, 0, "OWNER_ONLY"},
		{user2.ID, 0, "SHARED"},
		{0, repo1.ID, "SHARED"},
		{0, 0, "GLOBAL_ONLY"},
		{0, 0, "OWNER_ONLY"},
	} {
		_, err := actions_model.InsertVariable(t.Context(), v.ownerID, v.repoID, v.name, "x")
		require.NoError(t, err)
	}

	url := "/" + repo1.FullName() + "/settings/actions/variables"
	ownerPage := NewHTMLParser(t, loginUser(t, user2.Name).MakeRequest(t, NewRequest(t, "GET", url), http.StatusOK).Body)
	adminPage := NewHTMLParser(t, loginUser(t, "user1").MakeRequest(t, NewRequest(t, "GET", url), http.StatusOK).Body)

	// the page has the repo list, then one list per inherited source
	ownerItems := ownerPage.Find(".flex-list").Eq(1).Find(".flex-item-title")
	instanceItems := ownerPage.Find(".flex-list").Eq(2).Find(".flex-item-title")

	t.Run("owner variables come first", func(t *testing.T) {
		assert.Contains(t, ownerPage.Find("h5").Eq(0).Text(), "user2")
		require.Equal(t, 2, ownerItems.Length())
		assert.Contains(t, ownerItems.Eq(0).Text(), "OWNER_ONLY")
		assert.Contains(t, ownerItems.Eq(1).Text(), "SHARED")
	})

	t.Run("instance variables come second", func(t *testing.T) {
		assert.Contains(t, ownerPage.Find("h5").Eq(1).Text(), "Instance")
		require.Equal(t, 2, instanceItems.Length())
		assert.Contains(t, instanceItems.Eq(0).Text(), "GLOBAL_ONLY")
		assert.Contains(t, instanceItems.Eq(1).Text(), "OWNER_ONLY")
	})

	t.Run("variables redefined at a closer level are overridden", func(t *testing.T) {
		assert.Empty(t, ownerItems.Eq(0).Find(".label").Text())                     // owner OWNER_ONLY
		assert.Contains(t, ownerItems.Eq(1).Find(".label").Text(), "Overridden")    // owner SHARED, by repo
		assert.Empty(t, instanceItems.Eq(0).Find(".label").Text())                  // instance GLOBAL_ONLY
		assert.Contains(t, instanceItems.Eq(1).Find(".label").Text(), "Overridden") // instance OWNER_ONLY, by owner
	})

	t.Run("owner can manage their own variables only", func(t *testing.T) {
		ownerPage.AssertElement(t, `h5 a[href="/user/settings/actions/variables"]`, true)
		ownerPage.AssertElement(t, `h5 a[href="/admin/actions/variables"]`, false)
	})

	t.Run("admin can manage instance variables only", func(t *testing.T) {
		adminPage.AssertElement(t, `h5 a[href="/user/settings/actions/variables"]`, false)
		adminPage.AssertElement(t, `h5 a[href="/admin/actions/variables"]`, true)
	})
}
