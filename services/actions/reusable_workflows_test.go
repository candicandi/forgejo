// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forgejo.org/models/db"
	repo_model "forgejo.org/models/repo"
	"forgejo.org/models/unittest"
	"forgejo.org/modules/git"
	"forgejo.org/modules/setting"

	"code.forgejo.org/forgejo/runner/v13/act/jobparser"
	"code.forgejo.org/forgejo/runner/v13/act/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

const testWorkflow string = `on:
  workflow_call:
    inputs:
      example-string-required:
        required: true
        type: string

name: test
jobs:
  job1:
    name: "job1 (local)"
    runs-on: ubuntu-slim
    steps:
      - name: Echo inputs
        run: |
          echo example-string-required="${{ inputs.example-string-required }}"

`

func TestExpandForJob(t *testing.T) {
	job := jobparser.Job{}

	err := yaml.Unmarshal([]byte("{ name: job1 }"), &job)
	require.NoError(t, err)
	assert.True(t, expandForJob(&job))

	err = yaml.Unmarshal([]byte("{ name: job1, runs-on: ubuntu-latest }"), &job)
	require.NoError(t, err)
	assert.False(t, expandForJob(&job))

	err = yaml.Unmarshal([]byte("{ name: job1, runs-on: [x64, ubuntu-latest] }"), &job)
	require.NoError(t, err)
	assert.False(t, expandForJob(&job))
}

func TestExpandLocalReusableWorkflows(t *testing.T) {
	gitRepo, err := git.OpenRepository(git.DefaultContext, "./TestExpandLocalReusableWorkflows")
	require.NoError(t, err)
	defer gitRepo.Close()

	commit, err := gitRepo.GetCommit("0a621162c63e842226816407805f3ca4dfc4c8bc")
	require.NoError(t, err)

	fetcher := expandLocalReusableWorkflows(commit)
	require.NotNil(t, fetcher)

	t.Run("successful fetch", func(t *testing.T) {
		content, err := fetcher(&jobparser.Job{}, "./.forgejo/workflows/reusable-1.yml")
		require.NoError(t, err)
		assert.Equal(t, testWorkflow, string(content))
	})

	// modules/git/blob.go has a specific optimized codepath for reading files <4096 bytes, where all data is buffered
	// into memory immediately.  In that case, the reader doesn't need to be closed since it's a `NopCloser`, but in all
	// other cases it does.  This test verifies that >4k files can be read without errors.
	t.Run("successful fetch > 4k", func(t *testing.T) {
		content, err := fetcher(&jobparser.Job{}, "./.forgejo/workflows/reusable-more-than-4k.yml")
		require.NoError(t, err)
		assert.Greater(t, len(content), 4096)
	})

	t.Run("file not exist", func(t *testing.T) {
		_, err = fetcher(&jobparser.Job{}, "./forgejo/workflows/reusable-2.yml")
		require.ErrorContains(t, err, "expanding reusable workflow failed to access path ./forgejo/workflows/reusable-2.yml: object does not exist")
	})

	t.Run("do not expand due to runs-on", func(t *testing.T) {
		jobWithRunsOn := jobparser.Job{}
		err = yaml.Unmarshal([]byte("{ name: job1, runs-on: ubuntu-latest }"), &jobWithRunsOn)
		require.NoError(t, err)
		assert.False(t, expandForJob(&jobWithRunsOn))
		_, err = fetcher(&jobWithRunsOn, "./.forgejo/workflows/reusable-1.yml")
		require.ErrorIs(t, jobparser.ErrUnsupportedReusableWorkflowFetch, err)
	})
}

func replaceTestRepo(t *testing.T, owner, repo, replacement string) {
	t.Helper()

	// Copy the repository into the target path that `gitrepo.OpenRepository` will look for it.
	repoPath := filepath.Join(setting.RepoRootPath, strings.ToLower(owner), strings.ToLower(repo)+".git")
	err := os.RemoveAll(repoPath) // there's a default repo copied here by the fixture setup that we want to replace
	require.NoError(t, err)
	err = os.CopyFS(repoPath, os.DirFS(replacement))
	require.NoError(t, err)
}

