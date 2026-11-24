// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"testing"

	"code.forgejo.org/forgejo/runner/v13/act/jobparser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func assertSingleWorkflowJobOptions(t *testing.T, workflow *jobparser.SingleWorkflow, expected map[string]any) {
	t.Helper()

	id, job := workflow.Job()
	require.NotNil(t, job)

	options, err := ExtractJobOptions(workflow)
	require.NoError(t, err)
	if expected == nil {
		assert.Nil(t, options)
	} else {
		assert.Equal(t, expected, options)
	}

	payload, err := workflow.Marshal()
	require.NoError(t, err)

	var decoded struct {
		Jobs map[string]struct {
			Options map[string]any `yaml:"options,omitempty"`
		} `yaml:"jobs,omitempty"`
	}
	require.NoError(t, yaml.Unmarshal(payload, &decoded))
	require.Len(t, decoded.Jobs, 1)
	decodedJob, ok := decoded.Jobs[id]
	require.True(t, ok)
	if expected == nil {
		assert.Empty(t, decodedJob.Options)
	} else {
		assert.Equal(t, expected, decodedJob.Options)
	}
}

func TestJobParser_JobOptions(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		workflow string
		errorMsg string
		expected []map[string]any
	}{
		{
			name:     "NoOptions",
			workflow: "\njobs:\n  job1:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo OK\n",
			expected: []map[string]any{nil},
		},
		{
			name:     "ScalarAndStringOptions",
			workflow: "\njobs:\n  job1:\n    runs-on: ubuntu-latest\n    options:\n      cpu: 4\n      memory: 8gib\n      gpu: 1\n      gpu-mem: 8gib\n      allow-fail: false\n      ratio: 1.5\n    steps:\n      - run: echo OK\n",
			expected: []map[string]any{
				{
					"cpu":        4,
					"memory":     "8gib",
					"gpu":        1,
					"gpu-mem":    "8gib",
					"allow-fail": false,
					"ratio":      1.5,
				},
			},
		},
		{
			name:     "WorkflowLevelOptionsInherited",
			workflow: "\noptions:\n  cpu: 2\n  memory: 4gib\njobs:\n  job1:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo OK\n",
			expected: []map[string]any{{"cpu": 2, "memory": "4gib"}},
		},
		{
			name:     "JobOptionsOverrideWorkflowLevelOptionsPerKey",
			workflow: "\noptions:\n  cpu: 1\n  memory: 4gib\njobs:\n  job1:\n    runs-on: ubuntu-latest\n    options:\n      cpu: 4\n    steps:\n      - run: echo OK\n",
			expected: []map[string]any{{"cpu": 4, "memory": "4gib"}},
		},
		{
			name:     "EmptyJobOptionsMapInheritsWorkflowLevelOptions",
			workflow: "\noptions:\n  cpu: 2\njobs:\n  job1:\n    runs-on: ubuntu-latest\n    options: {}\n    steps:\n      - run: echo OK\n",
			expected: []map[string]any{{"cpu": 2}},
		},
		{
			name:     "OptionsAreNotAMapping",
			workflow: "\noptions:\n  cpu: 1\njobs:\n  job1:\n    runs-on: ubuntu-latest\n    options: [2]\n    steps:\n      - run: echo OK\n",
			errorMsg: "must be a mapping of scalar values",
		},
		{
			name:     "WorkflowLevelOptionsAreNotAMapping",
			workflow: "\noptions: 8\njobs:\n  job1:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo OK\n",
			errorMsg: "must be a mapping of scalar values",
		},
		{
			name:     "OptionValueMustBeAScalarMappingValue",
			workflow: "\njobs:\n  job1:\n    runs-on: ubuntu-latest\n    options:\n      cpu: {value: 4}\n    steps:\n      - run: echo OK\n",
			errorMsg: "must be a scalar value",
		},
		{
			name:     "OptionValueMustBeAScalarSequenceValue",
			workflow: "\noptions:\n  cpu: [1, 2]\njobs:\n  job1:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo OK\n",
			errorMsg: "must be a scalar value",
		},
		{
			name:     "OptionValueMustNotBeNull",
			workflow: "\njobs:\n  job1:\n    runs-on: ubuntu-latest\n    options:\n      cpu:\n    steps:\n      - run: echo OK\n",
			errorMsg: "must be a scalar value",
		},
		{
			name:     "OptionKeyMustNotBeEmpty",
			workflow: "\njobs:\n  job1:\n    runs-on: ubuntu-latest\n    options:\n      \"\": 1\n    steps:\n      - run: echo OK\n",
			errorMsg: "must not be empty",
		},
		{
			name:     "OptionKeyMustBeAString",
			workflow: "\njobs:\n  job1:\n    runs-on: ubuntu-latest\n    options:\n      1: cpu\n    steps:\n      - run: echo OK\n",
			errorMsg: "must be a mapping of scalar values",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			workflows, err := JobParser([]byte(testCase.workflow), jobparser.WithJobOutputs(map[string]map[string]string{}))
			if testCase.errorMsg != "" {
				require.ErrorContains(t, err, testCase.errorMsg)
				return
			}
			require.NoError(t, err)
			require.Len(t, workflows, len(testCase.expected))
			for i, expected := range testCase.expected {
				assertSingleWorkflowJobOptions(t, workflows[i], expected)
			}
		})
	}
}

