// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package setting

import "strings"

// RemoteIssueReferences lists the known forge hosts which may be referenced.
var RemoteIssueReferences = struct {
	ForgejoHosts []string
	GiteaHosts   []string
	GitlabHosts  []string
}{
	ForgejoHosts: []string{"codeberg.org"},
	GitlabHosts:  []string{"gitlab.com"},
}

func loadRemoteIssueReferencesFrom(rootCfg ConfigProvider) {
	mustMapSetting(rootCfg, "remote_issue_references", &RemoteIssueReferences)
	for _, hosts := range [][]string{RemoteIssueReferences.ForgejoHosts, RemoteIssueReferences.GiteaHosts, RemoteIssueReferences.GitlabHosts} {
		for i, host := range hosts {
			hosts[i] = strings.ToLower(strings.TrimSpace(host))
		}
	}
}
