// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

// Package schemavalue compares authored JSON literals shared by the OpenAPI and standalone schema comparators.
package schemavalue

import (
	"encoding/json"
	"math/big"
	"slices"
	"strings"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/utils"
)

// Encode retains typed values in report records and their hashes.
func Encode(n *yaml.Node) string {
	var e encoder
	return e.encode(n)
}

// Bound only alias expansion. Ordinary JSON trees do not need a visited map.
type encoder struct {
	active   map[*yaml.Node]bool
	expanded int
	identity bool
}

func (e *encoder) encode(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	if len(e.active) > 0 {
		e.expanded++
		if e.expanded > 65536 {
			return ""
		}
	}
	switch n.Kind {
	case yaml.AliasNode:
		if e.active[n] || len(e.active) >= 128 {
			return ""
		}
		if e.active == nil {
			e.active = make(map[*yaml.Node]bool)
		}
		e.active[n] = true
		result := e.encode(n.Alias)
		delete(e.active, n)
		return result
	case yaml.MappingNode:
		if len(n.Content)%2 != 0 {
			return ""
		}
		fields := make([]string, 0, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			name := utils.NodeAlias(n.Content[i])
			if name == nil || name.Kind != yaml.ScalarNode {
				return ""
			}
			key, _ := json.Marshal(name.Value)
			value := e.encode(n.Content[i+1])
			if value == "" {
				return ""
			}
			fields = append(fields, string(key)+":"+value)
		}
		slices.Sort(fields)
		return "{" + strings.Join(fields, ",") + "}"
	case yaml.SequenceNode:
		values := make([]string, 0, len(n.Content))
		for _, child := range n.Content {
			v := e.encode(child)
			if v == "" {
				return ""
			}
			values = append(values, v)
		}
		return "[" + strings.Join(values, ",") + "]"
	}
	switch n.ShortTag() {
	case "!!str":
		if utils.IsNodeFloatValue(n) {
			return n.Value
		}
	case "!!int", "!!float":
		// Keep JSON tokens exact, including exponents outside float64.
		if json.Valid([]byte(n.Value)) {
			return n.Value
		}
		if n.ShortTag() == "!!int" {
			if len(n.Value) <= 1024 {
				if x, ok := new(big.Int).SetString(n.Value, 0); ok {
					return x.String()
				}
			}
		} else if x, ok := utils.ParseBoundedRat(n.Value); ok {
			if digits, exact := x.FloatPrec(); exact {
				return x.FloatString(digits)
			}
		}
		if !e.identity {
			return ""
		}
	case "!!null":
		return "null"
	case "!!bool":
		return strings.ToLower(n.Value)
	}
	quoted, _ := json.Marshal(n.Value)
	if e.identity && n.Kind == yaml.ScalarNode && n.ShortTag() != "!!str" {
		// quote both parts so arbitrary tag text cannot imitate a sibling.
		tag, _ := json.Marshal(n.ShortTag())
		return string(tag) + ":" + string(quoted)
	}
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
		e := encoder{identity: true}
		wire := e.encode(nodes[i])
		if wire == "" {
			// Incomplete values cannot establish equality.
			ids[i] = -len(nodes) - i - 1
			continue
		}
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
