// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"testing"

	migration_tests "forgejo.org/models/gitea_migrations/test"

	"github.com/stretchr/testify/require"
)

func TestAddActionRunJobOptions(t *testing.T) {
	type ActionRunJob struct {
		ID int64
	}
	x, deferable := migration_tests.PrepareTestEnv(t, 0, new(ActionRunJob))
	defer deferable()
	if x == nil || t.Failed() {
		return
	}

	_, err := x.Exec("SELECT `options` FROM `action_run_job`")
	require.Error(t, err)

	require.NoError(t, addActionRunJobOptions(x))

	_, err = x.Exec("SELECT `options` FROM `action_run_job`")
	require.NoError(t, err)
}
