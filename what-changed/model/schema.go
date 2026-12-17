// Copyright 2022-2025 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low"
	"github.com/pb33f/libopenapi/datamodel/low/base"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/internal/schemavalue"
	"github.com/pb33f/libopenapi/orderedmap"
	"github.com/pb33f/libopenapi/utils"
)

// SchemaChanges represent all changes to a base.Schema OpenAPI object. These changes are represented
// by all versions of OpenAPI.
//
// Any additions or removals to slice based results will be recorded in the PropertyChanges of the parent
// changes, and not the child for example, adding a new schema to `anyOf` will create a new change result in
// PropertyChanges.Changes, and not in the AnyOfChanges property.
type SchemaChanges struct {
	*PropertyChanges
	DiscriminatorChanges        *DiscriminatorChanges     `json:"discriminator,omitempty" yaml:"discriminator,omitempty"`
	AllOfChanges                []*SchemaChanges          `json:"allOf,omitempty" yaml:"allOf,omitempty"`
	AnyOfChanges                []*SchemaChanges          `json:"anyOf,omitempty" yaml:"anyOf,omitempty"`
	OneOfChanges                []*SchemaChanges          `json:"oneOf,omitempty" yaml:"oneOf,omitempty"`
	PrefixItemsChanges          []*SchemaChanges          `json:"prefixItems,omitempty" yaml:"prefixItems,omitempty"`
	NotChanges                  *SchemaChanges            `json:"not,omitempty" yaml:"not,omitempty"`
	ItemsChanges                *SchemaChanges            `json:"items,omitempty" yaml:"items,omitempty"`
	SchemaPropertyChanges       map[string]*SchemaChanges `json:"properties,omitempty" yaml:"properties,omitempty"`
	ExternalDocChanges          *ExternalDocChanges       `json:"externalDoc,omitempty" yaml:"externalDoc,omitempty"`
	XMLChanges                  *XMLChanges               `json:"xml,omitempty" yaml:"xml,omitempty"`
	ExtensionChanges            *ExtensionChanges         `json:"extensions,omitempty" yaml:"extensions,omitempty"`
	AdditionalPropertiesChanges *SchemaChanges            `json:"additionalProperties,omitempty" yaml:"additionalProperties,omitempty"`

	// 3.1 specifics
	IfChanges                    *SchemaChanges            `json:"if,omitempty" yaml:"if,omitempty"`
	ElseChanges                  *SchemaChanges            `json:"else,omitempty" yaml:"else,omitempty"`
	ThenChanges                  *SchemaChanges            `json:"then,omitempty" yaml:"then,omitempty"`
	PropertyNamesChanges         *SchemaChanges            `json:"propertyNames,omitempty" yaml:"propertyNames,omitempty"`
	ContainsChanges              *SchemaChanges            `json:"contains,omitempty" yaml:"contains,omitempty"`
	UnevaluatedItemsChanges      *SchemaChanges            `json:"unevaluatedItems,omitempty" yaml:"unevaluatedItems,omitempty"`
	UnevaluatedPropertiesChanges *SchemaChanges            `json:"unevaluatedProperties,omitempty" yaml:"unevaluatedProperties,omitempty"`
	DependentSchemasChanges      map[string]*SchemaChanges `json:"dependentSchemas,omitempty" yaml:"dependentSchemas,omitempty"`
	DependentRequiredChanges     []*Change                 `json:"dependentRequired,omitempty" yaml:"dependentRequired,omitempty"`
	PatternPropertiesChanges     map[string]*SchemaChanges `json:"patternProperties,omitempty" yaml:"patternProperties,omitempty"`
	ContentSchemaChanges         *SchemaChanges            `json:"contentSchema,omitempty" yaml:"contentSchema,omitempty"`
	VocabularyChanges            []*Change                 `json:"$vocabulary,omitempty" yaml:"$vocabulary,omitempty"`
	compositionSlot              int
}

// CompositionIndex returns the zero-based position of this branch in the revised
// allOf, anyOf, oneOf or prefixItems list. Only changed branches appear in the
// report, and their order can differ from the order in the source document.
func (s *SchemaChanges) CompositionIndex() (int, bool) {
	if s == nil || s.compositionSlot == 0 {
		return 0, false
	}
	return s.compositionSlot - 1, true
}

func (s *SchemaChanges) GetPropertyChanges() []*Change {
	if s == nil {
		return nil
	}
	changes := s.Changes
	if s.SchemaPropertyChanges != nil {
		for n := range s.SchemaPropertyChanges {
			if s.SchemaPropertyChanges[n] != nil {
				changes = append(changes, s.SchemaPropertyChanges[n].GetAllChanges()...)
			}
		}
	}
	if s.DependentSchemasChanges != nil {
		for n := range s.DependentSchemasChanges {
			if s.DependentSchemasChanges[n] != nil {
				changes = append(changes, s.DependentSchemasChanges[n].GetAllChanges()...)
			}
		}
	}
	if len(s.DependentRequiredChanges) > 0 {
		changes = append(changes, s.DependentRequiredChanges...)
	}
	if s.PatternPropertiesChanges != nil {
		for n := range s.PatternPropertiesChanges {
			if s.PatternPropertiesChanges[n] != nil {
				changes = append(changes, s.PatternPropertiesChanges[n].GetAllChanges()...)
			}
		}
	}
	if s.XMLChanges != nil {
		changes = append(changes, s.XMLChanges.GetAllChanges()...)
	}
	return changes
}

// GetAllChanges returns the edits to this schema and all of its subschemas.
func (s *SchemaChanges) GetAllChanges() []*Change {
	if s == nil {
		return nil
	}
	var changes []*Change
	changes = append(changes, s.Changes...)
	if s.DiscriminatorChanges != nil {
		changes = append(changes, s.DiscriminatorChanges.GetAllChanges()...)
	}
	if len(s.AllOfChanges) > 0 {
		for n := range s.AllOfChanges {
			if s.AllOfChanges[n] != nil {
				changes = append(changes, s.AllOfChanges[n].GetAllChanges()...)
			}
		}
	}
	if len(s.AnyOfChanges) > 0 {
		for n := range s.AnyOfChanges {
			if s.AnyOfChanges[n] != nil {
				changes = append(changes, s.AnyOfChanges[n].GetAllChanges()...)
			}
		}
	}
	if len(s.OneOfChanges) > 0 {
		for n := range s.OneOfChanges {
			if s.OneOfChanges[n] != nil {
				changes = append(changes, s.OneOfChanges[n].GetAllChanges()...)
			}
		}
	}
	if len(s.PrefixItemsChanges) > 0 {
		for n := range s.PrefixItemsChanges {
			if s.PrefixItemsChanges[n] != nil {
				changes = append(changes, s.PrefixItemsChanges[n].GetAllChanges()...)
			}
		}
	}
	if s.NotChanges != nil {
		changes = append(changes, s.NotChanges.GetAllChanges()...)
	}
	if s.ItemsChanges != nil {
		changes = append(changes, s.ItemsChanges.GetAllChanges()...)
	}
	if s.IfChanges != nil {
		changes = append(changes, s.IfChanges.GetAllChanges()...)
	}
	if s.ElseChanges != nil {
		changes = append(changes, s.ElseChanges.GetAllChanges()...)
	}
	if s.ThenChanges != nil {
		changes = append(changes, s.ThenChanges.GetAllChanges()...)
	}
	if s.PropertyNamesChanges != nil {
		changes = append(changes, s.PropertyNamesChanges.GetAllChanges()...)
	}
	if s.ContainsChanges != nil {
		changes = append(changes, s.ContainsChanges.GetAllChanges()...)
	}
	if s.UnevaluatedItemsChanges != nil {
		changes = append(changes, s.UnevaluatedItemsChanges.GetAllChanges()...)
	}
	if s.UnevaluatedPropertiesChanges != nil {
		changes = append(changes, s.UnevaluatedPropertiesChanges.GetAllChanges()...)
	}
	if s.AdditionalPropertiesChanges != nil {
		changes = append(changes, s.AdditionalPropertiesChanges.GetAllChanges()...)
	}
	if s.SchemaPropertyChanges != nil {
		for n := range s.SchemaPropertyChanges {
			if s.SchemaPropertyChanges[n] != nil {
				changes = append(changes, s.SchemaPropertyChanges[n].GetAllChanges()...)
			}
		}
	}
	if s.DependentSchemasChanges != nil {
		for n := range s.DependentSchemasChanges {
			if s.DependentSchemasChanges[n] != nil {
				changes = append(changes, s.DependentSchemasChanges[n].GetAllChanges()...)
			}
		}
	}
	if len(s.DependentRequiredChanges) > 0 {
		changes = append(changes, s.DependentRequiredChanges...)
	}
	if s.PatternPropertiesChanges != nil {
		for n := range s.PatternPropertiesChanges {
			if s.PatternPropertiesChanges[n] != nil {
				changes = append(changes, s.PatternPropertiesChanges[n].GetAllChanges()...)
			}
		}
	}
	if s.ContentSchemaChanges != nil {
		changes = append(changes, s.ContentSchemaChanges.GetAllChanges()...)
	}
	changes = append(changes, s.VocabularyChanges...)
	if s.ExternalDocChanges != nil {
		changes = append(changes, s.ExternalDocChanges.GetAllChanges()...)
	}
	if s.XMLChanges != nil {
		changes = append(changes, s.XMLChanges.GetAllChanges()...)
	}
	if s.ExtensionChanges != nil {
		changes = append(changes, s.ExtensionChanges.GetAllChanges()...)
	}
	return changes
}

// TotalChanges returns a count of the total number of changes made to this schema and all sub-schemas
func (s *SchemaChanges) TotalChanges() int {
	if s == nil {
		return 0
	}
	t := s.PropertyChanges.TotalChanges()
	if s.DiscriminatorChanges != nil {
		t += s.DiscriminatorChanges.TotalChanges()
	}
	if len(s.AllOfChanges) > 0 {
		for n := range s.AllOfChanges {
			t += s.AllOfChanges[n].TotalChanges()
		}
	}
	if len(s.AnyOfChanges) > 0 {
		for n := range s.AnyOfChanges {
			if s.AnyOfChanges[n] != nil {
				t += s.AnyOfChanges[n].TotalChanges()
			}
		}
	}
	if len(s.OneOfChanges) > 0 {
		for n := range s.OneOfChanges {
			t += s.OneOfChanges[n].TotalChanges()
		}
	}
	if len(s.PrefixItemsChanges) > 0 {
		for n := range s.PrefixItemsChanges {
			t += s.PrefixItemsChanges[n].TotalChanges()
		}
	}

	if s.NotChanges != nil {
		t += s.NotChanges.TotalChanges()
	}
	if s.ItemsChanges != nil {
		t += s.ItemsChanges.TotalChanges()
	}
	if s.IfChanges != nil {
		t += s.IfChanges.TotalChanges()
	}
	if s.ElseChanges != nil {
		t += s.ElseChanges.TotalChanges()
	}
	if s.ThenChanges != nil {
		t += s.ThenChanges.TotalChanges()
	}
	if s.PropertyNamesChanges != nil {
		t += s.PropertyNamesChanges.TotalChanges()
	}
	if s.ContainsChanges != nil {
		t += s.ContainsChanges.TotalChanges()
	}
	if s.UnevaluatedItemsChanges != nil {
		t += s.UnevaluatedItemsChanges.TotalChanges()
	}
	if s.UnevaluatedPropertiesChanges != nil {
		t += s.UnevaluatedPropertiesChanges.TotalChanges()
	}
	if s.AdditionalPropertiesChanges != nil {
		t += s.AdditionalPropertiesChanges.TotalChanges()
	}
	if s.SchemaPropertyChanges != nil {
		for n := range s.SchemaPropertyChanges {
			if s.SchemaPropertyChanges[n] != nil {
				t += s.SchemaPropertyChanges[n].TotalChanges()
			}
		}
	}
	if s.DependentSchemasChanges != nil {
		for n := range s.DependentSchemasChanges {
			t += s.DependentSchemasChanges[n].TotalChanges()
		}
	}
	if len(s.DependentRequiredChanges) > 0 {
		t += len(s.DependentRequiredChanges)
	}
	if s.PatternPropertiesChanges != nil {
		for n := range s.PatternPropertiesChanges {
			t += s.PatternPropertiesChanges[n].TotalChanges()
		}
	}
	if s.ContentSchemaChanges != nil {
		t += s.ContentSchemaChanges.TotalChanges()
	}
	if len(s.VocabularyChanges) > 0 {
		t += len(s.VocabularyChanges)
	}
	if s.ExternalDocChanges != nil {
		t += s.ExternalDocChanges.TotalChanges()
	}
	if s.XMLChanges != nil {
		t += s.XMLChanges.TotalChanges()
	}
	if s.ExtensionChanges != nil {
		t += s.ExtensionChanges.TotalChanges()
	}
	return t
}

