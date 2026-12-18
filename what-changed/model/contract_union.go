// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/pb33f/go-yaml"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/internal/schemavalue"
	"github.com/pb33f/libopenapi/utils"
)

// overlap in anyOf can hide a change but cannot reverse it. In oneOf,
// matching a second branch can instead make the instance invalid.
type unionGuard uint8

const (
	unmasked unionGuard = iota
	possibleMask
	fullyMasked
	complement
	unresolved
	deferredGuard
)

// for a single overlapping branch, keep the two nodes on the graph.
// The use only needs a small index into this comparison-local table.
type unionOverlap struct{ selected, other *yaml.Node }

type unionBranch struct {
	types                typeSet
	object, scalar, item *yaml.Node
	alternatives         []unionBranch
	tag, value           string
}

// visit each alternative with its own proof. Two overlapping object
// alternatives do not make a separate string alternative ambiguous.
func (w *usageWalker) walkUnion(value *yaml.Node, dir schemaDirection, exclusive bool) {
	seq := utils.NodeAlias(value)
	if w.graph == nil || exclusive || seq.Kind != yaml.SequenceNode {
		w.each(value, schemaObject, dir)
		return
	}
	// for small unions eager analysis avoids locks and a separate cache.
	// Wider unions would compare every pair even when no branch changed.
	if len(seq.Content) > 8 {
		g := w.graph
		u := &wideUnion{seq: seq, index: w.index, nullable: w.nullable, siblings: w.siblings}
		if w.edge.key == v3.AnyOfLabel {
			// reserve stable slots before concurrent traces can read the table.
			u.start = len(g.overlaps)
			g.overlaps = append(g.overlaps, make([]unionOverlap, len(seq.Content))...)
		}
		w.edge.guard, w.edge.overlap = deferredGuard, uint32(len(g.wide))
		g.wide = append(g.wide, u)
		w.each(seq, schemaObject, dir)
		return
	}
	branches := w.describeBranches(seq, true)
	for i, n := range seq.Content {
		w.edge.name = strconv.Itoa(i)
		guard, pair := w.branchGuard(branches, i, w.edge.key == v3.OneOfLabel, nil)
		w.edge.guard, w.edge.overlap = guard, 0
		if pair.selected != nil {
			w.graph.overlaps = append(w.graph.overlaps, pair)
			w.edge.overlap = uint32(len(w.graph.overlaps))
		}
		w.walk(n, schemaObject, dir)
	}
}

// wideUnion belongs to one document. Its walker resolves local references
// against that document and never shares mutable lookup state with a trace.
type wideUnion struct {
	mu                 sync.Mutex
	seq                *yaml.Node
	index              *index.SpecIndex
	nullable, siblings bool
	start              int
	branches           []unionBranch
	guards             []unionGuard
	targets            map[string]*yaml.Node
	fields             *unionFields
}

func (u *wideUnion) resolve(g *contractIndex, edge *useEdge) {
	i, _ := strconv.Atoi(edge.name)
	u.mu.Lock()
	defer u.mu.Unlock()
	oneOf := edge.key == v3.OneOfLabel
	if u.targets == nil {
		u.targets = make(map[string]*yaml.Node)
	}
	w := usageWalker{index: u.index, nullable: u.nullable, siblings: u.siblings, targets: u.targets}
	if u.branches == nil {
		u.branches = w.describeBranches(u.seq, true)
		u.guards = make([]unionGuard, len(u.branches))
		if !oneOf {
			u.fields = indexUnionFields(u.branches)
		}
		if oneOf || !w.independentObjects(u.branches, u.fields) {
			for j := range u.guards {
				u.guards[j] = deferredGuard
			}
		}
	}
	if u.guards[i] == deferredGuard {
		guard, pair := w.branchGuard(u.branches, i, oneOf, u.fields)
		u.guards[i] = guard
		if !oneOf {
			g.overlaps[u.start+i] = pair
		}
	}
	edge.guard, edge.overlap = u.guards[i], 0
	if !oneOf && g.overlaps[u.start+i].selected != nil {
		edge.overlap = uint32(u.start + i + 1)
	}
}

