// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"code.forgejo.org/xorm/xorm"
)

func init() {
	registerMigration(&Migration{
		Description: "Add AllowScheduleAutoMerge=true field to the repository pull request unit ",
		Upgrade:     addAllowScheduleAutoMerge,
	})
}

func addAllowScheduleAutoMerge(x *xorm.Engine) error {

	type PullRequestConfig struct {
		AllowScheduleAutoMerge bool `xorm:"DEFAULT true"`
	}

	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(PullRequestConfig))
	return err
}