// TotalBreakingChanges returns the total number of breaking changes made to this schema and all sub-schemas.
func (s *SchemaChanges) TotalBreakingChanges() int {
	if s == nil {
		return 0
	}
	t := s.PropertyChanges.TotalBreakingChanges()
	if s.DiscriminatorChanges != nil {
		t += s.DiscriminatorChanges.TotalBreakingChanges()
	}
	if len(s.AllOfChanges) > 0 {
		for n := range s.AllOfChanges {
			t += s.AllOfChanges[n].TotalBreakingChanges()
		}
	}
	if len(s.AnyOfChanges) > 0 {
		for n := range s.AnyOfChanges {
			t += s.AnyOfChanges[n].TotalBreakingChanges()
		}
	}
	if len(s.OneOfChanges) > 0 {
		for n := range s.OneOfChanges {
			t += s.OneOfChanges[n].TotalBreakingChanges()
		}
	}
	if len(s.PrefixItemsChanges) > 0 {
		for n := range s.PrefixItemsChanges {
			t += s.PrefixItemsChanges[n].TotalBreakingChanges()
		}
	}
	if s.NotChanges != nil {
		t += s.NotChanges.TotalBreakingChanges()
	}
	if s.ItemsChanges != nil {
		t += s.ItemsChanges.TotalBreakingChanges()
	}
	if s.IfChanges != nil {
		t += s.IfChanges.TotalBreakingChanges()
	}
	if s.ElseChanges != nil {
		t += s.ElseChanges.TotalBreakingChanges()
	}
	if s.ThenChanges != nil {
		t += s.ThenChanges.TotalBreakingChanges()
	}
	if s.PropertyNamesChanges != nil {
		t += s.PropertyNamesChanges.TotalBreakingChanges()
	}
	if s.ContainsChanges != nil {
		t += s.ContainsChanges.TotalBreakingChanges()
	}
	if s.UnevaluatedItemsChanges != nil {
		t += s.UnevaluatedItemsChanges.TotalBreakingChanges()
	}
	if s.UnevaluatedPropertiesChanges != nil {
		t += s.UnevaluatedPropertiesChanges.TotalBreakingChanges()
	}
	if s.AdditionalPropertiesChanges != nil {
		t += s.AdditionalPropertiesChanges.TotalBreakingChanges()
	}
	if s.DependentSchemasChanges != nil {
		for n := range s.DependentSchemasChanges {
			t += s.DependentSchemasChanges[n].TotalBreakingChanges()
		}
	}
	if len(s.DependentRequiredChanges) > 0 {
		// Count breaking changes in dependent required changes
		for _, change := range s.DependentRequiredChanges {
			if change.Breaking {
				t++
			}
		}
	}
	if s.PatternPropertiesChanges != nil {
		for n := range s.PatternPropertiesChanges {
			t += s.PatternPropertiesChanges[n].TotalBreakingChanges()
		}
	}
	if s.ContentSchemaChanges != nil {
		t += s.ContentSchemaChanges.TotalBreakingChanges()
	}
	if len(s.VocabularyChanges) > 0 {
		for _, change := range s.VocabularyChanges {
			if change.Breaking {
				t++
			}
		}
	}
	if s.ExternalDocChanges != nil {
		t += s.ExternalDocChanges.TotalBreakingChanges()
	}
	if s.XMLChanges != nil {
		t += s.XMLChanges.TotalBreakingChanges()
	}
	if s.SchemaPropertyChanges != nil {
		for n := range s.SchemaPropertyChanges {
			t += s.SchemaPropertyChanges[n].TotalBreakingChanges()
		}
	}
	return t + s.ExtensionChanges.TotalBreakingChanges()
}

// canCompareBehindRefChange reports whether the schemas either side of a changed $ref can be compared like any
// other two schemas. Both must resolve, and neither may be on a reference loop, which can only be known once the
// document has been checked for circular references. A 3.1 $ref with sibling keywords is held in an internal allOf
// form that doesn't line up with the referenced schema field by field, so it stops at the $ref change too.
func canCompareBehindRefChange(l, r *base.SchemaProxy) bool {
	for _, proxy := range []*base.SchemaProxy{l, r} {
		if proxy.Schema() == nil || proxy.IsTransformedRefWithSiblings() {
			return false
		}
		idx := proxy.GetIndex()
		if idx == nil || idx.GetRolodex() == nil || !idx.GetRolodex().HasCheckedForCircularReferences() ||
			base.CheckSchemaProxyForCircularRefs(proxy) {
			return false
		}
	}
	return true
}

// CompareSchemas accepts a left and right SchemaProxy and checks for changes. If anything is found, returns
// a pointer to SchemaChanges, otherwise returns nil. Within one call, a retargeted reference's schema pair
// is compared once; later occurrences retain their reference change. Separate calls produce independent reports.
func CompareSchemas(l, r *base.SchemaProxy) *SchemaChanges {
	return new(schemaComparison).compareSchemas(l, r)
}

func (c *schemaComparison) compareSchemas(l, r *base.SchemaProxy) *SchemaChanges {
	sc := new(SchemaChanges)
	var changes []*Change

	// Added
	if l == nil && r != nil {
		CreateChange(&changes, ObjectAdded, v3.SchemaLabel,
			nil, nil, BreakingAdded(CompSchemas, ""), nil, r)
		sc.PropertyChanges = NewPropertyChanges(changes)
	}

	// Removed
	if l != nil && r == nil {
		CreateChange(&changes, ObjectRemoved, v3.SchemaLabel,
			nil, nil, BreakingRemoved(CompSchemas, ""), l, nil)
		sc.PropertyChanges = NewPropertyChanges(changes)
	}

	if l != nil && r != nil {

		// if left proxy is a reference and right is a reference (we won't recurse into circular references here)
		if l.IsReference() && r.IsReference() {

			// points to the same schema
			if l.GetReference() == r.GetReference() {

				// check if this is a circular ref.
				if base.CheckSchemaProxyForCircularRefs(l) || base.CheckSchemaProxyForCircularRefs(r) {
					// if we have a circular reference, we can't do any more work here.
					return nil
				}

				if idx := r.GetIndex(); idx != nil && (idx.GetSpecAbsolutePath() == "" || idx.GetSpecAbsolutePath() == "root.yaml") {
					return nil
				}
				// A named root file also compares its own components. Following
				// the same declaration here would repeat the edit and all its uses.
				if c.indexes != nil {
					if c.indexes.ownsExternal(l, r) {
						return c.indexes.external.takeDirect(r.GetReferenceNode())
					}
					if c.indexes.left.ownsSchema(l) && c.indexes.right.ownsSchema(r) {
						return nil
					}
				}

				// continue on because the external references are the same and we need to check things going forward.

			} else {
				// the reference points somewhere else: record that, then compare the schema it now points to.
				CreateChange(&changes, Modified, v3.RefLabel,
					l.GetValueNode().Content[1], r.GetValueNode().Content[1], BreakingModified(CompSchema, PropRef), l.GetReference(),
					r.GetReference())

				if c.indexes != nil && c.indexes.ownsExternal(l, r) || !canCompareBehindRefChange(l, r) || low.AreEqual(l.Schema(), r.Schema()) {
					sc.PropertyChanges = NewPropertyChanges(changes)
					return sc
				}
			}
		}

		// changed from inline to ref
		if !l.IsReference() && r.IsReference() {
			// check if the referenced schema matches or not
			// https://github.com/pb33f/libopenapi/issues/218
			lHash := l.Schema().Hash()
			rHash := r.Schema().Hash()
			if lHash != rHash {
				CreateChange(&changes, Modified, v3.RefLabel,
					l.GetValueNode(), r.GetValueNode().Content[1], BreakingModified(CompSchema, PropRef), l, r.GetReference())

				if !canCompareBehindRefChange(l, r) {
					sc.PropertyChanges = NewPropertyChanges(changes)
					return sc
				}
			}
		}

		// changed from ref to inline
		if l.IsReference() && !r.IsReference() {
			// check if the referenced schema matches or not
			// https://github.com/pb33f/libopenapi/issues/218
			lHash := l.Schema().Hash()
			rHash := r.Schema().Hash()
			if lHash != rHash {
				CreateChange(&changes, Modified, v3.RefLabel,
					l.GetValueNode().Content[1], r.GetValueNode(), BreakingModified(CompSchema, PropRef), l.GetReference(), r)

				if !canCompareBehindRefChange(l, r) {
					sc.PropertyChanges = NewPropertyChanges(changes)
					return sc
				}
			}
		}

		if len(changes) > 0 && !c.visit(l, r) {
			sc.PropertyChanges = NewPropertyChanges(changes)
			return sc
		}

		lSchema := l.Schema()
		rSchema := r.Schema()
		// A chain of references can end at a separately owned fragment
		// even when the immediate value node is another reference.
		if c.indexes != nil && c.indexes.external != nil && lSchema != nil && rSchema != nil && len(changes) == 0 {
			if owner := c.indexes.external.roots[schemaComparisonPair{lSchema.RootNode, rSchema.RootNode}]; owner != nil && owner != l {
				return nil
			}
		}
		if lSchema != nil && rSchema != nil && (!lSchema.BooleanSchema.IsEmpty() || !rSchema.BooleanSchema.IsEmpty()) {
			if !low.AreEqual(lSchema, rSchema) {
				left, right := lSchema.RootNode, rSchema.RootNode
				if !lSchema.BooleanSchema.IsEmpty() {
					left = lSchema.BooleanSchema.ValueNode
				}
				if !rSchema.BooleanSchema.IsEmpty() {
					right = rSchema.BooleanSchema.ValueNode
				}
				// encoding a replacement object must not alter shared source nodes.
				CreateChangeWithEncoding(&changes, Modified, v3.SchemaLabel,
					utils.CloneYAMLNode(left), utils.CloneYAMLNode(right),
					BreakingModified(CompSchema, PropType), lSchema, rSchema)
			}
			if len(changes) == 0 {
				return nil
			}
			sc.PropertyChanges = NewPropertyChanges(changes)
			return sc
		}
		preserved := preservedObjectBranch(l, r, lSchema, rSchema)
		if preserved != nil {
			checkObjectCompositionAlternatives(lSchema, rSchema, preserved, &changes)
			rSchema = preserved
		}
		comparisonLSchema := schemaComparisonViewForSimpleAllOfObject(l, lSchema)
		comparisonRSchema := schemaComparisonViewForSimpleAllOfObject(r, rSchema)

		if low.AreEqual(lSchema, rSchema) && len(changes) == 0 {
			// there is no point going on, we know nothing changed!
			return nil
		}

		// check XML
		checkSchemaXML(lSchema, rSchema, &changes, sc)

		// check examples
		checkExamples(lSchema, rSchema, &changes)

		skipSimpleScalarUnionDiff := schemasUseEquivalentSimpleScalarUnion(l, r)

		// check schema core properties for changes.
		c.checkSchemaPropertyChanges(comparisonLSchema, comparisonRSchema, l, r, &changes, sc,
			skipSimpleScalarUnionDiff || preserved != nil)

		// now for the confusing part, there is also a schema's 'properties' property to parse.
		// inception, eat your heart out.
		var lProperties, rProperties, lDepSchemas, rDepSchemas, lPattProp, rPattProp *orderedmap.Map[low.KeyReference[string], low.ValueReference[*base.SchemaProxy]]
		var loneOf, lallOf, lanyOf, roneOf, rallOf, ranyOf, lprefix, rprefix []low.ValueReference[*base.SchemaProxy]
		if comparisonLSchema != nil {
			lProperties = comparisonLSchema.Properties.Value
			lDepSchemas = comparisonLSchema.DependentSchemas.Value
			lPattProp = comparisonLSchema.PatternProperties.Value
		}
		if lSchema != nil {
			loneOf = lSchema.OneOf.Value
			lallOf = lSchema.AllOf.Value
			lanyOf = lSchema.AnyOf.Value
			lprefix = lSchema.PrefixItems.Value
		}
		if comparisonRSchema != nil {
			rProperties = comparisonRSchema.Properties.Value
			rDepSchemas = comparisonRSchema.DependentSchemas.Value
			rPattProp = comparisonRSchema.PatternProperties.Value
		}
		if rSchema != nil {
			roneOf = rSchema.OneOf.Value
			rallOf = rSchema.AllOf.Value
			ranyOf = rSchema.AnyOf.Value
			rprefix = rSchema.PrefixItems.Value
		}
		if skipSimpleScalarUnionDiff {
			lanyOf = nil
			ranyOf = nil
		}

		props := c.checkMappedSchemaOfASchema(lProperties, rProperties, &changes)
		sc.SchemaPropertyChanges = props

		deps := c.checkMappedSchemaOfASchema(lDepSchemas, rDepSchemas, &changes)
		sc.DependentSchemasChanges = deps

		// Check dependent required changes
		var lDepRequired, rDepRequired *orderedmap.Map[low.KeyReference[string], low.ValueReference[[]string]]
		if comparisonLSchema != nil {
			lDepRequired = comparisonLSchema.DependentRequired.Value
		}
		if comparisonRSchema != nil {
			rDepRequired = comparisonRSchema.DependentRequired.Value
		}

		depRequiredChanges := checkDependentRequiredChanges(lDepRequired, rDepRequired)
		if len(depRequiredChanges) > 0 {
			sc.DependentRequiredChanges = depRequiredChanges
		}

		patterns := c.checkMappedSchemaOfASchema(lPattProp, rPattProp, &changes)
		sc.PatternPropertiesChanges = patterns

		compositionCount := 0
		for _, size := range [4]int{len(loneOf) + len(roneOf), len(lallOf) + len(rallOf), len(lanyOf) + len(ranyOf), len(lprefix) + len(rprefix)} {
			if size > 0 {
				compositionCount++
			}
		}
		if c.serial || compositionCount < 2 {
			c.extractSchemaChanges(loneOf, roneOf, v3.OneOfLabel, &sc.OneOfChanges, &changes)
			c.extractSchemaChanges(lallOf, rallOf, v3.AllOfLabel, &sc.AllOfChanges, &changes)
			c.extractSchemaChanges(lanyOf, ranyOf, v3.AnyOfLabel, &sc.AnyOfChanges, &changes)
			c.extractSchemaChanges(lprefix, rprefix, v3.PrefixItemsLabel, &sc.PrefixItemsChanges, &changes)
		} else {
			c.compareCompositions([]schemaCompositionTask{
				{left: loneOf, right: roneOf, label: v3.OneOfLabel, result: &sc.OneOfChanges},
				{left: lallOf, right: rallOf, label: v3.AllOfLabel, result: &sc.AllOfChanges},
				{left: lanyOf, right: ranyOf, label: v3.AnyOfLabel, result: &sc.AnyOfChanges},
				{left: lprefix, right: rprefix, label: v3.PrefixItemsLabel, result: &sc.PrefixItemsChanges},
			}, &changes)
		}

		c.classifySchema(lSchema, rSchema, changes, l.IsReference() && r.IsReference() && l.GetReference() != r.GetReference())
		// Enum members and required names do not store their owner in
		// NewObject. Capture the source path while the schema is in scope.
		if len(changes) > 0 && c.indexes != nil && c.indexes.external != nil && rSchema != nil {
			if path := c.indexes.external.paths[rSchema.RootNode]; path != "" {
				for _, ch := range changes {
					ch.Path = path
				}
			}
		}
	}
	// done
	if changes != nil {
		sc.PropertyChanges = NewPropertyChanges(changes)
	} else {
		sc.PropertyChanges = NewPropertyChanges(nil)
	}
	if sc.TotalChanges() > 0 {
		return sc
	}
	return nil
}