func TestJobParser_JobOptionsMatrixJobs(t *testing.T) {
	workflows, err := JobParser([]byte(`
jobs:
  job1:
    runs-on: ubuntu-latest
    options:
      cpu: 4
    strategy:
      matrix:
        version: [1.17, 1.19]
    steps:
      - run: echo OK
`), jobparser.WithJobOutputs(map[string]map[string]string{}))
	require.NoError(t, err)
	require.Len(t, workflows, 2)
	for _, workflow := range workflows {
		assertSingleWorkflowJobOptions(t, workflow, map[string]any{"cpu": 4})
	}
}

func TestJobParser_JobOptionsDuplicateJobNames(t *testing.T) {
	workflows, err := JobParser([]byte(`
jobs:
  job1:
    name: duplicate
    runs-on: ubuntu-latest
    options:
      cpu: 4
    steps:
      - run: echo OK
  job2:
    name: duplicate
    runs-on: ubuntu-latest
    options:
      cpu: 8
    steps:
      - run: echo OK
`), jobparser.WithJobOutputs(map[string]map[string]string{}))
	require.NoError(t, err)
	require.Len(t, workflows, 2)

	id, _ := workflows[0].Job()
	options, err := ExtractJobOptions(workflows[0])
	require.NoError(t, err)
	if id == "job1" {
		assert.Equal(t, map[string]any{"cpu": 4}, options)
	} else {
		assert.Equal(t, map[string]any{"cpu": 8}, options)
	}
}

func TestSetJobOptions(t *testing.T) {
	t.Run("Replaces an existing options entry", func(t *testing.T) {
		workflows, err := JobParser([]byte(`
jobs:
  job1:
    runs-on: ubuntu-latest
    options:
      cpu: 4
    steps:
      - run: echo OK
`), jobparser.WithJobOutputs(map[string]map[string]string{}))
		require.NoError(t, err)

		require.NoError(t, SetJobOptions(workflows[0], map[string]any{"cpu": 2, "memory": "1gib"}))
		assertSingleWorkflowJobOptions(t, workflows[0], map[string]any{"cpu": 2, "memory": "1gib"})
	})

	t.Run("Without a job it is a no-op", func(t *testing.T) {
		workflow := &jobparser.SingleWorkflow{}
		require.NoError(t, SetJobOptions(workflow, map[string]any{"cpu": 2}))
		options, err := ExtractJobOptions(workflow)
		require.NoError(t, err)
		assert.Nil(t, options)
	})
}

func TestExtractJobOptionsInvalid(t *testing.T) {
	workflow, err := JobParser([]byte("\njobs:\n  job1:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo OK\n"), jobparser.WithJobOutputs(map[string]map[string]string{}))
	require.NoError(t, err)

	require.Error(t, SetJobOptions(workflow[0], map[string]any{"cpu": map[string]any{"value": 4}}))
	options, err := ExtractJobOptions(workflow[0])
	require.NoError(t, err)
	assert.Nil(t, options)
}
