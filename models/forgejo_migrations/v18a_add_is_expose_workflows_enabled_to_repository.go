// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"code.forgejo.org/xorm/xorm"
)

func init() {
	registerMigration(&Migration{
		Description: "add is_expose_workflows_enabled to repository",
		Upgrade:     addIsExposeWorkflowsEnabledToRepository,
	})
}

func addIsExposeWorkflowsEnabledToRepository(x *xorm.Engine) error {
	type Repository struct {
		IsExposeWorkflowsEnabled bool `xorm:"NOT NULL DEFAULT false"`
	}
	return x.Sync(new(Repository))
}
