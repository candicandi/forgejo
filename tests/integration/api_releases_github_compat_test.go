// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package integration

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	auth_model "forgejo.org/models/auth"
	repo_model "forgejo.org/models/repo"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/tests"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAPIReleaseAssetsGitHubCompat ensures release assets carry the
// GitHub-compatible `url` field (plus state/content_type) so that clients
// speaking the GitHub REST API (e.g. mise's `github:` backend, whose asset
// struct requires `url`) can decode release responses.
func TestAPIReleaseAssetsGitHubCompat(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1})
	user2 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	token := getUserToken(t, user2.LowerName, auth_model.AccessTokenScopeReadRepository)

	link := fmt.Sprintf("/api/v1/repos/%s/%s/releases", user2.Name, repo.Name)
	resp := MakeRequest(t, NewRequest(t, "GET", link).AddTokenAuth(token), http.StatusOK)

	var releases []struct {
		ID     int64 `json:"id"`
		Assets []struct {
			ID                 int64  `json:"id"`
			Name               string `json:"name"`
			URL                string `json:"url"`
			BrowserDownloadURL string `json:"browser_download_url"`
			State              string `json:"state"`
			ContentType        string `json:"content_type"`
			NodeID             string `json:"node_id"`
		} `json:"assets"`
	}
	DecodeJSON(t, resp, &releases)

	found := 0
	for _, rel := range releases {
		for _, a := range rel.Assets {
			found++
			wantSuffix := fmt.Sprintf("/api/v1/repos/%s/%s/releases/%d/assets/%d", user2.Name, repo.Name, rel.ID, a.ID)
			assert.True(t, strings.HasSuffix(a.URL, wantSuffix), "asset %d url=%q, want suffix %q", a.ID, a.URL, wantSuffix)
			assert.NotEmpty(t, a.BrowserDownloadURL)
			assert.Equal(t, "uploaded", a.State)
			assert.NotEmpty(t, a.ContentType)
			assert.NotEmpty(t, a.NodeID)
		}
	}
	require.Positive(t, found, "fixtures should contain at least one release asset")
}
