// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later.

package integration

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"forgejo.org/models/auth"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	scim_module "forgejo.org/modules/scim"
	"forgejo.org/tests"
	"forgejo.org/tests/forgery"

	"github.com/elimity-com/scim"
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

func TestAPISCIMPermissions(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	// Create Admin, create client with token, get token for requests
	user := forgery.CreateUser(t, &forgery.CreateUserOptions{IsAdmin: true})
	clientName := "scimClient"
	_, client := addSCIMClient(t, user.Name, map[string]string{
		"name":           clientName,
		"is_active":      "on",
		"generate_token": "on",
	})

	validAT := unittest.AssertExistsAndLoadBean(t, &auth.AccessToken{TokenLastEight: client.TokenLastEight})
	// make a request against /api/scim/test which should "succeed" its not blocked by checks
	scimTokenUser := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: validAT.UID})
	// Token field is empty, so we need to create a new token for this user
	validAT = forgery.CreateAccessToken(t, scimTokenUser, &forgery.CreateAccessTokenOptions{
		Scope: string(auth.AccessTokenScopeWriteOrganization) + "," + string(auth.AccessTokenScopeWriteUser),
	})
	uri := "/api/scim/%s/v2/Schemas"
	req := NewRequestf(t, "GET", uri, clientName).AddTokenAuth(validAT.Token)
	resp := MakeRequest(t, req, http.StatusOK)
	println(resp.Body.String())

	// Request with invalid token - the client does not exist
	detachedUser := forgery.CreateUser(t, &forgery.CreateUserOptions{IsAdmin: false})
	detached := forgery.CreateAccessToken(t, detachedUser, &forgery.CreateAccessTokenOptions{
		Scope: string(auth.AccessTokenScopeWriteOrganization) + "," + string(auth.AccessTokenScopeWriteUser),
	})
	req = NewRequestf(t, "POST", uri, clientName).AddTokenAuth(detached.Token)
	MakeRequest(t, req, http.StatusUnauthorized)

	// Request with invalid token - the token does not have the correct scopes
	wrongScope := forgery.CreateAccessToken(t, scimTokenUser, &forgery.CreateAccessTokenOptions{
		Scope: string(auth.AccessTokenScopeWriteRepository),
	})
	req = NewRequestf(t, "POST", uri, clientName).AddTokenAuth(wrongScope.Token)
	MakeRequest(t, req, http.StatusForbidden)
}

/*
Assumption here is:
Forgejo SCIM Server responded with its user schema and the client sends a POST that fits the schema
*/
func TestAPISCIMUserCreate(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	scimUserName := "scu"
	scimUserFullName := "scu scu"
	scimUserMail := "scu@example.com"
	active := true

	// userBody must conform to schema
	type meta struct {
		ResourceType string `json:"resourceType"`
		Location     string `json:"location"`
	}
	userBody := scim.ResourceAttributes{
		"userName": scimUserName,
		"emails": []map[string]any{
			{"value": scimUserMail, "primary": true},
		},
		"active":      active,
		"displayName": scimUserFullName,
	}
	userBody["id"] = strconv.FormatInt(0, 10)
	userBody["externalId"] = "extService-" + scimUserName
	userBody["schemas"] = []string{scim_module.UserSchema.ID}
	userBody["meta"] = meta{
		ResourceType: "User",
		Location:     "",
	}

	// Create Admin, create client with token, get token for requests
	user := forgery.CreateUser(t, &forgery.CreateUserOptions{IsAdmin: true})
	clientName := "my-service-consumer"
	_, client := addSCIMClient(t, user.Name, map[string]string{
		"name":           clientName,
		"is_active":      "on",
		"generate_token": "on",
	})

	validAT := unittest.AssertExistsAndLoadBean(t, &auth.AccessToken{TokenLastEight: client.TokenLastEight})
	scimTokenUser := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: validAT.UID})
	validAT = forgery.CreateAccessToken(t, scimTokenUser, &forgery.CreateAccessTokenOptions{
		Scope: string(auth.AccessTokenScopeWriteOrganization) + "," + string(auth.AccessTokenScopeWriteUser),
	})

	// Endpoint defined by scim.ResourceType on creating a scim.Server
	uri := fmt.Sprintf("/api/scim/%s/v2/Users", client.Name)
	req := NewRequestWithJSON(t, "POST", uri, userBody).AddTokenAuth(validAT.Token)
	MakeRequest(t, req, http.StatusOK)

	unittest.AssertExistsAndLoadBean(t, &user_model.User{Name: scimUserName})
}
