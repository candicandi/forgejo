// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package integration

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"forgejo.org/models/auth"
	scim_model "forgejo.org/models/scim"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	scim_module "forgejo.org/modules/scim"
	"forgejo.org/tests"
	"forgejo.org/tests/forgery"
	"github.com/elimity-com/scim"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSCIMToken = "test-scim-bearer-token"

type scimUserResponse struct {
	ID          string `json:"id"`
	ExternalID  string `json:"externalId"`
	UserName    string `json:"userName"`
	DisplayName string `json:"displayName"`
	Active      bool   `json:"active"`
	Emails      []struct {
		Value   string `json:"value"`
		Primary bool   `json:"primary"`
	} `json:"emails"`
}

type scimListResponse struct {
	TotalResults int                `json:"totalResults"`
	Resources    []scimUserResponse `json:"Resources"`
}

func createClientAndToken(t *testing.T) (*scim_model.Client, *auth.AccessToken) {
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
	return client, validAT
}

func newSCIMRequestWithBody(t *testing.T, method, url, token string, body any) *RequestWrapper {
	t.Helper()
	req := NewRequestWithJSON(t, method, url, &body).
		SetHeader("Content-Type", "application/scim+json").
		AddTokenAuth(token)
	return req
}

func newSCIMRequest(t *testing.T, method, url, token string) *RequestWrapper {
	t.Helper()
	req := NewRequest(t, method, url)
	if token != "" {
		req = req.SetHeader("Authorization", "Bearer "+token)
	}
	return req
}

func scimCreateUserBody(userName, externalID, email string, active bool) map[string]any {
	return map[string]any{
		"schemas":    []string{"urn:ietf:params:scim:schemas:core:2.0:User"},
		"userName":   userName,
		"externalId": externalID,
		"emails":     []map[string]any{{"value": email, "primary": true}},
		"active":     active,
	}
}

func newUserResourceBody(scimUserName, scimUserFullName, scimUserMail string, active bool) scim.ResourceAttributes {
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
	// userBody["id"] = strconv.FormatInt(0, 10)
	userBody["externalId"] = "extService-" + scimUserName
	userBody["schemas"] = []string{scim_module.UserSchema.ID}
	userBody["meta"] = meta{
		ResourceType: "User",
		Location:     "",
	}
	return userBody
}

func TestSCIM_UnknownProviderReturns404(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	MakeRequest(t, NewRequest(t, "GET", "/api/scim/nonexistent-provider/v2/Users"), http.StatusNotFound)
}

func TestSCIM_CreateUserMissingExternalIDReturns400(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	client, token := createClientAndToken(t)

	body := map[string]any{
		"schemas":  []string{"urn:ietf:params:scim:schemas:core:2.0:User"},
		"userName": "scimvaluser",
		"emails":   []map[string]any{{"value": "val@example.com", "primary": true}},
	}
	uri := fmt.Sprintf("/api/scim/%s/v2/Users", client.Name)
	MakeRequest(t, newSCIMRequestWithBody(t, "POST", uri, token.Token, body), http.StatusBadRequest)
}

func TestSCIM_CreateDuplicateUserUpserts(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	client, token := createClientAndToken(t)

	body := scimCreateUserBody("scimdupuser", "ext-dup-001", "scimdupuser@example.com", true)
	uri := fmt.Sprintf("/api/scim/%s/v2/Users", client.Name)
	MakeRequest(t, newSCIMRequestWithBody(t, "POST", uri, token.Token, body), http.StatusCreated)
	MakeRequest(t, newSCIMRequestWithBody(t, "POST", uri, token.Token, body), http.StatusOK)
}

func TestSCIM_GetNonExistentUserReturns404(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	client, token := createClientAndToken(t)
	uri := fmt.Sprintf("/api/scim/%s/v2/Users/99999", client.Name)
	MakeRequest(t, newSCIMRequest(t, "GET", uri, token.Token), http.StatusNotFound)
}

func TestSCIM_CrossSourceIsolation(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	client1, token1 := createClientAndToken(t)
	client2, token2 := createClientAndToken(t)

	uri1 := fmt.Sprintf("/api/scim/%s/v2/Users", client1.Name)
	body := scimCreateUserBody("scimisolationuser", "ext-isolation-001", "scimisolationuser@example.com", true)
	createResp := MakeRequest(t, newSCIMRequestWithBody(t, "POST", uri1, token1.Token, body), http.StatusCreated)
	var created scimUserResponse
	DecodeJSON(t, createResp, &created)

	// User belongs to source A — source B must not be able to see or delete it.
	uri2 := fmt.Sprintf("/api/scim/%s/v2/Users", client2.Name)
	MakeRequest(t, newSCIMRequest(t, "GET", uri2+created.ID, token2.Token), http.StatusNotFound)
	MakeRequest(t, newSCIMRequest(t, "DELETE", uri2+created.ID, token2.Token), http.StatusNotFound)
}

