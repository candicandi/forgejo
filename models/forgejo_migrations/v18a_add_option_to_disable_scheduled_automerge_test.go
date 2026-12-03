// Copyright 2026 The Forgejo Authors.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"testing"

	"code.forgejo.org/xorm/xorm/convert"
	"forgejo.org/models/db"
	migration_tests "forgejo.org/models/gitea_migrations/test"
	"forgejo.org/models/unit"
	"forgejo.org/modules/timeutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_addOptionToDisableScheduledAutomerge(t *testing.T) {
	type Type int
	type UnitAccessMode int
	type RepoUnit struct { //revive:disable-line:exported
		ID                 int64
		RepoID             int64              `xorm:"INDEX(s)"`
		Type               unit.Type          `xorm:"INDEX(s)"`
		Config             convert.Conversion `xorm:"TEXT"`
		CreatedUnix        timeutil.TimeStamp `xorm:"INDEX CREATED"`
		DefaultPermissions UnitAccessMode     `xorm:"NOT NULL DEFAULT 0"`
	}

	x, def := migration_tests.PrepareTestEnv(t, 0, new(RepoUnit))
	defer def()
	if x == nil || t.Failed() {
		return
	}

	require.NoError(t, addAllowScheduleAutoMerge(x))

	var result []map[string]string
	require.NoError(t,
		db.GetEngine(t.Context()).
			Table("repo_unit").
			Select("`id`, `repo_id`, `config`").
			OrderBy("'id'").
			Find(&result))
	assert.Equal(t, []map[string]string{
		{
			"id":      "1",
			"repo_id": "1",
			"config":  "{\"IgnoreWhitespaceConflicts\":false,\"AllowMerge\":true,\"AllowRebase\":true,\"AllowRebaseMerge\":true,\"AllowSquash\":true,\"AllowFastForwardOnly\":false,\"AllowManualMerge\":false,\"AutodetectManualMerge\":false,\"AllowRebaseUpdate\":false,\"DefaultDeleteBranchAfterMerge\":false,\"DefaultMergeStyle\":\"\",\"DefaultUpdateStyle\":\"\",\"DefaultAllowMaintainerEdit\":false,\"AllowScheduleAutoMerge\":true}",
		},
		{
			"id":      "2",
			"repo_id": "2",
			"config":  "",
		},
	}, result)

}
