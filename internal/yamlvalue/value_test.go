// Copyright 2022-2026 Princess Beef Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package yamlvalue

import (
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/testify/assert"
)

func TestFromNode(t *testing.T) {
	scalar := func(tag, value string) *yaml.Node {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
	}
	mapping := &yaml.Node{Kind: yaml.MappingNode}
	sequence := &yaml.Node{Kind: yaml.SequenceNode}
	alias := &yaml.Node{Kind: yaml.AliasNode}

	for name, tc := range map[string]struct {
		node *yaml.Node
		want any
	}{
		"nil node":    {nil, nil},
		"string":      {scalar("!!str", "ok"), "ok"},
		"int":         {scalar("!!int", "5"), int64(5)},
		"float":       {scalar("!!float", "2.5"), 2.5},
		"bool":        {scalar("!!bool", "true"), true},
		"null":        {scalar("!!null", "null"), nil},
		"bad int":     {scalar("!!int", "x"), "x"},
		"bad float":   {scalar("!!float", "x"), "x"},
		"bad bool":    {scalar("!!bool", "x"), "x"},
		"mapping":     {mapping, mapping},
		"sequence":    {sequence, sequence},
		"other kinds": {alias, alias},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, FromNode(tc.node))
		})
	}
}
