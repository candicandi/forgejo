// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package scim

import (
	"testing"

	"forgejo.org/models/auth"
	"forgejo.org/models/db"
	scim_model "forgejo.org/models/scim"
	"forgejo.org/models/unittest"
	"forgejo.org/models/user"

	_ "forgejo.org/modules/testimport"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	unittest.MainTest(m)
}

func TestCreateSCIMClient(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	// New Client baseline
	opts := ClientOpts{
		Name:     "TestClient",
		IsActive: true,
	}
	client, err := NewSCIMClient(&opts)
	require.NoError(t, err)
	assert.Equal(t, opts.Name, client.Name)
	assert.Equal(t, opts.IsActive, client.IsActive)

	err = CreateSCIMClient(db.DefaultContext, client, &auth.AccessToken{})
	require.NoError(t, err)
	dbClient := unittest.AssertExistsAndLoadBean(t, &scim_model.Client{ID: client.ID})
	assert.Equal(t, opts.Name, dbClient.Name)
	assert.Equal(t, opts.IsActive, dbClient.IsActive)

	// New Client with generate token
	opts = ClientOpts{
		Name:     "OtherClient",
		IsActive: true,
	}

	client, err = NewSCIMClient(&opts)
	require.NoError(t, err)
	err = CreateSCIMClient(db.DefaultContext, client, &auth.AccessToken{})
	require.NoError(t, err)
	dbClient = unittest.AssertExistsAndLoadBean(t, &scim_model.Client{ID: client.ID})
	assert.Equal(t, opts.Name, dbClient.Name)
	assert.Equal(t, opts.IsActive, dbClient.IsActive)

	tokenUser := unittest.AssertExistsAndLoadBean(t, &user.User{Name: client.TokenUserName})
	assert.Contains(t, tokenUser.Name, client.Name)
	assert.NotEmpty(t, client.TokenID)
	assert.NotEmpty(t, client.TokenLastEight)
	assert.NotEmpty(t, client.TokenUserID)

	token := unittest.AssertExistsAndLoadBean(t, &auth.AccessToken{TokenLastEight: client.TokenLastEight, UID: tokenUser.ID})
	hasScopes, err := token.Scope.HasScope(auth.AccessTokenScopeWriteUser, auth.AccessTokenScopeWriteOrganization)
	require.NoError(t, err)
	assert.True(t, hasScopes)

	// Update
	client.Name = "TokenUpdate"
	token = &auth.AccessToken{}
	err = UpdateSCIMClient(t.Context(), client, token)
	require.NoError(t, err)
	// dbClient still has pre-Update values
	assert.Equal(t, "TokenUpdate", client.Name)
	assert.Equal(t, client.IsActive, dbClient.IsActive)
	assert.Equal(t, client.TokenID, dbClient.TokenID)
	assert.Equal(t, client.TokenUserName, dbClient.TokenUserName)
	assert.NotEqual(t, client.TokenLastEight, dbClient.TokenLastEight)
	assert.NotEmpty(t, token.Token)

	// New Client with empty or invalid name throws
	opts = ClientOpts{
		Name:     "",
		IsActive: true,
	}

	client, err = NewSCIMClient(&opts)
	assert.Error(t, err)

	opts = ClientOpts{
		Name:     "a__",
		IsActive: true,
	}

	client, err = NewSCIMClient(&opts)
	assert.Error(t, err)
}
