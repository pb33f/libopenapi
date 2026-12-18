// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pb33f/go-yaml"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/internal/schemavalue"
	"github.com/pb33f/libopenapi/utils"
)

// A changed enum member is a concrete witness. Follow only applicators on
// that same value. An enclosing union on a different object needs its own proof.
func memberUnion(path []useEdge) *yaml.Node {
	var scope *yaml.Node
	nested := false
	for _, e := range path {
		if e.object != schemaObject {
			break
		}
		if e.parent.unsafeScope || e.parent.nestedResource || e.parent.checksEvaluation {
			return nil
		}
		switch e.key {
		case v3.AnyOfLabel, v3.OneOfLabel:
			if nested {
				return nil
			}
			scope = e.parent.node
		case v3.RefLabel, v3.AllOfLabel:
			if scope != nil && !nested && (e.key != v3.RefLabel || len(e.parent.node.Content) > 2) {
				scope = e.parent.node
			}
		case v3.PropertiesLabel, v3.ItemsLabel, v3.AdditionalPropertiesLabel, v3.PrefixItemsLabel:
			nested = true
		default:
			return nil
		}
	}
	return scope
}

type enumMember struct {
	value, declaration *yaml.Node
	masks              enumMasks
}

func changedMember(ch *Change, before, after *yaml.Node, left, right enumMasks) enumMember {
	object, decl, cache := ch.OriginalObject, before, left
	if ch.ChangeType == PropertyAdded {
		object, decl, cache = ch.NewObject, after, right
	}
	if get, ok := object.(func() *yaml.Node); ok {
		return enumMember{utils.NodeAlias(get()), decl, cache}
	}
	return enumMember{}
}

func (m enumMember) effect(a, b useSite) (string, bool) {
	// A cached owner walk starts one instance above the property.
	// Project the witness through that field in *every* branch, including
	// the rival. A scalar alone would fail both object type checks.
	var field string
	if a.scope == nil || b.scope == nil {
		if a.scope != b.scope {
			return unknownEffect, false
		}
		v := a.graph.vertices[m.declaration]
		if v == nil {
			v = b.graph.vertices[m.declaration]
		}
		if v == nil || len(v.edges) != 1 || v.edges[0].key != v3.PropertiesLabel || v.edges[0].name == "" {
			return unknownEffect, false
		}
		field = v.edges[0].name
	}
	left := memberCheck{enumMember: m, graph: a.graph, field: field}
	was, ok := left.accepts(a.union)
	if !ok {
		return unknownEffect, false
	}
	right := memberCheck{enumMember: m, graph: b.graph, field: field}
	now, ok := right.accepts(b.union)
	if !ok {
		return unknownEffect, false
	}
	return booleanEffect(!was, !now), true
}

type membership struct{ accepts, known bool }

type memberCheck struct {
	enumMember
	field string
	graph *contractIndex
	seen  map[*yaml.Node]membership
}

// memoize shared targets only for this literal and this document.
// The initial unknown entry stops a cycle before a result is available.
func (c *memberCheck) target(n *yaml.Node) (bool, bool) {
	if result, ok := c.seen[n]; ok {
		return result.accepts, result.known
	}
	if c.seen == nil {
		c.seen = make(map[*yaml.Node]membership)
	}
	c.seen[n] = membership{}
	accepted, known := c.accepts(n)
	c.seen[n] = membership{accepted, known}
	return accepted, known
}

