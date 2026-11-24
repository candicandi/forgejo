// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package convert

import (
	"testing"

	actions_model "forgejo.org/models/actions"
	"forgejo.org/models/unittest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToActionRunJobOptions(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	job, err := actions_model.GetRunJobByID(t.Context(), 397)
	require.NoError(t, err)

	apiJob, err := ToActionRunJob(t.Context(), job, nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"cpu": float64(4), "memory": "8gib"}, apiJob.Options)

	job, err = actions_model.GetRunJobByID(t.Context(), 192)
	require.NoError(t, err)

	apiJob, err = ToActionRunJob(t.Context(), job, nil)
	require.NoError(t, err)
	assert.Nil(t, apiJob.Options)
}
