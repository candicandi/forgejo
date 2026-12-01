// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"forgejo.org/modules/timeutil"

	"code.forgejo.org/xorm/xorm"
)

func init() {
	registerMigration(&Migration{
		Description: "add scim_client table",
		Upgrade:     addSCIMClientTable,
	})
}

func addSCIMClientTable(x *xorm.Engine) error {
	type Client struct {
		ID             int64              `xorm:"pk autoincr"`
		Name           string             `xorm:"varchar(255) unique"`
		TokenUserName  string             `xorm:"UNIQUE NOT NULL"`
		TokenUserID    int64              `xorm:"NOT NULL"`
		TokenLastEight string             `xorm:"NOT NULL"`
		IsActive       bool               `xorm:"NOT NULL DEFAULT false"`
		CreatedUnix    timeutil.TimeStamp `xorm:"created"`
		UpdatedUnix    timeutil.TimeStamp `xorm:"updated"`
	}

	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, &Client{})
	return err
}