/*
Assumption here is:
Forgejo SCIM Server responded with its user schema and the client sends a POST that fits the schema
*/
func TestAPISCIMUserCRUD(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	scimUserName := "scu"
	scimUserFullName := "scu scu"
	scimUserMail := "scu@example.com"
	scimUserNewMail := "some@different.mail"
	active := true

	userBody := newUserResourceBody(scimUserName, scimUserFullName, scimUserMail, active)
	client, validAT := createClientAndToken(t)

	// Create User
	uri := fmt.Sprintf("/api/scim/%s/v2/Users", client.Name)
	req := NewRequestWithJSON(t, "POST", uri, userBody).AddTokenAuth(validAT.Token)
	MakeRequest(t, req, http.StatusCreated)

	dbUser := unittest.AssertExistsAndLoadBean(t, &user_model.User{Name: scimUserName})
	require.Equal(t, client.ID, dbUser.SCIMClientID)

	// Update the user via scim
	userBody["emails"] = []map[string]any{
		{"value": scimUserNewMail, "primary": true},
	}
	req = NewRequestWithJSON(t, "POST", uri, userBody).AddTokenAuth(validAT.Token)
	MakeRequest(t, req, http.StatusOK)

	user := unittest.AssertExistsAndLoadBean(t, &user_model.User{Name: scimUserName})
	assert.Equal(t, scimUserNewMail, user.Email)

	// Get User via scim
	// Endpoint defined by scim.ResourceType on creating a scim.Server
	req = NewRequest(t, "GET", uri+"/"+strconv.FormatInt(user.ID, 10)).AddTokenAuth(validAT.Token)
	resp := MakeRequest(t, req, http.StatusOK)
	assert.Contains(t, resp.Body.String(), user.Name)
	assert.Contains(t, resp.Body.String(), user.Email)

	// Replace
	userBody["userName"] = "newUserName"
	userBody["displayName"] = "scu new"
	userBody["emails"] = []map[string]any{
		{"value": "yetanother@mail.inuse", "primary": true},
	}
	req = NewRequestWithJSON(t, "PUT", uri+"/"+strconv.FormatInt(user.ID, 10), userBody).AddTokenAuth(validAT.Token)
	resp = MakeRequest(t, req, http.StatusOK)
	assert.Contains(t, resp.Body.String(), "newUserName")
	assert.Contains(t, resp.Body.String(), "yetanother@mail.inuse")
	assert.Contains(t, resp.Body.String(), "scu new")

	// Delete
	req = NewRequest(t, "DELETE", uri+"/"+strconv.FormatInt(user.ID, 10)).AddTokenAuth(validAT.Token)
	MakeRequest(t, req, http.StatusNoContent)
	unittest.AssertNotExistsBean(t, &user_model.User{Name: scimUserName})
}

func TestAPISCIMUserList(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	client, validAT := createClientAndToken(t)

	uri := fmt.Sprintf("/api/scim/%s/v2/Users", client.Name)
	for i := range 100 {
		scimUserName := fmt.Sprintf("scu%d", i)
		scimUserFullName := fmt.Sprintf("scu scu%d", i)
		scimUserMail := fmt.Sprintf("scu%d@example.com", i)
		active := true

		userBody := newUserResourceBody(scimUserName, scimUserFullName, scimUserMail, active)

		// Endpoint defined by scim.ResourceType on creating a scim.Server
		uri := fmt.Sprintf("/api/scim/%s/v2/Users", client.Name)
		req := NewRequestWithJSON(t, "POST", uri, userBody).AddTokenAuth(validAT.Token)
		MakeRequest(t, req, http.StatusCreated)
	}

	// Get User via scim
	// Endpoint defined by scim.ResourceType on creating a scim.Server
	req := NewRequest(t, "GET", uri).AddTokenAuth(validAT.Token)
	resp := MakeRequest(t, req, http.StatusOK)
	assert.Contains(t, resp.Body.String(), "scu0")
}
