// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"encoding/json"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low"
	"github.com/pb33f/libopenapi/datamodel/low/base"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/internal/schemavalue"
	"github.com/pb33f/libopenapi/utils"
)

const (
	wider         = EffectWidened
	narrower      = EffectNarrowed
	equivalent    = EffectUnchanged
	replaced      = EffectReplaced
	unknownEffect = EffectUnknown
)

func constraintEffect(added bool) string {
	if added {
		return narrower
	}
	return wider
}

// every candidate in a pairing row or column reaches the same sites.
// cache those walks only while pairing, with separate keys for each side.
func (g *contractIndex) candidateSites(node *yaml.Node) []useSite {
	if cached, ok := g.siteCache.Load(node); ok {
		return cached.(func() []useSite)()
	}
	load, _ := g.siteCache.LoadOrStore(node, sync.OnceValue(func() []useSite { return g.sites(node) }))
	return load.(func() []useSite)()
}

// a YAML merge gives the built schema a new mapping. The graph links the
// authored mapping, while constraint evaluation needs the expanded one.
func (g *contractIndex) schemaSites(schema *base.Schema, match *retargetMatch) []useSite {
	if match != nil && !g.unsupported {
		if root := g.vertices[schema.RootNode]; root != nil {
			return g.trace(root, false, match)
		}
	}
	sites := g.sites(schema.RootNode)
	if len(sites) == 0 && schema.ParentProxy != nil {
		if source := schema.ParentProxy.GetValueNode(); source != schema.RootNode {
			return g.sites(source)
		}
	}
	return sites
}

func (d *schemaComparison) classifySchema(old, next *base.Schema, changes []*Change, retarget bool) {
	if d.indexes == nil || old == nil || next == nil {
		return
	}
	var l, r []useSite
	var checks schemaChecks
	for _, ch := range changes {
		switch ch.Property {
		case v3.EnumLabel, v3.RequiredLabel, v3.MinimumLabel, v3.MaximumLabel, v3.ExclusiveMinimumLabel, v3.ExclusiveMaximumLabel,
			v3.MinLengthLabel, v3.MaxLengthLabel, v3.MinItemsLabel, v3.MaxItemsLabel, v3.MinPropertiesLabel, v3.MaxPropertiesLabel,
			v3.UniqueItemsLabel, v3.TypeLabel, v3.NullableLabel, v3.AdditionalPropertiesLabel, v3.PropertiesLabel:
		default:
			continue
		}
		if l == nil {
			left, right := d.indexes.left.load(), d.indexes.right.load()
			if d.authored[old.RootNode] != nil && d.authored[next.RootNode] != nil {
				l, r = left.sites(d.authored[old.RootNode]), right.sites(d.authored[next.RootNode])
			} else if !retarget && d.scoring != nil && d.omitUses && left.vertices[old.RootNode] != nil && right.vertices[next.RootNode] != nil {
				l, r = left.candidateSites(old.RootNode), right.candidateSites(next.RootNode)
				if len(l) == 0 || len(r) == 0 {
					l, r = left.schemaSites(old, nil), right.schemaSites(next, nil)
				}
			} else if retarget {
				l = left.schemaSites(old, &retargetMatch{right, next.RootNode})
				r = right.schemaSites(next, &retargetMatch{left, old.RootNode})
			} else {
				l, r = left.schemaSites(old, nil), right.schemaSites(next, nil)
			}
			if len(l) == 0 || len(r) == 0 {
				return
			}
			// even a single bound edit can test an entire enum against
			// the same sibling constraint in sameFiniteDomain.
			cache := len(changes) > 1 || ch.Property != v3.EnumLabel
			if cache && len(old.Enum.Value) > 1 {
				checks.oldMasks = make(enumMasks)
			}
			if cache && len(next.Enum.Value) > 1 {
				checks.nextMasks = make(enumMasks)
			}
		}
		if checks.old == nil && checks.next == nil && (ch.Property == v3.RequiredLabel || ch.Property == v3.PropertiesLabel) {
			checks.old, checks.next = exactFields(old), exactFields(next)
		}
		// interleaved requests and responses share scope checks within each
		// direction. The old and new constraint scopes are both part of the key.
		type cachedEffect struct {
			before, after *yaml.Node
			result        string
		}
		var input, output cachedEffect
		if ch.Property == v3.EnumLabel {
			checks.member = changedMember(ch, old.RootNode, next.RootNode, checks.oldMasks, checks.nextMasks)
		} else {
			checks.member = enumMember{}
		}
		d.classify(ch, CompSchema, l, r, func(a, b useSite) (string, bool) {
			return checks.unionEffect(ch.Property, old, next, a, b)
		}, func(a, b useSite) string {
			if a.scope == nil {
				a.scope = old.RootNode
			}
			if b.scope == nil {
				b.scope = next.RootNode
			}
			cached := &input
			if a.flow == FlowOutput {
				cached = &output
			}
			if cached.before != a.scope || cached.after != b.scope {
				cached.before, cached.after = a.scope, b.scope
				cached.result = schemaEffect(ch, old, next, &checks, a, b)
			}
			return cached.result
		})
	}
}