func TestLazyRepoExpandLocalReusableWorkflows(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	// Shouldn't need valid content if we never call the lazy evaluator
	lazy1, cleanup := lazyRepoExpandLocalReusableWorkflow(t.Context(), -123456, "this is not a valid commit SHA")
	assert.NotNil(t, lazy1)
	assert.NotNil(t, cleanup)
	cleanup()

	replaceTestRepo(t, "user2", "repo1", "./TestExpandLocalReusableWorkflows")

	lazy2, cleanup := lazyRepoExpandLocalReusableWorkflow(t.Context(), 1, "e3868ecb4f8b483fc0bdd422561bf0062a7df907")
	assert.NotNil(t, lazy2)
	assert.NotNil(t, cleanup)
	content, err := lazy2(&jobparser.Job{}, "./.forgejo/workflows/reusable-1.yml")
	require.NoError(t, err)
	assert.Equal(t, testWorkflow, string(content))
	cleanup()
}

func setExpose(org, repoName string, val bool) error {
	ctx := db.DefaultContext
	repo, err := repo_model.GetRepositoryByOwnerAndName(ctx, org, repoName)
	if err != nil {
		return err
	}
	repo.IsExposeWorkflowsEnabled = val
	_, err = db.GetEngine(ctx).ID(repo.ID).Cols("is_expose_workflows_enabled").Update(repo)
	return err
}

