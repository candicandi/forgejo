// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"code.forgejo.org/xorm/xorm"
)

func init() {
	registerMigration(&Migration{
		Description: "add confirmation info to user table",
		Upgrade:     addSCIMClientIDToUser,
	})
}

func addSCIMClientIDToUser(x *xorm.Engine) error {
	type User struct {
		ID           int64 `xorm:"pk autoincr"`
		SCIMClientID int64
	}
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, &User{})
	return err
}