// count matches instead of inferring the effect from a single branch.
func (c *memberCheck) accepts(n *yaml.Node) (bool, bool) {
	if n == nil {
		return false, false
	}
	if n.Kind == yaml.AliasNode {
		return c.target(n.Alias)
	}
	if n.Kind != yaml.MappingNode {
		return strings.EqualFold(n.Value, "true"), utils.IsNodeBoolValue(n)
	}
	for key, v := range keywordFields(n) {
		v = utils.NodeAlias(v)
		switch key {
		case v3.RefLabel:
			if c.graph.nullable && len(n.Content) > 2 {
				return false, false
			}
			if accepted, ok := c.target(c.graph.targets[v]); !accepted || !ok {
				return accepted, ok
			}
		case v3.OneOfLabel, v3.AnyOfLabel, v3.AllOfLabel:
			if v.Kind != yaml.SequenceNode || len(v.Content) == 0 {
				return false, false
			}
			count := 0
			for _, branch := range v.Content {
				accepted, ok := c.accepts(branch)
				if !ok {
					return false, false
				}
				if accepted {
					count++
				}
			}
			if count == 0 || key == v3.OneOfLabel && count != 1 || key == v3.AllOfLabel && count != len(v.Content) {
				return false, true
			}
		case "description", "title", "example", "examples", "deprecated", "default", "nullable":
		case v3.ReadOnlyLabel, v3.WriteOnlyLabel:
			if !strings.EqualFold(v.Value, "false") {
				return false, false
			}
		default:
			if strings.HasPrefix(key, "x-") {
				continue
			}
			if c.field != "" {
				if accepted, ok := c.objectField(n, key, v); !accepted || !ok {
					return accepted, ok
				}
				continue
			}
			if accepted, ok := c.matches(c.graph, n, key, v); !accepted || !ok {
				return accepted, ok
			}
		}
	}
	return true, true
}

// objectField proves the effect for an object whose only constrained
// key is the changed field. Other assertions can distinguish objects
// containing the same member, so they require the ordinary overlap proof.
func (c *memberCheck) objectField(n *yaml.Node, key string, v *yaml.Node) (bool, bool) {
	switch key {
	case v3.TypeLabel:
		types, ok := c.graph.types(n)
		return types&objectType != 0, ok
	case v3.PropertiesLabel:
		if v.Kind != yaml.MappingNode || len(v.Content) != 2 || v.Content[0].Value != c.field {
			return false, false
		}
		child := memberCheck{enumMember: c.enumMember, graph: c.graph}
		return child.accepts(v.Content[1])
	case v3.RequiredLabel:
		if v.Kind == yaml.SequenceNode && len(v.Content) == 1 && v.Content[0].Value == c.field {
			return true, true
		}
	}
	return false, false
}

// matches tests one assertion. An unknown assertion cannot establish
// membership, but an independent conjunct may still prove exclusion.
func (m enumMember) matches(g *contractIndex, n *yaml.Node, key string, v *yaml.Node) (bool, bool) {
	switch key {
	case v3.TypeLabel:
		types, ok := g.types(n)
		return types&literalType(m.value) != 0, ok
	case v3.EnumLabel:
		if v.Kind != yaml.SequenceNode {
			return false, false
		}
		return n == m.declaration || m.masks.contains(m.declaration, v, m.value, v.Content), true
	case v3.ConstLabel:
		if g.nullable {
			return false, false
		}
		return m.masks.contains(m.declaration, v, m.value, []*yaml.Node{v}), true
	case v3.MinLengthLabel, v3.MaxLengthLabel:
		if m.value.ShortTag() != "!!str" || utils.IsNodeFloatValue(m.value) {
			return true, true
		}
		limit, err := strconv.Atoi(v.Value)
		length := utf8.RuneCountInString(m.value.Value)
		return key == v3.MinLengthLabel && length >= limit || key == v3.MaxLengthLabel && length <= limit, err == nil && limit >= 0
	case v3.MinimumLabel, v3.MaximumLabel, v3.ExclusiveMinimumLabel, v3.ExclusiveMaximumLabel:
		if !utils.IsNodeNumberValue(m.value) || g.nullable && (key == v3.ExclusiveMinimumLabel || key == v3.ExclusiveMaximumLabel) {
			return true, true
		}
		order, ok := schemavalue.NumericOrder(v.Value, m.value.Value)
		if order == 0 {
			return !boundExclusive(n, key, g.nullable), ok
		}
		lower := key == v3.MinimumLabel || key == v3.ExclusiveMinimumLabel
		return (order > 0) == lower, ok
	default:
		return false, false
	}
}
