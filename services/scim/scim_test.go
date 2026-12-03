// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package scim

import (
	"testing"

	"forgejo.org/models/auth"
	"forgejo.org/models/db"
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

	// New Client with generate token
	opts = ClientOpts{
		Name:     "OtherClient",
		IsActive: true,
	}

	client, err = NewSCIMClient(&opts)
	require.NoError(t, err)
	err = CreateSCIMClient(db.DefaultContext, client, &auth.AccessToken{})
	require.NoError(t, err)

	tokenUser := unittest.AssertExistsAndLoadBean(t, &user.User{Name: client.TokenUserName})
	assert.Contains(t, tokenUser.Name, client.Name)

	token := unittest.AssertExistsAndLoadBean(t, &auth.AccessToken{TokenLastEight: client.TokenLastEight, UID: tokenUser.ID})
	hasScopes, err := token.Scope.HasScope(auth.AccessTokenScopeWriteUser, auth.AccessTokenScopeWriteOrganization)
	require.NoError(t, err)
	assert.True(t, hasScopes)
}
