// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadRemoteIssueReferences(t *testing.T) {
	original := RemoteIssueReferences
	t.Cleanup(func() { RemoteIssueReferences = original })
	cfg, err := NewConfigProviderFromData(`
[remote_issue_references]
FORGEJO_HOSTS = codeberg.org, Forge.Example
GITEA_HOSTS = gitea.example:8443
GITLAB_HOSTS = GitLab.Example
`)
	require.NoError(t, err)
	loadRemoteIssueReferencesFrom(cfg)
	assert.Equal(t, []string{"codeberg.org", "forge.example"}, RemoteIssueReferences.ForgejoHosts)
	assert.Equal(t, []string{"gitea.example:8443"}, RemoteIssueReferences.GiteaHosts)
	assert.Equal(t, []string{"gitlab.example"}, RemoteIssueReferences.GitlabHosts)
}