// inspect at most one nested union. Cycles, references with siblings
// and unrecognized shapes retain their conservative overlap result.
func (w *usageWalker) describeBranches(seq *yaml.Node, nested bool) []unionBranch {
	branches := make([]unionBranch, len(seq.Content))
	for i, n := range seq.Content {
		b := &branches[i]
		if types, ok := w.instanceTypes(n); ok {
			b.types = types
		}
		if ref := usageField(n, v3.RefLabel); ref != nil && len(n.Content) == 2 {
			n = w.localTarget(ref.Value)
		}
		if n == nil || n.Kind != yaml.MappingNode || usageField(n, v3.RefLabel) != nil {
			continue
		}
		if b.types == objectType {
			b.object = n
			if required := usageField(n, v3.RequiredLabel); required != nil {
				for _, key := range required.Content {
					if value, ok := requiredTag(n, key.Value); ok {
						b.tag, b.value = key.Value, value
						break
					}
				}
			}
		} else if b.types == arrayType {
			b.item = w.arrayItem(n)
		} else if b.types == stringType {
			b.scalar = n
		} else if b.types == 0 && nested && simpleShape(n, v3.AnyOfLabel) {
			if children := usageField(n, v3.AnyOfLabel); children != nil && children.Kind == yaml.SequenceNode {
				b.alternatives = w.describeBranches(children, false)
				// the union is bounded only if every child has a known type.
				for _, child := range b.alternatives {
					if child.types == 0 {
						b.types = 0
						break
					}
					b.types |= child.types
				}
			}
		}
	}
	return branches
}

// in an anyOf, a witness for an edit inside one property can omit
// unrelated fields. If every other branch requires such a field, none
// can mask the edit. This does not prove exclusivity for a oneOf.
func exposedAlternative(a, b unionBranch) bool {
	if a.tag != "" && a.tag == b.tag && a.value != b.value {
		return true
	}
	if len(a.alternatives) > 0 {
		for _, sub := range a.alternatives {
			if !exposedAlternative(sub, b) {
				return false
			}
		}
		return true
	}
	if len(b.alternatives) > 0 {
		for _, sub := range b.alternatives {
			if !exposedAlternative(a, sub) {
				return false
			}
		}
		return true
	}
	if a.object == nil || b.object == nil || !simpleShape(a.object, v3.TypeLabel, v3.RequiredLabel, v3.PropertiesLabel) {
		return false
	}
	fields := usageField(a.object, v3.PropertiesLabel)
	keys := usageField(b.object, v3.RequiredLabel)
	if keys == nil || keys.Kind != yaml.SequenceNode {
		return false
	}
	for _, key := range keys.Content {
		if usageField(fields, key.Value) != nil {
			continue
		}
		field := usageField(usageField(b.object, v3.PropertiesLabel), key.Value)
		if !conditionalField(field) {
			if required := usageField(a.object, v3.RequiredLabel); required != nil {
				for _, k := range required.Content {
					if k.Value == key.Value {
						return false
					}
				}
			}
			return true
		}
	}
	return false
}

func conditionalField(field *yaml.Node) bool {
	return field != nil && (usageField(field, v3.ReadOnlyLabel) != nil || usageField(field, v3.WriteOnlyLabel) != nil || usageField(field, v3.RefLabel) != nil)
}

// an open object can supply a value of the wrong type for a property
// declared only by its rival. Require a single overlapping rival, since
// the witness could satisfy a third alternative.
func permitsRejectedValue(a, b *yaml.Node) bool {
	if a == nil || b == nil || !simpleShape(a, v3.TypeLabel, v3.RequiredLabel, v3.PropertiesLabel) {
		return false
	}
	fields := usageField(a, v3.PropertiesLabel)
	for name, field := range keywordFields(usageField(b, v3.PropertiesLabel)) {
		if usageField(fields, name) != nil || conditionalField(field) {
			continue
		}
		if typ := usageField(field, v3.TypeLabel); typ != nil && utils.IsNodeStringValue(typ) {
			if _, ok := typeBit(typ.Value); ok {
				return true
			}
		}
	}
	return false
}