func checkSchemaXML(lSchema *base.Schema, rSchema *base.Schema, changes *[]*Change, sc *SchemaChanges) {
	// XML removed
	if lSchema == nil || rSchema == nil {
		return
	}
	if lSchema.XML.Value != nil && rSchema.XML.Value == nil {
		CreateChange(changes, ObjectRemoved, v3.XMLLabel,
			lSchema.XML.GetValueNode(), nil, BreakingRemoved(CompSchema, PropXML), lSchema.XML.GetValue(), nil)
	}
	// XML added
	if lSchema.XML.Value == nil && rSchema.XML.Value != nil {
		CreateChange(changes, ObjectAdded, v3.XMLLabel,
			nil, rSchema.XML.GetValueNode(), BreakingAdded(CompSchema, PropXML), nil, rSchema.XML.GetValue())
	}

	// compare XML
	if lSchema.XML.Value != nil && rSchema.XML.Value != nil {
		if !low.AreEqual(lSchema.XML.Value, rSchema.XML.Value) {
			sc.XMLChanges = CompareXML(lSchema.XML.Value, rSchema.XML.Value)
		}
	}
}

func (c *schemaComparison) checkMappedSchemaOfASchema(
	lSchema,
	rSchema *orderedmap.Map[low.KeyReference[string], low.ValueReference[*base.SchemaProxy]],
	changes *[]*Change,
) map[string]*SchemaChanges {
	if orderedmap.Len(lSchema) == 0 && orderedmap.Len(rSchema) == 0 {
		return nil
	}
	propChanges := make(map[string]*SchemaChanges)
	var lProps []string
	lEntities := make(map[string]*base.SchemaProxy)
	lKeyNodes := make(map[string]*yaml.Node)
	var rProps []string
	rEntities := make(map[string]*base.SchemaProxy)
	rKeyNodes := make(map[string]*yaml.Node)

	for k, v := range lSchema.FromOldest() {
		lProps = append(lProps, k.Value)
		lEntities[k.Value] = v.Value
		lKeyNodes[k.Value] = k.KeyNode
	}
	for k, v := range rSchema.FromOldest() {
		rProps = append(rProps, k.Value)
		rEntities[k.Value] = v.Value
		rKeyNodes[k.Value] = k.KeyNode
	}
	sort.Strings(lProps)
	sort.Strings(rProps)
	c.buildProperty(lProps, rProps, lEntities, rEntities, propChanges, changes, rKeyNodes, lKeyNodes)

	return propChanges
}

func (c *schemaComparison) buildProperty(lProps, rProps []string, lEntities, rEntities map[string]*base.SchemaProxy,
	propChanges map[string]*SchemaChanges, changes *[]*Change, rKeyNodes, lKeyNodes map[string]*yaml.Node,
) {
	type propertyTask struct {
		key         string
		left, right *base.SchemaProxy
		result      *SchemaChanges
	}
	var tasks []propertyTask
	checkProperty := func(key string, lp, rp *base.SchemaProxy) {
		if _, compared := propChanges[key]; compared {
			return
		}
		if low.AreEqual(lp, rp) {
			return
		}
		if c.serial || min(len(lProps), len(rProps)) < 2 {
			propChanges[key] = c.compareSchemas(lp, rp)
			return
		}
		propChanges[key] = nil
		tasks = append(tasks, propertyTask{key: key, left: lp, right: rp})
	}

	// left and right equal.
	if len(lProps) == len(rProps) {
		for w := range lProps {
			lp := lEntities[lProps[w]]
			rp := rEntities[rProps[w]]
			if lProps[w] == rProps[w] && lp != nil && rp != nil {
				checkProperty(lProps[w], lp, rp)
			}
			// Handle keys that do not match.
			if lProps[w] != rProps[w] {
				if !slices.Contains(lProps, rProps[w]) {
					// new property added.
					CreateChange(changes, ObjectAdded, v3.PropertiesLabel,
						nil, rKeyNodes[rProps[w]], BreakingAdded(CompSchema, PropProperties), nil, rEntities[rProps[w]])
				}
				if !slices.Contains(rProps, lProps[w]) {
					CreateChange(changes, ObjectRemoved, v3.PropertiesLabel,
						lKeyNodes[lProps[w]], nil, BreakingRemoved(CompSchema, PropProperties), lEntities[lProps[w]], nil)
				}
				if slices.Contains(lProps, rProps[w]) {
					h := slices.Index(lProps, rProps[w])
					lp = lEntities[lProps[h]]
					rp = rEntities[rProps[w]]
					checkProperty(lProps[h], lp, rp)
				}
			}
		}
	}

	// things removed
	if len(lProps) > len(rProps) {
		for w := range lProps {
			if rEntities[lProps[w]] != nil {
				checkProperty(lProps[w], lEntities[lProps[w]], rEntities[lProps[w]])
			} else {
				CreateChange(changes, ObjectRemoved, v3.PropertiesLabel,
					lKeyNodes[lProps[w]], nil, BreakingRemoved(CompSchema, PropProperties), lEntities[lProps[w]], nil)
			}
		}
		for w := range rProps {
			if lEntities[rProps[w]] != nil {
				checkProperty(rProps[w], lEntities[rProps[w]], rEntities[rProps[w]])
			} else {
				CreateChange(changes, ObjectAdded, v3.PropertiesLabel,
					nil, rKeyNodes[rProps[w]], BreakingAdded(CompSchema, PropProperties), nil, rEntities[rProps[w]])
			}
		}
	}

	// stuff added
	if len(rProps) > len(lProps) {
		for _, propName := range rProps {
			if lEntities[propName] != nil {
				checkProperty(propName, lEntities[propName], rEntities[propName])
			} else {
				CreateChange(changes, ObjectAdded, v3.PropertiesLabel,
					nil, rKeyNodes[propName], BreakingAdded(CompSchema, PropProperties), nil, rEntities[propName])
			}
		}
		for _, propName := range lProps {
			if rEntities[propName] != nil {
				checkProperty(propName, lEntities[propName], rEntities[propName])
			} else {
				CreateChange(changes, ObjectRemoved, v3.PropertiesLabel,
					lKeyNodes[propName], nil, BreakingRemoved(CompSchema, PropProperties), lEntities[propName], nil)
			}
		}
	}
	c.branch(len(tasks), func(i int, branch *schemaComparison) {
		tasks[i].result = branch.compareSchemas(tasks[i].left, tasks[i].right)
	})
	for _, task := range tasks {
		propChanges[task.key] = task.result
	}
}

// Intern both sides together so membership includes JSON type and nested
// values. Emit in source order, retaining the legacy scalar and getter fields.
func compareSchemaEnum(l, r *base.Schema, changes *[]*Change) {
	var old, next []low.ValueReference[*yaml.Node]
	if l != nil {
		old = l.Enum.Value
	}
	if r != nil {
		next = r.Enum.Value
	}
	if len(old)+len(next) == 0 {
		return
	}
	nodes := make([]*yaml.Node, 0, len(old)+len(next))
	for _, set := range [][]low.ValueReference[*yaml.Node]{old, next} {
		for _, v := range set {
			nodes = append(nodes, v.Value)
		}
	}
	ids := schemavalue.IDs(nodes)
	before, after := make(map[int]bool, len(old)), make(map[int]bool, len(next))
	for _, id := range ids[:len(old)] {
		before[id] = true
	}
	for _, id := range ids[len(old):] {
		after[id] = true
	}
	for i, v := range next {
		id := ids[len(old)+i]
		if !before[id] {
			CreateChange(changes, PropertyAdded, v3.EnumLabel, nil, v.GetValueNode(), BreakingAdded(CompSchema, PropEnum), nil, v.GetValue)
			ch := (*changes)[len(*changes)-1]
			ch.NewEncoded = schemavalue.Encode(v.Value)
			checkLocation(ch.Context, r)
			before[id] = true
		}
	}
	for i, v := range old {
		id := ids[i]
		if !after[id] {
			CreateChange(changes, PropertyRemoved, v3.EnumLabel, v.GetValueNode(), nil, BreakingRemoved(CompSchema, PropEnum), v.GetValue, nil)
			ch := (*changes)[len(*changes)-1]
			ch.OriginalEncoded = schemavalue.Encode(v.Value)
			checkLocation(ch.Context, l)
			after[id] = true
		}
	}
}

