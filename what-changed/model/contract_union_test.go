// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"strings"
	"testing"

	"github.com/pb33f/testify/require"
)

func TestTaggedUnionEffect(t *testing.T) {
	const item = "{$ref: '#/components/schemas/Item'}"
	const tag = "{type: object, required: [kind], properties: {kind: {type: string, enum: [item]}}}"
	const overlap = "{type: object, required: [memo], properties: {memo: {type: integer}}}"
	const plain = "plain: " + item
	const mixed = "mixed: {anyOf: [" + item + ", " + overlap + "]}"
	for _, tc := range []struct {
		name, fields, forward, reverse string
	}{
		{"plain", plain, narrower, wider},
		{"unresolved overlap", mixed, unknownEffect, unknownEffect},
		{"mixed first", mixed + ", " + plain, narrower, wider},
		{"plain first", plain + ", " + mixed, narrower, wider},
		{"anyOf covered", "mixed: {anyOf: [" + item + ", " + tag + "]}", equivalent, equivalent},
		{"oneOf covered", "mixed: {oneOf: [" + item + ", " + tag + "]}", wider, narrower},
		{"anyOf disjoint", "mixed: {anyOf: [" + item + ", " + strings.Replace(tag, "item", "other", 1) + "]}", narrower, wider},
		{"oneOf disjoint", "mixed: {oneOf: [" + item + ", " + strings.Replace(tag, "item", "other", 1) + "]}", narrower, wider},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := usageSpec(usageShared, `    Widget:
      type: object
      properties: {`+tc.fields+`}
    Item:
      type: object
      required: [kind]
      properties:
        kind: {type: string, enum: [item]}
        memo: {type: string, nullable: true}`)
			before := strings.Replace(spec, "3.1.0", "3.0.3", 1)
			after := strings.Replace(before, "nullable: true", "nullable: false", 1)
			for i, want := range []string{tc.forward, tc.reverse} {
				changes := compareUsageDocuments(t, before, after)
				require.Equal(t, 1, changes.TotalChanges())
				ch := changes.GetAllChanges()[0]
				require.Len(t, ch.GetUses(), 2)
				for _, u := range ch.GetUses() {
					require.Equal(t, want, u.Effect)
					require.Equal(t, []string{"#/components/schemas/Widget", "#/components/schemas/Item"}, u.References)
					narrows := want == narrower || want == unknownEffect && i == 0
					require.Equal(t, want != equivalent && (u.Flow == "input") == narrows, u.Breaking)
				}
				require.Equal(t, want != equivalent, ch.Breaking)
				before, after = after, before
			}
		})
	}
}

func TestDisjointScalarInOverlappingObjectUnion(t *testing.T) {
	for _, key := range []string{"anyOf", "oneOf"} {
		spec := usageSpec(usageShared, "    Widget: {"+key+": [{type: string}, {type: object, required: [name]}, {type: object, required: [id]}]}")
		changes := compareUsageDocuments(t, spec, strings.Replace(spec, "type: string", "type: integer", 1))
		require.Equal(t, 1, changes.TotalChanges())
		uses := changes.GetAllChanges()[0].GetUses()
		require.Len(t, uses, 2)
		for _, u := range uses {
			require.Equal(t, replaced, u.Effect)
			require.True(t, u.Breaking)
		}
	}
}

func TestOptionalFieldThroughLiveAndDeletedResources(t *testing.T) {
	for _, wrap := range []bool{false, true} {
		schema := `    Widget:
      anyOf: [{$ref: '#/components/schemas/Live'}, {$ref: '#/components/schemas/Removed'}]
    Live:
      type: object
      required: [id]
      properties: {id: {type: string}, email: {type: string, nullable: true}}
    Removed:
      type: object
      required: [id, deleted]
      properties: {id: {type: string}, deleted: {type: boolean, enum: [true]}}`
		if wrap {
			schema = strings.ReplaceAll(schema, "schemas/Live'", "schemas/Active'")
			schema = strings.ReplaceAll(schema, "schemas/Removed'", "schemas/Inactive'")
			schema += "\n    Active: {anyOf: [{$ref: '#/components/schemas/Live'}]}\n    Inactive: {anyOf: [{$ref: '#/components/schemas/Removed'}]}"
		}
		left := strings.Replace(usageSpec(usageResponseOnly, schema), "3.1.0", "3.0.3", 1)
		right := strings.Replace(left, "nullable: true", "nullable: false", 1)
		change := compareUsageDocuments(t, left, right).GetAllChanges()[0]
		require.False(t, change.Breaking)
		require.Equal(t, narrower, change.GetUses()[0].Effect)
	}
}

