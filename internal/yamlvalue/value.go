// Copyright 2022-2026 Princess Beef Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

// Package yamlvalue converts YAML nodes to Go values.
package yamlvalue

import (
	"strconv"

	"github.com/pb33f/go-yaml"
)

// FromNode converts a scalar node to its Go value. Other nodes are returned as they are.
func FromNode(node *yaml.Node) any {
	if node == nil {
		return nil
	}
	switch node.Kind {
	case yaml.ScalarNode:
		switch node.Tag {
		case "!!int":
			if v, err := strconv.ParseInt(node.Value, 10, 64); err == nil {
				return v
			}
		case "!!float":
			if v, err := strconv.ParseFloat(node.Value, 64); err == nil {
				return v
			}
		case "!!bool":
			if v, err := strconv.ParseBool(node.Value); err == nil {
				return v
			}
		case "!!null":
			return nil
		}
		return node.Value
	case yaml.MappingNode:
		return node
	case yaml.SequenceNode:
		return node
	default:
		return node
	}
}
