// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later.

package integration

import (
	"fmt"
	"net/http"
	"testing"

	"forgejo.org/models/auth"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/tests"
	"forgejo.org/tests/forgery"

	"github.com/stretchr/testify/assert"
)

func TestAdminCRUDSCIMClient(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	user := forgery.CreateUser(t, &forgery.CreateUserOptions{IsAdmin: true})
	session := loginUser(t, user.Name)

	newClientResp, client := addSCIMClient(t, user.Name, map[string]string{
		"name":           "some-name",
		"is_active":      "on",
		"generate_token": "on",
	})
	// We want a redirect
	assert.Greater(t, newClientResp.Code, 299)
	assert.Less(t, newClientResp.Code, 400)
	// The token info needs to be filled
	assert.NotEmpty(t, client.TokenLastEight)
	assert.NotEmpty(t, client.TokenUserID)
	assert.Contains(t, client.TokenUserName, client.Name)

	// Check client settings
	response := session.MakeRequest(t, NewRequestf(t, "GET", "/admin/scim/%d", client.ID), http.StatusOK)
	htmlDoc := NewHTMLParser(t, response.Body)
	htmlDoc.AssertElement(t, "#client_active[checked]", true)

	// Check if client is listed
	listResp := session.MakeRequest(t, NewRequestf(t, "GET", "/admin/scim"), http.StatusOK)
	htmlDoc = NewHTMLParser(t, listResp.Body)
	selection := htmlDoc.Find("tbody>tr")
	assert.NotEmpty(t, selection.Nodes)

	// Update Client
	updateResp, updatedClient := updateSCIMClient(t, client.ID, user.Name, map[string]string{
		"name":      "some-name",
		"is_active": "off",
	})
	assert.Greater(t, updateResp.Code, 299)
	assert.Less(t, updateResp.Code, 400)
	assert.False(t, updatedClient.IsActive)

	updateResp, updatedClient = updateSCIMClient(t, client.ID, user.Name, map[string]string{
		"name":           "some-name",
		"is_active":      "on",
		"generate_token": "on",
	})
	assert.Greater(t, updateResp.Code, 299)
	assert.Less(t, updateResp.Code, 400)
	assert.True(t, updatedClient.IsActive)
	assert.NotEqual(t, updatedClient.TokenLastEight, client.TokenLastEight)
	assert.Equal(t, updatedClient.TokenUserName, client.TokenUserName)
	assert.Equal(t, updatedClient.TokenUserID, client.TokenUserID)

	// Delete and make sure everything is deleted
	delURL := fmt.Sprintf("/admin/scim/%d/delete", client.ID)
	session.MakeRequest(t, NewRequest(t, "POST", delURL), http.StatusOK)
	unittest.AssertNotExistsBean(t, updatedClient)
	unittest.AssertNotExistsBean(t, &auth.AccessToken{TokenLastEight: updatedClient.TokenLastEight})
	unittest.AssertNotExistsBean(t, &user_model.User{ID: updatedClient.TokenUserID})
}
