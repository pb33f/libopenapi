// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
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

const (
	wider         = "widened"
	narrower      = "narrowed"
	equivalent    = "unchanged"
	replaced      = "replaced"
	unknownEffect = "unknown"
)

func constraintEffect(added bool) string {
	if added {
		return narrower
	}
	return wider
}

func (d documentComparison) classifySchema(old, next *base.Schema, changes []*Change) {
	if d.left == nil || old == nil || next == nil {
		return
	}
	var l, r []useSite
	for _, ch := range changes {
		switch ch.Property {
		case v3.EnumLabel, v3.RequiredLabel, v3.MinimumLabel, v3.MaximumLabel, v3.ExclusiveMinimumLabel, v3.ExclusiveMaximumLabel,
			v3.MinLengthLabel, v3.MaxLengthLabel, v3.MinItemsLabel, v3.MaxItemsLabel, v3.MinPropertiesLabel, v3.MaxPropertiesLabel,
			v3.UniqueItemsLabel, v3.TypeLabel, v3.NullableLabel, v3.AdditionalPropertiesLabel, v3.PropertiesLabel:
		default:
			continue
		}
		if l == nil {
			l, r = d.left().sites(old.RootNode), d.right().sites(next.RootNode)
			if len(l) == 0 || len(l) != len(r) {
				return
			}
		}
		d.classify(ch, CompSchema, l, r, func(a, b useSite) string { return schemaEffect(ch, old, next, a, b) })
	}
}

func (d documentComparison) classify(ch *Change, component string, left, right []useSite, effect func(useSite, useSite) string) {
	if len(left) == 0 || len(left) != len(right) {
		return
	}
	uses := make([]ChangeUse, 0, len(left))
	breaking := false
	for i, a := range left {
		b := right[i]
		if a.at != b.at || a.flow != b.flow {
			return
		}
		change := unknownEffect
		if !a.uncertain && !b.uncertain && a.negated == b.negated {
			change = effect(a, b)
			if a.negated {
				switch change {
				case wider:
					change = narrower
				case narrower:
					change = wider
				}
			}
		}
		if change == "" {
			return
		}
		breaks := change == replaced || change == narrower && a.flow == "input" || change == wider && a.flow == "output"
		if change == unknownEffect {
			breaks = ch.Breaking
		}
		uses = append(uses, ChangeUse{At: a.at, Flow: a.flow, Effect: change, Breaking: breaks, Context: CreateContext(a.node, b.node), References: b.refs})
		breaking = breaking || breaks
	}
	ch.Uses = uses
	// Required already checks both directions and closed objects. Keep its
	// conservative verdict when a parent applicator can change that proof.
	if ch.Property == v3.RequiredLabel && ch.Breaking && uses[0].Effect != equivalent {
		breaking = true
	}
	if override := d.rules.explicitAction(component, ch.Property, ch.ChangeType); override != nil {
		breaking = *override
	}
	ch.Breaking = breaking
}

// Merge retains the original action pointers for inherited defaults. Compare
// their identity so an explicit override equal to the default still wins.
func (rules *BreakingRulesConfig) explicitAction(component, property string, kind int) *bool {
	defaults := GenerateDefaultBreakingRules()
	if rules == nil || rules == defaults {
		return nil
	}
	action := func(r *BreakingChangeRule) *bool {
		if r == nil {
			return nil
		}
		switch kind {
		case PropertyAdded, ObjectAdded:
			return r.Added
		case PropertyRemoved, ObjectRemoved:
			return r.Removed
		default:
			return r.Modified
		}
	}
	v := action(rules.GetRule(component, property))
	if v == action(defaults.GetRule(component, property)) {
		return nil
	}
	return v
}

func schemaEffect(ch *Change, old, next *base.Schema, a, b useSite) string {
	added := ch.ChangeType == PropertyAdded || ch.ChangeType == ObjectAdded
	switch ch.Property {
	case v3.RequiredLabel:
		name := ch.New
		if !added {
			name = ch.Original
		}
		if hiddenProperty(old, name, a.flow) && hiddenProperty(next, name, b.flow) {
			return equivalent
		}
		if added && a.flow == "output" && old.FindProperty(name) == nil && (restrictsProperties(old.AdditionalProperties.Value) || restrictsProperties(old.UnevaluatedProperties.Value)) {
			if ch.Breaking {
				return replaced
			}
		}
		return constraintEffect(added)
	case v3.PropertiesLabel:
		if !added || !restrictsProperties(old.AdditionalProperties.Value) {
			return ""
		}
		// A required addition on a closed object already carries this break.
		for _, v := range next.Required.Value {
			if v.Value == ch.New {
				return ""
			}
		}
		if hiddenProperty(next, ch.New, b.flow) {
			return equivalent
		}
		return wider
	case v3.EnumLabel:
		if old.Enum.IsEmpty() || next.Enum.IsEmpty() {
			return constraintEffect(old.Enum.IsEmpty())
		}
		side, decl, get := a, old.RootNode, ch.OriginalObject
		if added {
			side, decl, get = b, next.RootNode, ch.NewObject
		}
		if member, ok := get.(func() *yaml.Node); ok && side.excludes(decl, member()) {
			return equivalent
		}
		return constraintEffect(!added)
	case v3.TypeLabel, v3.NullableLabel:
		x, ok := a.types(old.RootNode)
		y, valid := b.types(next.RootNode)
		if !ok || !valid {
			return unknownEffect
		}
		if x^y == nullType {
			null := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
			if x&nullType != 0 && a.excludes(nil, null) || y&nullType != 0 && b.excludes(nil, null) {
				return equivalent
			}
		}
		switch {
		case x == y:
			return equivalent
		case x&y == x:
			return wider
		case x&y == y:
			return narrower
		default:
			return replaced
		}
	case v3.AdditionalPropertiesLabel:
		if !old.UnevaluatedProperties.IsEmpty() || !next.UnevaluatedProperties.IsEmpty() {
			return unknownEffect
		}
		x, y := old.AdditionalProperties.Value, next.AdditionalProperties.Value
		if x != nil && x.IsA() || y != nil && y.IsA() {
			return unknownEffect
		}
		return booleanEffect(restrictsProperties(x), restrictsProperties(y))
	case v3.UniqueItemsLabel:
		return booleanEffect(old.UniqueItems.Value, next.UniqueItems.Value)
	default:
		if ch.ChangeType != Modified {
			return constraintEffect(added)
		}
		if ch.Property == v3.ExclusiveMinimumLabel || ch.Property == v3.ExclusiveMaximumLabel {
			if a.graph.nullable || b.graph.nullable {
				return booleanEffect(strings.EqualFold(ch.Original, "true"), strings.EqualFold(ch.New, "true"))
			}
		}
		order, ok := schemavalue.NumericOrder(ch.Original, ch.New)
		if !ok {
			return unknownEffect
		}
		if order == 0 {
			return equivalent
		}
		upper := strings.HasPrefix(ch.Property, "max") || ch.Property == v3.ExclusiveMaximumLabel
		return constraintEffect((order < 0) == upper)
	}
}