func simpleShape(n *yaml.Node, keys ...string) bool {
	for key := range keywordFields(n) {
		switch key {
		case "description", "title", "example", "deprecated":
			continue
		}
		if !strings.HasPrefix(key, "x-") && !slices.Contains(keys, key) {
			return false
		}
	}
	return true
}

// branchGuard distinguishes disjoint branches (unmasked), partial coverage
// (possibleMask), full coverage (fullyMasked), a reversed oneOf (complement)
// and incomplete proofs (unresolved). Wide unions use deferredGuard until a
// changed branch needs this check.
func (w *usageWalker) branchGuard(branches []unionBranch, i int, oneOf bool, fields *unionFields) (unionGuard, unionOverlap) {
	branch := branches[i]
	result := unmasked
	var rival *yaml.Node
	overlapping, covers := 0, 0
	for j, other := range branches {
		if i == j || branch.types != 0 && other.types != 0 && branch.types&other.types == 0 {
			continue
		}
		if branch.tag != "" && branch.tag == other.tag && branch.value != other.value {
			continue
		}
		overlapping++
		rival = other.object
		if branch.scalar != nil {
			rival = other.scalar
		}
		if !oneOf && (exposedAlternative(branch, other) ||
			w.separateItems(branch.item, other.item) ||
			len(branches) > 2 && w.rejectsExtraNull(branch.object, other.object, branches, fields)) {
			continue
		}
		if branch.object != nil && other.object != nil {
			tagged := coversObject(other.object, branch.object)
			if branch.object == other.object || tagged && coversObject(branch.object, other.object) {
				if !oneOf {
					continue
				}
				if len(branches) == 2 {
					return fullyMasked, unionOverlap{}
				}
			} else if tagged || oneOf && w.broaderObject(other.object, branch.object) {
				if !oneOf {
					return fullyMasked, unionOverlap{}
				}
				covers++
				if covers >= 2 {
					// every affected instance already matches at least two
					// other branches and cannot satisfy exactly one.
					return fullyMasked, unionOverlap{}
				}
				continue
			}
		}
		if oneOf {
			if !exposedAlternative(branch, other) {
				result = unresolved
			}
			continue
		}
		result = possibleMask
	}
	if oneOf && overlapping > 0 {
		if covers == 1 && result != unresolved {
			// only the cover matches outside the selected branch. Each
			// other alternative can be rejected by omitting extra fields.
			return complement, unionOverlap{}
		}
		return unresolved, unionOverlap{}
	}
	if !oneOf && overlapping == 1 && rival != nil && branch.scalar != nil && emptyStringOnly(rival) {
		return result, unionOverlap{branch.scalar, rival}
	}
	if !oneOf && overlapping == 1 && branch.object != nil && rival != nil {
		if result == possibleMask && permitsRejectedValue(branch.object, rival) {
			result = unmasked
		}
		return result, unionOverlap{branch.object, rival}
	}
	return result, unionOverlap{}
}

// A required, single-valued string property is a witness of disjointness
// even when no OpenAPI discriminator has been declared.
func requiredTag(object *yaml.Node, key string) (string, bool) {
	required := usageField(object, v3.RequiredLabel)
	if required == nil || required.Kind != yaml.SequenceNode {
		return "", false
	}
	for _, name := range required.Content {
		if name.Value != key {
			continue
		}
		field := usageField(usageField(object, v3.PropertiesLabel), key)
		if conditionalField(field) {
			return "", false
		}
		values := usageField(field, v3.EnumLabel)
		if values != nil && values.Kind == yaml.SequenceNode && len(values.Content) == 1 && utils.IsNodeStringValue(values.Content[0]) {
			return utils.NodeAlias(values.Content[0]).Value, true
		}
		break
	}
	return "", false
}

