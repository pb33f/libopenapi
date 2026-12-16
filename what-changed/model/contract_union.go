// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"slices"
	"strconv"
	"strings"

	"github.com/pb33f/go-yaml"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/internal/schemavalue"
	"github.com/pb33f/libopenapi/utils"
)

// Overlap in anyOf can hide a change but cannot reverse it. In oneOf,
// matching a second branch can instead make the instance invalid.
type unionGuard uint8

const (
	unmasked unionGuard = iota
	possibleMask
	fullyMasked
	complement
	unresolved
)

// For a single overlapping object, keep the two nodes on the graph.
// The use only needs a small index into this comparison-local table.
type objectOverlap struct{ selected, other *yaml.Node }

type unionBranch struct {
	types        typeSet
	object       *yaml.Node
	alternatives []unionBranch
	tag, value   string
}

// Visit each alternative with its own proof. Two overlapping object
// alternatives do not make a separate string alternative ambiguous.
func (w *usageWalker) walkUnion(value *yaml.Node, dir schemaDirection, exclusive bool) {
	seq := utils.NodeAlias(value)
	if w.graph == nil || exclusive || seq.Kind != yaml.SequenceNode {
		w.each(value, schemaObject, dir)
		return
	}
	branches := w.describeBranches(seq, true)
	for i, n := range seq.Content {
		w.edge.name = strconv.Itoa(i)
		w.edge.guard, w.edge.overlap = w.branchGuard(branches, i, w.edge.key == v3.OneOfLabel)
		w.walk(n, schemaObject, dir)
	}
}

// Inspect at most one nested union. Cycles, references with siblings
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
		} else if b.types == 0 && nested && simpleShape(n, v3.AnyOfLabel) {
			if children := usageField(n, v3.AnyOfLabel); children != nil && children.Kind == yaml.SequenceNode {
				b.alternatives = w.describeBranches(children, false)
			}
		}
	}
	return branches
}

// In an anyOf, a witness for an edit inside one property can omit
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

// An open object can supply a value of the wrong type for a property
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

func (w *usageWalker) branchGuard(branches []unionBranch, i int, oneOf bool) (unionGuard, uint32) {
	branch := branches[i]
	result := unmasked
	var rival *yaml.Node
	overlapping := 0
	for j, other := range branches {
		if i == j || branch.types != 0 && other.types != 0 && branch.types&other.types == 0 {
			continue
		}
		if branch.tag != "" && branch.tag == other.tag && branch.value != other.value {
			continue
		}
		overlapping++
		rival = other.object
		if !oneOf && exposedAlternative(branch, other) {
			continue
		}
		if branch.object != nil && other.object != nil {
			if branch.object == other.object || coversObject(other.object, branch.object) && coversObject(branch.object, other.object) {
				// Duplicate alternatives admit the same set once under
				// anyOf. A two-way oneOf with identical branches is empty.
				if oneOf && len(branches) == 2 {
					return fullyMasked, 0
				}
				if !oneOf {
					continue
				}
			} else if coversObject(other.object, branch.object) {
				if !oneOf {
					return fullyMasked, 0
				}
				if len(branches) == 2 {
					return complement, 0
				}
			}
		}
		if oneOf {
			return unresolved, 0
		}
		result = possibleMask
	}
	if !oneOf && overlapping == 1 && branch.object != nil && rival != nil {
		if result == possibleMask && permitsRejectedValue(branch.object, rival) {
			result = unmasked
		}
		w.graph.overlaps = append(w.graph.overlaps, objectOverlap{branch.object, rival})
		return result, uint32(len(w.graph.overlaps))
	}
	return result, 0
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

// Prove containment only for an open object that requires a tag and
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

// An open object also covers a more restrictive alternative when all its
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

// Reuse one proof across consecutive operations that reach the same pair.
type overlapProof struct {
	pair    objectOverlap
	covered bool
}

// For a narrowing the original instance must escape the new siblings.
// For a widening the opposite holds. A sibling can itself gain a required
// field even if the original alternatives completely overlapped.
func (p *overlapProof) guard(accepting, rejecting useSite) unionGuard {
	if accepting.negated || accepting.overlap == 0 || rejecting.overlap == 0 {
		return possibleMask
	}
	selected := accepting.graph.overlaps[accepting.overlap-1].selected
	other := rejecting.graph.overlaps[rejecting.overlap-1].other
	if rejecting.mask == unmasked && exposedAlternative(unionBranch{object: selected}, unionBranch{object: other}) {
		return unmasked
	}
	if accepting.mask == possibleMask && rejecting.mask == possibleMask && accepting.graph.nullable == rejecting.graph.nullable {
		if pair := (objectOverlap{selected, other}); pair != p.pair {
			p.pair, p.covered = pair, matchingFieldsCover(other, selected)
		}
		if p.covered {
			return fullyMasked
		}
	}
	return possibleMask
}