func booleanEffect(old, next bool) string {
	if old == next {
		return equivalent
	}
	return constraintEffect(next)
}

func hiddenProperty(s *base.Schema, name, flow string) bool {
	if p := s.FindProperty(name); p != nil && p.Value != nil {
		if property := p.Value.Schema(); property != nil {
			return flow == "input" && property.ReadOnly.Value || flow == "output" && property.WriteOnly.Value
		}
	}
	return false
}

func (s useSite) types(node *yaml.Node) (typeSet, bool) {
	t := usageField(node, v3.TypeLabel)
	if t == nil {
		return nullType | booleanType | objectType | arrayType | stringType | numberType, true
	}
	nullable := usageField(node, v3.NullableLabel)
	w := usageWalker{nullable: s.graph.nullable}
	return w.declaredTypes(utils.NodeAlias(t), nullable != nil && strings.EqualFold(nullable.Value, "true"))
}

// excludes checks whether another conjunct rules out this member. Do not
// search the declaration's own enum again for every changed value.
func (s useSite) excludes(declaration, value *yaml.Node) bool {
	value = utils.NodeAlias(value)
	seen := make(map[*yaml.Node]bool)
	var rejects func(*yaml.Node) bool
	rejects = func(n *yaml.Node) bool {
		n = utils.NodeAlias(n)
		if n == nil || seen[n] {
			return false
		}
		seen[n] = true
		if n.Kind == yaml.ScalarNode {
			return utils.IsNodeBoolValue(n) && strings.EqualFold(n.Value, "false")
		}
		ref := usageField(n, v3.RefLabel)
		if ref != nil {
			rejected := rejects(s.graph.targets[ref.Value])
			if rejected || s.graph.nullable {
				return rejected
			}
		}
		for key, v := range keywordFields(n) {
			v = utils.NodeAlias(v)
			switch key {
			case v3.AllOfLabel:
				for _, branch := range v.Content {
					if rejects(branch) {
						return true
					}
				}
			case v3.TypeLabel:
				if types, ok := s.types(n); ok && types&literalType(value) == 0 {
					return true
				}
			case v3.EnumLabel, v3.ConstLabel:
				if n == declaration && key == v3.EnumLabel {
					continue
				}
				members := v.Content
				if key == v3.ConstLabel {
					members = []*yaml.Node{v}
				}
				nodes := append([]*yaml.Node{value}, members...)
				ids := schemavalue.IDs(nodes)
				found := false
				for _, id := range ids[1:] {
					if ids[0] == id {
						found = true
						break
					}
				}
				if !found {
					return true
				}
			case v3.MinLengthLabel, v3.MaxLengthLabel:
				if value.ShortTag() == "!!str" {
					length := utf8.RuneCountInString(value.Value)
					if limit, err := strconv.Atoi(v.Value); err == nil && (key == v3.MinLengthLabel && length < limit || key == v3.MaxLengthLabel && length > limit) {
						return true
					}
				}
			case v3.MinimumLabel, v3.MaximumLabel, v3.ExclusiveMinimumLabel, v3.ExclusiveMaximumLabel:
				if utils.IsNodeNumberValue(value) {
					if order, ok := schemavalue.NumericOrder(v.Value, value.Value); ok && (key == v3.MinimumLabel && order < 0 || key == v3.MaximumLabel && order > 0 || key == v3.ExclusiveMinimumLabel && order <= 0 || key == v3.ExclusiveMaximumLabel && order >= 0) {
						return true
					}
				}
			}
		}
		return false
	}
	return rejects(s.scope)
}

func literalType(n *yaml.Node) typeSet {
	switch n.ShortTag() {
	case "!!bool":
		return booleanType
	case "!!null":
		return nullType
	case "!!map":
		return objectType
	case "!!seq":
		return arrayType
	case "!!int":
		return integerType
	case "!!float":
		if x, ok := utils.ParseBoundedRat(n.Value); ok && !x.IsInt() {
			return numberType &^ integerType
		}
		return integerType
	}
	return stringType
}
