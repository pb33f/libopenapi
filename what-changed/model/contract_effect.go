// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low"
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

// A YAML merge gives the built schema a new mapping. The graph links the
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

func (d documentComparison) classifySchema(old, next *base.Schema, changes []*Change, retarget bool) {
	if d.indexes == nil || old == nil || next == nil {
		return
	}
	var l, r []useSite
	var fields *propertyIndex
	var oldMasks, nextMasks enumMasks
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
			if retarget {
				l = left.schemaSites(old, &retargetMatch{right, next.RootNode})
				r = right.schemaSites(next, &retargetMatch{left, old.RootNode})
			} else {
				l, r = left.schemaSites(old, nil), right.schemaSites(next, nil)
			}
			if len(l) == 0 || len(r) == 0 {
				return
			}
			// Even a single bound edit can test an entire enum against
			// the same sibling constraint in sameFiniteDomain.
			if len(old.Enum.Value) > 1 {
				oldMasks = make(enumMasks)
			}
			if len(next.Enum.Value) > 1 {
				nextMasks = make(enumMasks)
			}
		}
		if fields == nil && (ch.Property == v3.RequiredLabel || ch.Property == v3.PropertiesLabel) {
			fields = &propertyIndex{old: exactFields(old), next: exactFields(next)}
		}
		// A run of references to the same value can share the constraint
		// evaluation. A local restriction or a different flow starts a new run.
		var lastOld, lastNew *yaml.Node
		var lastFlow, result string
		d.classify(ch, CompSchema, l, r, func(a, b useSite) string {
			if a.scope == nil {
				a.scope = old.RootNode
			}
			if b.scope == nil {
				b.scope = next.RootNode
			}
			if a.scope != lastOld || b.scope != lastNew || a.flow != lastFlow {
				lastOld, lastNew, lastFlow = a.scope, b.scope, a.flow
				a.masks, b.masks = oldMasks, nextMasks
				result = schemaEffect(ch, old, next, fields, a, b)
			}
			return result
		})
	}
}