func TestNullableIndependentOfTypeReplacement(t *testing.T) {
	left := strings.Replace(usageSpec(usageShared, "    Widget: {type: string, nullable: true}"), "3.1.0", "3.0.3", 1)
	right := strings.Replace(left, "string, nullable: true", "integer, nullable: false", 1)
	for i, want := range []string{narrower, wider} {
		changes := compareUsageDocuments(t, left, right)
		require.Equal(t, 2, changes.TotalChanges())
		for _, ch := range changes.GetAllChanges() {
			require.Len(t, ch.GetUses(), 2)
			for _, u := range ch.GetUses() {
				if ch.Property == "type" {
					require.True(t, u.Breaking)
					require.Equal(t, replaced, u.Effect)
				} else {
					require.Equal(t, "nullable", ch.Property)
					require.Equal(t, want, u.Effect)
					require.Equal(t, (i == 0) == (u.Flow == "input"), u.Breaking)
				}
			}
		}
		left, right = right, left
	}
}

func TestOpenUnionHasUncoveredValues(t *testing.T) {
	for _, other := range []string{
		"required: [active]",
		"properties: {end: {type: integer}}",
	} {
		schema := `    Widget:
      anyOf:
        - {type: string}
        - {type: object, ` + other + `}
        - $ref: '#/components/schemas/Removed'
    Removed:
      type: object
      properties: {name: {type: string, nullable: true}}`
		before := strings.Replace(usageSpec(usageResponseOnly, schema), "3.1.0", "3.0.3", 1)
		after := strings.Replace(before, "nullable: true", "nullable: false", 1)
		change := compareUsageDocuments(t, before, after).GetAllChanges()[0]
		require.False(t, change.Breaking)
		require.Equal(t, narrower, change.GetUses()[0].Effect)
	}
}

func TestUnionRetainsBothPolaritiesAfterReorder(t *testing.T) {
	const item = "{$ref: '#/components/schemas/Item'}"
	const plain = "plain: " + item
	const inverse = "inverse: {oneOf: [" + item + ", {type: object, required: [kind], properties: {kind: {type: string, enum: [item]}}}]}"
	doc := func(fields, values string) string {
		return usageSpec(usageRequestOnly, "    Widget: {type: object, properties: {"+fields+"}}\n    Item: {type: object, required: [kind], properties: {kind: {type: string, enum: [item]}, memo: {enum: ["+values+"]}}}")
	}
	left := doc(plain+", "+inverse, "x")
	for _, order := range []string{plain + ", " + inverse, inverse + ", " + plain} {
		ch := compareUsageDocuments(t, left, doc(order, "x,y")).GetAllChanges()[0]
		require.True(t, ch.Breaking)
		require.Len(t, ch.GetUses(), 2)
		require.Equal(t, wider, ch.GetUses()[0].Effect)
		require.Equal(t, narrower, ch.GetUses()[1].Effect)
	}
}

func TestCoverNeedsStableIndependentValidation(t *testing.T) {
	const item = "{$ref: '#/components/schemas/Item'}"
	const tag = "{type: object, required: [kind], properties: {kind: {type: string, enum: [a]}}}"
	for _, sibling := range []string{item, tag} {
		for _, key := range []string{"anyOf", "oneOf"} {
			a := usageSpec(usageRequestOnly, "    Widget: {"+key+": ["+item+", "+sibling+"]}\n    Item: "+tag)
			b := strings.ReplaceAll(a, "[a]", "[b]")
			changes := compareUsageDocuments(t, a, b)
			require.Positive(t, changes.TotalChanges())
			require.Equal(t, key == "anyOf", changes.TotalBreakingChanges() > 0)
		}
	}
	a := usageSpec(usageRequestOnly, "    Widget: {unevaluatedProperties: false, anyOf: ["+item+", "+tag+"]}\n    Item: {type: object, required: [kind], properties: {kind: {type: string, enum: [a]}, memo: {enum: [x,y]}}}")
	b := strings.Replace(a, "[x,y]", "[x]", 1)
	require.Equal(t, 1, compareUsageDocuments(t, a, b).TotalBreakingChanges())
}

