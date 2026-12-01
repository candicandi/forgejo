// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later.

package integration

import (
	"fmt"
	"net/http"
	"testing"

	"forgejo.org/tests"
	"forgejo.org/tests/forgery"

	"github.com/stretchr/testify/assert"
)

func TestAdminCRUDSCIMClient(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	user := forgery.CreateUser(t, &forgery.CreateUserOptions{IsAdmin: true})
	session := loginUser(t, user.Name)

	client := addSCIMClient(t, user.Name, map[string]string{
		"name":           "some-name",
		"is_active":      "on",
		"generate_token": "on",
	})
	assert.NotEmpty(t, client.TokenLastEight)

	response := session.MakeRequest(t, NewRequestf(t, "GET", "/admin/scim/%d", client.ID), http.StatusOK)
	htmlDoc := NewHTMLParser(t, response.Body)
	htmlDoc.AssertElement(t, "#client_active[checked]", true)

	list := session.MakeRequest(t, NewRequestf(t, "GET", "/admin/scim"), http.StatusOK)
	htmlDoc = NewHTMLParser(t, list.Body)
	selection := htmlDoc.Find("tbody>tr")
	assert.NotEmpty(t, selection.Nodes)

	updatedClient := updateSCIMClient(t, client.ID, user.Name, map[string]string{
		"name":      "some-name",
		"is_active": "off",
	})
	assert.False(t, updatedClient.IsActive)

	delURL := fmt.Sprintf("/admin/scim/%d/delete", client.ID)
	session.MakeRequest(t, NewRequest(t, "POST", delURL), http.StatusOK)
}