func (c *schemaComparison) checkSchemaPropertyChanges(
	lSchema *base.Schema,
	rSchema *base.Schema,
	lProxy *base.SchemaProxy,
	rProxy *base.SchemaProxy,
	changes *[]*Change, sc *SchemaChanges, skipSimpleScalarUnionDiff bool,
) {
	var props []*PropertyCheck
	addCheck := func(left, right *yaml.Node, label, property string) {
		if left == nil && right == nil {
			return
		}
		switch label {
		case v3.MinimumLabel, v3.MaximumLabel, v3.ExclusiveMinimumLabel, v3.ExclusiveMaximumLabel, v3.MultipleOfLabel:
			if left != nil && right != nil {
				if order, ok := schemavalue.NumericOrder(left.Value, right.Value); ok && order == 0 {
					return
				}
			}
		}
		addPropertyCheck(&props, left, right, lSchema, rSchema, changes, label,
			BreakingModified(CompSchema, property), CompSchema, property)
	}

	// $schema (breaking change)
	var lnv, rnv *yaml.Node
	if lSchema != nil && lSchema.SchemaTypeRef.ValueNode != nil {
		lnv = lSchema.SchemaTypeRef.ValueNode
	}
	if rSchema != nil && rSchema.SchemaTypeRef.ValueNode != nil {
		rnv = rSchema.SchemaTypeRef.ValueNode
	}

	addCheck(lnv, rnv, v3.SchemaDialectLabel, PropSchemaDialect)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.ExclusiveMaximum.ValueNode != nil {
		lnv = lSchema.ExclusiveMaximum.ValueNode
	}
	if rSchema != nil && rSchema.ExclusiveMaximum.ValueNode != nil {
		rnv = rSchema.ExclusiveMaximum.ValueNode
	}
	// ExclusiveMaximum
	addCheck(lnv, rnv, v3.ExclusiveMaximumLabel, PropExclusiveMaximum)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.ExclusiveMinimum.ValueNode != nil {
		lnv = lSchema.ExclusiveMinimum.ValueNode
	}
	if rSchema != nil && rSchema.ExclusiveMinimum.ValueNode != nil {
		rnv = rSchema.ExclusiveMinimum.ValueNode
	}

	// ExclusiveMinimum
	addCheck(lnv, rnv, v3.ExclusiveMinimumLabel, PropExclusiveMinimum)
	lnv = nil
	rnv = nil

	if !skipSimpleScalarUnionDiff {
		if lSchema != nil && lSchema.Type.ValueNode != nil {
			lnv = lSchema.Type.ValueNode
		}
		if rSchema != nil && rSchema.Type.ValueNode != nil {
			rnv = rSchema.Type.ValueNode
		}
		if !equalSchemaTypes(lnv, rnv) {
			addCheck(lnv, rnv, v3.TypeLabel, PropType)
		}
		lnv = nil
		rnv = nil
	}

	if lSchema != nil && lSchema.Title.ValueNode != nil {
		lnv = lSchema.Title.ValueNode
	}
	if rSchema != nil && rSchema.Title.ValueNode != nil {
		rnv = rSchema.Title.ValueNode
	}
	// Title
	addCheck(lnv, rnv, v3.TitleLabel, PropTitle)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.MultipleOf.ValueNode != nil {
		lnv = lSchema.MultipleOf.ValueNode
	}
	if rSchema != nil && rSchema.MultipleOf.ValueNode != nil {
		rnv = rSchema.MultipleOf.ValueNode
	}

	// MultipleOf
	addCheck(lnv, rnv, v3.MultipleOfLabel, PropMultipleOf)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.Maximum.ValueNode != nil {
		lnv = lSchema.Maximum.ValueNode
	}
	if rSchema != nil && rSchema.Maximum.ValueNode != nil {
		rnv = rSchema.Maximum.ValueNode
	}
	// Maximum
	addCheck(lnv, rnv, v3.MaximumLabel, PropMaximum)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.Minimum.ValueNode != nil {
		lnv = lSchema.Minimum.ValueNode
	}
	if rSchema != nil && rSchema.Minimum.ValueNode != nil {
		rnv = rSchema.Minimum.ValueNode
	}
	// Minimum
	addCheck(lnv, rnv, v3.MinimumLabel, PropMinimum)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.MaxLength.ValueNode != nil {
		lnv = lSchema.MaxLength.ValueNode
	}
	if rSchema != nil && rSchema.MaxLength.ValueNode != nil {
		rnv = rSchema.MaxLength.ValueNode
	}
	// MaxLength
	addCheck(lnv, rnv, v3.MaxLengthLabel, PropMaxLength)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.MinLength.ValueNode != nil {
		lnv = lSchema.MinLength.ValueNode
	}
	if rSchema != nil && rSchema.MinLength.ValueNode != nil {
		rnv = rSchema.MinLength.ValueNode
	}
	// MinLength
	addCheck(lnv, rnv, v3.MinLengthLabel, PropMinLength)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.Pattern.ValueNode != nil {
		lnv = lSchema.Pattern.ValueNode
	}
	if rSchema != nil && rSchema.Pattern.ValueNode != nil {
		rnv = rSchema.Pattern.ValueNode
	}
	// Pattern
	addCheck(lnv, rnv, v3.PatternLabel, PropPattern)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.Format.ValueNode != nil {
		lnv = lSchema.Format.ValueNode
	}
	if rSchema != nil && rSchema.Format.ValueNode != nil {
		rnv = rSchema.Format.ValueNode
	}
	// Format
	addCheck(lnv, rnv, v3.FormatLabel, PropFormat)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.MaxItems.ValueNode != nil {
		lnv = lSchema.MaxItems.ValueNode
	}
	if rSchema != nil && rSchema.MaxItems.ValueNode != nil {
		rnv = rSchema.MaxItems.ValueNode
	}
	// MaxItems
	addCheck(lnv, rnv, v3.MaxItemsLabel, PropMaxItems)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.MinItems.ValueNode != nil {
		lnv = lSchema.MinItems.ValueNode
	}
	if rSchema != nil && rSchema.MinItems.ValueNode != nil {
		rnv = rSchema.MinItems.ValueNode
	}
	// MinItems
	addCheck(lnv, rnv, v3.MinItemsLabel, PropMinItems)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.MaxProperties.ValueNode != nil {
		lnv = lSchema.MaxProperties.ValueNode
	}
	if rSchema != nil && rSchema.MaxProperties.ValueNode != nil {
		rnv = rSchema.MaxProperties.ValueNode
	}
	// MaxProperties
	addCheck(lnv, rnv, v3.MaxPropertiesLabel, PropMaxProperties)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.MinProperties.ValueNode != nil {
		lnv = lSchema.MinProperties.ValueNode
	}
	if rSchema != nil && rSchema.MinProperties.ValueNode != nil {
		rnv = rSchema.MinProperties.ValueNode
	}

	// MinProperties
	addCheck(lnv, rnv, v3.MinPropertiesLabel, PropMinProperties)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.UniqueItems.ValueNode != nil {
		lnv = lSchema.UniqueItems.ValueNode
	}
	if rSchema != nil && rSchema.UniqueItems.ValueNode != nil {
		rnv = rSchema.UniqueItems.ValueNode
	}
	// UniqueItems
	addCheck(lnv, rnv, v3.UniqueItemsLabel, PropUniqueItems)

	lnv = nil
	rnv = nil

	// AdditionalProperties
	if lSchema != nil && lSchema.AdditionalProperties.Value != nil && rSchema != nil && rSchema.AdditionalProperties.Value != nil {
		if lSchema.AdditionalProperties.Value.IsA() && rSchema.AdditionalProperties.Value.IsA() {
			if !low.AreEqual(lSchema.AdditionalProperties.Value.A, rSchema.AdditionalProperties.Value.A) {
				sc.AdditionalPropertiesChanges = c.compareSchemas(lSchema.AdditionalProperties.Value.A, rSchema.AdditionalProperties.Value.A)
			}
		} else {
			if lSchema.AdditionalProperties.Value.IsB() && rSchema.AdditionalProperties.Value.IsB() {
				if lSchema.AdditionalProperties.Value.B != rSchema.AdditionalProperties.Value.B {
					CreateChange(changes, Modified, v3.AdditionalPropertiesLabel,
						lSchema.AdditionalProperties.ValueNode, rSchema.AdditionalProperties.ValueNode, BreakingModified(CompSchema, PropAdditionalProperties),
						lSchema.AdditionalProperties.Value.B, rSchema.AdditionalProperties.Value.B)
				}
			} else {
				CreateChange(changes, Modified, v3.AdditionalPropertiesLabel,
					lSchema.AdditionalProperties.ValueNode, rSchema.AdditionalProperties.ValueNode, BreakingModified(CompSchema, PropAdditionalProperties),
					lSchema.AdditionalProperties.Value.B, rSchema.AdditionalProperties.Value.B)
			}
		}
	}

	// added AdditionalProperties
	if (lSchema == nil || lSchema.AdditionalProperties.Value == nil) && (rSchema != nil && rSchema.AdditionalProperties.Value != nil) {
		CreateChange(changes, ObjectAdded, v3.AdditionalPropertiesLabel,
			nil, rSchema.AdditionalProperties.ValueNode, BreakingAdded(CompSchema, PropAdditionalProperties), nil, rSchema.AdditionalProperties.Value)
	}
	// removed AdditionalProperties
	if (lSchema != nil && lSchema.AdditionalProperties.Value != nil) && (rSchema == nil || rSchema.AdditionalProperties.Value == nil) {
		CreateChange(changes, ObjectRemoved, v3.AdditionalPropertiesLabel,
			lSchema.AdditionalProperties.ValueNode, nil, BreakingRemoved(CompSchema, PropAdditionalProperties), lSchema.AdditionalProperties.Value, nil)
	}

	if lSchema != nil && lSchema.Description.ValueNode != nil {
		lnv = lSchema.Description.ValueNode
	}
	if rSchema != nil && rSchema.Description.ValueNode != nil {
		rnv = rSchema.Description.ValueNode
	}
	// Description
	addCheck(lnv, rnv, v3.DescriptionLabel, PropDescription)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.ContentEncoding.ValueNode != nil {
		lnv = lSchema.ContentEncoding.ValueNode
	}
	if rSchema != nil && rSchema.ContentEncoding.ValueNode != nil {
		rnv = rSchema.ContentEncoding.ValueNode
	}
	// ContentEncoding
	addCheck(lnv, rnv, v3.ContentEncodingLabel, PropContentEncoding)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.ContentMediaType.ValueNode != nil {
		lnv = lSchema.ContentMediaType.ValueNode
	}
	if rSchema != nil && rSchema.ContentMediaType.ValueNode != nil {
		rnv = rSchema.ContentMediaType.ValueNode
	}
	// ContentMediaType
	addCheck(lnv, rnv, v3.ContentMediaType, PropContentMediaType)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.Default.ValueNode != nil {
		lnv = lSchema.Default.ValueNode
	}
	if rSchema != nil && rSchema.Default.ValueNode != nil {
		rnv = rSchema.Default.ValueNode
	}
	// Default
	addCheck(lnv, rnv, v3.DefaultLabel, PropDefault)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.Const.ValueNode != nil {
		lnv = lSchema.Const.ValueNode
	}
	if rSchema != nil && rSchema.Const.ValueNode != nil {
		rnv = rSchema.Const.ValueNode
	}
	// Const
	addCheck(lnv, rnv, v3.ConstLabel, PropConst)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.Nullable.ValueNode != nil {
		lnv = lSchema.Nullable.ValueNode
	}
	if rSchema != nil && rSchema.Nullable.ValueNode != nil {
		rnv = rSchema.Nullable.ValueNode
	}
	// Nullable
	addCheck(lnv, rnv, v3.NullableLabel, PropNullable)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.ReadOnly.ValueNode != nil {
		lnv = lSchema.ReadOnly.ValueNode
	}
	if rSchema != nil && rSchema.ReadOnly.ValueNode != nil {
		rnv = rSchema.ReadOnly.ValueNode
	}
	// ReadOnly
	addCheck(lnv, rnv, v3.ReadOnlyLabel, PropReadOnly)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.WriteOnly.ValueNode != nil {
		lnv = lSchema.WriteOnly.ValueNode
	}
	if rSchema != nil && rSchema.WriteOnly.ValueNode != nil {
		rnv = rSchema.WriteOnly.ValueNode
	}
	// WriteOnly
	addCheck(lnv, rnv, v3.WriteOnlyLabel, PropWriteOnly)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.Example.ValueNode != nil {
		lnv = lSchema.Example.ValueNode
	}
	if rSchema != nil && rSchema.Example.ValueNode != nil {
		rnv = rSchema.Example.ValueNode
	}
	// Example
	CheckPropertyAdditionOrRemovalWithEncoding(lnv, rnv,
		v3.ExampleLabel, changes, false, lSchema, rSchema)
	CheckForModificationWithEncoding(lnv, rnv,
		v3.ExampleLabel, changes, false, lSchema, rSchema)
	lnv = nil
	rnv = nil

	if lSchema != nil && lSchema.Deprecated.ValueNode != nil {
		lnv = lSchema.Deprecated.ValueNode
	}
	if rSchema != nil && rSchema.Deprecated.ValueNode != nil {
		rnv = rSchema.Deprecated.ValueNode
	}
	// Deprecated
	addCheck(lnv, rnv, v3.DeprecatedLabel, PropDeprecated)

	// Required entries carry scalar getters. Their parent proxy retains the source index
	// even when the comparison uses a normalized schema view.
	j := make(map[string]int)
	k := make(map[string]int)
	if lSchema != nil {
		for i := range lSchema.Required.Value {
			j[lSchema.Required.Value[i].Value] = i
		}
	}
	if rSchema != nil {
		for i := range rSchema.Required.Value {
			k[rSchema.Required.Value[i].Value] = i
		}
	}
	var addedBreaking func(string) bool
	for g := range k {
		if _, ok := j[g]; !ok {
			if addedBreaking == nil {
				addedBreaking = c.requiredAdditionRule(lProxy, rProxy, lSchema, rSchema)
			}
			CreateChange(changes, PropertyAdded, v3.RequiredLabel,
				nil, rSchema.Required.Value[k[g]].GetValueNode(), addedBreaking(g), nil,
				rSchema.Required.Value[k[g]].GetValue)
			checkLocation((*changes)[len(*changes)-1].Context, rSchema.ParentProxy.Schema())
		}
	}
	for g := range j {
		if _, ok := k[g]; !ok {
			breaking := BreakingRemoved(CompSchema, PropRequired) && !c.exclusively(lProxy, rProxy, requestSchema)
			CreateChange(changes, PropertyRemoved, v3.RequiredLabel,
				lSchema.Required.Value[j[g]].GetValueNode(), nil, breaking, lSchema.Required.Value[j[g]].GetValue,
				nil)
			checkLocation((*changes)[len(*changes)-1].Context, lSchema.ParentProxy.Schema())
		}
	}

	compareSchemaEnum(lSchema, rSchema, changes)

	// Discriminator
	if (lSchema != nil && lSchema.Discriminator.Value != nil) && (rSchema != nil && rSchema.Discriminator.Value != nil) {
		// check if hash matches, if not then compare.
		if lSchema.Discriminator.Value.Hash() != rSchema.Discriminator.Value.Hash() {
			sc.DiscriminatorChanges = CompareDiscriminator(lSchema.Discriminator.Value, rSchema.Discriminator.Value)
		}
	}
	// added Discriminator
	if (lSchema == nil || lSchema.Discriminator.Value == nil) && (rSchema != nil && rSchema.Discriminator.Value != nil) {
		CreateChange(changes, ObjectAdded, v3.DiscriminatorLabel,
			nil, rSchema.Discriminator.ValueNode, BreakingAdded(CompSchema, PropDiscriminator), nil, rSchema.Discriminator.Value)
	}
	// removed Discriminator
	if (lSchema != nil && lSchema.Discriminator.Value != nil) && (rSchema == nil || rSchema.Discriminator.Value == nil) {
		CreateChange(changes, ObjectRemoved, v3.DiscriminatorLabel,
			lSchema.Discriminator.ValueNode, nil, BreakingRemoved(CompSchema, PropDiscriminator), lSchema.Discriminator.Value, nil)
	}

	// ExternalDocs
	if (lSchema != nil && lSchema.ExternalDocs.Value != nil) && (rSchema != nil && rSchema.ExternalDocs.Value != nil) {
		// check if hash matches, if not then compare.
		if lSchema.ExternalDocs.Value.Hash() != rSchema.ExternalDocs.Value.Hash() {
			sc.ExternalDocChanges = CompareExternalDocs(lSchema.ExternalDocs.Value, rSchema.ExternalDocs.Value)
		}
	}
	// added ExternalDocs
	if (lSchema == nil || lSchema.ExternalDocs.Value == nil) && (rSchema != nil && rSchema.ExternalDocs.Value != nil) {
		CreateChange(changes, ObjectAdded, v3.ExternalDocsLabel,
			nil, rSchema.ExternalDocs.ValueNode, BreakingAdded(CompSchema, PropExternalDocs), nil, rSchema.ExternalDocs.Value)
	}
	// removed ExternalDocs
	if (lSchema != nil && lSchema.ExternalDocs.Value != nil) && (rSchema == nil || rSchema.ExternalDocs.Value == nil) {
		CreateChange(changes, ObjectRemoved, v3.ExternalDocsLabel,
			lSchema.ExternalDocs.ValueNode, nil, BreakingRemoved(CompSchema, PropExternalDocs), lSchema.ExternalDocs.Value, nil)
	}

	// 3.1 properties
	// If
	if (lSchema != nil && lSchema.If.Value != nil) && (rSchema != nil && rSchema.If.Value != nil) {
		if !low.AreEqual(lSchema.If.Value, rSchema.If.Value) {
			sc.IfChanges = c.compareSchemas(lSchema.If.Value, rSchema.If.Value)
		}
	}
	// added If
	if (lSchema == nil || lSchema.If.Value == nil) && (rSchema != nil && rSchema.If.Value != nil) {
		CreateChange(changes, ObjectAdded, v3.IfLabel,
			nil, rSchema.If.ValueNode, BreakingAdded(CompSchema, PropIf), nil, rSchema.If.Value)
	}
	// removed If
	if (lSchema != nil && lSchema.If.Value != nil) && (rSchema == nil || rSchema.If.Value == nil) {
		CreateChange(changes, ObjectRemoved, v3.IfLabel,
			lSchema.If.ValueNode, nil, BreakingRemoved(CompSchema, PropIf), lSchema.If.Value, nil)
	}
	// Else
	if (lSchema != nil && lSchema.Else.Value != nil) && (rSchema == nil || rSchema.Else.Value != nil) {
		if !low.AreEqual(lSchema.Else.Value, rSchema.Else.Value) {
			sc.ElseChanges = c.compareSchemas(lSchema.Else.Value, rSchema.Else.Value)
		}
	}
	// added Else
	if (lSchema == nil || lSchema.Else.Value == nil) && (rSchema != nil && rSchema.Else.Value != nil) {
		CreateChange(changes, ObjectAdded, v3.ElseLabel,
			nil, rSchema.Else.ValueNode, BreakingAdded(CompSchema, PropElse), nil, rSchema.Else.Value)
	}
	// removed Else
	if (lSchema != nil && lSchema.Else.Value != nil) && (rSchema == nil || rSchema.Else.Value == nil) {
		CreateChange(changes, ObjectRemoved, v3.ElseLabel,
			lSchema.Else.ValueNode, nil, BreakingRemoved(CompSchema, PropElse), lSchema.Else.Value, nil)
	}
	// Then
	if (lSchema != nil && lSchema.Then.Value != nil) && (rSchema != nil && rSchema.Then.Value != nil) {
		if !low.AreEqual(lSchema.Then.Value, rSchema.Then.Value) {
			sc.ThenChanges = c.compareSchemas(lSchema.Then.Value, rSchema.Then.Value)
		}
	}
	// added Then
	if (lSchema == nil || lSchema.Then.Value == nil) && (rSchema != nil && rSchema.Then.Value != nil) {
		CreateChange(changes, ObjectAdded, v3.ThenLabel,
			nil, rSchema.Then.ValueNode, BreakingAdded(CompSchema, PropThen), nil, rSchema.Then.Value)
	}
	// removed Then
	if (lSchema != nil && lSchema.Then.Value != nil) && (rSchema == nil || rSchema.Then.Value == nil) {
		CreateChange(changes, ObjectRemoved, v3.ThenLabel,
			lSchema.Then.ValueNode, nil, BreakingRemoved(CompSchema, PropThen), lSchema.Then.Value, nil)
	}
	// PropertyNames
	if (lSchema != nil && lSchema.PropertyNames.Value != nil) && (rSchema != nil && rSchema.PropertyNames.Value != nil) {
		if !low.AreEqual(lSchema.PropertyNames.Value, rSchema.PropertyNames.Value) {
			sc.PropertyNamesChanges = c.compareSchemas(lSchema.PropertyNames.Value, rSchema.PropertyNames.Value)
		}
	}
	// added PropertyNames
	if (lSchema == nil || lSchema.PropertyNames.Value == nil) && (rSchema != nil && rSchema.PropertyNames.Value != nil) {
		CreateChange(changes, ObjectAdded, v3.PropertyNamesLabel,
			nil, rSchema.PropertyNames.ValueNode, BreakingAdded(CompSchema, PropPropertyNames), nil, rSchema.PropertyNames.Value)
	}
	// removed PropertyNames
	if (lSchema != nil && lSchema.PropertyNames.Value != nil) && (rSchema == nil || rSchema.PropertyNames.Value == nil) {
		CreateChange(changes, ObjectRemoved, v3.PropertyNamesLabel,
			lSchema.PropertyNames.ValueNode, nil, BreakingRemoved(CompSchema, PropPropertyNames), lSchema.PropertyNames.Value, nil)
	}
	// Contains
	if (lSchema != nil && lSchema.Contains.Value != nil) && (rSchema != nil && rSchema.Contains.Value != nil) {
		if !low.AreEqual(lSchema.Contains.Value, rSchema.Contains.Value) {
			sc.ContainsChanges = c.compareSchemas(lSchema.Contains.Value, rSchema.Contains.Value)
		}
	}
	// added Contains
	if (lSchema == nil || lSchema.Contains.Value == nil) && (rSchema != nil && rSchema.Contains.Value != nil) {
		CreateChange(changes, ObjectAdded, v3.ContainsLabel,
			nil, rSchema.Contains.ValueNode, BreakingAdded(CompSchema, PropContains), nil, rSchema.Contains.Value)
	}
	// removed Contains
	if (lSchema != nil && lSchema.Contains.Value != nil) && (rSchema == nil || rSchema.Contains.Value == nil) {
		CreateChange(changes, ObjectRemoved, v3.ContainsLabel,
			lSchema.Contains.ValueNode, nil, BreakingRemoved(CompSchema, PropContains), lSchema.Contains.Value, nil)
	}
	// UnevaluatedItems
	if (lSchema != nil && lSchema.UnevaluatedItems.Value != nil) && (rSchema != nil && rSchema.UnevaluatedItems.Value != nil) {
		if !low.AreEqual(lSchema.UnevaluatedItems.Value, rSchema.UnevaluatedItems.Value) {
			sc.UnevaluatedItemsChanges = c.compareSchemas(lSchema.UnevaluatedItems.Value, rSchema.UnevaluatedItems.Value)
		}
	}
	// added UnevaluatedItems
	if (lSchema == nil || lSchema.UnevaluatedItems.Value == nil) && (rSchema != nil && rSchema.UnevaluatedItems.Value != nil) {
		CreateChange(changes, ObjectAdded, v3.UnevaluatedItemsLabel,
			nil, rSchema.UnevaluatedItems.ValueNode, BreakingAdded(CompSchema, PropUnevaluatedItems), nil, rSchema.UnevaluatedItems.Value)
	}
	// removed UnevaluatedItems
	if (lSchema != nil && lSchema.UnevaluatedItems.Value != nil) && (rSchema == nil || rSchema.UnevaluatedItems.Value == nil) {
		CreateChange(changes, ObjectRemoved, v3.UnevaluatedItemsLabel,
			lSchema.UnevaluatedItems.ValueNode, nil, BreakingRemoved(CompSchema, PropUnevaluatedItems), lSchema.UnevaluatedItems.Value, nil)
	}

	// UnevaluatedProperties
	if (lSchema != nil && lSchema.UnevaluatedProperties.Value != nil) && (rSchema != nil && rSchema.UnevaluatedProperties.Value != nil) {
		if lSchema.UnevaluatedProperties.Value.IsA() && rSchema.UnevaluatedProperties.Value.IsA() {
			if !low.AreEqual(lSchema.UnevaluatedProperties.Value.A, rSchema.UnevaluatedProperties.Value.A) {
				sc.UnevaluatedPropertiesChanges = c.compareSchemas(lSchema.UnevaluatedProperties.Value.A, rSchema.UnevaluatedProperties.Value.A)
			}
		} else {
			if lSchema.UnevaluatedProperties.Value.IsB() && rSchema.UnevaluatedProperties.Value.IsB() {
				if lSchema.UnevaluatedProperties.Value.B != rSchema.UnevaluatedProperties.Value.B {
					CreateChange(changes, Modified, v3.UnevaluatedPropertiesLabel,
						lSchema.UnevaluatedProperties.ValueNode, rSchema.UnevaluatedProperties.ValueNode, BreakingModified(CompSchema, PropUnevaluatedProps),
						lSchema.UnevaluatedProperties.Value.B, rSchema.UnevaluatedProperties.Value.B)
				}
			} else {
				CreateChange(changes, Modified, v3.UnevaluatedPropertiesLabel,
					lSchema.UnevaluatedProperties.ValueNode, rSchema.UnevaluatedProperties.ValueNode, BreakingModified(CompSchema, PropUnevaluatedProps),
					lSchema.UnevaluatedProperties.Value.B, rSchema.UnevaluatedProperties.Value.B)
			}
		}
	}

	// added UnevaluatedProperties
	if (lSchema == nil || lSchema.UnevaluatedProperties.Value == nil) && (rSchema != nil && rSchema.UnevaluatedProperties.Value != nil) {
		CreateChange(changes, ObjectAdded, v3.UnevaluatedPropertiesLabel,
			nil, rSchema.UnevaluatedProperties.ValueNode, BreakingAdded(CompSchema, PropUnevaluatedProps), nil, rSchema.UnevaluatedProperties.Value)
	}
	// removed UnevaluatedProperties
	if (lSchema != nil && lSchema.UnevaluatedProperties.Value != nil) && (rSchema == nil || rSchema.UnevaluatedProperties.Value == nil) {
		CreateChange(changes, ObjectRemoved, v3.UnevaluatedPropertiesLabel,
			lSchema.UnevaluatedProperties.ValueNode, nil, BreakingRemoved(CompSchema, PropUnevaluatedProps), lSchema.UnevaluatedProperties.Value, nil)
	}

	// Not
	if (lSchema != nil && lSchema.Not.Value != nil) && (rSchema != nil && rSchema.Not.Value != nil) {
		if !low.AreEqual(lSchema.Not.Value, rSchema.Not.Value) {
			sc.NotChanges = c.compareSchemas(lSchema.Not.Value, rSchema.Not.Value)
		}
	}
	// added Not
	if (lSchema == nil || lSchema.Not.Value == nil) && (rSchema != nil && rSchema.Not.Value != nil) {
		CreateChange(changes, ObjectAdded, v3.NotLabel,
			nil, rSchema.Not.ValueNode, BreakingAdded(CompSchema, PropNot), nil, rSchema.Not.Value)
	}
	// removed not
	if (lSchema != nil && lSchema.Not.Value != nil) && (rSchema == nil || rSchema.Not.Value == nil) {
		CreateChange(changes, ObjectRemoved, v3.NotLabel,
			lSchema.Not.ValueNode, nil, BreakingRemoved(CompSchema, PropNot), lSchema.Not.Value, nil)
	}

	// items
	if (lSchema != nil && lSchema.Items.Value != nil) && (rSchema != nil && rSchema.Items.Value != nil) {
		if lSchema.Items.Value.IsA() && rSchema.Items.Value.IsA() {
			if !low.AreEqual(lSchema.Items.Value.A, rSchema.Items.Value.A) {
				sc.ItemsChanges = c.compareSchemas(lSchema.Items.Value.A, rSchema.Items.Value.A)
			}
		} else {
			CreateChange(changes, Modified, v3.ItemsLabel,
				lSchema.Items.ValueNode, rSchema.Items.ValueNode, BreakingModified(CompSchema, PropItems), lSchema.Items.Value.B, rSchema.Items.Value.B)
		}
	}
	// added Items
	if (lSchema == nil || lSchema.Items.Value == nil) && (rSchema != nil && rSchema.Items.Value != nil) {
		CreateChange(changes, ObjectAdded, v3.ItemsLabel,
			nil, rSchema.Items.ValueNode, BreakingAdded(CompSchema, PropItems), nil, rSchema.Items.Value)
	}
	// removed Items
	if (lSchema != nil && lSchema.Items.Value != nil) && (rSchema == nil || rSchema.Items.Value == nil) {
		CreateChange(changes, ObjectRemoved, v3.ItemsLabel,
			lSchema.Items.ValueNode, nil, BreakingRemoved(CompSchema, PropItems), lSchema.Items.Value, nil)
	}

	// $dynamicAnchor (JSON Schema 2020-12)
	lnv = nil
	rnv = nil
	if lSchema != nil && lSchema.DynamicAnchor.ValueNode != nil {
		lnv = lSchema.DynamicAnchor.ValueNode
	}
	if rSchema != nil && rSchema.DynamicAnchor.ValueNode != nil {
		rnv = rSchema.DynamicAnchor.ValueNode
	}
	addCheck(lnv, rnv, v3.DynamicAnchorLabel, PropDynamicAnchor)
	lnv = nil
	rnv = nil

	// $dynamicRef (JSON Schema 2020-12)
	if lSchema != nil && lSchema.DynamicRef.ValueNode != nil {
		lnv = lSchema.DynamicRef.ValueNode
	}
	if rSchema != nil && rSchema.DynamicRef.ValueNode != nil {
		rnv = rSchema.DynamicRef.ValueNode
	}
	addCheck(lnv, rnv, v3.DynamicRefLabel, PropDynamicRef)
	lnv = nil
	rnv = nil

	// $id (JSON Schema 2020-12)
	if lSchema != nil && lSchema.Id.ValueNode != nil {
		lnv = lSchema.Id.ValueNode
	}
	if rSchema != nil && rSchema.Id.ValueNode != nil {
		rnv = rSchema.Id.ValueNode
	}
	addCheck(lnv, rnv, base.IdLabel, PropId)
	lnv = nil
	rnv = nil

	// $comment (JSON Schema 2020-12)
	if lSchema != nil && lSchema.Comment.ValueNode != nil {
		lnv = lSchema.Comment.ValueNode
	}
	if rSchema != nil && rSchema.Comment.ValueNode != nil {
		rnv = rSchema.Comment.ValueNode
	}
	addCheck(lnv, rnv, base.CommentLabel, PropComment)
	lnv = nil
	rnv = nil

	// contentSchema (JSON Schema 2020-12) - recursive schema comparison
	if lSchema != nil && !lSchema.ContentSchema.IsEmpty() && rSchema != nil && !rSchema.ContentSchema.IsEmpty() {
		sc.ContentSchemaChanges = c.compareSchemas(lSchema.ContentSchema.Value, rSchema.ContentSchema.Value)
	}
	if lSchema != nil && !lSchema.ContentSchema.IsEmpty() && (rSchema == nil || rSchema.ContentSchema.IsEmpty()) {
		CreateChange(changes, PropertyRemoved, base.ContentSchemaLabel,
			lSchema.ContentSchema.ValueNode, nil,
			BreakingRemoved(CompSchema, PropContentSchema),
			lSchema.ContentSchema.Value, nil)
	}
	if (lSchema == nil || lSchema.ContentSchema.IsEmpty()) && rSchema != nil && !rSchema.ContentSchema.IsEmpty() {
		CreateChange(changes, PropertyAdded, base.ContentSchemaLabel,
			nil, rSchema.ContentSchema.ValueNode,
			BreakingAdded(CompSchema, PropContentSchema),
			nil, rSchema.ContentSchema.Value)
	}

	// $vocabulary (JSON Schema 2020-12) - map comparison
	// note: vocabulary changes are stored in VocabularyChanges and counted separately
	// in TotalChanges(), so they should NOT be appended to the main changes slice
	var lVocab, rVocab *orderedmap.Map[low.KeyReference[string], low.ValueReference[bool]]
	if lSchema != nil {
		lVocab = lSchema.Vocabulary.Value
	}
	if rSchema != nil {
		rVocab = rSchema.Vocabulary.Value
	}
	if lVocab != nil || rVocab != nil {
		sc.VocabularyChanges = checkVocabularyChanges(lVocab, rVocab)
	}

	// check extensions
	var lext *orderedmap.Map[low.KeyReference[string], low.ValueReference[*yaml.Node]]
	var rext *orderedmap.Map[low.KeyReference[string], low.ValueReference[*yaml.Node]]
	if lSchema != nil {
		lext = lSchema.Extensions
	}
	if rSchema != nil {
		rext = rSchema.Extensions
	}
	if lext != nil && rext != nil {
		sc.ExtensionChanges = CompareExtensions(lext, rext)
		for _, edit := range sc.ExtensionChanges.GetAllChanges() {
			// Kubernetes list topology only applies to arrays. Retain the
			// removal, including its source, even when it had no effect.
			if edit.ChangeType == ObjectRemoved && edit.Property == "x-kubernetes-list-type" &&
				usageField(lSchema.RootNode, edit.Property) != nil &&
				excludesArrays(lSchema, make(map[*yaml.Node]bool)) && excludesArrays(rSchema, make(map[*yaml.Node]bool)) {
				edit.Breaking = false
			}
		}
	}

	// check core properties
	CheckProperties(props)

	// Post-process: Update context line numbers for Type changes to use schema KeyNode for better context
	// This provides line where "schema:" is defined, not "type: value"
	if changes != nil && len(*changes) > 0 {
		for _, change := range *changes {
			if change.Property == v3.TypeLabel && change.Context != nil {
				// A YAML sequence has no scalar text. Preserve its members for
				// consumers that distinguish edits to different unions.
				if lSchema != nil && utils.IsNodeArray(lSchema.Type.ValueNode) {
					change.OriginalEncoded = schemavalue.Encode(lSchema.Type.ValueNode)
				}
				if rSchema != nil && utils.IsNodeArray(rSchema.Type.ValueNode) {
					change.NewEncoded = schemavalue.Encode(rSchema.Type.ValueNode)
				}
				if lProxy != nil && lProxy.GetKeyNode() != nil {
					line := lProxy.GetKeyNode().Line
					col := lProxy.GetKeyNode().Column
					change.Context.OriginalLine = &line
					change.Context.OriginalColumn = &col
				}
				if rProxy != nil && rProxy.GetKeyNode() != nil {
					line := rProxy.GetKeyNode().Line
					col := rProxy.GetKeyNode().Column
					change.Context.NewLine = &line
					change.Context.NewColumn = &col
				}
				break // found the type change, no need to continue
			}
		}
	}
}

