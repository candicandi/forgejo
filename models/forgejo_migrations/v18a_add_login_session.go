// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"forgejo.org/modules/timeutil"

	"code.forgejo.org/xorm/xorm"
)

func init() {
	registerMigration(&Migration{
		Description: "add login_session table",
		Upgrade:     addLoginSessionTable,
	})
}

func addLoginSessionTable(x *xorm.Engine) error {
	type LoginSession struct {
		ID          int64              `xorm:"pk autoincr"`
		UserID      int64              `xorm:"INDEX NOT NULL"`
		SessionID   string             `xorm:"VARCHAR(64) UNIQUE NOT NULL"`
		IPAddress   string             `xorm:"VARCHAR(64)"`
		UserAgent   string             `xorm:"VARCHAR(255)"`
		CreatedUnix timeutil.TimeStamp `xorm:"created"`
	}

	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(LoginSession))
	return err
}