func (d documentComparison) classify(ch *Change, component string, left, right []useSite, effect func(useSite, useSite) string) {
	if len(left) == 0 || len(right) == 0 {
		return
	}
	uses := make([]ChangeUse, 0, len(left))
	// Keep each change self-contained and allocate its locations together.
	type location struct {
		context                          ChangeContext
		oldLine, oldColumn, line, column int
	}
	positions := make([]location, len(left))
	breaking := false
	var proof overlapProof
	// Match retained uses by operation and parameter identity. Added and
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
		if !a.uncertain && !b.uncertain && a.negated == b.negated && (a.mask == fullyMasked) == (b.mask == fullyMasked) {
			change = effect(a, b)
			// Exactly-one validation can mask or reverse a set change.
			// A client still loses a named response member. Check its
			// visibility before the union changes the set direction.
			removedOutput = a.exactOne && b.exactOne && a.flow == "output" && change == wider &&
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
		breaks := change == replaced || change == narrower && a.flow == "input" || change == wider && a.flow == "output"
		if change == unknownEffect {
			breaks = ch.Breaking
		} else if change != equivalent && (a.mask == possibleMask || b.mask == possibleMask) {
			// An overlapping anyOf can hide the edit. Preserve a safe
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
		u := ChangeUse{At: b.at, Flow: a.flow, Effect: change, Breaking: breaks, References: b.refs}
		// Copy positions so a retained report cannot pin an entire parser slab.
		pos := &positions[len(uses)]
		pos.oldLine, pos.oldColumn, pos.line, pos.column = a.node.Line, a.node.Column, b.node.Line, b.node.Column
		pos.context = ChangeContext{OriginalLine: &pos.oldLine, OriginalColumn: &pos.oldColumn, NewLine: &pos.line, NewColumn: &pos.column}
		u.Context = &pos.context
		if b.at != b.identity {
			u.Identity = b.identity
		}
		if a.at != b.at {
			u.OriginalAt = a.at
		}
		uses = append(uses, u)
		breaking = breaking || breaks
	}
	if len(uses) == 0 {
		return
	}
	ch.Uses = &uses
	// Required already checks both directions and closed objects. Keep its
	// conservative verdict when a parent applicator can change that proof.
	if ch.Property == v3.RequiredLabel && ch.Breaking && !breaking {
		for i := range uses {
			if uses[i].Effect != equivalent {
				uses[i].Effect = unknownEffect
				uses[i].Breaking = true
				breaking = true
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

// An explicit action equal to the default must also override the per-use
// verdict. Merge keeps the action pointer for each inherited field.
func (rules *BreakingRulesConfig) explicitAction(component, property string, kind int) *bool {
	if rules == nil {
		return nil
	}
	rule := rules.GetRule(component, property)
	if rule == nil {
		return nil
	}
	base := GenerateDefaultBreakingRules().inherited[component+"."+property]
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

func schemaEffect(ch *Change, old, next *base.Schema, fields *propertyIndex, a, b useSite) string {
	added := ch.ChangeType == PropertyAdded || ch.ChangeType == ObjectAdded
	switch ch.Property {
	case v3.RequiredLabel:
		name := ch.New
		if !added {
			name = ch.Original
		}
		if hiddenProperty(fields.old[name], a.flow) && hiddenProperty(fields.next[name], b.flow) {
			return equivalent
		}
		if added && a.flow == "output" && fields.old[name] == nil && (restrictsProperties(old.AdditionalProperties.Value) || restrictsProperties(old.UnevaluatedProperties.Value)) {
			if ch.Breaking {
				return replaced
			}
		}
		return constraintEffect(added)
	case v3.PropertiesLabel:
		// A property edit belongs to the containing object. The new or
		// removed child has no counterpart on the other side of the diff.
		field := fields.next[ch.New]
		if !added {
			field = fields.old[ch.Original]
		}
		if field == nil || (added && ch.NewObject != field) || (!added && ch.OriginalObject != field) {
			return ""
		}
		if hiddenProperty(field, a.flow) {
			return equivalent
		}
		// On an open object the named request contract gains an accepted
		// field. In a response the new declaration constrains that field.
		// This also applies to references and composed schemas. Required
		// membership has its own edit and compatibility check.
		if !added || (!restrictsProperties(old.AdditionalProperties.Value) &&
			old.PatternProperties.Value == nil && old.UnevaluatedProperties.IsEmpty()) {
			if a.flow == "input" {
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
		// A required addition on a closed object already carries this break.
		for _, v := range next.Required.Value {
			if v.Value == ch.New {
				return ""
			}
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
	case v3.NullableLabel:
		// Nullable changes only membership of null. A simultaneous type
		// replacement has its own edit and must not be attributed twice.
		if a.graph.nullable == b.graph.nullable {
			if !a.graph.nullable {
				return equivalent
			}
			null := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
			before := old.Nullable.Value && !old.Type.IsEmpty() && !a.excludes(nil, null)
			after := next.Nullable.Value && !next.Type.IsEmpty() && !b.excludes(nil, null)
			return booleanEffect(after, before)
		}
		// A dialect migration can encode the same nullability in type.
		fallthrough
	case v3.TypeLabel:
		if sameFiniteDomain(old, next, a, b) {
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
		return boundEffect(ch, old, next, a, b, added)
	}
}

// Compare the allowed members of a fixed scalar enum when another
// constraint changes. The same bound can be redundant at just one use.
func sameFiniteDomain(old, next *base.Schema, a, b useSite) bool {
	if len(old.Enum.Value) == 0 || !slices.EqualFunc(old.Enum.Value, next.Enum.Value, func(x, y low.ValueReference[*yaml.Node]) bool {
		return x.Value.Kind == yaml.ScalarNode && y.Value.Kind == yaml.ScalarNode && x.Value.Value == y.Value.Value && x.Value.Tag == y.Value.Tag
	}) {
		return false
	}
	// The values are equal, but sibling enum masks are indexed by the
	// member nodes in their own document. Keep each lookup on its side.
	for i, v := range old.Enum.Value {
		if a.excludes(old.RootNode, v.Value) != b.excludes(next.RootNode, next.Enum.Value[i].Value) {
			return false
		}
	}
	return true
}

func boundEffect(ch *Change, old, next *base.Schema, a, b useSite, added bool) string {
	switch ch.Property {
	case v3.MinLengthLabel, v3.MaxLengthLabel, v3.MinimumLabel, v3.MaximumLabel, v3.ExclusiveMinimumLabel, v3.ExclusiveMaximumLabel:
		if sameFiniteDomain(old, next, a, b) {
			return equivalent
		}
	}
	// OpenAPI 3.0 uses switches on minimum and maximum. An absent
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
	x, ok := a.types(old)
	y, valid := b.types(next)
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
}

type propertyIndex struct{ old, next map[string]*base.SchemaProxy }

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
			return flow == "input" && field.ReadOnly.Value || flow == "output" && field.WriteOnly.Value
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

// A single schema comparison can produce many member edits. Intersect each
// sibling enum once per side, never sharing mutable state between comparisons.
type enumMasks map[*yaml.Node]map[*yaml.Node]bool

func (m enumMasks) contains(declaration, mask, value *yaml.Node, members []*yaml.Node) bool {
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
func (s useSite) excludes(declaration, value *yaml.Node) bool {
	value = utils.NodeAlias(value)
	return s.anyConjunct(func(n *yaml.Node, key string, v *yaml.Node) bool {
		switch key {
		case v3.TypeLabel:
			if types, ok := s.types(n); ok && types&literalType(value) == 0 {
				return true
			}
		case v3.EnumLabel, v3.ConstLabel:
			if n == declaration && key == v3.EnumLabel {
				return false
			}
			members := v.Content
			if key == v3.ConstLabel {
				members = []*yaml.Node{v}
			}
			if !s.masks.contains(declaration, v, value, members) {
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
			if utils.IsNodeNumberValue(value) && rejectsNumber(n, key, v, value, s.graph.nullable) {
				return true
			}
		}
		return false
	})
}

// Follow only constraints on the same instance. A property, item or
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

func rejectsNumber(schema *yaml.Node, keyword string, bound, value *yaml.Node, booleanExclusives bool) bool {
	order, ok := schemavalue.NumericOrder(bound.Value, value.Value)
	if !ok {
		return false
	}
	lower := keyword == v3.MinimumLabel || keyword == v3.ExclusiveMinimumLabel
	if order != 0 {
		return (order < 0) == lower
	}
	if !booleanExclusives {
		return keyword == v3.ExclusiveMinimumLabel || keyword == v3.ExclusiveMaximumLabel
	}
	flag := v3.ExclusiveMaximumLabel
	if lower {
		flag = v3.ExclusiveMinimumLabel
	}
	v := usageField(schema, flag)
	return v != nil && strings.EqualFold(v.Value, "true")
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

// A bound matters only if the less restrictive side permits a value beyond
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
				types, ok := wide.types(n)
				limit.integer = limit.integer || ok && types&numberType == integerType
			case v3.MultipleOfLabel:
				if step, ok := utils.ParseBoundedRat(v.Value); ok && step.Sign() > 0 {
					limit.step = step
				}
			}
			return false
		})
		// If p/q is in lowest terms, its integer multiples that are
		// themselves integers are exactly the multiples of p.
		if limit.integer && limit.step != nil {
			limit.step.SetInt(limit.step.Num())
		}
	}
	if wide.anyConjunct(func(n *yaml.Node, key string, v *yaml.Node) bool {
		switch key {
		case v3.TypeLabel:
			types, ok := wide.types(n)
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
	if literalType(v)&l.domain == 0 {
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
