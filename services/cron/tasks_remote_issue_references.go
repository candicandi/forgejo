// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package cron

import (
	"context"

	user_model "forgejo.org/models/user"
	issue_service "forgejo.org/services/issue"
)

func registerUpdateRemoteIssueReferences() {
	type RemoteIssueReferencesConfig struct {
		BaseConfig
		Limit int
	}
	RegisterTaskFatal("update_remote_issue_references", &RemoteIssueReferencesConfig{
		BaseConfig: BaseConfig{
			Enabled:    true,
			RunAtStart: false,
			Schedule:   "@every 1m",
		},
		Limit: 100,
	}, func(ctx context.Context, doer *user_model.User, config Config) error {
		return issue_service.UpdateRemoteIssueReferences(ctx, doer, config.(*RemoteIssueReferencesConfig).Limit)
	})
}
