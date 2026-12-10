// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"forgejo.org/modules/timeutil"

	"code.forgejo.org/xorm/xorm"
)

func init() {
	registerMigration(&Migration{
		Description: "add client_service_consumer table",
		Upgrade:     addSCIMClientTable,
	})
}

func addSCIMClientTable(x *xorm.Engine) error {
	type Client struct {
		ID             int64  `xorm:"pk autoincr"`
		Name           string `xorm:"index varchar(255) unique"`
		TokenID        int64
		TokenUserName  string
		TokenUserID    int64
		TokenLastEight string
		IsActive       bool               `xorm:"NOT NULL DEFAULT false"`
		CreatedUnix    timeutil.TimeStamp `xorm:"created"`
		UpdatedUnix    timeutil.TimeStamp `xorm:"updated"`
	}

	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, &Client{})
	return err
}
