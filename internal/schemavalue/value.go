// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

// Package schemavalue compares authored JSON literals shared by the OpenAPI and standalone schema comparators.
package schemavalue

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/utils"
)

// Encode retains typed values in report records and their hashes.
func Encode(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	switch n.Kind {
	case yaml.MappingNode:
		fields := make([]string, 0, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			key, _ := json.Marshal(n.Content[i].Value)
			fields = append(fields, string(key)+":"+Encode(n.Content[i+1]))
		}
		slices.Sort(fields)
		return "{" + strings.Join(fields, ",") + "}"
	case yaml.SequenceNode:
		values := make([]string, 0, len(n.Content))
		for _, child := range n.Content {
			values = append(values, Encode(child))
		}
		return "[" + strings.Join(values, ",") + "]"
	}
	switch n.ShortTag() {
	case "!!int", "!!float":
		return n.Value
	case "!!null":
		return "null"
	case "!!bool":
		return strings.ToLower(n.Value)
	}
	quoted, _ := json.Marshal(n.Value)
	return string(quoted)
}

// IDs assigns a common ID to mathematically equal values, preserving unsupported literals by spelling.
func IDs(nodes []*yaml.Node) []int {
	ids := utils.JSONValueIDs(nodes)
	var fallback map[string]int
	for i, id := range ids {
		if id != 0 {
			continue
		}
		// The shared interner bounds arbitrary-precision arithmetic. Keep distinct
		// out-of-range literals distinguishable without expanding their exponents.
		if fallback == nil {
			fallback = make(map[string]int)
		}
		wire := Encode(nodes[i])
		if fallback[wire] == 0 {
			fallback[wire] = -len(fallback) - 1
		}
		ids[i] = fallback[wire]
	}
	return ids
}

// NumericOrder compares two authored numbers exactly and returns the sign of
// b-a. It reports false for a literal beyond the exact-arithmetic limits.
func NumericOrder(a, b string) (int, bool) {
	x, ok1 := utils.ParseBoundedRat(a)
	y, ok2 := utils.ParseBoundedRat(b)
	if !ok1 || !ok2 {
		return 0, false
	}
	return y.Cmp(x), true
}
