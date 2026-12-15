// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	actions_model "forgejo.org/models/actions"
	git_model "forgejo.org/models/git"
	"forgejo.org/models/unittest"
	"forgejo.org/modules/cache"
	"forgejo.org/modules/setting"
	api "forgejo.org/modules/structs"
	"forgejo.org/modules/test"
	"forgejo.org/modules/timeutil"
	actions_service "forgejo.org/services/actions"

	runnerv1 "code.forgejo.org/forgejo/actions-proto/runner/v1"
	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
	"xorm.io/builder"
)

func TestUpdateStepSummary(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	task := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionTask{ID: 47})
	firstStep := &actions_model.ActionTaskStep{TaskID: task.ID, Index: 0, RepoID: task.RepoID}
	secondStep := &actions_model.ActionTaskStep{TaskID: task.ID, Index: 1, RepoID: task.RepoID}
	unittest.AssertSuccessfulInsert(t, firstStep, secondStep)

	service := &Service{}
	ctxWithRunner := func(runnerID int64) context.Context {
		return context.WithValue(t.Context(), runnerCtxKey{}, &actions_model.ActionRunner{ID: runnerID})
	}

	updateStepSummary := func(runnerID int64, summaries ...*runnerv1.StepSummary) error {
		_, err := service.UpdateStepSummary(ctxWithRunner(runnerID), connect.NewRequest(&runnerv1.UpdateStepSummaryRequest{
			TaskId:    task.ID,
			Summaries: summaries,
		}))
		return err
	}

	t.Run("saving and updating the summaries", func(t *testing.T) {
		require.NoError(t, updateStepSummary(task.RunnerID,
			&runnerv1.StepSummary{StepNumber: 0, Content: "## first heading"},
			&runnerv1.StepSummary{StepNumber: 1, Content: "## second heading"},
		))
		summaries, err := actions_model.GetTaskStepSummaries(t.Context(), task.ID)
		require.NoError(t, err)
		require.Len(t, summaries, 2)
		assert.Equal(t, firstStep.ID, summaries[0].StepID)
		assert.Equal(t, "## first heading", summaries[0].Content)
		assert.Equal(t, secondStep.ID, summaries[1].StepID)
		assert.Equal(t, "## second heading", summaries[1].Content)

		// resending should only update it and not duplicate it
		require.NoError(t, updateStepSummary(task.RunnerID,
			&runnerv1.StepSummary{StepNumber: 0, Content: "### updated"},
		))
		summaries, err = actions_model.GetTaskStepSummaries(t.Context(), task.ID)
		require.NoError(t, err)
		require.Len(t, summaries, 2)
		assert.Equal(t, "### updated", summaries[0].Content)
	})

	t.Run("rejects invalid step numbers", func(t *testing.T) {
		err := updateStepSummary(task.RunnerID, &runnerv1.StepSummary{StepNumber: 42, Content: "## rejected"})
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	t.Run("rejects invalid runner", func(t *testing.T) {
		err := updateStepSummary(task.RunnerID+1, &runnerv1.StepSummary{StepNumber: 0, Content: "## rejected"})
		require.Error(t, err)
	})

	t.Run("does nothing on empty summary", func(t *testing.T) {
		require.NoError(t, updateStepSummary(task.RunnerID))
	})

	t.Run("truncates if size exceeds MaxStepSummarySize", func(t *testing.T) {
		require.NoError(t, updateStepSummary(task.RunnerID,
			&runnerv1.StepSummary{StepNumber: 1, Content: strings.Repeat("x", actions_model.MaxStepSummarySizeBytes+42)},
		))
		summary := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionTaskStepSummary{StepID: secondStep.ID})
		assert.LessOrEqual(t, len(summary.Content), actions_model.MaxStepSummarySizeBytes)
	})
}