// prove containment only for an open object that requires a tag and
// imposes no other constraints. Extra validation keywords invalidate it.
func coversObject(cover, branch *yaml.Node) bool {
	fields, required := usageField(cover, v3.PropertiesLabel), usageField(cover, v3.RequiredLabel)
	if len(cover.Content) != 6 || fields == nil || len(fields.Content) != 2 || required == nil || len(required.Content) != 1 {
		return false
	}
	key := fields.Content[0].Value
	x, ok := requiredTag(cover, key)
	if !ok {
		return false
	}
	y, ok := requiredTag(branch, key)
	if !ok || x != y {
		return false
	}
	for keyword, value := range keywordFields(fields.Content[1]) {
		switch keyword {
		case v3.TypeLabel:
			if value.Value != "string" {
				return false
			}
		case v3.EnumLabel:
		default:
			return false
		}
	}
	return true
}

// an open object also covers a more restrictive alternative when all its
// fields have identical local constraints and it requires no extra keys.
func matchingFieldsCover(cover, branch *yaml.Node) bool {
	if !simpleShape(cover, v3.TypeLabel, v3.RequiredLabel, v3.PropertiesLabel) {
		return false
	}
	if required := usageField(cover, v3.RequiredLabel); required != nil {
		keys := usageField(branch, v3.RequiredLabel)
		if keys == nil || required.Kind != yaml.SequenceNode || keys.Kind != yaml.SequenceNode {
			return false
		}
		for _, k := range required.Content {
			if !utils.IsNodeStringValue(k) || !slices.ContainsFunc(keys.Content, func(n *yaml.Node) bool {
				return utils.IsNodeStringValue(n) && utils.NodeAlias(n).Value == utils.NodeAlias(k).Value
			}) {
				return false
			}
		}
	}
	fields := usageField(branch, v3.PropertiesLabel)
	for key, field := range keywordFields(usageField(cover, v3.PropertiesLabel)) {
		other := usageField(fields, key)
		if other == nil || !simpleShape(field, v3.TypeLabel, v3.NullableLabel, v3.EnumLabel, v3.MinLengthLabel, v3.MaxLengthLabel) {
			return false
		}
		if value := schemavalue.Encode(field); value == "" || value != schemavalue.Encode(other) {
			return false
		}
	}
	return true
}

// reuse one proof across consecutive operations that reach the same pair.
type overlapProof struct {
	pair    unionOverlap
	covered bool
}

// for a narrowing the original instance must escape the new siblings.
// For a widening the opposite holds. A sibling can itself gain a required
// field even if the original alternatives completely overlapped.
func (p *overlapProof) guard(accepting, rejecting useSite, property string) unionGuard {
	if accepting.negated || accepting.overlap == 0 || rejecting.overlap == 0 {
		return possibleMask
	}
	left := accepting.graph.overlaps[accepting.overlap-1]
	right := rejecting.graph.overlaps[rejecting.overlap-1]
	selected, other := left.selected, right.other
	if accepting.scope == selected || rejecting.scope == right.selected {
		if accepting.scope == selected && rejecting.scope == right.selected && emptyStringOnly(left.other) && emptyStringOnly(other) {
			return lengthGuard(selected, right.selected, property)
		}
		return possibleMask
	}
	if rejecting.mask == unmasked && exposedAlternative(unionBranch{object: selected}, unionBranch{object: other}) {
		return unmasked
	}
	if accepting.mask == possibleMask && rejecting.mask == possibleMask && accepting.graph.nullable == rejecting.graph.nullable {
		if pair := (unionOverlap{selected, other}); pair != p.pair {
			p.pair, p.covered = pair, matchingFieldsCover(other, selected)
		}
		if p.covered {
			return fullyMasked
		}
		// changes inside a member may leave independent fields free
		// to reject the rival, even when both objects declare them.
		if accepting.scope != nil && !accepting.graph.aliases {
			if _, escapes := nestedEscape(selected, other, accepting.scope, 4); escapes {
				return unmasked
			}
		}
	}
	return possibleMask
}