func (d documentComparison) classify(ch *Change, component string, left, right []useSite, unionEffect func(useSite, useSite) (string, bool), effect func(useSite, useSite) string) {
	if len(left) == 0 || len(right) == 0 {
		return
	}
	var uses []ChangeUse
	var positions []usePosition
	if !d.omitUses {
		uses = make([]ChangeUse, 0, min(len(left), len(right)))
	}
	matched, changed, hidden := false, false, false
	breaking := false
	var proof overlapProof
	var prior schemaComparisonPair
	var membershipEffect string
	var known bool
	// match retained uses by operation and parameter identity. Added and
	// removed operations are classified separately by the document comparator.
	j := 0
	for _, a := range left {
		for j < len(right) && right[j].identity < a.identity {
			j++
		}
		if j == len(right) || right[j].identity != a.identity {
			continue
		}
		b := right[j]
		j++
		if a.flow != b.flow {
			continue
		}
		change := unknownEffect
		removedOutput := false
		exact := false
		if a.union != nil && b.union != nil && unionEffect != nil && (a.uncertain || b.uncertain || a.mask == possibleMask || b.mask == possibleMask) {
			// shared unions accept the same literal in either flow.
			if a.union != prior.left || b.union != prior.right {
				prior = schemaComparisonPair{a.union, b.union}
				membershipEffect, known = unionEffect(a, b)
			}
			change, exact = membershipEffect, known
		}
		if !exact && !a.uncertain && !b.uncertain && a.negated == b.negated && (a.mask == fullyMasked) == (b.mask == fullyMasked) {
			change = effect(a, b)
			// a required field can be invisible in the only direction
			// that would otherwise break. Check before masking by a union.
			hidden = hidden || ch.Property == v3.RequiredLabel && change == equivalent
			// check for lost response members before exactly-one validation
			// can mask or reverse the direction of the change.
			removedOutput = a.conditions&b.conditions&oneOfCover != 0 && a.flow == FlowOutput && change == wider &&
				(ch.Property == v3.PropertiesLabel && ch.ChangeType == ObjectRemoved ||
					ch.Property == v3.RequiredLabel && ch.ChangeType == PropertyRemoved)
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
		if a.mask == fullyMasked && b.mask == fullyMasked && !a.uncertain && !b.uncertain {
			change = equivalent
		}
		breaks := change == replaced || change == narrower && a.flow == FlowInput || change == wider && a.flow == FlowOutput
		if exact && change != equivalent && (a.conditions|b.conditions)&enclosingAssertion != 0 {
			// the surrounding object may hide this difference, but cannot
			// turn a safe direction into a breaking one.
			change = unknownEffect
		} else if change == unknownEffect {
			breaks = ch.Breaking
		} else if !exact && change != equivalent && (a.mask == possibleMask || b.mask == possibleMask) {
			// an overlapping anyOf can hide the edit. Preserve a safe
			// direction even when a strict set difference is unproven.
			guard := possibleMask
			switch change {
			case narrower:
				guard = proof.guard(a, b, ch.Property)
			case wider:
				guard = proof.guard(b, a, ch.Property)
			}
			switch guard {
			case fullyMasked:
				change, breaks = equivalent, false
			case possibleMask:
				change = unknownEffect
			}
		}
		breaks = breaks || removedOutput
		matched = true
		changed = changed || change != equivalent
		breaking = breaking || breaks
		if d.omitUses {
			continue
		}
		u := ChangeUse{At: b.at, Flow: a.flow, Effect: change, Breaking: breaks, References: b.refs}
		// share the location only if a parameter reorder did not move the use.
		pos := b.position.Load()
		if pos == nil || pos.oldLine != a.node.Line || pos.oldColumn != a.node.Column {
			if positions == nil {
				positions = make([]usePosition, cap(uses)-len(uses))
			}
			pos, positions = &positions[0], positions[1:]
			pos.oldLine, pos.oldColumn, pos.line, pos.column = a.node.Line, a.node.Column, b.node.Line, b.node.Column
			pos.context = ChangeContext{OriginalLine: &pos.oldLine, OriginalColumn: &pos.oldColumn, NewLine: &pos.line, NewColumn: &pos.column}
			b.position.Store(pos)
		}
		u.Context = &pos.context
		if b.at != b.identity {
			u.Identity = b.identity
		}
		if a.at != b.at {
			u.OriginalAt = a.at
		}
		uses = append(uses, u)
	}
	if !matched {
		return
	}
	if !d.omitUses {
		ch.Uses = &uses
		if d.indexes != nil {
			ch.UseDetail = d.indexes.useDetail
		}
	}
	// required already checks both directions and closed objects. Keep its
	// conservative verdict when a parent applicator can change that proof.
	if ch.Property == v3.RequiredLabel && ch.Breaking && !breaking && changed && !hidden {
		breaking = true
		for i := range uses {
			if uses[i].Effect != equivalent {
				uses[i].Effect = unknownEffect
				uses[i].Breaking = true
			}
		}
	}
	if override := d.rules.explicitAction(component, ch.Property, ch.ChangeType); override != nil {
		breaking = *override
	}
	ch.Breaking = breaking
}

type defaultActions struct {
	rule                     BreakingChangeRule
	added, modified, removed bool
}

// an explicit action equal to the default must also override the per-use
// verdict. Merge keeps the action pointer for each inherited field.
func (rules *BreakingRulesConfig) explicitAction(component, property string, kind int) *bool {
	if rules == nil {
		return nil
	}
	rule := rules.GetRule(component, property)
	if rule == nil {
		return nil
	}
	base := rules.inherited[component+"."+property]
	var action, original *bool
	var initial bool
	switch kind {
	case PropertyAdded, ObjectAdded:
		action, original, initial = rule.Added, base.rule.Added, base.added
	case PropertyRemoved, ObjectRemoved:
		action, original, initial = rule.Removed, base.rule.Removed, base.removed
	default:
		action, original, initial = rule.Modified, base.rule.Modified, base.modified
	}
	if action == nil || action == original && *action == initial {
		return nil
	}
	return action
}

func schemaEffect(ch *Change, old, next *base.Schema, checks *schemaChecks, a, b useSite) string {
	added := ch.ChangeType == PropertyAdded || ch.ChangeType == ObjectAdded
	switch ch.Property {
	case v3.RequiredLabel:
		name := ch.New
		if !added {
			name = ch.Original
		}
		if hiddenProperty(checks.old[name], a.flow) && hiddenProperty(checks.next[name], b.flow) {
			return equivalent
		}
		if added && a.flow == FlowOutput && checks.old[name] == nil && (restrictsProperties(old.AdditionalProperties.Value) || restrictsProperties(old.UnevaluatedProperties.Value)) {
			if ch.Breaking {
				return replaced
			}
		}
		return constraintEffect(added)
	case v3.PropertiesLabel:
		// a property edit belongs to the containing object. The new or
		// removed child has no counterpart on the other side of the diff.
		field := checks.next[ch.New]
		if !added {
			field = checks.old[ch.Original]
		}
		if field == nil || (added && ch.NewObject != field) || (!added && ch.OriginalObject != field) {
			return ""
		}
		if hiddenProperty(field, a.flow) {
			return equivalent
		}
		// on an open object the named request contract gains an accepted
		// field. In a response the new declaration constrains that field,
		// including references and composed schemas. Check required separately.
		if !added || (!restrictsProperties(old.AdditionalProperties.Value) &&
			old.PatternProperties.Value == nil && old.UnevaluatedProperties.IsEmpty()) {
			if a.flow == FlowInput {
				return constraintEffect(!added)
			}
			return constraintEffect(added)
		}
		if old.AdditionalProperties.Value == nil || old.PatternProperties.Value != nil {
			return unknownEffect
		}
		if extra := old.AdditionalProperties.Value; extra.IsA() {
			from, to := extra.A.Schema(), field
			if from == nil || to.Schema() == nil {
				return unknownEffect
			}
			if schemaNodeHasSingleKey(from.RootNode, v3.TypeLabel) && schemaNodeHasSingleKey(to.Schema().RootNode, v3.TypeLabel) {
				return typeEffect(a, b, from.RootNode, to.Schema().RootNode)
			}
			return unknownEffect
		} else if extra.B {
			return unknownEffect
		}
		// a required addition on a closed object already carries this break.
		for _, v := range next.Required.Value {
			if v.Value == ch.New {
				return ""
			}
		}
		return wider
	case v3.EnumLabel:
		if (old.Enum.IsEmpty() || next.Enum.IsEmpty()) && !checks.member.typeExcludes(old, next, a, b) {
			wide, domain := a, next.Enum.ValueNode
			if next.Enum.IsEmpty() {
				wide, domain = b, old.Enum.ValueNode
			}
			if checks.coveredByEnum(wide, domain) {
				return equivalent
			}
			return constraintEffect(old.Enum.IsEmpty())
		}
		side := a
		if added {
			side = b
		}
		if checks.member.value != nil && side.excludes(checks.member) {
			return equivalent
		}
		return constraintEffect(!added)
	case v3.NullableLabel:
		// nullable changes only membership of null. A simultaneous type
		// replacement has its own edit and must not be attributed twice.
		if a.graph.nullable == b.graph.nullable {
			if !a.graph.nullable {
				return equivalent
			}
			null := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
			before := old.Nullable.Value && !old.Type.IsEmpty() && !a.excludes(enumMember{value: null})
			after := next.Nullable.Value && !next.Type.IsEmpty() && !b.excludes(enumMember{value: null})
			return booleanEffect(after, before)
		}
		// a dialect migration can encode the same nullability in type.
		fallthrough
	case v3.TypeLabel:
		if checks.sameFiniteDomain(old, next, a, b) {
			return equivalent
		}
		return typeEffect(a, b, old.RootNode, next.RootNode)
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
		return checks.boundEffect(ch, old, next, a, b, added)
	}
}

// compare the allowed members of a fixed scalar enum when another
// constraint changes. The same bound can be redundant at just one use.
func (checks *schemaChecks) sameFiniteDomain(old, next *base.Schema, a, b useSite) bool {
	if len(old.Enum.Value) == 0 || !slices.EqualFunc(old.Enum.Value, next.Enum.Value, func(x, y low.ValueReference[*yaml.Node]) bool {
		return x.Value.Kind == yaml.ScalarNode && y.Value.Kind == yaml.ScalarNode && x.Value.Value == y.Value.Value && x.Value.Tag == y.Value.Tag
	}) {
		return false
	}
	// the values are equal, but sibling enum masks are indexed by the
	// member nodes in their own document. Keep each lookup on its side.
	for i, v := range old.Enum.Value {
		before, knownBefore := a.exclusion(enumMember{v.Value, old.RootNode, checks.oldMasks})
		after, knownAfter := b.exclusion(enumMember{next.Enum.Value[i].Value, next.RootNode, checks.nextMasks})
		if !knownBefore || !knownAfter || before != after {
			return false
		}
	}
	return true
}

func (checks *schemaChecks) boundEffect(ch *Change, old, next *base.Schema, a, b useSite, added bool) string {
	switch ch.Property {
	case v3.MinLengthLabel, v3.MaxLengthLabel, v3.MinimumLabel, v3.MaximumLabel, v3.ExclusiveMinimumLabel, v3.ExclusiveMaximumLabel:
		if checks.sameFiniteDomain(old, next, a, b) {
			return equivalent
		}
	}
	// in OpenAPI 3.0, switches qualify minimum and maximum. An absent
	// switch has the same meaning as false.
	if (ch.Property == v3.ExclusiveMinimumLabel || ch.Property == v3.ExclusiveMaximumLabel) && (a.graph.nullable || b.graph.nullable) {
		if a.graph.nullable != b.graph.nullable {
			return unknownEffect
		}
		was, now := strings.EqualFold(ch.Original, "true"), strings.EqualFold(ch.New, "true")
		if was == now {
			return equivalent
		}
		key := v3.MaximumLabel
		if ch.Property == v3.ExclusiveMinimumLabel {
			key = v3.MinimumLabel
		}
		tight := next.RootNode
		if !now {
			tight = old.RootNode
		}
		limit := usageField(tight, key)
		if limit == nil {
			return equivalent
		}
		bound := Change{Property: key, Original: limit.Value, New: limit.Value}
		return effectiveBound(&bound, old.RootNode, next.RootNode, a, b, now)
	}
	if ch.ChangeType != Modified {
		switch ch.Property {
		case v3.MinLengthLabel, v3.MinItemsLabel, v3.MinPropertiesLabel:
			if ch.New == "0" || ch.Original == "0" {
				return equivalent
			}
		}
		return effectiveBound(ch, old.RootNode, next.RootNode, a, b, added)
	}
	order, ok := schemavalue.NumericOrder(ch.Original, ch.New)
	if !ok {
		return unknownEffect
	}
	if order == 0 {
		return equivalent
	}
	upper := strings.HasPrefix(ch.Property, "max") || ch.Property == v3.ExclusiveMaximumLabel
	return effectiveBound(ch, old.RootNode, next.RootNode, a, b, (order < 0) == upper)
}

// integerLimit returns the inclusive endpoint of an integer constraint.
func integerLimit(n *big.Rat, upper, exclusive bool) *big.Int {
	if upper != exclusive {
		x := new(big.Int).Div(n.Num(), n.Denom())
		if exclusive {
			x.Add(x, big.NewInt(1))
		}
		return x
	}
	x := new(big.Int).Neg(n.Num())
	x.Neg(x.Div(x, n.Denom()))
	if exclusive {
		x.Sub(x, big.NewInt(1))
	}
	return x
}

func booleanEffect(old, next bool) string {
	if old == next {
		return equivalent
	}
	return constraintEffect(next)
}

func typeEffect(a, b useSite, old, next *yaml.Node) string {
	x, ok := a.graph.types(old)
	y, valid := b.graph.types(next)
	if !ok || !valid {
		return unknownEffect
	}
	if x^y == nullType {
		null := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
		if x&nullType != 0 && a.excludes(enumMember{value: null}) || y&nullType != 0 && b.excludes(enumMember{value: null}) {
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
}

// keep the declaration caches once per schema pair, outside the per-use list.
type schemaChecks struct {
	old, next           map[string]*base.SchemaProxy
	oldMasks, nextMasks enumMasks
	member              enumMember
	covered             map[*yaml.Node]bool
}

// adding or removing a whole enum has no effect if the unrestricted side
// already admits only its members. Share the proof across all member edits.
func (checks *schemaChecks) coveredByEnum(wide useSite, domain *yaml.Node) bool {
	if result, ok := checks.covered[wide.scope]; ok {
		return result
	}
	types := booleanType | nullType | numberType | objectType | arrayType | stringType
	var declaration *yaml.Node
	var candidates []*yaml.Node
	covered := wide.anyConjunct(func(n *yaml.Node, key string, v *yaml.Node) bool {
		switch key {
		case v3.TypeLabel:
			if t, ok := wide.graph.types(n); ok {
				types &= t
			}
		case v3.EnumLabel:
			if v.Kind == yaml.SequenceNode && (candidates == nil || len(v.Content) < len(candidates)) {
				declaration, candidates = n, v.Content
			}
		case v3.ConstLabel:
			if !wide.graph.nullable {
				declaration, candidates = nil, []*yaml.Node{v}
			}
		}
		return false
	})
	if candidates == nil && types&^(booleanType|nullType) == 0 {
		if types&booleanType != 0 {
			candidates = append(candidates,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"},
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"})
		}
		if types&nullType != 0 {
			candidates = append(candidates, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"})
		}
	}
	if domain = utils.NodeAlias(domain); !covered && candidates != nil && domain != nil {
		masks := make(enumMasks)
		covered = true
		for _, candidate := range candidates {
			value := utils.NodeAlias(candidate)
			if !masks.contains(declaration, domain, value, domain.Content) &&
				!wide.excludes(enumMember{value, declaration, masks}) {
				covered = false
				break
			}
		}
	}
	if checks.covered == nil {
		checks.covered = make(map[*yaml.Node]bool)
	}
	checks.covered[wide.scope] = covered
	return covered
}

func exactFields(s *base.Schema) map[string]*base.SchemaProxy {
	fields := make(map[string]*base.SchemaProxy)
	for k, p := range s.Properties.Value.FromOldest() {
		fields[k.Value] = p.Value
	}
	return fields
}

func hiddenProperty(p *base.SchemaProxy, flow string) bool {
	if p != nil {
		if field := p.Schema(); field != nil {
			return flow == FlowInput && field.ReadOnly.Value || flow == FlowOutput && field.WriteOnly.Value
		}
	}
	return false
}

func (g *contractIndex) types(node *yaml.Node) (typeSet, bool) {
	t := usageField(node, v3.TypeLabel)
	if t == nil {
		return nullType | booleanType | objectType | arrayType | stringType | numberType, true
	}
	nullable := usageField(node, v3.NullableLabel)
	w := usageWalker{nullable: g.nullable}
	return w.declaredTypes(utils.NodeAlias(t), nullable != nil && strings.EqualFold(nullable.Value, "true"))
}

// a single schema comparison can produce many member edits. Intersect each
// sibling enum once per side, never sharing mutable state between comparisons.
type enumMasks map[*yaml.Node]map[*yaml.Node]bool

func (m enumMasks) contains(declaration, mask, value *yaml.Node, members []*yaml.Node) bool {
	// compare singletons directly to avoid indexing the entire domain
	// for each rival in a wide union.
	if len(members) == 1 {
		other := utils.NodeAlias(members[0])
		if value.ShortTag() == other.ShortTag() && !utils.IsNodeFloatValue(value) && !utils.IsNodeFloatValue(other) {
			switch value.ShortTag() {
			case "!!str":
				return value.Value == other.Value
			case "!!int":
				a, err := strconv.ParseInt(value.Value, 0, 64)
				b, err2 := strconv.ParseInt(other.Value, 0, 64)
				if err == nil && err2 == nil {
					return a == b
				}
			}
		}
		ids := schemavalue.IDs([]*yaml.Node{value, other})
		return ids[0] == ids[1]
	}
	if m != nil && declaration != nil {
		if found, ok := m[mask][value]; ok {
			return found
		}
		if domain := usageField(declaration, v3.EnumLabel); domain != nil && len(domain.Content) > 1 {
			all := make([]*yaml.Node, 0, len(members)+len(domain.Content))
			ids := schemavalue.IDs(append(append(all, members...), domain.Content...))
			accepted := make(map[int]bool, len(members))
			for _, id := range ids[:len(members)] {
				accepted[id] = true
			}
			matches := make(map[*yaml.Node]bool, len(domain.Content))
			for i, n := range domain.Content {
				matches[utils.NodeAlias(n)] = accepted[ids[len(members)+i]]
			}
			m[mask] = matches
			if found, ok := matches[value]; ok {
				return found
			}
		}
	}
	ids := schemavalue.IDs(append([]*yaml.Node{value}, members...))
	return slices.Contains(ids[1:], ids[0])
}

// excludes checks whether another conjunct rules out this member. Do not
// search the declaration's own enum again for every changed value.
func (s useSite) excludes(m enumMember) bool {
	excluded, _ := s.exclusion(m)
	return excluded
}

func (s useSite) exclusion(m enumMember) (excluded, known bool) {
	m.value = utils.NodeAlias(m.value)
	known = true
	excluded = s.anyConjunct(func(n *yaml.Node, key string, v *yaml.Node) bool {
		accepts, ok := m.conjunct(s.graph, n, key, v, true)
		known = known && ok
		return ok && !accepts
	})
	return excluded, excluded || known
}

// follow only constraints on the same instance. A property, item or
// alternative cannot impose a bound on every member of its parent.
func (s useSite) anyConjunct(matches func(*yaml.Node, string, *yaml.Node) bool) bool {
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
			rejected := rejects(s.graph.targets[ref])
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
			default:
				if matches(n, key, v) {
					return true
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
	case "!!str":
		if !utils.IsNodeFloatValue(n) {
			return stringType
		}
		fallthrough
	case "!!float":
		x, ok := utils.ParseBoundedRat(n.Value)
		if !ok {
			// test integrality from the digits without expanding a huge exponent.
			if !json.Valid([]byte(n.Value)) {
				return 0
			}
			if _, integer := schemavalue.ParseDecimalInt64(n.Value); integer {
				return integerType
			}
			return numberType &^ integerType
		}
		if !x.IsInt() {
			return numberType &^ integerType
		}
		return integerType
	}
	return stringType
}

// a bound matters only if the less restrictive side permits a value beyond
// it at this use. The same declaration may have a stricter sibling elsewhere.
func effectiveBound(ch *Change, old, next *yaml.Node, before, after useSite, narrowing bool) string {
	wide, tight, declaration := before, ch.New, next
	if !narrowing {
		wide, tight, declaration = after, ch.Original, old
	}
	limit := useBound{keyword: ch.Property, token: tight}
	switch ch.Property {
	case v3.MinLengthLabel, v3.MaxLengthLabel:
		limit.domain = stringType
	case v3.MinItemsLabel, v3.MaxItemsLabel:
		limit.domain = arrayType
	case v3.MinPropertiesLabel, v3.MaxPropertiesLabel:
		limit.domain = objectType
	default:
		limit.domain = numberType
	}
	limit.upper = strings.HasPrefix(ch.Property, "max") || ch.Property == v3.ExclusiveMaximumLabel
	limit.exclusive = boundExclusive(declaration, ch.Property, wide.graph.nullable)
	if limit.domain == numberType {
		wide.anyConjunct(func(n *yaml.Node, key string, v *yaml.Node) bool {
			switch key {
			case v3.TypeLabel:
				types, ok := wide.graph.types(n)
				limit.integer = limit.integer || ok && types&numberType == integerType
			case v3.MultipleOfLabel:
				if step, ok := utils.ParseBoundedRat(v.Value); ok && step.Sign() > 0 {
					limit.step = step
				}
			}
			return false
		})
		// if p/q is in lowest terms, its integer multiples that are
		// themselves integers are exactly the multiples of p.
		if limit.integer && limit.step != nil {
			limit.step.SetInt(limit.step.Num())
		}
	}
	if wide.anyConjunct(func(n *yaml.Node, key string, v *yaml.Node) bool {
		switch key {
		case v3.TypeLabel:
			types, ok := wide.graph.types(n)
			return ok && types&limit.domain == 0
		case v3.ConstLabel:
			return !wide.graph.nullable && limit.accepts(v)
		case v3.EnumLabel:
			return v.Kind == yaml.SequenceNode && !slices.ContainsFunc(v.Content, func(member *yaml.Node) bool { return !limit.accepts(utils.NodeAlias(member)) })
		}
		return limit.impliedBy(n, key, v, wide.graph.nullable)
	}) {
		return equivalent
	}
	return constraintEffect(narrowing)
}

type useBound struct {
	keyword, token            string
	domain                    typeSet
	upper, exclusive, integer bool
	step                      *big.Rat
}

func boundExclusive(n *yaml.Node, key string, booleanFlags bool) bool {
	if !booleanFlags {
		return key == v3.ExclusiveMinimumLabel || key == v3.ExclusiveMaximumLabel
	}
	var flag *yaml.Node
	switch key {
	case v3.MinimumLabel:
		flag = usageField(n, v3.ExclusiveMinimumLabel)
	case v3.MaximumLabel:
		flag = usageField(n, v3.ExclusiveMaximumLabel)
	}
	return flag != nil && strings.EqualFold(flag.Value, "true")
}

func (l useBound) accepts(v *yaml.Node) bool {
	kind := literalType(v)
	if kind == 0 {
		// the token is numeric even when its exact value is unavailable.
		return l.domain != numberType
	}
	if kind&l.domain == 0 {
		return true
	}
	if l.domain == numberType {
		order, ok := schemavalue.NumericOrder(l.token, v.Value)
		return ok && (order == 0 && !l.exclusive || order != 0 && (order < 0) == l.upper)
	}
	length := len(v.Content)
	switch l.domain {
	case stringType:
		length = utf8.RuneCountInString(v.Value)
	case objectType:
		length /= 2
	}
	limit, err := strconv.Atoi(l.token)
	return err == nil && (l.upper && length <= limit || !l.upper && length >= limit)
}

func (l useBound) impliedBy(n *yaml.Node, key string, v *yaml.Node, booleanFlags bool) bool {
	if key != l.keyword {
		if l.domain != numberType || booleanFlags {
			return false
		}
		if l.upper && key != v3.MaximumLabel && key != v3.ExclusiveMaximumLabel ||
			!l.upper && key != v3.MinimumLabel && key != v3.ExclusiveMinimumLabel {
			return false
		}
	}
	exclusive := boundExclusive(n, key, booleanFlags)
	tight, ok := utils.ParseBoundedRat(l.token)
	other, valid := utils.ParseBoundedRat(v.Value)
	if !ok || !valid {
		return false
	}
	if l.step != nil {
		other.Quo(other, l.step)
		tight.Quo(tight, l.step)
	}
	order := other.Cmp(tight)
	if l.integer || l.step != nil {
		order = integerLimit(other, l.upper, exclusive).Cmp(integerLimit(tight, l.upper, l.exclusive))
	}
	if order == 0 {
		return l.integer || l.step != nil || !l.exclusive || exclusive
	}
	return (order < 0) == l.upper
}
