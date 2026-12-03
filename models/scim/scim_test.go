// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package scim

import (
	"strconv"
	"testing"

	"forgejo.org/models/unittest"
	_ "forgejo.org/modules/testimport"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	unittest.MainTest(m)
}

func TestCRUDSCIMClient(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	// wanted project settings
	wantName := "SCIM Client"
	wantIsActive := true
	wantToken := "someAccessToken"

	sc := &ClientServiceConsumer{
		Name:           wantName,
		IsActive:       wantIsActive,
		TokenLastEight: wantToken,
	}

	t.Run("CRUD", func(t *testing.T) {
		// create SCIMClient
		err := CreateSCIMClient(t.Context(), sc)
		require.NoError(t, err)

		// check project in db
		out := unittest.AssertExistsAndLoadBean(t, &ClientServiceConsumer{ID: sc.ID})
		assert.Equal(t, wantName, out.Name)
		assert.Equal(t, wantIsActive, out.IsActive)
		assert.Equal(t, wantToken, out.TokenLastEight)

		// try to create duplicate project
		err = CreateSCIMClient(t.Context(), sc)
		require.ErrorContains(t, err, "already exist")

		// update
		updateSC := &ClientServiceConsumer{
			ID:             sc.ID,
			Name:           wantName,
			IsActive:       false,
			TokenLastEight: wantToken,
		}
		err = UpdateSCIMClient(t.Context(), updateSC)
		require.NoError(t, err)
		out = unittest.AssertExistsAndLoadBean(t, &ClientServiceConsumer{ID: sc.ID})
		assert.Equal(t, wantIsActive, !out.IsActive)

		// delete project
		err = DeleteSCIMClientByID(t.Context(), sc.ID)
		require.NoError(t, err)
		unittest.AssertNotExistsBean(t, sc)
	})

	t.Run("List", func(t *testing.T) {
		// Listing
		numClients := 5
		for i := range numClients {
			client := &ClientServiceConsumer{
				Name:           wantName + " " + strconv.Itoa(i),
				IsActive:       true,
				TokenLastEight: wantToken,
			}
			err := CreateSCIMClient(t.Context(), client)
			require.NoError(t, err)
		}

		scList, total, err := ListSCIMClientsByOptions(t.Context(), &FindSCIMClientsOptions{})
		require.NoError(t, err)
		assert.Len(t, scList, numClients)
		assert.Equal(t, int64(numClients), total)
		for i, client := range scList {
			assert.Equal(t, wantName+" "+strconv.Itoa(i), client.Name)
		}
	})
}