// A single conjunct can rule arrays out. An untyped schema, an unresolved
// reference or a cycle alone cannot establish this.
func excludesArrays(schema *base.Schema, seen map[*yaml.Node]bool) bool {
	if schema == nil || schema.RootNode == nil || seen[schema.RootNode] {
		return false
	}
	seen[schema.RootNode] = true
	if declared := schema.Type.ValueNode; declared != nil {
		var walker usageWalker
		if types, ok := walker.declaredTypes(utils.NodeAlias(declared), false); ok && types&arrayType == 0 {
			return true
		}
	}
	for _, branch := range schema.AllOf.Value {
		if branch.Value != nil && excludesArrays(branch.Value.Schema(), seen) {
			return true
		}
	}
	return false
}

// equalSchemaTypes reports whether two type nodes allow the same types, the way Schema.Hash reads them:
// order is ignored, a bare YAML null is the type name 'null', and a single type equals a one entry array.
func equalSchemaTypes(left, right *yaml.Node) bool {
	left, right = utils.NodeAlias(left), utils.NodeAlias(right)
	if left == nil || right == nil || (left.Kind != yaml.SequenceNode && right.Kind != yaml.SequenceNode) {
		return false
	}
	lt, lok := schemaTypeNames(left)
	rt, rok := schemaTypeNames(right)
	if !lok || !rok || len(lt) != len(rt) {
		return false
	}
	slices.Sort(lt)
	slices.Sort(rt)
	return slices.Equal(lt, rt)
}

