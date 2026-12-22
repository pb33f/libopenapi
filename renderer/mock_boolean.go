// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package renderer

import (
	"slices"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/high/base"
)

// renderMockBooleanValue renders true, unless the enum or the first usable example says otherwise. Values that a boolean
// schema can't hold, such as the string "false", are skipped.
func (wr *SchemaRenderer) renderMockBooleanValue(schema *base.Schema) any {
	if schema == nil {
		return nil
	}
	nullable := slices.Contains(schema.Type, "null") || (schema.Nullable != nil && *schema.Nullable)
	usable := func(nodes []*yaml.Node) []any {
		var values []any
		for _, node := range nodes {
			var value any
			if node == nil || node.Decode(&value) != nil {
				continue
			}
			if _, ok := value.(bool); ok || (value == nil && nullable) {
				values = append(values, value)
			}
		}
		return values
	}
	if allowed := usable(schema.Enum); len(allowed) > 0 {
		for _, preferred := range []any{true, false} {
			if slices.Contains(allowed, preferred) {
				return preferred
			}
		}
		return nil
	}
	if examples := usable(schema.Examples); len(examples) > 0 {
		return examples[0]
	}
	return true
}