func TestExpandInstanceReusableWorkflows(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	tests := []struct {
		name          string
		ref           *model.NonLocalReusableWorkflowReference
		errIs         error
		errorContains string
		repo          string
		hasRunsOn     bool
		hasExpose     bool
		thisRepoID    int64
	}{
		// basic prerequisites: expandable, owner and repo exist
		{
			name:      "hasRunsOn",
			hasRunsOn: true,
			ref:       &model.NonLocalReusableWorkflowReference{},
			errIs:     jobparser.ErrUnsupportedReusableWorkflowFetch,
		},
		{
			name: "non-existent owner",
			ref: &model.NonLocalReusableWorkflowReference{
				Org: "owner-does-not-exist",
			},
			errorContains: "owner-does-not-exist: user does not exist",
		},
		{
			name: "non-existent repo",
			ref: &model.NonLocalReusableWorkflowReference{
				Org:  "user2",
				Repo: "repo10000",
			},
			errorContains: "repo10000: repo does not exist",
		},
		// fully public repos should work...
		{
			name: "exposing public/public from same/public",
			ref: &model.NonLocalReusableWorkflowReference{
				Org:         "user2", // public
				Repo:        "repo1", // public
				GitPlatform: "forgejo",
				Filename:    "reusable-1.yml",
				Ref:         "main",
			},
			hasExpose:  true,
			thisRepoID: 33, // same/public
			repo:       "./TestExpandLocalReusableWorkflows",
		},
		// ... even as different private/private user/repo when not exposing
		{
			name: "non-exposing public/public from private/private",
			ref: &model.NonLocalReusableWorkflowReference{
				Org:         "user2", // public
				Repo:        "repo1", // public
				GitPlatform: "forgejo",
				Filename:    "reusable-1.yml",
				Ref:         "main",
			},
			// shouldn't matter as user2/repo1 is public/public
			hasExpose:  false,
			thisRepoID: 41, // private/private
			repo:       "./TestExpandLocalReusableWorkflows",
		},
		// cases where repo isn't fully public, part 1: different owner
		{
			name: "exposing public/private from public/private",
			ref: &model.NonLocalReusableWorkflowReference{
				Org:  "org3",  // public
				Repo: "repo3", // private
			},
			hasExpose:     true,
			thisRepoID:    2, // public/private
			errorContains: "repo3: repo does not exist",
		},
		{
			name: "exposing limited/public from public/public",
			ref: &model.NonLocalReusableWorkflowReference{
				Org:  "limited_org",
				Repo: "public_repo_on_limited_org",
			},
			hasExpose:     true,
			errorContains: "limited_org: user does not exist",
		},
		{
			name: "exposing private/public from public/public",
			ref: &model.NonLocalReusableWorkflowReference{
				Org:  "privated_org",
				Repo: "public_repo_on_private_org",
			},
			hasExpose:     true,
			errorContains: "privated_org: user does not exist",
		},
		// cases where repo isn't fully public, part 2: relative visibility
		// cases where repo isn't fully public, part 2.1: public owner
		{
			name: "exposing public/private from same/public",
			ref: &model.NonLocalReusableWorkflowReference{
				Org:  "user2", // public
				Repo: "repo2", // private
			},
			// should still fail as the repo is public and this should never work, as
			// it leaks info from the private repo
			hasExpose:     true,
			errorContains: "repo2: repo does not exist",
		},
		{
			name: "exposing public/private from same/private",
			ref: &model.NonLocalReusableWorkflowReference{
				Org:         "org3",  // public
				Repo:        "repo3", // private
				GitPlatform: "forgejo",
				Filename:    "reusable-1.yml",
				Ref:         "main",
			},
			hasExpose:  true,
			thisRepoID: 5, // same/private
			repo:       "./TestExpandLocalReusableWorkflows",
		},
		// cases where repo isn't fully public, part 2.2: private/limited owner
		{
			name: "exposing private/private from same/private",
			ref: &model.NonLocalReusableWorkflowReference{
				Org:         "privated_org",
				Repo:        "private_repo_on_private_org",
				GitPlatform: "forgejo",
				Filename:    "reusable-1.yml",
				Ref:         "main",
			},
			hasExpose:  true,
			thisRepoID: 69, // same/private
			repo:       "./TestExpandLocalReusableWorkflows",
		},
		{
			name: "exposing limited/private from same/public",
			ref: &model.NonLocalReusableWorkflowReference{
				Org:         "limited_org",
				Repo:        "private_repo_on_limited_org",
				GitPlatform: "forgejo",
				Filename:    "reusable-1.yml",
				Ref:         "main",
			},
			hasExpose:     true,
			thisRepoID:    38, // same/public
			errorContains: "private_repo_on_limited_org: repo does not exist",
		},
		{
			name: "exposing limited/public from same/private",
			ref: &model.NonLocalReusableWorkflowReference{
				Org:         "limited_org",
				Repo:        "public_repo_on_limited_org",
				GitPlatform: "forgejo",
				Filename:    "reusable-1.yml",
				Ref:         "main",
			},
			hasExpose:  true,
			thisRepoID: 39, // same/private
			repo:       "./TestExpandLocalReusableWorkflows",
		},
		{
			name: "exposing private/public from same/public",
			ref: &model.NonLocalReusableWorkflowReference{
				Org:         "privated_org",
				Repo:        "public_repo_on_private_org",
				GitPlatform: "forgejo",
				Filename:    "reusable-1.yml",
				Ref:         "main",
			},
			hasExpose:  true,
			thisRepoID: 67, // same/public
			repo:       "./TestExpandLocalReusableWorkflows",
		},
		// cases where repo isn't fully public, part 3: not exposing
		{
			name: "non-exposing limited/public from same/private",
			ref: &model.NonLocalReusableWorkflowReference{
				Org:  "limited_org",
				Repo: "public_repo_on_limited_org",
			},
			hasExpose:     false,
			thisRepoID:    39, // same/private
			errorContains: "public_repo_on_limited_org: repo does not exist",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.thisRepoID == 0 {
				tt.thisRepoID = 1
			}
			if tt.repo != "" {
				replaceTestRepo(t, tt.ref.Org, tt.ref.Repo, tt.repo)
			}
			if tt.hasExpose {
				require.NoError(t, setExpose(tt.ref.Org, tt.ref.Repo, tt.hasExpose))
			}

			job := jobparser.Job{}
			if tt.hasRunsOn {
				err := yaml.Unmarshal([]byte("{ name: job1, runs-on: ubuntu-latest }"), &job)
				require.NoError(t, err)
			}
			fetcher := expandInstanceReusableWorkflows(t.Context(), tt.thisRepoID)
			content, err := fetcher(&job, tt.ref)
			if tt.hasExpose {
				require.NoError(t, setExpose(tt.ref.Org, tt.ref.Repo, false))
			}
			if tt.errIs != nil {
				require.ErrorIs(t, err, tt.errIs)
			} else if tt.errorContains != "" {
				require.ErrorContains(t, err, tt.errorContains)
			} else {
				require.NoError(t, err)
				assert.Equal(t, testWorkflow, string(content))
			}
		})
	}
}