// schemaTypeNames returns the type names held by a type node, which is a single type or an array of them.
func schemaTypeNames(node *yaml.Node) ([]string, bool) {
	items := []*yaml.Node{node}
	if node.Kind == yaml.SequenceNode {
		items = node.Content
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		name, ok := extractScalarTypeName(utils.NodeAlias(item))
		if !ok {
			return nil, false
		}
		names = append(names, name)
	}
	return names, true
}

func schemasUseEquivalentSimpleScalarUnion(l, r *base.SchemaProxy) bool {
	return schemaPairUsesEquivalentSimpleScalarUnion(l, r) ||
		schemaPairUsesEquivalentSimpleScalarUnion(r, l)
}

func schemaComparisonViewForSimpleAllOfObject(proxy *base.SchemaProxy, schema *base.Schema) *base.Schema {
	if !isSimpleAllOfObjectSchema(proxy, schema) {
		return schema
	}
	merged, ok := mergeSimpleAllOfObjectSchemaView(schema)
	if !ok {
		return schema
	}
	return merged
}

func isSimpleAllOfObjectSchema(proxy *base.SchemaProxy, schema *base.Schema) bool {
	if proxy == nil || schema == nil || len(schema.AllOf.Value) == 0 {
		return false
	}
	if len(schema.OneOf.Value) > 0 || len(schema.AnyOf.Value) > 0 || len(schema.PrefixItems.Value) > 0 || schema.Not.Value != nil {
		return false
	}
	for _, branch := range schema.AllOf.Value {
		if branch.Value == nil || branch.Value.IsReference() || !schemaNodeHasOnlyAllowedKeys(branch.Value.GetValueNode(), simpleAllOfObjectBranchKeys) {
			return false
		}
		branchSchema := branch.Value.Schema()
		if branchSchema == nil || len(branchSchema.OneOf.Value) > 0 || len(branchSchema.AnyOf.Value) > 0 ||
			len(branchSchema.AllOf.Value) > 0 || len(branchSchema.PrefixItems.Value) > 0 || branchSchema.Not.Value != nil {
			return false
		}
	}
	return true
}

var simpleAllOfObjectBranchKeys = map[string]struct{}{
	v3.DescriptionLabel: {},
	v3.PropertiesLabel:  {},
	v3.RequiredLabel:    {},
	v3.TitleLabel:       {},
	v3.TypeLabel:        {},
}

func mergeSimpleAllOfObjectSchemaView(schema *base.Schema) (*base.Schema, bool) {
	if schema == nil {
		return nil, false
	}
	merged := copySchemaPublicFields(schema)

	typeRef, ok := mergeSimpleAllOfObjectType(schema)
	if !ok {
		return nil, false
	}
	descriptionRef, ok := mergeCompatibleStringNodeReference(schema.Description, schema.AllOf.Value, func(branch *base.Schema) low.NodeReference[string] {
		return branch.Description
	})
	if !ok {
		return nil, false
	}
	titleRef, ok := mergeCompatibleStringNodeReference(schema.Title, schema.AllOf.Value, func(branch *base.Schema) low.NodeReference[string] {
		return branch.Title
	})
	if !ok {
		return nil, false
	}
	propertiesRef, ok := mergeSimpleAllOfObjectProperties(schema)
	if !ok {
		return nil, false
	}
	requiredRef := mergeSimpleAllOfRequired(schema)

	merged.Type = typeRef
	merged.Description = descriptionRef
	merged.Title = titleRef
	merged.Properties = propertiesRef
	merged.Required = requiredRef

	return merged, true
}

// copySchemaPublicFields creates a shallow comparison view without copying the
// schema's internal sync.Map. Public model values intentionally retain their
// existing pointers because the view is read-only.
func copySchemaPublicFields(schema *base.Schema) *base.Schema {
	source := reflect.ValueOf(schema).Elem()
	destination := reflect.ValueOf(&base.Schema{}).Elem()
	schemaType := source.Type()
	for i := 0; i < source.NumField(); i++ {
		if schemaType.Field(i).PkgPath == "" {
			destination.Field(i).Set(source.Field(i))
		}
	}
	return destination.Addr().Interface().(*base.Schema)
}

func mergeSimpleAllOfObjectType(schema *base.Schema) (low.NodeReference[base.SchemaDynamicValue[string, []low.ValueReference[string]]], bool) {
	selected := schema.Type
	hasType := !schema.Type.IsEmpty()
	if hasType {
		if selected.Value.IsB() {
			return selected, false
		}
		if selected.Value.A != "" && selected.Value.A != "object" {
			return selected, false
		}
	}

	for _, branch := range schema.AllOf.Value {
		branchSchema := branch.Value.Schema()
		if branchSchema == nil || branchSchema.Type.IsEmpty() {
			continue
		}
		if branchSchema.Type.Value.IsB() {
			return selected, false
		}
		if branchSchema.Type.Value.A != "" && branchSchema.Type.Value.A != "object" {
			return selected, false
		}
		if !hasType {
			selected = branchSchema.Type
			hasType = true
			continue
		}
		if selected.Value.A != branchSchema.Type.Value.A {
			return selected, false
		}
	}
	return selected, true
}

func mergeCompatibleStringNodeReference(
	baseRef low.NodeReference[string],
	allOf []low.ValueReference[*base.SchemaProxy],
	selector func(*base.Schema) low.NodeReference[string],
) (low.NodeReference[string], bool) {
	selected := baseRef
	hasValue := selected.Value != ""

	for _, branch := range allOf {
		branchSchema := branch.Value.Schema()
		if branchSchema == nil {
			continue
		}
		candidate := selector(branchSchema)
		if candidate.Value == "" {
			continue
		}
		if !hasValue {
			selected = candidate
			hasValue = true
			continue
		}
		if selected.Value != candidate.Value {
			return selected, false
		}
	}

	return selected, true
}

func mergeSimpleAllOfObjectProperties(
	schema *base.Schema,
) (low.NodeReference[*orderedmap.Map[low.KeyReference[string], low.ValueReference[*base.SchemaProxy]]], bool) {
	merged := orderedmap.New[low.KeyReference[string], low.ValueReference[*base.SchemaProxy]]()
	seen := make(map[string]low.ValueReference[*base.SchemaProxy])

	appendProperties := func(properties *orderedmap.Map[low.KeyReference[string], low.ValueReference[*base.SchemaProxy]]) bool {
		if properties == nil {
			return true
		}
		for keyRef, valueRef := range properties.FromOldest() {
			existing, ok := seen[keyRef.Value]
			if ok {
				if existing.Value == nil || valueRef.Value == nil {
					if existing.Value != valueRef.Value {
						return false
					}
					continue
				}
				if existing.Value.Hash() != valueRef.Value.Hash() {
					return false
				}
				continue
			}
			merged.Set(keyRef, valueRef)
			seen[keyRef.Value] = valueRef
		}
		return true
	}

	if !appendProperties(schema.Properties.Value) {
		return low.NodeReference[*orderedmap.Map[low.KeyReference[string], low.ValueReference[*base.SchemaProxy]]]{}, false
	}
	for _, branch := range schema.AllOf.Value {
		branchSchema := branch.Value.Schema()
		if branchSchema == nil || !appendProperties(branchSchema.Properties.Value) {
			return low.NodeReference[*orderedmap.Map[low.KeyReference[string], low.ValueReference[*base.SchemaProxy]]]{}, false
		}
	}

	if len(seen) == 0 {
		return low.NodeReference[*orderedmap.Map[low.KeyReference[string], low.ValueReference[*base.SchemaProxy]]]{}, true
	}

	return low.NodeReference[*orderedmap.Map[low.KeyReference[string], low.ValueReference[*base.SchemaProxy]]]{
		Value: merged,
	}, true
}

func mergeSimpleAllOfRequired(schema *base.Schema) low.NodeReference[[]low.ValueReference[string]] {
	selected := schema.Required
	seen := make(map[string]struct{})
	var merged []low.ValueReference[string]

	appendRequired := func(values []low.ValueReference[string]) {
		for _, value := range values {
			if _, ok := seen[value.Value]; ok {
				continue
			}
			seen[value.Value] = struct{}{}
			merged = append(merged, value)
		}
	}

	appendRequired(schema.Required.Value)
	for _, branch := range schema.AllOf.Value {
		branchSchema := branch.Value.Schema()
		if branchSchema != nil {
			appendRequired(branchSchema.Required.Value)
		}
	}

	selected.Value = merged
	if len(merged) == 0 {
		selected.Value = nil
	}
	return selected
}

func schemaPairUsesEquivalentSimpleScalarUnion(typeProxy, anyOfProxy *base.SchemaProxy) bool {
	if !isPureTypeArraySchema(typeProxy) || !isPureAnyOfUnionSchema(anyOfProxy) {
		return false
	}

	typeSet, ok := extractTypeArraySet(typeProxy)
	if !ok {
		return false
	}
	anyOfSet, ok := extractSimpleAnyOfTypeSet(anyOfProxy.Schema().AnyOf.Value)
	if !ok || len(typeSet) != len(anyOfSet) {
		return false
	}
	for t := range typeSet {
		if _, found := anyOfSet[t]; !found {
			return false
		}
	}
	return true
}

func isPureTypeArraySchema(proxy *base.SchemaProxy) bool {
	node := schemaDefinitionNode(proxy)
	if !schemaNodeHasSingleKey(node, v3.TypeLabel) {
		return false
	}
	typeNode := node.Content[1]
	return typeNode.Kind == yaml.SequenceNode && len(typeNode.Content) > 0
}

