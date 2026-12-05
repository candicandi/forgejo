// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package user

import (
	"net/http"
	"testing"

	"forgejo.org/models/db"
	packages_model "forgejo.org/models/packages"
	"forgejo.org/models/perm"
	repo_model "forgejo.org/models/repo"
	"forgejo.org/models/unittest"
	"forgejo.org/modules/setting"
	"forgejo.org/modules/test"
	"forgejo.org/services/context"
	"forgejo.org/services/contexttest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPackageSettingsListsAllRepos(t *testing.T) {
	require.NoError(t, unittest.LoadFixtures())

	defer test.MockVariableValue(&setting.API.DefaultPagingNum, 2)()
	defer test.MockVariableValue(&setting.API.MaxResponseItems, 3)()

	ctx, _ := contexttest.MockContext(t, "/user2/-/packages/generic/test-pkg/1.0.0/settings")
	contexttest.LoadUser(t, ctx, 2)
	ctx.ContextUser = ctx.Doer
	ctx.Package = &context.Package{
		Owner:      ctx.Doer,
		AccessMode: perm.AccessModeOwner,
		Descriptor: &packages_model.PackageDescriptor{
			Package: &packages_model.Package{
				Name: "test-pkg",
			},
			Version: &packages_model.PackageVersion{
				Version: "1.0.0",
			},
			Owner: ctx.Doer,
		},
	}

	PackageSettings(ctx)
	require.Equal(t, http.StatusOK, ctx.Resp.Status())

	expectedRepos, total, err := repo_model.GetUserRepositories(db.DefaultContext, &repo_model.SearchRepoOptions{
		ListOptions: db.ListOptionsAll,
		Actor:       ctx.Doer,
		Private:     true,
		OrderBy:     db.SearchOrderByAlphabetically,
	})
	require.NoError(t, err)
	assert.Greater(t, total, int64(setting.API.MaxResponseItems))

	repos, ok := ctx.Data["Repos"].(repo_model.RepositoryList)
	require.True(t, ok)
	assert.Equal(t, expectedRepos, repos)
}
