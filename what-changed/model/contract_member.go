// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low/base"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/internal/schemavalue"
	"github.com/pb33f/libopenapi/utils"
)

// a changed enum member is a concrete witness. Follow only applicators on
// that same value. An enclosing union on a different object needs its own proof.
func (g *contractIndex) memberUnion(path []useEdge) (*yaml.Node, bool) {
	var scope *yaml.Node
	nested, enclosing := false, false
	for _, e := range path {
		if e.object != schemaObject {
			break
		}
		if e.parent.unsafeScope || e.parent.nestedResource || e.parent.checksEvaluation {
			return nil, false
		}
		switch e.key {
		case v3.AnyOfLabel, v3.OneOfLabel:
			if nested {
				return nil, false
			}
			scope = e.parent.node
		case v3.RefLabel, v3.AllOfLabel:
			if scope != nil && (e.key != v3.RefLabel || len(e.parent.node.Content) > 2) {
				if nested {
					// an annotated reference or singleton allOf adds no assertion.
					if !simpleShape(e.parent.node, e.key, "examples", "default", "$comment") ||
						e.key == v3.AllOfLabel && len(usageField(e.parent.node, e.key).Content) != 1 {
						enclosing = true
					}
				} else {
					scope = e.parent.node
				}
			}
		case v3.PropertiesLabel, v3.PatternPropertiesLabel, v3.ItemsLabel, v3.AdditionalPropertiesLabel, v3.PrefixItemsLabel:
			// a scalar witness cannot establish that its enclosing object
			// or array also passes another constraint on that field.
			if scope == nil {
				return nil, false
			}
			for key := range keywordFields(e.parent.node) {
				switch key {
				case v3.TypeLabel:
					want := objectType
					if e.key == v3.PrefixItemsLabel || e.key == v3.ItemsLabel {
						want = arrayType
					}
					types, ok := g.types(e.parent.node)
					enclosing = enclosing || !ok || types&want == 0
				case v3.RefLabel, v3.DynamicRefLabel, v3.AllOfLabel, v3.AnyOfLabel, v3.OneOfLabel,
					v3.NotLabel, v3.IfLabel, v3.PatternPropertiesLabel, v3.DependentSchemasLabel,
					v3.ContainsLabel, v3.ConstLabel, v3.EnumLabel:
					if key != v3.PatternPropertiesLabel || e.key != key || len(usageField(e.parent.node, key).Content) != 2 {
						enclosing = true
					}
				}
			}
			nested = true
		default:
			return nil, false
		}
	}
	return scope, enclosing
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
	// project the field into every branch when starting at its cached
	// owner. A scalar alone would fail both object type checks.
	var field string
	var owner *yaml.Node
	if a.scope == nil || b.scope == nil {
		if a.scope != b.scope {
			return unknownEffect, false
		}
		// projecting a field onto the rivals requires the same enclosing
		// applicator in both documents.
		if (usageField(a.union, v3.AnyOfLabel) != nil) != (usageField(b.union, v3.AnyOfLabel) != nil) ||
			(usageField(a.union, v3.OneOfLabel) != nil) != (usageField(b.union, v3.OneOfLabel) != nil) {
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
		owner = v.edges[0].parent.node
	}
	left := memberCheck{enumMember: m, graph: a.graph, field: field, owner: owner}
	was, ok := left.accepts(a.union)
	if !ok {
		return unknownEffect, false
	}
	right := memberCheck{enumMember: m, graph: b.graph, field: field, owner: owner}
	now, ok := right.accepts(b.union)
	if !ok {
		return unknownEffect, false
	}
	if left.partial || right.partial {
		// an optional sibling permits both a match and a non-match on
		// the rival. Under oneOf these flip in opposite directions.
		if branches := usageField(a.union, v3.OneOfLabel); branches != nil {
			if was != now {
				return booleanEffect(!was, !now), true
			}
			if left.partial && right.partial {
				return replaced, true
			}
		}
		if usageField(a.union, v3.AnyOfLabel) != nil && was && now && left.partial != right.partial {
			return constraintEffect(a.graph.vertices[m.declaration] != nil), true
		}
		return unknownEffect, false
	}
	return booleanEffect(!was, !now), true
}

// replacing a type can exclude a literal even when removing the last
// enum restriction would normally widen the domain (and vice versa).
func (m enumMember) typeExcludes(old, next *base.Schema, a, b useSite) bool {
	if m.value == nil {
		return false
	}
	x, ok := a.graph.types(old.RootNode)
	y, valid := b.graph.types(next.RootNode)
	if m.declaration == next.RootNode {
		x, y = y, x
	}
	return ok && valid && (x&^y)&literalType(m.value) != 0
}

// unionEffect checks a changed literal or a pair of opposing type witnesses,
// leaving the ordinary branch guard in place when the result is unknown.
func (checks *schemaChecks) unionEffect(property string, old, next *base.Schema, a, b useSite) (string, bool) {
	switch property {
	case v3.EnumLabel:
		m := checks.member
		if m.value != nil && (len(old.Enum.Value) != 0 && len(next.Enum.Value) != 0 || m.typeExcludes(old, next, a, b)) {
			return m.effect(a, b)
		}
	case v3.TypeLabel:
		// a cached object scope would need a complete object witness.
		if a.scope == nil || b.scope == nil {
			return unknownEffect, false
		}
		x, ok := a.graph.types(old.RootNode)
		y, valid := b.graph.types(next.RootNode)
		if ok && valid && x&^y != 0 && y&^x != 0 &&
			losesTypeValue(a, b, old.RootNode, x&^y, checks.oldMasks) &&
			losesTypeValue(b, a, next.RootNode, y&^x, checks.nextMasks) {
			return replaced, true
		}
	}
	return unknownEffect, false
}

// a type replacement needs evidence in both directions. Check a value
// of the changed branch that the opposite type excludes, then require
// the whole union to lose it. A rival may still accept the same value.
func losesTypeValue(a, b useSite, before *yaml.Node, removed typeSet, masks enumMasks) bool {
	if candidates := usageField(before, v3.EnumLabel); candidates != nil {
		// reuse the declaration's indexed intersections. A rival can
		// cover every literal except the last, in any order.
		for _, value := range candidates.Content {
			member := enumMember{value: utils.NodeAlias(value), declaration: before, masks: masks}
			if literalType(member.value)&removed != 0 && member.lost(a, b, before) {
				return true
			}
		}
		return false
	}
	for _, sample := range []struct {
		kind       typeSet
		tag, value string
	}{
		{integerType, "!!int", "0"},
		{numberType &^ integerType, "!!float", "0.5"},
		{stringType, "!!str", ""},
		{booleanType, "!!bool", "false"},
		{nullType, "!!null", "null"},
	} {
		if removed&sample.kind != 0 {
			member := enumMember{value: &yaml.Node{Kind: yaml.ScalarNode, Tag: sample.tag, Value: sample.value}}
			if member.lost(a, b, before) {
				return true
			}
		}
	}
	return false
}

func (member enumMember) lost(a, b useSite, before *yaml.Node) bool {
	check := memberCheck{enumMember: member, graph: a.graph}
	if valid, known := check.accepts(before); !valid || !known {
		return false
	}
	effect, ok := member.effect(a, b)
	return ok && effect == narrower
}

type membership struct{ accepts, known, partial bool }

type memberCheck struct {
	enumMember
	partial bool
	owner   *yaml.Node
	field   string
	graph   *contractIndex
	seen    map[*yaml.Node]membership
}

// memoize shared targets for this literal and document, using an initial
// unknown entry to stop cycles.
func (c *memberCheck) target(n *yaml.Node) (bool, bool) {
	if result, ok := c.seen[n]; ok {
		c.partial = c.partial || result.partial
		return result.accepts, result.known
	}
	if c.seen == nil {
		c.seen = make(map[*yaml.Node]membership)
	}
	c.seen[n] = membership{}
	prior := c.partial
	c.partial = false
	accepted, known := c.accepts(n)
	c.seen[n] = membership{accepted, known, c.partial}
	c.partial = prior || c.partial
	return accepted, known
}

// count matches instead of inferring the effect from a single branch.
func (c *memberCheck) accepts(n *yaml.Node) (bool, bool) {
	// a rejected rival contributes no partial coverage, regardless of
	// the order in which its keywords appear.
	prior := c.partial
	accepted, known := c.check(n)
	if !accepted {
		c.partial = prior
	}
	return accepted, known
}

func (c *memberCheck) check(n *yaml.Node) (bool, bool) {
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
			prior := c.partial
			count, partial := 0, 0
			for _, branch := range v.Content {
				c.partial = false
				accepted, ok := c.accepts(branch)
				if !ok {
					return false, false
				}
				if accepted {
					count++
					if c.partial {
						partial++
					}
				}
			}
			// only unconditional matches prove rejection by oneOf. A single
			// optional match can disappear when a sibling changes value.
			definite := count - partial
			if count == 0 || key == v3.OneOfLabel && definite > 1 || key == v3.AllOfLabel && count != len(v.Content) {
				return false, true
			}
			if key == v3.OneOfLabel && partial > 1 {
				return false, false
			}
			c.partial = prior || partial > 0 && (key != v3.AnyOfLabel || definite == 0)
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

// objectField checks whether a rival accepts the changed member and
// covers its surrounding object. A different optional sibling can make
// coverage partial even when both branches accept the member alone.
func (c *memberCheck) objectField(n *yaml.Node, key string, v *yaml.Node) (bool, bool) {
	switch key {
	case v3.TypeLabel:
		types, ok := c.graph.types(n)
		return types&objectType != 0, ok
	case v3.PropertiesLabel:
		if v.Kind != yaml.MappingNode {
			return false, false
		}
		if field := usageField(v, c.field); field != nil {
			child := memberCheck{enumMember: c.enumMember, graph: c.graph}
			if valid, ok := child.accepts(field); !ok || !valid {
				return valid, ok
			}
		}
		declared := usageField(c.owner, v3.PropertiesLabel)
		for name, rival := range keywordFields(v) {
			if name == c.field {
				continue
			}
			local := usageField(declared, name)
			if local == nil && closedObject(c.owner) {
				continue
			}
			if local == rival {
				continue
			}
			if !simpleShape(local, v3.TypeLabel) || !simpleShape(rival, v3.TypeLabel) {
				return false, false
			}
			have, ok := c.graph.types(local)
			want, valid := c.graph.types(rival)
			if !ok || !valid {
				return false, false
			}
			if have&^want != 0 {
				if have&want == 0 && requiresField(c.owner, name) {
					return false, true
				}
				c.partial = true
			}
		}
		return true, true
	case v3.RequiredLabel:
		if v.Kind != yaml.SequenceNode {
			return false, false
		}
		for _, entry := range v.Content {
			if entry.Value != c.field && !requiresField(c.owner, entry.Value) {
				return false, false
			}
		}
		return true, true
	case v3.AdditionalPropertiesLabel:
		if !utils.IsNodeBoolValue(v) {
			return false, false
		}
		if strings.EqualFold(v.Value, "true") {
			return true, true
		}
		fields := usageField(n, v3.PropertiesLabel)
		if usageField(fields, c.field) == nil {
			return false, true
		}
		if !closedObject(c.owner) {
			c.partial = true
		}
		for name := range keywordFields(usageField(c.owner, v3.PropertiesLabel)) {
			if usageField(fields, name) == nil {
				if requiresField(c.owner, name) {
					return false, true
				}
				c.partial = true
			}
		}
		return true, true
	}
	return false, false
}

func closedObject(n *yaml.Node) bool {
	value := usageField(n, v3.AdditionalPropertiesLabel)
	return utils.IsNodeBoolValue(value) && strings.EqualFold(value.Value, "false")
}

// matches tests one assertion. An unknown assertion cannot establish
// membership, but an independent conjunct may still prove exclusion.
func (m enumMember) matches(g *contractIndex, n *yaml.Node, key string, v *yaml.Node) (bool, bool) {
	return m.conjunct(g, n, key, v, false)
}

// unchanged sibling keywords cannot expose a difference between two equal
// finite domains. A rival branch instead needs proof of every assertion.
func (m enumMember) conjunct(g *contractIndex, n *yaml.Node, key string, v *yaml.Node, ignoreOther bool) (bool, bool) {
	switch key {
	case v3.TypeLabel:
		types, ok := g.types(n)
		kind := literalType(m.value)
		return types&kind != 0, ok && kind != 0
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
		return ignoreOther, ignoreOther
	}
}