func isPureAnyOfUnionSchema(proxy *base.SchemaProxy) bool {
	if !schemaNodeHasSingleKey(schemaDefinitionNode(proxy), v3.AnyOfLabel) {
		return false
	}
	schema := proxy.Schema()
	return schema != nil && len(schema.AnyOf.Value) > 0
}

// schemaDefinitionNode returns the node a schema is defined by, following a reference to the schema it points to.
func schemaDefinitionNode(proxy *base.SchemaProxy) *yaml.Node {
	if proxy == nil {
		return nil
	}
	node := proxy.GetValueNode()
	if isRef, _, _ := utils.IsNodeRefValue(node); isRef {
		if proxy.GetIndex() == nil {
			return nil
		}
		node, _, _, _ = low.LocateRefNodeWithContext(proxy.GetContext(), node, proxy.GetIndex())
	}
	return node
}

func schemaNodeHasSingleKey(node *yaml.Node, key string) bool {
	return node != nil && node.Kind == yaml.MappingNode && len(node.Content) == 2 && node.Content[0].Value == key
}

func schemaNodeHasOnlyAllowedKeys(node *yaml.Node, allowed map[string]struct{}) bool {
	if node == nil || node.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i < len(node.Content); i += 2 {
		if _, ok := allowed[node.Content[i].Value]; !ok {
			return false
		}
	}
	return true
}

func extractTypeArraySet(proxy *base.SchemaProxy) (map[string]struct{}, bool) {
	node := schemaDefinitionNode(proxy)
	if !schemaNodeHasSingleKey(node, v3.TypeLabel) {
		return nil, false
	}
	typeNode := node.Content[1]
	if typeNode.Kind != yaml.SequenceNode || len(typeNode.Content) == 0 {
		return nil, false
	}
	typeSet := make(map[string]struct{}, len(typeNode.Content))
	for _, value := range typeNode.Content {
		typeName, ok := extractScalarTypeName(value)
		if !ok {
			return nil, false
		}
		typeSet[typeName] = struct{}{}
	}
	return typeSet, len(typeSet) > 0
}

func extractSimpleAnyOfTypeSet(anyOf []low.ValueReference[*base.SchemaProxy]) (map[string]struct{}, bool) {
	if len(anyOf) == 0 {
		return nil, false
	}
	typeSet := make(map[string]struct{}, len(anyOf))
	for _, branch := range anyOf {
		if branch.Value == nil || branch.Value.IsReference() || !schemaNodeHasSingleKey(branch.Value.GetValueNode(), v3.TypeLabel) {
			return nil, false
		}
		typeName, ok := extractScalarTypeName(branch.Value.GetValueNode().Content[1])
		if !ok {
			return nil, false
		}
		typeSet[typeName] = struct{}{}
	}
	return typeSet, len(typeSet) > 0
}

func extractScalarTypeName(node *yaml.Node) (string, bool) {
	if node == nil || node.Kind != yaml.ScalarNode {
		return "", false
	}
	if node.Tag == "!!null" {
		return "null", true
	}
	if node.Value == "" {
		return "", false
	}
	return node.Value, true
}

func checkExamples(lSchema *base.Schema, rSchema *base.Schema, changes *[]*Change) {
	if lSchema == nil && rSchema == nil {
		return
	}

	// check examples (3.1+)
	var lExampKey, rExampKey []string
	lExampN := make(map[string]*yaml.Node)
	rExampN := make(map[string]*yaml.Node)
	lExampVal := make(map[string]any)
	rExampVal := make(map[string]any)

	// create keys by hashing values
	if lSchema != nil && lSchema.Examples.ValueNode != nil {
		for i := range lSchema.Examples.ValueNode.Content {
			key := low.GenerateHashString(lSchema.Examples.ValueNode.Content[i].Value)
			lExampKey = append(lExampKey, key)
			lExampVal[key] = lSchema.Examples.ValueNode.Content[i].Value
			lExampN[key] = lSchema.Examples.ValueNode.Content[i]

		}
	}
	if rSchema != nil && rSchema.Examples.ValueNode != nil {
		for i := range rSchema.Examples.ValueNode.Content {
			key := low.GenerateHashString(rSchema.Examples.ValueNode.Content[i].Value)
			rExampKey = append(rExampKey, key)
			rExampVal[key] = rSchema.Examples.ValueNode.Content[i].Value
			rExampN[key] = rSchema.Examples.ValueNode.Content[i]
		}
	}

	// if examples equal lengths, check for equality
	if len(lExampKey) == len(rExampKey) {
		for i := range lExampKey {
			if lExampKey[i] != rExampKey[i] {
				CreateChangeWithEncoding(changes, Modified, v3.ExamplesLabel,
					lExampN[lExampKey[i]], rExampN[rExampKey[i]], BreakingModified(CompSchema, PropExamples),
					lExampVal[lExampKey[i]], rExampVal[rExampKey[i]])
			}
		}
	}
	// examples were removed.
	if len(lExampKey) > len(rExampKey) {
		for i := range lExampKey {
			if i < len(rExampKey) && lExampKey[i] != rExampKey[i] {
				CreateChangeWithEncoding(changes, Modified, v3.ExamplesLabel,
					lExampN[lExampKey[i]], rExampN[rExampKey[i]], BreakingModified(CompSchema, PropExamples),
					lExampVal[lExampKey[i]], rExampVal[rExampKey[i]])
			}
			if i >= len(rExampKey) {
				CreateChangeWithEncoding(changes, ObjectRemoved, v3.ExamplesLabel,
					lExampN[lExampKey[i]], nil, BreakingRemoved(CompSchema, PropExamples),
					lExampVal[lExampKey[i]], nil)
			}
		}
	}

	// examples were added
	if len(lExampKey) < len(rExampKey) {
		for i := range rExampKey {
			if i < len(lExampKey) && lExampKey[i] != rExampKey[i] {
				CreateChangeWithEncoding(changes, Modified, v3.ExamplesLabel,
					lExampN[lExampKey[i]], rExampN[rExampKey[i]], BreakingModified(CompSchema, PropExamples),
					lExampVal[lExampKey[i]], rExampVal[rExampKey[i]])
			}
			if i >= len(lExampKey) {
				CreateChangeWithEncoding(changes, ObjectAdded, v3.ExamplesLabel,
					nil, rExampN[rExampKey[i]], BreakingAdded(CompSchema, PropExamples),
					nil, rExampVal[rExampKey[i]])
			}
		}
	}
}

func (c *schemaComparison) compareBranch(left, right *base.SchemaProxy, index int) *SchemaChanges {
	change := c.compareSchemas(left, right)
	if change != nil {
		change.compositionSlot = index + 1
	}
	return change
}

func (c *schemaComparison) extractSchemaChanges(
	lSchema []low.ValueReference[*base.SchemaProxy],
	rSchema []low.ValueReference[*base.SchemaProxy],
	label string,
	sc *[]*SchemaChanges,
	changes *[]*Change,
) {
	// if there is nothing here, there is nothing to do.
	if lSchema == nil && rSchema == nil {
		return
	}

	if isOrderInsensitiveSchemaCompositionLabel(label) {
		c.extractOrderInsensitiveSchemaChanges(lSchema, rSchema, label, sc, changes)
		return
	}

	x := "%x"
	// create hash key maps to check equality
	lKeys := make([]string, 0, len(lSchema))
	rKeys := make([]string, 0, len(rSchema))
	lEntities := make(map[string]*base.SchemaProxy)
	rEntities := make(map[string]*base.SchemaProxy)

	for h := range lSchema {
		q := lSchema[h].Value
		z := fmt.Sprintf(x, q.Hash())
		lKeys = append(lKeys, z)
		lEntities[z] = q
	}
	for h := range rSchema {
		q := rSchema[h].Value
		z := fmt.Sprintf(x, q.Hash())
		rKeys = append(rKeys, z)
		rEntities[z] = q
	}

	// check for identical lengths
	if len(lKeys) == len(rKeys) {
		for w := range lKeys {
			// keys are different, which means there are changes.
			if lKeys[w] != rKeys[w] {
				*sc = append(*sc, c.compareBranch(lEntities[lKeys[w]], rEntities[rKeys[w]], w))
			}
		}
	}

	// things were removed
	if len(lKeys) > len(rKeys) {
		for w := range lKeys {
			if w < len(rKeys) && lKeys[w] != rKeys[w] {
				*sc = append(*sc, c.compareBranch(lEntities[lKeys[w]], rEntities[rKeys[w]], w))
			}
			if w >= len(rKeys) {
				breaking := schemaCompositionChangeBreaking(label, ObjectRemoved)
				CreateChange(changes, ObjectRemoved, label,
					lEntities[lKeys[w]].GetValueNode(), nil, breaking, lEntities[lKeys[w]], nil)
			}
		}
	}

	// things were added
	if len(rKeys) > len(lKeys) {
		for w := range rKeys {
			if w < len(lKeys) && rKeys[w] != lKeys[w] {
				*sc = append(*sc, c.compareBranch(lEntities[lKeys[w]], rEntities[rKeys[w]], w))
			}
			if w >= len(lKeys) {
				breaking := schemaCompositionChangeBreaking(label, ObjectAdded)
				CreateChange(changes, ObjectAdded, label,
					nil, rEntities[rKeys[w]].GetValueNode(), breaking, nil, rEntities[rKeys[w]])
			}
		}
	}
}

type schemaCompositionEntry struct {
	identity  string
	stableKey string
	position  int
	proxy     *base.SchemaProxy
}

type schemaCompositionPair struct {
	left  schemaCompositionEntry
	right schemaCompositionEntry
}

type schemaCompositionPairCandidate struct {
	left            schemaCompositionEntry
	right           schemaCompositionEntry
	totalChanges    int
	breakingChanges int
	stableKeyMatch  bool
}

func isOrderInsensitiveSchemaCompositionLabel(label string) bool {
	switch label {
	case v3.AllOfLabel, v3.AnyOfLabel, v3.OneOfLabel:
		return true
	default:
		return false
	}
}

func schemaCompositionEntryIdentity(proxy *base.SchemaProxy) string {
	if proxy == nil {
		return "nil"
	}
	if proxy.IsReference() {
		return "ref:" + proxy.GetReference()
	}
	return fmt.Sprintf("hash:%x", proxy.Hash())
}

func buildSchemaCompositionEntries(schema []low.ValueReference[*base.SchemaProxy]) []schemaCompositionEntry {
	entries := make([]schemaCompositionEntry, 0, len(schema))
	for i := range schema {
		proxy := schema[i].Value
		entries = append(entries, schemaCompositionEntry{
			identity:  schemaCompositionEntryIdentity(proxy),
			stableKey: schemaCompositionEntryStableKey(proxy),
			position:  i,
			proxy:     proxy,
		})
	}
	return entries
}

func schemaCompositionEntryStableKey(proxy *base.SchemaProxy) string {
	if proxy == nil {
		return "nil"
	}
	if proxy.IsReference() {
		return "ref:" + proxy.GetReference()
	}
	schema := proxy.Schema()
	if schema == nil {
		return fmt.Sprintf("hash:%x", proxy.Hash())
	}

	parts := make([]string, 0, 4)
	switch {
	case schema.Type.Value.A != "":
		parts = append(parts, "type:"+schema.Type.Value.A)
	case len(schema.Type.Value.B) > 0:
		types := make([]string, len(schema.Type.Value.B))
		for i := range schema.Type.Value.B {
			types[i] = schema.Type.Value.B[i].Value
		}
		sort.Strings(types)
		parts = append(parts, "types:"+strings.Join(types, ","))
	}
	if schema.Title.Value != "" {
		parts = append(parts, "title:"+schema.Title.Value)
	}
	if schema.Properties.Value != nil {
		propertyNames := make([]string, 0, schema.Properties.Value.Len())
		for k := range schema.Properties.Value.KeysFromOldest() {
			propertyNames = append(propertyNames, k.Value)
		}
		sort.Strings(propertyNames)
		parts = append(parts, "props:"+strings.Join(propertyNames, ","))
	}
	if len(parts) == 0 {
		return fmt.Sprintf("hash:%x", proxy.Hash())
	}
	return strings.Join(parts, "|")
}

func pairExactSchemaCompositionEntries(
	leftEntries, rightEntries []schemaCompositionEntry,
) ([]schemaCompositionPair, []schemaCompositionEntry, []schemaCompositionEntry) {
	rightIndexesByIdentity := make(map[string][]int)
	matchedRightIndexes := make(map[int]bool)
	pairs := make([]schemaCompositionPair, 0)
	leftUnmatched := make([]schemaCompositionEntry, 0)
	rightUnmatched := make([]schemaCompositionEntry, 0)

	for i := range rightEntries {
		rightIndexesByIdentity[rightEntries[i].identity] = append(rightIndexesByIdentity[rightEntries[i].identity], i)
	}

	for i := range leftEntries {
		indexes := rightIndexesByIdentity[leftEntries[i].identity]
		if len(indexes) == 0 {
			leftUnmatched = append(leftUnmatched, leftEntries[i])
			continue
		}

		rightIndex := indexes[0]
		rightIndexesByIdentity[leftEntries[i].identity] = indexes[1:]
		matchedRightIndexes[rightIndex] = true
		pairs = append(pairs, schemaCompositionPair{
			left:  leftEntries[i],
			right: rightEntries[rightIndex],
		})
	}

	for i := range rightEntries {
		if matchedRightIndexes[i] {
			continue
		}
		rightUnmatched = append(rightUnmatched, rightEntries[i])
	}

	return pairs, leftUnmatched, rightUnmatched
}