func TestUpdateTask(t *testing.T) {
	defer unittest.OverrideFixtures("routers/api/actions/runner/TestUpdateTask")()
	require.NoError(t, unittest.PrepareTestDatabase())
	cache.Init()

	// EmitJobsIfReady pushes to the job emitter queue, which only actions_service.Init creates.
	queueCfg, err := setting.NewConfigProviderFromData(`
[queue.actions_ready_job]
TYPE = channel
`)
	require.NoError(t, err)
	defer test.MockVariableValue(&setting.CfgProvider, queueCfg)()
	defer test.MockVariableValue(&setting.Actions.Enabled, true)()
	actions_service.Init()

	const (
		staleUpdated = 1683636635
		commitSHA    = "c7cd3cd144e6d23c9d6f3d07e52b2c1a956e0338"
	)
	commitStatusFilter := builder.Eq{"repo_id": 4, "sha": commitSHA}

	service := &Service{}
	ctxWithRunner := context.WithValue(t.Context(), runnerCtxKey{}, &actions_model.ActionRunner{ID: 41901})

	t.Run("heartbeat writes no commit status and no step rows", func(t *testing.T) {
		resp, err := service.UpdateTask(ctxWithRunner, connect.NewRequest(&runnerv1.UpdateTaskRequest{
			State: &runnerv1.TaskState{
				Id: 87901,
				Steps: []*runnerv1.StepState{
					{Id: 0, LogLength: 10, StartedAt: timestamppb.New(time.Unix(1683636528, 0))},
					{Id: 1},
				},
			},
			Outputs: map[string]string{"output_key": "output_value"},
		}))
		require.NoError(t, err)
		assert.Equal(t, runnerv1.Result_RESULT_UNSPECIFIED, resp.Msg.State.Result)
		assert.Equal(t, []string{"output_key"}, resp.Msg.SentOutputs)

		assert.Equal(t, 0, unittest.GetCount(t, &git_model.CommitStatus{}, commitStatusFilter))

		task := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionTask{ID: 87901})
		assert.NotEqual(t, timeutil.TimeStamp(staleUpdated), task.Updated)

		for _, stepID := range []int64{98951, 98952} {
			step := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionTaskStep{ID: stepID})
			assert.Equal(t, timeutil.TimeStamp(staleUpdated), step.Updated)
		}
	})

	t.Run("final report writes the final commit status", func(t *testing.T) {
		stoppedAt := time.Date(2026, 9, 20, 15, 40, 0, 0, time.UTC)

		resp, err := service.UpdateTask(ctxWithRunner, connect.NewRequest(&runnerv1.UpdateTaskRequest{
			State: &runnerv1.TaskState{
				Id:        87902,
				Result:    runnerv1.Result_RESULT_SUCCESS,
				StoppedAt: timestamppb.New(stoppedAt),
				Steps: []*runnerv1.StepState{
					{
						Id:        0,
						Result:    runnerv1.Result_RESULT_SUCCESS,
						StartedAt: timestamppb.New(time.Unix(1683636528, 0)),
						StoppedAt: timestamppb.New(stoppedAt),
						LogLength: 7,
					},
				},
			},
		}))
		require.NoError(t, err)
		assert.Equal(t, runnerv1.Result_RESULT_SUCCESS, resp.Msg.State.Result)

		status := unittest.AssertExistsAndLoadBean(t, &git_model.CommitStatus{State: api.CommitStatusSuccess}, commitStatusFilter)
		assert.True(t, strings.HasPrefix(status.Description, "Successful in "))

		unittest.AssertExistsAndLoadBean(t, &actions_model.ActionTask{ID: 87902, Status: actions_model.StatusSuccess})
		unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRunJob{ID: 47902, Status: actions_model.StatusSuccess})
		unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRun{ID: 35902, Status: actions_model.StatusSuccess})
		unittest.AssertExistsAndLoadBean(t, &actions_model.ActionTaskStep{ID: 98953, Status: actions_model.StatusSuccess})
	})
}