func emptyStringOnly(n *yaml.Node) bool {
	if limit := usageField(n, v3.MaxLengthLabel); limit != nil && limit.Value == "0" {
		t := usageField(n, v3.TypeLabel)
		return t != nil && t.Value == "string" && simpleShape(n, v3.TypeLabel, v3.MaxLengthLabel)
	}
	enum := usageField(n, v3.EnumLabel)
	return enum != nil && enum.Kind == yaml.SequenceNode && len(enum.Content) == 1 &&
		utils.IsNodeStringValue(enum.Content[0]) && utils.NodeAlias(enum.Content[0]).Value == "" &&
		simpleShape(n, v3.TypeLabel, v3.EnumLabel)
}

// an empty-string alternative fills the gap at length zero. Compare
// the remaining nonempty lengths independently for each changed bound.
func lengthGuard(accept, reject *yaml.Node, property string) unionGuard {
	if property != v3.MinLengthLabel && property != v3.MaxLengthLabel {
		return possibleMask
	}
	if !simpleShape(accept, v3.TypeLabel, v3.MinLengthLabel, v3.MaxLengthLabel) ||
		!simpleShape(reject, v3.TypeLabel, v3.MinLengthLabel, v3.MaxLengthLabel) {
		return possibleMask
	}
	lo, hi, ok := stringLengths(accept)
	minReject, maxReject, valid := stringLengths(reject)
	if !ok || !valid {
		return possibleMask
	}
	lo = max(1, lo)
	if property == v3.MinLengthLabel && lo <= hi && lo < minReject ||
		property == v3.MaxLengthLabel && lo <= hi && hi > maxReject {
		return unmasked
	}
	return fullyMasked
}

// follow only inline, open objects to the changed schema. An independent
// sibling can be omitted or use a literal that the rival rejects. Bound
// the search and leave references and coupled constraints undecided.
func nestedEscape(selected, rival, leaf *yaml.Node, depth int) (found, escapes bool) {
	if selected == leaf {
		return true, false
	}
	if depth == 0 || !openObject(selected) || !openObject(rival) {
		return false, false
	}
	fields := usageField(selected, v3.PropertiesLabel)
	others := usageField(rival, v3.PropertiesLabel)
	for name, field := range keywordFields(fields) {
		reached, escaped := nestedEscape(field, usageField(others, name), leaf, depth-1)
		if escaped {
			return true, true
		}
		if !reached {
			continue
		}
		required := usageField(rival, v3.RequiredLabel)
		if required == nil {
			return true, false
		}
		for _, key := range required.Content {
			if key.Value == name || !utils.IsNodeStringValue(key) {
				continue
			}
			a, b := usageField(fields, key.Value), usageField(others, key.Value)
			if conditionalField(a) || conditionalField(b) {
				continue
			}
			if !requiresField(selected, key.Value) || distinctStringMember(a, b) {
				return true, true
			}
		}
		return true, false
	}
	return false, false
}

func requiresField(n *yaml.Node, name string) bool {
	keys := usageField(n, v3.RequiredLabel)
	return keys != nil && keys.Kind == yaml.SequenceNode && slices.ContainsFunc(keys.Content, func(k *yaml.Node) bool {
		return utils.IsNodeStringValue(k) && utils.NodeAlias(k).Value == name
	})
}

func openObject(n *yaml.Node) bool {
	t := usageField(n, v3.TypeLabel)
	return t != nil && t.Value == "object" && simpleShape(n, v3.TypeLabel, v3.RequiredLabel, v3.PropertiesLabel)
}

