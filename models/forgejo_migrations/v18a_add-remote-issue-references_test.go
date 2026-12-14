// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"testing"

	migration_tests "forgejo.org/models/gitea_migrations/test"

	"code.forgejo.org/xorm/xorm/schemas"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_addRemoteIssueReferences(t *testing.T) {
	x, cleanup := migration_tests.PrepareTestEnv(t, 0)
	defer cleanup()
	if x == nil || t.Failed() {
		return
	}
	require.NoError(t, addRemoteIssueReferences(x))
	require.NoError(t, addRemoteIssueReferences(x))
	tables, err := x.DBMetas()
	require.NoError(t, err)
	for _, table := range tables {
		if table.Name != "remote_issue_reference" {
			continue
		}
		for _, column := range []string{"issue_id", "relation", "url_hash", "title", "state", "checked_unix", "attempted_unix"} {
			assert.NotNil(t, table.GetColumn(column))
		}
		var foundUnique bool
		for _, index := range table.Indexes {
			if len(index.Cols) == 3 {
				assert.ElementsMatch(t, []string{"issue_id", "url_hash", "relation"}, index.Cols)
				assert.Equal(t, schemas.UniqueType, index.Type)
				foundUnique = true
			}
		}
		assert.True(t, foundUnique)
		return
	}
	t.Fatal("remote_issue_reference table not created")
}
