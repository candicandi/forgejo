// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"forgejo.org/modules/timeutil"

	"code.forgejo.org/xorm/xorm"
)

func init() {
	registerMigration(&Migration{
		Description: "Add remote issue references.",
		Upgrade:     addRemoteIssueReferences,
	})
}

func addRemoteIssueReferences(x *xorm.Engine) error {
	type RemoteIssueReference struct {
		ID            int64  `xorm:"pk autoincr"`
		IssueID       int64  `xorm:"UNIQUE(remote_reference) INDEX NOT NULL"`
		UserID        int64  `xorm:"NOT NULL"`
		Relation      string `xorm:"VARCHAR(20) UNIQUE(remote_reference) NOT NULL"`
		URLHash       string `xorm:"VARCHAR(64) UNIQUE(remote_reference) NOT NULL"`
		URL           string `xorm:"TEXT NOT NULL"`
		Title         string `xorm:"TEXT NOT NULL"`
		State         string `xorm:"VARCHAR(10) INDEX(remote_poll) NOT NULL"`
		IsPull        bool
		CheckedUnix   timeutil.TimeStamp
		AttemptedUnix timeutil.TimeStamp `xorm:"INDEX(remote_poll)"`
		CreatedUnix   timeutil.TimeStamp `xorm:"created"`
		UpdatedUnix   timeutil.TimeStamp `xorm:"updated"`
	}
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(RemoteIssueReference))
	return err
}
