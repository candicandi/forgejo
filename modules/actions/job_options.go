// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"code.forgejo.org/forgejo/runner/v13/act/jobparser"
	"forgejo.org/modules/util"
	"go.yaml.in/yaml/v3"
)

func findMappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func validateScalarOptions(options map[string]any) error {
	for key, value := range options {
		if key == "" {
			return util.NewInvalidArgumentErrorf("an `options` key must not be empty")
		}
		switch value.(type) {
		case string, bool, int, int64, uint64, float64:
		default:
			return util.NewInvalidArgumentErrorf("the value of the `options.%s` entry must be a scalar value", key)
		}
	}
	return nil
}

func scalarOptionsFromNode(name string, node *yaml.Node) (map[string]any, error) {
	if node.Tag == "!!null" {
		return nil, nil //nolint:nilnil
	}
	if node.Kind != yaml.MappingNode {
		return nil, util.NewInvalidArgumentErrorf("%s must be a mapping of scalar values", name)
	}
	options := make(map[string]any, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if key.Kind != yaml.ScalarNode || key.Tag != "!!str" {
			return nil, util.NewInvalidArgumentErrorf("%s must be a mapping of scalar values", name)
		}
		if key.Value == "" {
			return nil, util.NewInvalidArgumentErrorf("an `options` key must not be empty in %s", name)
		}
		isScalar := value.Kind == yaml.ScalarNode && (value.Tag == "!!str" || value.Tag == "!!int" || value.Tag == "!!float" || value.Tag == "!!bool")
		if !isScalar {
			return nil, util.NewInvalidArgumentErrorf("the option `%s` in %s must be a scalar value", key.Value, name)
		}
		var decoded any
		if err := value.Decode(&decoded); err != nil {
			return nil, util.NewInvalidArgumentErrorf("%s must be a mapping of scalar values: %v", name, err)
		}
		options[key.Value] = decoded
	}
	if len(options) == 0 {
		return nil, nil
	}
	return options, nil
}

func workflowJobOptions(content []byte) (map[string]map[string]any, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(content, &document); err != nil {
		return nil, util.NewInvalidArgumentErrorf("the workflow YAML is not valid: %v", err)
	}
	if document.Kind != yaml.DocumentNode || len(document.Content) != 1 {
		return nil, nil //nolint:nilnil
	}
	root := document.Content[0]

	workflowOptions := map[string]any{}
	if node := findMappingValue(root, "options"); node != nil {
		var err error
		workflowOptions, err = scalarOptionsFromNode("the workflow-level `options`", node)
		if err != nil {
			return nil, err
		}
	}

	options := map[string]map[string]any{}
	jobs := findMappingValue(root, "jobs")
	if jobs == nil || jobs.Kind != yaml.MappingNode {
		return options, nil
	}
	for i := 0; i+1 < len(jobs.Content); i += 2 {
		jobID := jobs.Content[i].Value
		jobOptions := map[string]any{}
		if node := findMappingValue(jobs.Content[i+1], "options"); node != nil {
			var err error
			jobOptions, err = scalarOptionsFromNode(fmt.Sprintf("job %q `options`", jobID), node)
			if err != nil {
				return nil, err
			}
		}
		merged := maps.Clone(workflowOptions)
		if merged == nil {
			merged = map[string]any{}
		}
		maps.Copy(merged, jobOptions)
		if len(merged) > 0 {
			options[jobID] = merged
		}
	}
	return options, nil
}

func optionsNode(options map[string]any) (*yaml.Node, error) {
	if err := validateScalarOptions(options); err != nil {
		return nil, err
	}
	keys := slices.Sorted(maps.Keys(options))

	node := &yaml.Node{
		Kind:  yaml.MappingNode,
		Tag:   "!!map",
		Value: "",
	}
	for _, key := range keys {
		node.Content = append(node.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
			scalarValueNode(options[key]),
		)
	}
	return node, nil
}

func scalarValueNode(value any) *yaml.Node {
	node := &yaml.Node{Kind: yaml.ScalarNode, Style: 0}
	switch v := value.(type) {
	case bool:
		node.Tag, node.Value = "!!bool", strconv.FormatBool(v)
	case int:
		node.Tag, node.Value = "!!int", strconv.Itoa(v)
	case int64:
		node.Tag, node.Value = "!!int", strconv.FormatInt(v, 10)
	case uint64:
		node.Tag, node.Value = "!!int", strconv.FormatUint(v, 10)
	case float64:
		node.Tag, node.Value = "!!float", strconv.FormatFloat(v, 'g', -1, 64)
	case string:
		node.Tag, node.Value = "!!str", v
	default:
		node.Tag, node.Value = "!!str", fmt.Sprintf("%v", v)
	}
	return node
}

func replaceMappingValue(node *yaml.Node, key string, value *yaml.Node) {
	if node == nil || node.Kind != yaml.MappingNode {
		return
	}
	content := make([]*yaml.Node, 0, len(node.Content)+2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			continue
		}
		content = append(content, node.Content[i], node.Content[i+1])
	}
	node.Content = append(content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

func jobMappingNode(workflow *jobparser.SingleWorkflow) *yaml.Node {
	if workflow == nil {
		return nil
	}
	_, job := workflow.Job()
	if job == nil || len(workflow.RawJobs.Content) < 2 {
		return nil
	}
	return workflow.RawJobs.Content[1]
}

// ExtractJobOptions returns the `options` map of the job in the given single-job workflow, or nil if it is not set.
func ExtractJobOptions(workflow *jobparser.SingleWorkflow) (map[string]any, error) {
	jobNode := jobMappingNode(workflow)
	node := findMappingValue(jobNode, "options")
	if node == nil {
		return nil, nil //nolint:nilnil
	}
	return scalarOptionsFromNode("the job `options`", node)
}

// SetJobOptions attaches the `options` map to the job of the given single-job workflow, replacing any existing one.
func SetJobOptions(workflow *jobparser.SingleWorkflow, options map[string]any) error {
	jobNode := jobMappingNode(workflow)
	if jobNode == nil || len(options) == 0 && findMappingValue(jobNode, "options") == nil {
		return nil
	}
	node, err := optionsNode(options)
	if err != nil {
		return err
	}
	replaceMappingValue(jobNode, "options", node)
	return nil
}
