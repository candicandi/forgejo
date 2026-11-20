// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package integration

import (
	"net/url"
	"testing"
	"time"

	actions_model "forgejo.org/models/actions"
	repo_model "forgejo.org/models/repo"
	unit_model "forgejo.org/models/unit"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/setting"
	"forgejo.org/modules/timeutil"
	"forgejo.org/tests/forgery"

	runnerv1 "code.forgejo.org/forgejo/actions-proto/runner/v1"
	"code.forgejo.org/xorm/xorm/convert"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const listAvailableJobsWorkflow = `
on:
  push:
jobs:
  job1:
    runs-on: ubuntu-latest
    steps:
      - run: echo OK
`

func createListAvailableJobsRepo(t *testing.T, owner *user_model.User, repoName string) *repo_model.Repository {
	t.Helper()

	repo := forgery.CreateRepository(t, owner, &forgery.CreateRepositoryOptions{
		LatestSha: new(string),
		Name:      repoName,
		Files: forgery.MapFS{
			".forgejo/workflows/simple.yml": forgery.MapFile(listAvailableJobsWorkflow),
		},
	})

	var unitConfig convert.Conversion
	forgery.EnableRepoUnit(t, repo, unit_model.TypeActions, unitConfig)

	return repo
}

func TestActionListAvailableJobs(t *testing.T) {
	if !setting.Database.Type.IsSQLite3() {
		t.Skip()
	}

	onApplicationRun(t, func(t *testing.T, u *url.URL) {
		user2 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})

		repo := createListAvailableJobsRepo(t, user2, "repo-list-available-jobs")

		runner := newMockRunner()
		runner.registerAsRepoRunner(t, user2.Name, repo.Name, "mock-runner", []string{"ubuntu-latest"})

		job := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRunJob{RepoID: repo.ID, Name: "job1"})
		require.Equal(t, actions_model.StatusWaiting, job.Status)
		assert.NotEmpty(t, job.Handle)

		resp := runner.listAvailableJobs(t, &runnerv1.ListAvailableJobsRequest{
			Labels:       []string{"ubuntu-latest"},
			Limit:        10,
			TasksVersion: runner.lastTasksVersion,
		})
		require.Len(t, resp.Jobs, 1)

		available := resp.Jobs[0]
		assert.NotEmpty(t, available.Handle)
		assert.Equal(t, job.ID, available.Id)
		assert.Equal(t, job.RunID, available.RunId)
		assert.Equal(t, job.Attempt, available.Attempt)
		assert.Equal(t, job.Handle, available.Handle)
		assert.Equal(t, job.RunsOn, available.RunsOn)
		assert.Equal(t, repo.ID, available.RepoId)
		assert.Equal(t, user2.ID, available.OwnerId)
		assert.Equal(t, "job1", available.Name)

		// ListAvailableJobs must not claim: DB state is unchanged.
		jobAfter := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRunJob{ID: job.ID})
		assert.Equal(t, actions_model.StatusWaiting, jobAfter.Status)
		assert.Zero(t, jobAfter.TaskID)
		unittest.AssertNotExistsBean(t, &actions_model.ActionTask{JobID: job.ID})
	})
}

func TestActionListAvailableJobs_Scoping(t *testing.T) {
	if !setting.Database.Type.IsSQLite3() {
		t.Skip()
	}

	onApplicationRun(t, func(t *testing.T, u *url.URL) {
		user2 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})

		repoA := createListAvailableJobsRepo(t, user2, "repo-list-scope-a")
		repoB := createListAvailableJobsRepo(t, user2, "repo-list-scope-b")

		jobB := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRunJob{RepoID: repoB.ID, Name: "job1"})
		require.Equal(t, actions_model.StatusWaiting, jobB.Status)

		runnerA := newMockRunner()
		runnerA.registerAsRepoRunner(t, user2.Name, repoA.Name, "mock-runner-a", []string{"ubuntu-latest"})

		resp := runnerA.listAvailableJobs(t, &runnerv1.ListAvailableJobsRequest{
			Labels: []string{"ubuntu-latest"},
			Limit:  10,
		})
		for _, j := range resp.Jobs {
			assert.NotEqual(t, jobB.ID, j.Id, "repo-A runner must not see repo-B job")
			assert.Equal(t, repoA.ID, j.RepoId)
		}
	})
}

func TestActionListAvailableJobs_UpdateOnline(t *testing.T) {
	if !setting.Database.Type.IsSQLite3() {
		t.Skip()
	}

	onApplicationRun(t, func(t *testing.T, u *url.URL) {
		user2 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})

		repo := createListAvailableJobsRepo(t, user2, "repo-list-update-online")

		runner := newMockRunner()
		runner.registerAsRepoRunner(t, user2.Name, repo.Name, "mock-runner", []string{"ubuntu-latest"})

		dbRunner := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRunner{UUID: runner.uuid})
		dbRunner.LastOnline = timeutil.TimeStamp(time.Now().Add(-time.Hour).Unix())
		require.NoError(t, actions_model.UpdateRunner(t.Context(), dbRunner, "last_online"))

		before := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRunner{UUID: runner.uuid}).LastOnline

		runner.listAvailableJobs(t, &runnerv1.ListAvailableJobsRequest{
			Labels:       []string{"ubuntu-latest"},
			Limit:        10,
			UpdateOnline: false,
		})
		afterFalse := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRunner{UUID: runner.uuid}).LastOnline
		assert.Equal(t, before, afterFalse)

		runner.listAvailableJobs(t, &runnerv1.ListAvailableJobsRequest{
			Labels:       []string{"ubuntu-latest"},
			Limit:        10,
			UpdateOnline: true,
		})
		afterTrue := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRunner{UUID: runner.uuid}).LastOnline
		assert.Greater(t, afterTrue, before)
	})
}

func TestActionListAvailableJobs_ThenFetchSingleTask(t *testing.T) {
	if !setting.Database.Type.IsSQLite3() {
		t.Skip()
	}

	onApplicationRun(t, func(t *testing.T, u *url.URL) {
		user2 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})

		repo := createListAvailableJobsRepo(t, user2, "repo-list-then-fetch")

		runner := newMockRunner()
		runner.registerAsRepoRunner(t, user2.Name, repo.Name, "mock-runner", []string{"ubuntu-latest"})

		resp := runner.listAvailableJobs(t, &runnerv1.ListAvailableJobsRequest{
			Labels: []string{"ubuntu-latest"},
			Limit:  10,
		})
		require.Len(t, resp.Jobs, 1)
		handle := resp.Jobs[0].Handle
		require.NotEmpty(t, handle)

		runner.lastTasksVersion = 0
		task := runner.maybeFetchSingleTask(t, &handle)
		require.NotNil(t, task)

		// The listed job is now claimed: its handle is the one we fetched and task.Id is the new task.
		claimed := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRunJob{ID: resp.Jobs[0].Id})
		assert.Equal(t, handle, claimed.Handle)
		assert.Equal(t, task.Id, claimed.TaskID)
		unittest.AssertExistsAndLoadBean(t, &actions_model.ActionTask{ID: task.Id, JobID: claimed.ID})
	})
}