func TestDirectFieldUnderUnevaluatedProperties(t *testing.T) {
	s := usageSpec(usageShared, "    Widget: {type: object, unevaluatedProperties: false, properties: {status: {type: string, enum: [ready]}}}")
	other := strings.Replace(s, "[ready]", "[ready, paused]", 1)
	for i, want := range []string{wider, narrower} {
		ch := compareUsageDocuments(t, s, other).GetAllChanges()[0]
		require.True(t, ch.Breaking)
		for _, u := range ch.GetUses() {
			require.Equal(t, want, u.Effect)
			require.Equal(t, (i == 0) == (u.Flow == "output"), u.Breaking)
		}
		s, other = other, s
	}
}

func TestAliasedTagUsesValue(t *testing.T) {
	s := usageSpec(usageRequestOnly, `    Widget:
      anyOf:
        - $ref: '#/components/schemas/Item'
        - {type: object, required: [kind], properties: {kind: {type: string, enum: [other]}}}
    Item:
      type: object
      required: [kind]
      properties: {kind: {type: string, enum: [*other]}, memo: {enum: [a, b]}}`)
	s = strings.Replace(s, "paths:", "x-kind: &other item\npaths:", 1)
	ch := compareUsageDocuments(t, s, strings.Replace(s, "[a, b]", "[a]", 1)).GetAllChanges()[0]
	require.True(t, ch.Breaking)
	require.Equal(t, narrower, ch.GetUses()[0].Effect)
}

func TestUnionWithChangedRequiredSibling(t *testing.T) {
	s := strings.Replace(usageSpec(usageResponseOnly, `    Widget:
      anyOf:
        - {type: object, required: [id], properties: {id: {type: string}, name: {type: string, nullable: true}}}
        - $ref: '#/components/schemas/Removed'
    Removed:
      type: object
      required: [id, removed]
      properties: {id: {type: string}, removed: {type: boolean}, name: {type: string, nullable: true}}`), "3.1.0", "3.0.3", 1)
	other := strings.ReplaceAll(strings.Replace(s, "[id]", "[id, active]", 1), "nullable: true", "nullable: false")
	for _, want := range []string{narrower, wider} {
		var found bool
		for _, ch := range compareUsageDocuments(t, s, other).GetAllChanges() {
			if ch.Property == "nullable" && len(ch.GetUses()) == 1 && len(ch.GetUses()[0].References) == 2 {
				require.Equal(t, want, ch.GetUses()[0].Effect)
				found = true
			}
		}
		require.True(t, found)
		s, other = other, s
	}
}

func TestCoveredOpenObjectField(t *testing.T) {
	const schema = `    Widget:
      anyOf:
        - $ref: '#/components/schemas/Removed'
        - type: object
          required: [id]
          properties: {id: {type: string}, name: {type: string, maxLength: 50, nullable: true}}
    Removed:
      type: object
      required: [id, removed]
      properties: {id: {type: string}, removed: {type: boolean}, name: {type: string, maxLength: 50, nullable: true}}`
	for _, tc := range []struct{ name, rival, want string }{
		{"matching fields", "50, nullable: true", equivalent},
		{"rival also rejects null", "50, nullable: false", unknownEffect},
		{"conditional field", "50, nullable: true, writeOnly: true", unknownEffect},
		{"different constraint", "30, nullable: true", unknownEffect},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := strings.Replace(schema, "50, nullable: true", tc.rival, 1)
			after := strings.TrimSuffix(before, "true}}") + "false}}"
			s := strings.Replace(usageSpec(usageShared, before), "3.1.0", "3.0.3", 1)
			other := strings.Replace(usageSpec(usageShared, after), "3.1.0", "3.0.3", 1)
			for i := range 2 {
				changes := compareUsageDocuments(t, s, other)
				require.Equal(t, 1, changes.TotalChanges())
				ch := changes.GetAllChanges()[0]
				require.Len(t, ch.GetUses(), 2)
				for _, u := range ch.GetUses() {
					require.Equal(t, tc.want, u.Effect)
					require.Equal(t, tc.want != equivalent && (u.Flow == "input") == (i == 0), u.Breaking)
				}
				s, other = other, s
			}
		})
	}
}