func distinctStringMember(a, b *yaml.Node) bool {
	domain, other := usageField(a, v3.EnumLabel), usageField(b, v3.EnumLabel)
	t := usageField(a, v3.TypeLabel)
	if domain == nil || other == nil || domain.Kind != yaml.SequenceNode || other.Kind != yaml.SequenceNode ||
		t == nil || t.Value != "string" || !simpleShape(a, v3.TypeLabel, v3.EnumLabel, v3.MinLengthLabel, v3.MaxLengthLabel) {
		return false
	}
	lo, hi, ok := stringLengths(a)
	if !ok {
		return false
	}
	for _, v := range domain.Content {
		length := uint64(utf8.RuneCountInString(utils.NodeAlias(v).Value))
		if !utils.IsNodeStringValue(v) || length < lo || length > hi {
			continue
		}
		if !slices.ContainsFunc(other.Content, func(o *yaml.Node) bool {
			return utils.IsNodeStringValue(o) && utils.NodeAlias(o).Value == utils.NodeAlias(v).Value
		}) {
			return true
		}
	}
	return false
}

func stringLengths(n *yaml.Node) (uint64, uint64, bool) {
	lo, hi := uint64(0), ^uint64(0)
	for key, v := range keywordFields(n) {
		if key != v3.MinLengthLabel && key != v3.MaxLengthLabel {
			continue
		}
		limit, err := strconv.ParseUint(v.Value, 10, 63)
		if err != nil {
			return 0, 0, false
		}
		if key == v3.MinLengthLabel {
			lo = limit
		} else {
			hi = limit
		}
	}
	return lo, hi, true
}

// A singleton array witnesses an item change if the item can escape
// the other item schema. Empty arrays do not establish exclusivity.
func (w *usageWalker) arrayItem(n *yaml.Node) *yaml.Node {
	if !simpleShape(n, v3.TypeLabel, v3.ItemsLabel) {
		return nil
	}
	item := usageField(n, v3.ItemsLabel)
	if ref := usageField(item, v3.RefLabel); ref != nil && len(item.Content) == 2 && ref.Kind == yaml.ScalarNode {
		item = w.localTarget(ref.Value)
	}
	if openObject(item) {
		return item
	}
	return nil
}

// required item fields may refer to a schema. An unresolved reference
// or conditional property cannot prove that omission rejects the item.
func (w *usageWalker) separateItems(a, b *yaml.Node) bool {
	if a == nil || b == nil {
		return false
	}
	keys := usageField(b, v3.RequiredLabel)
	if keys == nil || keys.Kind != yaml.SequenceNode {
		return false
	}
	for _, k := range keys.Content {
		if usageField(usageField(a, v3.PropertiesLabel), k.Value) != nil || requiresField(a, k.Value) {
			continue
		}
		field := usageField(usageField(b, v3.PropertiesLabel), k.Value)
		if ref := usageField(field, v3.RefLabel); ref != nil && len(field.Content) == 2 {
			if field = w.localTarget(ref.Value); field == nil {
				continue
			}
		}
		if !conditionalField(field) {
			return true
		}
	}
	return false
}

// index the required names once. A shared edit may visit every alternative,
// so scanning the entire union again for each pair would be cubic.
type unionField struct {
	count    int
	required bool
}
type unionFields struct {
	fields  map[string]unionField
	unknown bool
}

func indexUnionFields(branches []unionBranch) *unionFields {
	index := &unionFields{fields: make(map[string]unionField)}
	for _, b := range branches {
		if b.object == nil {
			if b.types == 0 || b.types&objectType != 0 {
				index.unknown = true
				break
			}
			continue
		}
		if keys := usageField(b.object, v3.RequiredLabel); keys != nil {
			for _, key := range keys.Content {
				name := utils.NodeAlias(key).Value
				f := index.fields[name]
				f.required = true
				index.fields[name] = f
			}
		}
		for name := range keywordFields(usageField(b.object, v3.PropertiesLabel)) {
			f := index.fields[name]
			f.count++
			index.fields[name] = f
		}
	}
	return index
}