func (c *schemaComparison) buildSchemaCompositionPairCandidateMatrix(
	rowEntries, columnEntries []schemaCompositionEntry,
	swapPairDirection bool,
) [][]schemaCompositionPairCandidate {
	matrix := make([][]schemaCompositionPairCandidate, len(rowEntries))
	for i := range rowEntries {
		row := make([]schemaCompositionPairCandidate, len(columnEntries))
		for j := range columnEntries {
			leftEntry := rowEntries[i]
			rightEntry := columnEntries[j]
			if swapPairDirection {
				leftEntry = columnEntries[j]
				rightEntry = rowEntries[i]
			}
			score := c.score(leftEntry.proxy, rightEntry.proxy)
			row[j] = schemaCompositionPairCandidate{
				left:            leftEntry,
				right:           rightEntry,
				totalChanges:    score.total,
				breakingChanges: score.breaking,
				stableKeyMatch:  leftEntry.stableKey == rightEntry.stableKey,
			}
		}
		matrix[i] = row
	}
	return matrix
}

func schemaCompositionPairingSignature(candidates []schemaCompositionPairCandidate) []int {
	sortedCandidates := slices.Clone(candidates)
	sort.Slice(sortedCandidates, func(i, j int) bool {
		if sortedCandidates[i].left.position != sortedCandidates[j].left.position {
			return sortedCandidates[i].left.position < sortedCandidates[j].left.position
		}
		return sortedCandidates[i].right.position < sortedCandidates[j].right.position
	})

	signature := make([]int, 0, len(sortedCandidates)*2)
	for i := range sortedCandidates {
		signature = append(signature, sortedCandidates[i].left.position, sortedCandidates[i].right.position)
	}
	return signature
}

func schemaCompositionPairingIsBetter(
	candidates []schemaCompositionPairCandidate,
	best []schemaCompositionPairCandidate,
) bool {
	totalChanges := 0
	totalBreaking := 0
	stableKeyMismatches := 0
	for i := range candidates {
		totalChanges += candidates[i].totalChanges
		totalBreaking += candidates[i].breakingChanges
		if !candidates[i].stableKeyMatch {
			stableKeyMismatches++
		}
	}

	bestTotalChanges := 0
	bestTotalBreaking := 0
	bestStableKeyMismatches := 0
	for i := range best {
		bestTotalChanges += best[i].totalChanges
		bestTotalBreaking += best[i].breakingChanges
		if !best[i].stableKeyMatch {
			bestStableKeyMismatches++
		}
	}

	switch {
	case len(best) == 0:
		return true
	case totalChanges != bestTotalChanges:
		return totalChanges < bestTotalChanges
	case stableKeyMismatches != bestStableKeyMismatches:
		return stableKeyMismatches < bestStableKeyMismatches
	case totalBreaking != bestTotalBreaking:
		return totalBreaking < bestTotalBreaking
	}

	signature := schemaCompositionPairingSignature(candidates)
	bestSignature := schemaCompositionPairingSignature(best)
	for i := range signature {
		if signature[i] != bestSignature[i] {
			return signature[i] < bestSignature[i]
		}
	}
	return false
}

func selectBestSchemaCompositionPairCandidates(
	matrix [][]schemaCompositionPairCandidate,
) []schemaCompositionPairCandidate {
	if len(matrix) == 0 {
		return nil
	}

	// Single rows are linear. Up to three columns have at most six
	// assignments, so no assignment solver or cost vectors are needed.
	if len(matrix) > 1 && len(matrix[0]) > 3 {
		return minimumCompositionAssignment(matrix)
	}

	used := make([]bool, len(matrix[0]))
	current := make([]schemaCompositionPairCandidate, 0, len(matrix))
	var best []schemaCompositionPairCandidate

	var search func(int)
	search = func(row int) {
		if row == len(matrix) {
			if schemaCompositionPairingIsBetter(current, best) {
				best = slices.Clone(current)
			}
			return
		}

		for i := range matrix[row] {
			if used[i] {
				continue
			}
			used[i] = true
			current = append(current, matrix[row][i])
			search(row + 1)
			current = current[:len(current)-1]
			used[i] = false
		}
	}

	search(0)
	return best
}

func (c *schemaComparison) pairUnmatchedSchemaCompositionEntries(
	leftEntries, rightEntries []schemaCompositionEntry,
) []schemaCompositionPair {
	if len(leftEntries) == 0 || len(rightEntries) == 0 {
		return nil
	}

	// A shared reference can change every quick hash even though no
	// branch changed locally. Prove the optimum before building n*m scores.
	if len(leftEntries) > 3 && len(leftEntries) == len(rightEntries) {
		if pairs := c.unchangedCompositionPairs(leftEntries, rightEntries); pairs != nil {
			return pairs
		}
	}

	var matrix [][]schemaCompositionPairCandidate
	if len(leftEntries) > len(rightEntries) {
		matrix = c.buildSchemaCompositionPairCandidateMatrix(rightEntries, leftEntries, true)
	} else {
		matrix = c.buildSchemaCompositionPairCandidateMatrix(leftEntries, rightEntries, false)
	}

	selected := selectBestSchemaCompositionPairCandidates(matrix)
	pairs := make([]schemaCompositionPair, 0, len(selected))
	for i := range selected {
		pairs = append(pairs, schemaCompositionPair{
			left:  selected[i].left,
			right: selected[i].right,
		})
	}

	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].left.position != pairs[j].left.position {
			return pairs[i].left.position < pairs[j].left.position
		}
		return pairs[i].right.position < pairs[j].right.position
	})
	return pairs
}

func schemaCompositionChangeBreaking(label string, changeType int) bool {
	switch label {
	case v3.AllOfLabel:
		if changeType == ObjectAdded {
			return BreakingAdded(CompSchema, PropAllOf)
		}
		return BreakingRemoved(CompSchema, PropAllOf)
	case v3.AnyOfLabel:
		if changeType == ObjectAdded {
			return BreakingAdded(CompSchema, PropAnyOf)
		}
		return BreakingRemoved(CompSchema, PropAnyOf)
	case v3.OneOfLabel:
		if changeType == ObjectAdded {
			return BreakingAdded(CompSchema, PropOneOf)
		}
		return BreakingRemoved(CompSchema, PropOneOf)
	case v3.PrefixItemsLabel:
		if changeType == ObjectAdded {
			return BreakingAdded(CompSchema, PropPrefixItems)
		}
		return BreakingRemoved(CompSchema, PropPrefixItems)
	default:
		return changeType != ObjectAdded
	}
}

func (c *schemaComparison) extractOrderInsensitiveSchemaChanges(
	lSchema []low.ValueReference[*base.SchemaProxy],
	rSchema []low.ValueReference[*base.SchemaProxy],
	label string,
	sc *[]*SchemaChanges,
	changes *[]*Change,
) {
	leftEntries := buildSchemaCompositionEntries(lSchema)
	rightEntries := buildSchemaCompositionEntries(rSchema)

	exactPairs, leftUnmatched, rightUnmatched := pairExactSchemaCompositionEntries(leftEntries, rightEntries)
	unmatchedPairs := c.pairUnmatchedSchemaCompositionEntries(leftUnmatched, rightUnmatched)

	for i := range exactPairs {
		pair := exactPairs[i]
		if changes := c.compareBranch(pair.left.proxy, pair.right.proxy, pair.right.position); changes != nil {
			*sc = append(*sc, changes)
		}
	}
	for i := range unmatchedPairs {
		pair := unmatchedPairs[i]
		if change := c.compareBranch(pair.left.proxy, pair.right.proxy, pair.right.position); change != nil {
			*sc = append(*sc, change)
		}
	}

	matchedLeftPositions := make(map[int]bool)
	matchedRightPositions := make(map[int]bool)
	for i := range unmatchedPairs {
		matchedLeftPositions[unmatchedPairs[i].left.position] = true
		matchedRightPositions[unmatchedPairs[i].right.position] = true
	}

	remainingLeft := make([]schemaCompositionEntry, 0)
	remainingRight := make([]schemaCompositionEntry, 0)
	for i := range leftUnmatched {
		if matchedLeftPositions[leftUnmatched[i].position] {
			continue
		}
		remainingLeft = append(remainingLeft, leftUnmatched[i])
	}
	for i := range rightUnmatched {
		if matchedRightPositions[rightUnmatched[i].position] {
			continue
		}
		remainingRight = append(remainingRight, rightUnmatched[i])
	}

	for i := range remainingLeft {
		CreateChange(changes, ObjectRemoved, label,
			remainingLeft[i].proxy.GetValueNode(), nil,
			schemaCompositionChangeBreaking(label, ObjectRemoved),
			remainingLeft[i].proxy, nil)
	}

	for i := range remainingRight {
		CreateChange(changes, ObjectAdded, label,
			nil, remainingRight[i].proxy.GetValueNode(),
			schemaCompositionChangeBreaking(label, ObjectAdded),
			nil, remainingRight[i].proxy)
	}
}

// checkDependentRequiredChanges compares two DependentRequired maps and returns any changes found
func checkDependentRequiredChanges(
	left, right *orderedmap.Map[low.KeyReference[string], low.ValueReference[[]string]],
) []*Change {
	// If both are nil, no changes
	if left == nil && right == nil {
		return nil
	}

	var changes []*Change

	leftMap := make(map[string][]string)
	rightMap := make(map[string][]string)

	// Build left map
	if left != nil {
		for prop, reqArray := range left.FromOldest() {
			leftMap[prop.Value] = reqArray.Value
		}
	}

	// Build right map
	if right != nil {
		for prop, reqArray := range right.FromOldest() {
			rightMap[prop.Value] = reqArray.Value
		}
	}

	// Check for property additions and modifications
	for prop, rightReqs := range rightMap {
		if leftReqs, exists := leftMap[prop]; exists {
			// Property exists in both, check if requirements changed
			if !slicesEqual(leftReqs, rightReqs) {
				CreateChange(&changes, Modified, prop,
					getNodeForProperty(left, prop), getNodeForProperty(right, prop),
					BreakingModified(CompSchema, PropDependentRequired), leftReqs, rightReqs)
			}
		} else {
			// Property added
			CreateChange(&changes, PropertyAdded, prop,
				nil, getNodeForProperty(right, prop),
				BreakingAdded(CompSchema, PropDependentRequired), nil, rightReqs)
		}
	}

	// Check for property removals
	for prop, leftReqs := range leftMap {
		if _, exists := rightMap[prop]; !exists {
			CreateChange(&changes, PropertyRemoved, prop,
				getNodeForProperty(left, prop), nil,
				BreakingRemoved(CompSchema, PropDependentRequired), leftReqs, nil)
		}
	}

	return changes
}

// slicesEqual compares two string slices for equality (order matters)
func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i, v := range a {
		if b[i] != v {
			return false
		}
	}
	return true
}

// getNodeForProperty gets the YAML node for a specific property in a DependentRequired map
func getNodeForProperty(depMap *orderedmap.Map[low.KeyReference[string], low.ValueReference[[]string]], prop string) *yaml.Node {
	if depMap == nil {
		return nil
	}
	for key, value := range depMap.FromOldest() {
		if key.Value == prop {
			return value.ValueNode
		}
	}
	return nil
}

// checkVocabularyChanges compares $vocabulary maps and returns a list of changes.
// the caller is responsible for appending the returned changes to their main changes slice.
func checkVocabularyChanges(lVocab, rVocab *orderedmap.Map[low.KeyReference[string], low.ValueReference[bool]]) []*Change {
	if lVocab == nil && rVocab == nil {
		return nil
	}

	// pre-allocate maps with size hints for better memory efficiency
	lSize := orderedmap.Len(lVocab)
	rSize := orderedmap.Len(rVocab)

	lVocabMap := make(map[string]bool, lSize)
	lVocabNodes := make(map[string]*yaml.Node, lSize)
	rVocabMap := make(map[string]bool, rSize)
	rVocabNodes := make(map[string]*yaml.Node, rSize)

	if lVocab != nil {
		for k, v := range lVocab.FromOldest() {
			lVocabMap[k.Value] = v.Value
			lVocabNodes[k.Value] = v.ValueNode
		}
	}
	if rVocab != nil {
		for k, v := range rVocab.FromOldest() {
			rVocabMap[k.Value] = v.Value
			rVocabNodes[k.Value] = v.ValueNode
		}
	}

	// pre-allocate result slice with reasonable capacity
	var vocabChanges []*Change

	// check for removed or modified vocabularies
	for uri, lVal := range lVocabMap {
		if rVal, ok := rVocabMap[uri]; ok {
			// vocabulary exists in both - check if value changed
			if lVal != rVal {
				c := &Change{
					Property:       base.VocabularyLabel,
					ChangeType:     Modified,
					Original:       fmt.Sprintf("%s=%v", uri, lVal),
					New:            fmt.Sprintf("%s=%v", uri, rVal),
					Breaking:       BreakingModified(CompSchema, PropVocabulary),
					OriginalObject: lVocabMap,
					NewObject:      rVocabMap,
				}
				if lVocabNodes[uri] != nil {
					c.Context = CreateContext(lVocabNodes[uri], rVocabNodes[uri])
				}
				vocabChanges = append(vocabChanges, c)
			}
		} else {
			// vocabulary was removed
			c := &Change{
				Property:       base.VocabularyLabel,
				ChangeType:     PropertyRemoved,
				Original:       uri,
				Breaking:       BreakingRemoved(CompSchema, PropVocabulary),
				OriginalObject: lVocabMap,
			}
			if lVocabNodes[uri] != nil {
				c.Context = CreateContext(lVocabNodes[uri], nil)
			}
			vocabChanges = append(vocabChanges, c)
		}
	}

	// check for added vocabularies
	for uri := range rVocabMap {
		if _, ok := lVocabMap[uri]; !ok {
			// vocabulary was added
			c := &Change{
				Property:   base.VocabularyLabel,
				ChangeType: PropertyAdded,
				New:        uri,
				Breaking:   BreakingAdded(CompSchema, PropVocabulary),
				NewObject:  rVocabMap,
			}
			if rVocabNodes[uri] != nil {
				c.Context = CreateContext(nil, rVocabNodes[uri])
			}
			vocabChanges = append(vocabChanges, c)
		}
	}

	return vocabChanges
}