// if every open object has its own non-null field, setting all
// rivals' private fields to null rejects them simultaneously. Required
// only demands presence. The selected branch has no type for those keys.
func (w *usageWalker) independentObjects(branches []unionBranch, index *unionFields) bool {
	if index.unknown {
		return false
	}
	for _, b := range branches {
		if b.object == nil || !openObject(b.object) {
			return false
		}
		unique := false
		for name, field := range keywordFields(usageField(b.object, v3.PropertiesLabel)) {
			f := index.fields[name]
			if f.count != 1 || conditionalField(field) {
				continue
			}
			if types, ok := w.instanceTypes(field); ok && types&nullType == 0 {
				unique = true
				break
			}
		}
		if !unique {
			return false
		}
	}
	return true
}

// use null for extra fields that no alternative requires. This choice
// cannot conflict with a required-field omission used to escape another
// rival. A conditional field or a nullable type provides no such proof.
func (w *usageWalker) rejectsExtraNull(a, b *yaml.Node, branches []unionBranch, index *unionFields) bool {
	if a == nil || b == nil || !openObject(a) {
		return false
	}
	fields := usageField(a, v3.PropertiesLabel)
	for name, field := range keywordFields(usageField(b, v3.PropertiesLabel)) {
		if conditionalField(field) || usageField(fields, name) != nil || requiresField(a, name) {
			continue
		}
		if types, ok := w.instanceTypes(field); !ok || types&nullType != 0 {
			continue
		}
		if index != nil {
			if !index.unknown && !index.fields[name].required {
				return true
			}
			continue
		}
		if !slices.ContainsFunc(branches, func(branch unionBranch) bool {
			return branch.object == nil && (branch.types == 0 || branch.types&objectType != 0) || requiresField(branch.object, name)
		}) {
			return true
		}
	}
	return false
}

// A broader open object accepts every instance of the selected branch
// when it needs fewer fields and imposes no tighter field constraints.
// Do not treat equality as an independent, strict cover.
func (w *usageWalker) broaderObject(cover, branch *yaml.Node) bool {
	if !openObject(cover) || !openObject(branch) {
		return false
	}
	needs, keys := usageField(cover, v3.RequiredLabel), usageField(branch, v3.RequiredLabel)
	if keys == nil || keys.Kind != yaml.SequenceNode || len(keys.Content) == 0 {
		return false
	}
	if needs != nil {
		if needs.Kind != yaml.SequenceNode || len(needs.Content) >= len(keys.Content) {
			return false
		}
		for _, key := range needs.Content {
			if !utils.IsNodeStringValue(key) || !requiresField(branch, key.Value) {
				return false
			}
		}
	}
	fields := usageField(branch, v3.PropertiesLabel)
	for name, field := range keywordFields(usageField(cover, v3.PropertiesLabel)) {
		selected := usageField(fields, name)
		if selected == nil || !w.fieldContains(field, selected) {
			return false
		}
	}
	return true
}

func (w *usageWalker) fieldContains(cover, selected *yaml.Node) bool {
	if ref := usageField(cover, v3.RefLabel); ref != nil {
		target := usageField(selected, v3.RefLabel)
		return len(cover.Content) == 2 && len(selected.Content) == 2 && target != nil && ref.Kind == yaml.ScalarNode &&
			target.Kind == yaml.ScalarNode && ref.Value == target.Value && strings.HasPrefix(ref.Value, "#/") && w.localTarget(ref.Value) != nil
	}
	if !simpleShape(cover, v3.TypeLabel, v3.NullableLabel, v3.FormatLabel) ||
		!simpleShape(selected, v3.TypeLabel, v3.NullableLabel, v3.FormatLabel) {
		return false
	}
	x, ok := w.instanceTypes(cover)
	y, valid := w.instanceTypes(selected)
	if !ok || !valid || y&x != y {
		return false
	}
	format := usageField(cover, v3.FormatLabel)
	other := usageField(selected, v3.FormatLabel)
	return format == nil || other != nil && format.Value == other.Value
}
