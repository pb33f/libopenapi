// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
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

func TestStringBoundWithEmptyAlternative(t *testing.T) {
	for _, tc := range []struct{ key, before, after, other, forward, reverse string }{
		{"minimum gap", "", ", minLength: 1", "enum: ['']", equivalent, equivalent},
		{"accept one rune", ", minLength: 2", ", minLength: 1", "enum: ['']", wider, narrower},
		{"maximum", "", ", maxLength: 8", "enum: ['']", narrower, wider},
		{"only empty", ", maxLength: 0", ", maxLength: 0, minLength: 2", "enum: ['']", equivalent, equivalent},
		{"pattern", ", pattern: '^a'", ", pattern: '^a', minLength: 1", "enum: ['']", unknownEffect, unknownEffect},
		{"other rival", "", ", minLength: 1", "enum: [a]", unknownEffect, unknownEffect},
	} {
		t.Run(tc.key, func(t *testing.T) {
			doc := func(limit string) string {
				return usageSpec(usageShared, "    Widget: {anyOf: [{type: string"+limit+"}, {type: string, "+tc.other+"}]}")
			}
			checkUnionEffects(t, doc(tc.before), doc(tc.after), tc.forward, tc.reverse)
		})
	}
}

func checkUnionEffects(t *testing.T, before, after, forward, reverse string) {
	t.Helper()
	for _, want := range []string{forward, reverse} {
		changes := compareUsageDocuments(t, before, after).GetAllChanges()
		require.Len(t, changes, 1)
		uses := changes[0].GetUses()
		require.Len(t, uses, 2)
		for _, u := range uses {
			require.Equal(t, want, u.Effect)
			if want != unknownEffect {
				require.Equal(t, want == replaced || want == narrower && u.Flow == "input" || want == wider && u.Flow == "output", u.Breaking)
			}
		}
		before, after = after, before
	}
}

func TestNestedAlternativeTypeBound(t *testing.T) {
	for _, tc := range []struct{ last, forward, reverse string }{
		{"type: object", narrower, wider},
		{"type: array, items: {type: string}", narrower, wider},
		{"description: unbounded", unknownEffect, unknownEffect},
		{"type: string", unknownEffect, unknownEffect},
	} {
		left := usageSpec(usageShared, `    Widget: {anyOf: [{$ref: '#/components/schemas/Data'}, {type: string, maxLength: 12}]}
    Data: {anyOf: [{type: object}, {`+tc.last+`}]}`)
		checkUnionEffects(t, left, strings.Replace(left, "12", "9", 1), tc.forward, tc.reverse)
	}
}

func TestNestedObjectWitness(t *testing.T) {
	for _, tc := range []struct{ label, fields, selector, forward, reverse string }{
		{"optional sibling", "[mode]", "enum: [a]", narrower, wider},
		{"distinct choice", "[mode, code]", "enum: [a, b], maxLength: 1", narrower, wider},
		{"excluded choice", "[mode, code]", "enum: [a, bb], maxLength: 1", unknownEffect, unknownEffect},
		{"conditional choice", "[mode, code]", "enum: [a, b], writeOnly: true", unknownEffect, unknownEffect},
	} {
		t.Run(tc.label, func(t *testing.T) {
			left := usageSpec(usageShared, `    Widget:
      anyOf:
        - type: object
          properties:
            payment:
              type: object
              required: `+tc.fields+`
              properties:
                mode: {type: string, `+tc.selector+`}
                code: {type: string}
                price: {type: integer, minimum: 0}
        - type: object
          properties:
            payment:
              type: object
              required: [mode, code]
              properties:
                mode: {type: string, enum: [a]}
                code: {type: string}`)
			checkUnionEffects(t, left, strings.Replace(left, "minimum: 0", "minimum: 1", 1), tc.forward, tc.reverse)
			withMerge := strings.Replace(left, "components:", "  /other: {get: {responses: {'200': {description: ok, content: {application/json: {schema: {<<: &base {type: object}}}}}}}}\ncomponents:", 1)
			checkUnionEffects(t, withMerge, strings.Replace(withMerge, "minimum: 0", "minimum: 1", 1), tc.forward, tc.reverse)
		})
	}
}

func TestExactOneObjectCoverage(t *testing.T) {
	const cover = "{type: object, required: [id], properties: {id: {type: number}}}"
	const other = "{type: object, required: [extra], properties: {extra: {type: string}}}"
	for _, tc := range []struct{ name, alternatives, forward, reverse string }{
		{"single cover", cover + ", " + other, wider, narrower},
		{"two covers", other + ", " + cover + ", {type: object}", equivalent, equivalent},
		{"ambiguous", other + ", {type: object, properties: {label: {type: string}}}", unknownEffect, unknownEffect},
		{"partial cover", cover + ", {type: object, required: [id], properties: {id: {type: number, minimum: 2}}}", unknownEffect, unknownEffect},
	} {
		t.Run(tc.name, func(t *testing.T) {
			left := usageSpec(usageShared, `    Widget:
      oneOf: [{$ref: '#/components/schemas/Event'}, `+tc.alternatives+`]
    Event:
      type: object
      required: [id, payload]
      properties:
        id: {type: integer, format: int64}
        payload: {type: string, maxLength: 8}`)
			checkUnionEffects(t, left, strings.Replace(left, "maxLength: 8", "maxLength: 7", 1), tc.forward, tc.reverse)
		})
	}
}

func TestArrayAlternativeSingleItem(t *testing.T) {
	for _, tc := range []struct{ schema, forward, reverse string }{
		{"type: object", narrower, wider},
		{"type: object, readOnly: true", unknownEffect, unknownEffect},
	} {
		left := usageSpec(usageShared, `    Widget:
      anyOf:
        - {type: array, items: {$ref: '#/components/schemas/Item'}}
        - {type: array, items: {type: object, required: [outer], properties: {outer: {$ref: '#/components/schemas/Wrapper'}}}}
    Item: {type: object, required: [id], properties: {id: {type: string, maxLength: 8}}}
    Wrapper: {`+tc.schema+`}`)
		checkUnionEffects(t, left, strings.Replace(left, "maxLength: 8", "maxLength: 7", 1), tc.forward, tc.reverse)
	}
}

func TestMultipleOpenObjectRivals(t *testing.T) {
	for _, tc := range []struct{ other, forward, reverse string }{
		{"properties: {notes: {type: string}}", narrower, wider},
		{"required: [notes]", unknownEffect, unknownEffect},
		{"properties: {notes: {type: [string, 'null']}}", unknownEffect, unknownEffect},
	} {
		left := usageSpec(usageShared, `    Widget:
      anyOf:
        - {type: object, properties: {id: {type: string, maxLength: 8}}}
        - {type: object, properties: {notes: {type: array}}}
        - {type: object, `+tc.other+`}`)
		checkUnionEffects(t, left, strings.Replace(left, "maxLength: 8", "maxLength: 7", 1), tc.forward, tc.reverse)
	}
}

func TestExactOneNamedResponseRemoval(t *testing.T) {
	for _, tc := range []struct{ cover, effect string }{
		{"{type: object}", narrower},
		{"{type: object}, {type: object, required: [id], properties: {id: {type: number}}}", equivalent},
	} {
		for _, hidden := range []bool{false, true} {
			prop := ", label: {type: string}"
			if hidden {
				prop = ", label: {type: string, writeOnly: true}"
			}
			left := usageSpec(usageResponseOnly, "    Widget: {oneOf: [{$ref: '#/components/schemas/Message'}, "+tc.cover+"]}\n    Message: {type: object, required: [id, sent], properties: {id: {type: integer}, sent: {type: boolean}"+prop+"}}")
			edits := compareUsageDocuments(t, left, strings.Replace(left, prop, "", 1)).GetAllChanges()
			require.Len(t, edits, 1)
			use := edits[0].GetUses()[0]
			if hidden {
				require.Equal(t, equivalent, use.Effect)
			} else {
				require.Equal(t, tc.effect, use.Effect)
			}
			require.Equal(t, !hidden, use.Breaking)
			require.Equal(t, !hidden, edits[0].Breaking)
		}
	}
}

func TestExactOneResponseGuaranteeRemoval(t *testing.T) {
	left := usageSpec(usageResponseOnly, "    Widget: {oneOf: [{$ref: '#/components/schemas/Message'}, {type: object}]}\n    Message: {type: object, required: [id, sent], properties: {id: {type: integer}, sent: {type: boolean}}}")
	edits := compareUsageDocuments(t, left, strings.Replace(left, "[id, sent]", "[id]", 1)).GetAllChanges()
	require.Len(t, edits, 1)
	require.Equal(t, "required", edits[0].Property)
	require.True(t, edits[0].Breaking)
	require.Len(t, edits[0].GetUses(), 1)
	require.True(t, edits[0].GetUses()[0].Breaking)
	require.Equal(t, narrower, edits[0].GetUses()[0].Effect)
}

func TestUnionTagRequiresAnUnconditionalString(t *testing.T) {
	tag := func(field string) *yaml.Node {
		return contractNode(t, "{type: object, required: [kind], properties: {kind: {"+field+"}}}")
	}
	book := tag("type: string, enum: [book]")
	film := tag("type: string, enum: [film]")
	optional := contractNode(t, "{type: object, properties: {kind: {enum: [book]}}}")
	for _, item := range []*yaml.Node{optional, tag("readOnly: true, enum: [book]")} {
		_, ok := requiredTag(item, "kind")
		require.False(t, ok)
	}
	require.True(t, exposedAlternative(unionBranch{tag: "kind", value: "book"}, unionBranch{tag: "kind", value: "film"}))
	require.True(t, coversObject(book, book))
	require.False(t, coversObject(book, film))
	require.False(t, coversObject(book, optional))
	require.False(t, coversObject(tag("type: number, enum: [book]"), book))
	require.False(t, coversObject(tag("minLength: 5, enum: [book]"), book))
	require.False(t, matchingFieldsCover(book, optional))
}

func TestUnionObjectProofsRespectClosedAndRequiredFields(t *testing.T) {
	closed := contractNode(t, "{type: object, additionalProperties: false}")
	required := contractNode(t, "{type: object, required: [code]}")
	declared := contractNode(t, "{type: object, required: [code], properties: {code: {type: string}}}")
	require.False(t, exposedAlternative(unionBranch{object: required}, unionBranch{object: declared}))
	require.False(t, permitsRejectedValue(closed, declared))
	require.False(t, matchingFieldsCover(closed, declared))
	w := new(usageWalker)
	require.False(t, w.rejectsExtraNull(closed, declared, nil, nil))
	require.False(t, w.broaderObject(closed, declared))
}

func TestOverlapRequiresIndependentEvidence(t *testing.T) {
	selected := contractNode(t, "{type: object, properties: {memo: {type: string}}}")
	rival := contractNode(t, "{type: object, required: [memo], properties: {memo: {type: integer}}}")
	graph := &contractIndex{overlaps: []unionOverlap{{selected: selected, other: rival}}}
	site := useSite{useOrigin: &useOrigin{graph: graph}, scope: selected, overlap: 1}
	require.Equal(t, possibleMask, new(overlapProof).guard(site, site, "properties"))
	// The changed field cannot also be used as independent proof that the rival rejects the object.
	memo := usageField(usageField(selected, "properties"), "memo")
	found, escapes := nestedEscape(selected, rival, memo, 4)
	require.True(t, found)
	require.False(t, escapes)
	found, escapes = nestedEscape(selected, rival, contractNode(t, "{type: string}"), 4)
	require.False(t, found)
	require.False(t, escapes)
}

func TestStringGuardsDeclineUnprovenBounds(t *testing.T) {
	valid := contractNode(t, "{type: string, minLength: 1}")
	invalid := contractNode(t, "{type: string, minLength: -1}")
	require.Equal(t, possibleMask, lengthGuard(valid, valid, "pattern"))
	require.Equal(t, possibleMask, lengthGuard(valid, invalid, "minLength"))
	enum := contractNode(t, "{type: string, enum: [blue], minLength: -1}")
	require.False(t, distinctStringMember(enum, contractNode(t, "{enum: [red]}")))
}

func TestItemSeparationRequiresResolvedFields(t *testing.T) {
	str := contractNode(t, "{type: string}")
	w := usageWalker{targets: map[string]*yaml.Node{"#/components/schemas/Code": str}}
	ref := contractNode(t, "{$ref: '#/components/schemas/Code'}")
	external := contractNode(t, "{$ref: 'code.yaml'}")
	require.True(t, w.fieldContains(ref, ref))
	require.False(t, w.fieldContains(external, external))
	require.False(t, w.fieldContains(str, contractNode(t, "{type: integer}")))
	require.Nil(t, w.arrayItem(contractNode(t, "{type: array, minItems: 2, items: {type: object}}")))
	empty := contractNode(t, "{type: object}")
	declared := contractNode(t, "{type: object, properties: {code: {type: string}}}")
	required := contractNode(t, "{type: object, required: [code], properties: {code: {$ref: 'code.yaml'}}}")
	require.False(t, w.separateItems(empty, declared))
	require.False(t, w.separateItems(declared, required))
	require.False(t, w.separateItems(empty, required))
}

func TestWideUnionTracesOnlyEditedRoutes(t *testing.T) {
	for _, keyword := range []string{"anyOf", "oneOf"} {
		t.Run(keyword, func(t *testing.T) {
			branches := strings.Repeat("{type: integer}, ", 32) + "{$ref: '#/components/schemas/Name'}, {type: string, maxLength: 0}"
			spec := usageSpec(usageShared, "    Widget: {type: object, properties: {id: {type: string, minLength: 1}, payload: {"+keyword+": ["+branches+"]}}}\n    Name: {type: string, minLength: 0}")
			// Editing the independent id property never asks for an overlap proof.
			doc := namedContractDocument(t, spec, nil)
			g := indexContract(doc.Index)
			defer g.release()
			require.NotEmpty(t, g.wide)
			for _, u := range g.wide {
				require.Nil(t, u.branches)
			}
			outside := compareUsageDocuments(t, spec, strings.Replace(spec, "minLength: 1", "minLength: 2", 1))
			require.Equal(t, 1, outside.TotalBreakingChanges())
			require.Len(t, outside.GetAllChanges()[0].GetUses(), 2)
			// The empty string is still accepted by the second string branch
			// of anyOf. In a oneOf it overlaps and needs a conservative guard.
			inside := compareUsageDocuments(t, spec, strings.Replace(spec, "minLength: 0", "minLength: 1", 1))
			uses := inside.GetAllChanges()[0].GetUses()
			require.Len(t, uses, 2)
			for _, u := range uses {
				if keyword == "anyOf" {
					require.Equal(t, equivalent, u.Effect)
				} else {
					require.Equal(t, unknownEffect, u.Effect)
				}
			}
		})
	}
}

func TestCompositionMembersRetainAuthoredIdentity(t *testing.T) {
	for _, keyword := range []string{"oneOf", "anyOf", "allOf"} {
		spec := func(branches string) string {
			return usageSpec(usageRequestOnly, "    Widget: {"+keyword+": [{type: string}"+branches+"]}\n    Receipt: {type: object}")
		}
		before := spec("")
		for _, fields := range []string{"type: integer, minimum: 4", "minimum: 4, type: integer"} {
			after := spec(", {" + fields + "}, {$ref: '#/components/schemas/Receipt'}")
			for _, removed := range []bool{false, true} {
				l, r := before, after
				if removed {
					l, r = r, l
				}
				var members []string
				for _, ch := range compareUsageDocuments(t, l, r).GetAllChanges() {
					if ch.Property == keyword {
						if removed {
							members = append(members, ch.OriginalEncoded)
						} else {
							members = append(members, ch.NewEncoded)
						}
					}
				}
				require.ElementsMatch(t, []string{`{"minimum":4,"type":"integer"}`, `{"$ref":"#/components/schemas/Receipt"}`}, members, keyword)
			}
		}
	}
}

func TestWideAnyOfSharedEdit(t *testing.T) {
	for _, required := range []bool{false, true} {
		var branches []string
		for i := 0; i < 64; i++ {
			extra := ""
			if required {
				extra = fmt.Sprintf("required: [key%d], ", i)
			}
			branches = append(branches, fmt.Sprintf("{type: object, %sproperties: {key%d: {type: string}, code: {$ref: '#/components/schemas/Code'}}}", extra, i))
		}
		spec := usageSpec(usageRequestOnly, "    Widget: {anyOf: ["+strings.Join(branches, ",")+"]}\n    Code: {type: integer, maximum: 10}")
		doc := namedContractDocument(t, spec, nil)
		g := indexContract(doc.Index)
		defer g.release()
		require.Len(t, g.wide, 1)
		u := g.wide[0]
		e := useEdge{key: "anyOf", name: "0"}
		u.resolve(g, &e)
		for _, guard := range u.guards {
			require.Equal(t, unmasked, guard)
		}
		changes := compareUsageDocuments(t, spec, strings.Replace(spec, "maximum: 10", "maximum: 9", 1))
		require.Equal(t, 1, changes.TotalBreakingChanges())
		require.Equal(t, narrower, changes.GetAllChanges()[0].GetUses()[0].Effect)

		// An unknown branch could accept the chosen value. Individual
		// pair checks cannot use null if they rely on an omitted key.
		w := usageWalker{}
		require.Equal(t, !required, w.rejectsExtraNull(u.branches[1].object, u.branches[0].object, u.branches, u.fields))
		duplicate := []unionBranch{u.branches[0], u.branches[0]}
		require.False(t, w.independentObjects(duplicate, indexUnionFields(duplicate)))
		mixed := append(u.branches, unionBranch{})
		require.False(t, w.independentObjects(mixed, indexUnionFields(mixed)))
		mixed[len(u.branches)] = unionBranch{object: contractNode(t, "{type: object, required: [key0]}")}
		fields := indexUnionFields(mixed)
		require.True(t, fields.fields["key0"].required)
		require.False(t, w.independentObjects(mixed, fields))
		require.False(t, w.rejectsExtraNull(u.branches[1].object, u.branches[0].object, mixed, fields))
	}
}

func TestOverlappingEnumMemberAtEachUse(t *testing.T) {
	for _, tc := range []struct{ name, keyword, branch, other, value, forward, reverse string }{
		{"second match", "oneOf", "type: string, ", "{type: string, enum: [B, C]}", "B", narrower, wider},
		{"still accepted", "anyOf", "type: string, ", "{type: string, enum: [B, C]}", "B", equivalent, equivalent},
		{"genuine change", "anyOf", "type: string, ", "{type: string, enum: [C, D]}", "B", wider, narrower},
		{"unicode", "oneOf", "maxLength: 1, ", "{enum: [é, C]}", "é", narrower, wider},
		{"length", "oneOf", "maxLength: 2, ", "{minLength: 1, enum: [B, C]}", "B", narrower, wider},
		{"excluded", "oneOf", "maxLength: 1, ", "{enum: [BB, C]}", "BB", equivalent, equivalent},
		{"annotations", "oneOf", "readOnly: false, description: status, ", "{x-test: 1, enum: [B, C]}", "B", narrower, wider},
		{"inclusive", "oneOf", "minimum: 1, ", "{maximum: 1, enum: [1, 2]}", "1", narrower, wider},
		{"exclusive", "oneOf", "exclusiveMaximum: 1, ", "{enum: [1, 2]}", "1", equivalent, equivalent},
		{"third match", "oneOf", "", "{enum: [B, C]}, {const: B}", "B", equivalent, equivalent},
		{"typed", "oneOf", "", "{enum: ['1', C]}", "1", wider, narrower},
		{"numeric equality", "oneOf", "", "{enum: [1.0, 2]}", "1", narrower, wider},
		{"null", "anyOf", "", "{type: 'null'}", "null", equivalent, equivalent},
		{"conjunction", "oneOf", "", "{allOf: [{type: string}, {enum: [B, X]}]}", "B", narrower, wider},
		{"not an enum mask", "oneOf", "", "{pattern: '^B'}", "B", unknownEffect, unknownEffect},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := usageSpec(usageShared, "    Widget: {"+tc.keyword+": [{"+tc.branch+"enum: [A]}, "+tc.other+"]}")
			after := strings.Replace(before, "[A]", "[A, "+tc.value+"]", 1)
			for _, want := range []string{tc.forward, tc.reverse} {
				c := compareUsageDocuments(t, before, after)
				require.NotNil(t, c)
				require.Equal(t, 1, c.TotalChanges())
				e := c.GetAllChanges()[0]
				require.Equal(t, "enum", e.Property)
				require.Len(t, e.GetUses(), 2)
				for _, u := range e.GetUses() {
					require.Equal(t, want, u.Effect)
					if want != unknownEffect {
						require.Equal(t, want == narrower && u.Flow == "input" || want == wider && u.Flow == "output", u.Breaking)
					}
				}
				before, after = after, before
			}
		})
	}
}

func TestOverlappingEnumMemberSharedAcrossDifferentUnions(t *testing.T) {
	const ref = "{$ref: '#/components/schemas/Widget'}"
	operation := strings.Replace(usageShared, ref, "{oneOf: ["+ref+", {enum: [B, C]}]}", 1)
	operation = strings.Replace(operation, "schema: "+ref, "schema: {anyOf: ["+ref+", {enum: [B, C]}]}", 1)
	before := usageSpec(operation, "    Widget: {type: string, enum: [A]}")
	c := compareUsageDocuments(t, before, strings.Replace(before, "[A]", "[A, B]", 1))
	require.NotNil(t, c)
	require.Equal(t, 1, c.TotalBreakingChanges())
	uses := c.GetAllChanges()[0].GetUses()
	require.Len(t, uses, 2)
	require.Equal(t, narrower, uses[0].Effect)
	require.Equal(t, equivalent, uses[1].Effect)
	require.True(t, uses[0].Breaking)
	require.False(t, uses[1].Breaking)
}

func TestEnumMemberProofBoundaries(t *testing.T) {
	b := contractNode(t, "B")
	g := &contractIndex{targets: make(map[*yaml.Node]*yaml.Node)}
	check := memberCheck{enumMember: enumMember{value: b}, graph: g}
	for _, tc := range []struct {
		schema         string
		accepts, known bool
	}{
		{"true", true, true},
		{"{oneOf: [true, true]}", false, true},
		{"{oneOf: []}", false, false},
		{"{allOf: [{type: boolean}, true]}", false, true},
		{"{anyOf: [{const: C}, {enum: [B]}]}", true, true},
		{"{enum: false}", false, false},
		{"{enum: [B], writeOnly: true}", false, false},
		{"{minimum: 3}", true, true},
		{"{maxLength: bad}", true, false},
		{"{$ref: 'unavailable'}", false, false},
	} {
		v, k := check.accepts(contractNode(t, tc.schema))
		require.Equal(t, tc.known, k, tc.schema)
		if k {
			require.Equal(t, tc.accepts, v, tc.schema)
		}
	}
	ref := contractNode(t, "{$ref: '#/components/schemas/Loop'}")
	g.targets[ref.Content[1]] = ref
	_, known := check.accepts(ref)
	require.False(t, known)
	loop := contractNode(t, "{anyOf: [true]}")
	loop.Content[1].Content[0] = &yaml.Node{Kind: yaml.AliasNode, Alias: loop}
	_, known = check.accepts(loop)
	require.False(t, known)
	g.nullable = true
	for _, schema := range []string{"{const: B}", "{$ref: 'a', type: string}"} {
		_, known = check.accepts(contractNode(t, schema))
		require.False(t, known)
	}
	a := useSite{useOrigin: &useOrigin{graph: g}, union: contractNode(t, "true")}
	other := a
	other.union = ref
	_, known = check.enumMember.effect(a, other)
	require.False(t, known)
	require.Nil(t, changedMember(&Change{}, nil, nil, nil, nil).value)
}

func TestEnumMemberLocalConjunctionAndOuterGuard(t *testing.T) {
	before := usageSpec(usageRequestOnly, "    Widget: {maxLength: 1, allOf: [{oneOf: [{enum: [A]}, {enum: [BB, C]}]}]}")
	c := compareUsageDocuments(t, before, strings.Replace(before, "[A]", "[A, BB]", 1))
	require.NotNil(t, c)
	require.Zero(t, c.TotalBreakingChanges())
	require.Equal(t, equivalent, c.GetAllChanges()[0].GetUses()[0].Effect)
}

func TestMemberOnReferencedObjectUsesPropertyWitness(t *testing.T) {
	const ref = "{$ref: '#/components/schemas/Widget'}"
	for _, union := range []string{"anyOf", "oneOf"} {
		for _, tc := range []struct {
			rival  string
			covers bool
		}{
			{"{type: object, properties: {kind: {enum: [gold,bronze]}}}", false},
			{"{type: object, properties: {kind: {enum: [silver,bronze]}}}", true},
			{"{type: object}", true},
		} {
			schema := "{" + union + ": [" + ref + ", " + tc.rival + "]}"
			op := strings.ReplaceAll(usageShared, ref, schema)
			left := usageSpec(op, "    Widget: {type: object, properties: {kind: {type: string, enum: [gold, silver]}}}")
			right := strings.Replace(left, "gold, silver", "gold", 1)
			for _, add := range []bool{false, true} {
				a, b := left, right
				if add {
					a, b = b, a
				}
				change := compareUsageDocuments(t, a, b).GetAllChanges()[0]
				require.Len(t, change.GetUses(), 2)
				want := constraintEffect(!add)
				if tc.covers {
					want = equivalent
					if union == "oneOf" {
						want = constraintEffect(add)
					}
				}
				for _, u := range change.GetUses() {
					require.Equal(t, want, u.Effect, schema)
					require.Equal(t, want == narrower && u.Flow == FlowInput || want == wider && u.Flow == FlowOutput, u.Breaking)
				}
				require.Equal(t, want != equivalent, change.Breaking)
			}
		}
	}
}

func TestMemberUnionRoutesKeepIndependentProofs(t *testing.T) {
	for _, union := range []string{"anyOf", "oneOf"} {
		field := func(key, cover string) string {
			return key + ": {" + union + ": [{$ref: '#/components/schemas/Widget'}, {type: string, enum: [" + cover + "]}]}"
		}
		a, b := field("a", "silver"), field("b", "bronze")
		for _, props := range []string{a + ", " + b, b + ", " + a} {
			left := usageSpec(strings.ReplaceAll(usageRequestOnly, "Widget", "Outer"), "    Outer: {type: object, properties: {"+props+"}}\n    Widget: {type: string, enum: [gold, silver]}")
			change := compareUsageDocuments(t, left, strings.Replace(left, "gold, silver", "gold", 1)).GetAllChanges()[0]
			require.True(t, change.Breaking, props)
			uses := change.GetUses()
			require.Len(t, uses, 2)
			require.Contains(t, uses[0].Identity, "/properties/a")
			require.Contains(t, uses[1].Identity, "/properties/b")
			require.Equal(t, uses[0].At, uses[1].At)
			if union == "oneOf" {
				require.Equal(t, wider, uses[0].Effect)
			} else {
				require.Equal(t, equivalent, uses[0].Effect)
			}
			require.Equal(t, narrower, uses[1].Effect)
		}
	}
}

func TestMemberWitnessAccountsForSiblingCoverage(t *testing.T) {
	const ref = "{$ref: '#/components/schemas/Widget'}"
	for _, tc := range []struct{ object, extra, cover, any, one string }{
		{"", ", id: {type: integer}", "", equivalent, wider},
		{", required: [id]", ", id: {type: integer}", "", equivalent, wider},
		{", additionalProperties: false", "", "", equivalent, wider},
		{"", ", id: {type: integer}", ", id: {type: integer}", equivalent, wider},
		{"", ", id: {type: integer}", ", id: {type: string}", narrower, replaced},
		{"", "", ", id: {type: integer}", narrower, replaced},
	} {
		for union, want := range map[string]string{"anyOf": tc.any, "oneOf": tc.one} {
			op := strings.ReplaceAll(usageShared, ref, "{"+union+": ["+ref+", {type: object, properties: {kind: {enum: [silver,bronze]}"+tc.cover+"}}]}")
			spec := usageSpec(op, "    Widget: {type: object"+tc.object+", properties: {kind: {enum: [gold, silver]}"+tc.extra+"}}")
			report := compareUsageDocuments(t, spec, strings.Replace(spec, "gold, silver", "gold", 1))
			uses := report.GetAllChanges()[0].GetUses()
			require.Len(t, uses, 2)
			for _, use := range uses {
				require.Equal(t, want, use.Effect, union)
				require.Equal(t, want == replaced || want == wider && use.Flow == FlowOutput || want == narrower && use.Flow == FlowInput, use.Breaking)
			}
		}
	}
}

func TestRetainPropertyUnionAcrossReferenceAliasesAndReorder(t *testing.T) {
	const ref = "{$ref: '#/components/schemas/Alias'}"
	for _, union := range []string{"anyOf", "oneOf"} {
		for _, object := range []bool{false, true} {
			wrap := func(field string) string {
				if object {
					return "{type: object, properties: {kind: " + field + "}}"
				}
				return field
			}
			doc := func(swap bool) string {
				field := func(value string) string {
					a, b := ref, wrap("{type: string, enum: ["+value+"]}")
					if swap {
						a, b = b, a
					}
					return "{" + union + ": [" + a + ", " + b + "]}"
				}
				values := "gold"
				if swap {
					values += ", silver"
				}
				return usageSpec(strings.Replace(usageResponseOnly, "Widget", "Outer", 1),
					"    Outer: {type: object, properties: {a: "+field("silver")+", b: "+field("bronze")+"}}\n    Alias: {$ref: '#/components/schemas/Widget'}\n    Widget: "+wrap("{type: string, enum: ["+values+"]}"))
			}
			change := compareUsageDocuments(t, doc(false), doc(true)).GetAllChanges()[0]
			require.True(t, change.Breaking)
			require.Len(t, change.GetUses(), 2)
			require.Equal(t, wider, change.GetUses()[1].Effect)
		}
	}
}

func TestMemberUnionRoutesWithDisjointOrDirectSibling(t *testing.T) {
	const ref = "{$ref: '#/components/schemas/Widget'}"
	for _, union := range []string{"oneOf", "anyOf"} {
		a := "a: {" + union + ": [" + ref + ", {enum: [silver]}]}"
		for _, other := range []string{ref, "{" + union + ": [" + ref + ", {type: integer}]}"} {
			for _, props := range []string{a + ", b: " + other, "b: " + other + ", " + a} {
				left := usageSpec(strings.ReplaceAll(usageRequestOnly, "Widget", "Outer"), "    Outer: {type: object, properties: {"+props+"}}\n    Widget: {type: string, enum: [gold, silver]}")
				change := compareUsageDocuments(t, left, strings.Replace(left, "gold, silver", "gold", 1)).GetAllChanges()[0]
				require.True(t, change.Breaking, props)
				uses := change.GetUses()
				require.Len(t, uses, 2, props)
				require.Contains(t, uses[1].Identity, "/properties/b")
				require.Equal(t, narrower, uses[1].Effect)
				require.False(t, uses[0].Breaking)
			}
		}
	}
}

func TestRejectedRivalDoesNotLeakPartialCoverage(t *testing.T) {
	const ref = "{$ref: '#/components/schemas/Widget'}"
	for _, keys := range []string{"additionalProperties: false, properties: {kind: {enum: [bronze]}}", "properties: {kind: {enum: [bronze]}}, additionalProperties: false"} {
		for _, rival := range []string{"{type: object, " + keys + "}", "{$ref: '#/components/schemas/Rival'}"} {
			op := strings.ReplaceAll(usageShared, ref, "{oneOf: ["+ref+", "+rival+"]}")
			left := usageSpec(op, "    Rival: {type: object, "+keys+"}\n    Widget: {type: object, properties: {kind: {enum: [gold, silver]}}}")
			right := strings.Replace(left, "gold, silver", "gold", 1)
			for _, p := range []struct{ a, b, effect string }{{left, right, narrower}, {right, left, wider}} {
				uses := compareUsageDocuments(t, p.a, p.b).GetAllChanges()[0].GetUses()
				require.Len(t, uses, 2)
				for _, u := range uses {
					require.Equal(t, p.effect, u.Effect, keys)
				}
			}
		}
	}
}

func TestObjectMemberCoverageBoundaries(t *testing.T) {
	// A rival must cover the full object, including siblings of the
	// changed field, before it can mask the loss of silver.
	const open = "{properties: {kind: {enum: [silver]}, id: {type: integer}}}"
	const closed = "{additionalProperties: false, properties: {kind: {enum: [silver]}}}"
	const required = "{required: [id], properties: {kind: {enum: [silver]}, id: {type: integer}}}"
	const kindOnly = "{additionalProperties: false, properties: {kind: {type: string}}}"
	for _, tc := range []struct {
		name, owner, rival      string
		accepts, known, partial bool
	}{
		{"closed ignores extra rival field", closed, open, true, true, false},
		{"overlapping optional rivals", open, "{oneOf: [{properties: {id: {type: string}}}, {properties: {id: {type: boolean}}}]}", false, false, false},
		{"disjoint required sibling", required, "{properties: {id: {type: string}}}", false, true, false},
		{"unproven sibling", open, "{properties: {id: {minimum: 1}}}", false, false, false},
		{"unknown sibling type", open, "{properties: {id: {type: custom}}}", false, false, false},
		{"required sibling", required, "{required: [kind, id]}", true, true, false},
		{"extra requirement", open, "{required: [tag]}", false, false, false},
		{"open rival", open, "{additionalProperties: true}", true, true, false},
		{"schema for extra fields", open, "{additionalProperties: {type: integer}}", false, false, false},
		{"field excluded", open, "{additionalProperties: false}", false, true, false},
		{"extra keys excluded", open, kindOnly, true, true, true},
		{"required key excluded", required, kindOnly, false, true, false},
		{"same closed fields", closed, kindOnly, true, true, false},
		{"unsupported cardinality", open, "{maxProperties: 1}", false, false, false},
		{"malformed properties", open, "{properties: []}", false, false, false},
		{"malformed required", open, "{required: true}", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			check := memberCheck{field: "kind", owner: contractNode(t, tc.owner), graph: new(contractIndex), enumMember: enumMember{value: contractNode(t, "silver")}}
			accepted, known := check.accepts(contractNode(t, tc.rival))
			require.Equal(t, tc.known, known)
			require.Equal(t, tc.accepts, accepted)
			require.Equal(t, tc.partial, check.partial)
		})
	}
}

func TestMemberWitnessNeedsMatchingScopesAndKnownRivals(t *testing.T) {
	owner := contractNode(t, "{properties: {kind: {enum: [gold, silver]}, id: {type: integer}}}")
	field := usageField(usageField(owner, "properties"), "kind")
	member := enumMember{value: contractNode(t, "silver"), declaration: field}
	vertex := &useVertex{node: field, edges: []useEdge{{parent: &useVertex{node: owner}, key: "properties", name: "kind"}}}
	graph := &contractIndex{vertices: map[*yaml.Node]*useVertex{field: vertex}}
	before := useSite{useOrigin: &useOrigin{graph: graph}, union: owner}
	for _, rival := range []string{
		"{required: [unknown]}",
		"{properties: {id: {type: string}}}",
		"{anyOf: [{properties: {id: {type: string}}}, true, false]}",
	} {
		after := useSite{useOrigin: &useOrigin{graph: new(contractIndex)}, union: contractNode(t, rival)}
		effect, ok := member.effect(before, after)
		require.False(t, ok)
		require.Equal(t, unknownEffect, effect)
	}
	after := before
	after.scope = field
	effect, ok := member.effect(before, after)
	require.False(t, ok)
	require.Equal(t, unknownEffect, effect)
}

func TestUnionBranchTypeAndEnumChange(t *testing.T) {
	for _, union := range []string{"anyOf", "oneOf"} {
		for _, operation := range []string{usageRequestOnly, usageResponseOnly, usageShared} {
			flows := 1
			if operation == usageShared {
				flows++
			}
			const ref = "{$ref: '#/components/schemas/Widget'}"
			spec := func(enum, other string) string {
				return usageSpec(strings.ReplaceAll(operation, "Widget", "Outer"), fmt.Sprintf(`    Outer:
      type: object
      properties:
        a: {%s: [%s, {type: string, enum: [silver]}]}
        b: {%s: [%s, %s]}
    Widget: {type: string, enum: [%s]}`, union, ref, union, ref, other, enum))
			}
			left, right := spec("gold, silver", "{type: string, enum: [bronze]}"), spec("gold", "{type: integer}")
			for _, reverse := range []bool{false, true} {
				lost, gained := narrower, wider
				if reverse {
					left, right, lost, gained = right, left, gained, lost
				}
				changes := compareUsageDocuments(t, left, right)
				require.Equal(t, 3, changes.TotalChanges())
				for _, ch := range changes.GetAllChanges() {
					shared := ch.Original == "silver" || ch.New == "silver"
					count := flows
					if shared {
						count *= 2
					}
					require.Len(t, ch.GetUses(), count)
					breaking := false
					for _, u := range ch.GetUses() {
						want := lost
						switch {
						case ch.Property == "type":
							want = replaced
						case shared && strings.HasSuffix(u.Identity, "/properties/a"):
							want = equivalent
							if union == "oneOf" {
								want = gained
							}
						case shared:
							require.True(t, strings.HasSuffix(u.Identity, "/properties/b"))
						}
						require.Equal(t, want, u.Effect, "%s %s -> %s at %s", union, ch.Original, ch.New, u.Identity)
						fail := want == replaced || u.Flow == FlowInput && want == narrower || u.Flow == FlowOutput && want == wider
						require.Equal(t, fail, u.Breaking)
						breaking = breaking || fail
					}
					require.Equal(t, breaking, ch.Breaking)
				}
				brief := CompareDocumentsWithOptions(buildUsageDocument(t, left), buildUsageDocument(t, right), ComparisonOptions{OmitUses: true})
				require.Equal(t, changes.TotalBreakingChanges(), brief.TotalBreakingChanges())
			}
		}
	}
}

func TestUnionTypeReplacementRequiresBothWitnesses(t *testing.T) {
	for _, tc := range []struct{ before, after, other, want string }{
		{"type: string", "type: boolean", "type: string, enum: [ok]", replaced},
		{"type: integer, enum: [1e-100000]", "type: string", "type: integer, enum: [2]", unknownEffect},
		{"type: string, enum: [a,b,c,d,e,f,g,h,i]", "type: integer", "type: string, enum: [a,b,c,d,e,f,g,h]", replaced},
		{"type: string, enum: [i,a,b,c,d,e,f,g,h]", "type: integer", "type: string, enum: [a,b,c,d,e,f,g,h]", replaced},
		{"type: string, enum: [no, ok]", "type: integer", "type: string, enum: [no]", replaced},
		{"type: string, enum: [ok]", "type: integer", "type: string, enum: [ok]", unknownEffect},
		{"type: string, enum: [ok]", "type: integer, maximum: -1", "type: string, enum: [no]", unknownEffect},
		{"type: integer", "type: string, enum: [ok]", "type: string, enum: [ok]", unknownEffect},
		{"type: string", "type: boolean", "type: string, pattern: '.*'", unknownEffect},
		{"type: string, enum: [1]", "type: integer", "type: string, enum: [ok]", unknownEffect},
	} {
		makeDoc := func(branch string) string {
			return usageSpec(usageShared, "    Widget: {anyOf: [{"+branch+"}, {"+tc.other+"}]}")
		}
		found := false
		for _, change := range compareUsageDocuments(t, makeDoc(tc.before), makeDoc(tc.after)).GetAllChanges() {
			if change.Property != "type" {
				continue
			}
			found = true
			require.Len(t, change.GetUses(), 2)
			for _, u := range change.GetUses() {
				require.Equal(t, tc.want, u.Effect, "%+v", tc)
			}
		}
		require.True(t, found)
	}
}

func TestEnumMemberLostDuringTypeReplacement(t *testing.T) {
	for _, shape := range []string{"%s", "{anyOf: [%s, {type: boolean}]}", "{oneOf: [%s, {type: string, enum: [gold]}]}"} {
		doc := func(branch string) string {
			return usageSpec(usageShared, "    Widget: "+fmt.Sprintf(shape, branch))
		}
		left, right := doc("{type: string, enum: [bronze]}"), doc("{type: integer}")
		for _, want := range []string{narrower, wider} {
			report := compareUsageDocuments(t, left, right)
			require.Equal(t, 2, report.TotalChanges())
			for _, edit := range report.GetAllChanges() {
				require.Len(t, edit.GetUses(), 2)
				for _, use := range edit.GetUses() {
					if edit.Property == "enum" {
						require.Equal(t, want, use.Effect, shape)
					} else {
						require.Equal(t, replaced, use.Effect, shape)
					}
				}
			}
			left, right = right, left
		}
	}
}

func TestExtremeNumericWitness(t *testing.T) {
	n := contractNode(t, "1e-100000")
	require.Equal(t, numberType&^integerType, literalType(n))
	require.Equal(t, integerType, literalType(contractNode(t, "1e100000")))
	for _, typ := range []string{"integer", "string"} {
		src := usageSpec(usageRequestOnly, "    Widget: {type: number, enum: [1e-100000]}")
		ch := compareUsageDocuments(t, src, strings.Replace(src, "type: number", "type: "+typ, 1)).GetAllChanges()[0]
		require.True(t, ch.Breaking)
	}
	n = contractNode(t, ".nan")
	require.Zero(t, literalType(n))
	for _, domain := range []typeSet{stringType, arrayType, objectType, numberType} {
		b := useBound{domain: domain, token: "2", upper: true}
		require.Equal(t, domain != numberType, b.accepts(n))
	}
	m := enumMember{value: n}
	_, known := m.matches(new(contractIndex), contractNode(t, "{type: integer}"), "type", nil)
	require.False(t, known)
}

func TestUnionWitnessAllowsEnclosingAnnotations(t *testing.T) {
	left := usageSpec(usageRequestOnly, `    Widget:
      type: object
      minProperties: 1
      examples: [{b: gold}]
      default: {b: silver}
      $comment: describes the wrapper
      properties:
        b: {anyOf: [{type: string, enum: [gold, silver]}, {type: string, enum: [silver]}]}`)
	edit := compareUsageDocuments(t, left, strings.Replace(left, "gold, silver", "gold", 1)).GetAllChanges()[0]
	require.False(t, edit.Breaking)
	require.Equal(t, equivalent, edit.GetUses()[0].Effect)

	const inner = "{type: object, properties: {b: {anyOf: [{type: string, enum: [gold, silver]}, {type: string, enum: [silver]}]}}}"
	for _, extra := range []string{"", ", {properties: {c: {type: integer}}}"} {
		left = usageSpec(usageRequestOnly, "    Widget: {allOf: ["+inner+extra+"]}")
		edit = compareUsageDocuments(t, left, strings.Replace(left, "gold, silver", "gold", 1)).GetAllChanges()[0]
		require.False(t, edit.Breaking)
		require.Equal(t, equivalent, edit.GetUses()[0].Effect)
		left = strings.Replace(left, "anyOf", "oneOf", 1)
		left = strings.Replace(left, "schema: {$ref:", "schema: {description: wrapped, $ref:", 1)
		edit = compareUsageDocuments(t, left, strings.Replace(left, "gold, silver", "gold", 1)).GetAllChanges()[0]
		require.False(t, edit.Breaking)
		if extra == "" {
			require.Equal(t, wider, edit.GetUses()[0].Effect)
		}
	}
}

func TestUnionWitnessCannotIgnoreEnclosingAssertions(t *testing.T) {
	for _, extra := range []string{
		"allOf: [{properties: {b: {const: gold}}}]",
		"patternProperties: {^b$: {const: gold}}",
		"type: string",
	} {
		doc := func(branch string) string {
			return usageSpec(usageRequestOnly, "    Widget: {"+extra+", properties: {b: {oneOf: [{type: string, enum: [gold]}, "+branch+"]}}}")
		}
		report := compareUsageDocuments(t, doc("{type: string, enum: [bronze]}"), doc("{type: integer}"))
		require.Equal(t, 2, report.TotalChanges())
		for _, edit := range report.GetAllChanges() {
			require.Len(t, edit.GetUses(), 1)
			require.Equal(t, unknownEffect, edit.GetUses()[0].Effect)
		}
	}
}

func TestUnionProofRequiresSameInstance(t *testing.T) {
	const branch = "{oneOf: [{type: string, enum: [gold]}, {type: string, enum: [silver, bronze]}]}"
	for _, tc := range []struct{ shape, want string }{
		{"{type: array, items: %s}", narrower},
		{"{oneOf: [{type: array, items: %s}, {type: string}]}", unknownEffect},
	} {
		left := usageSpec(usageRequestOnly, "    Widget: "+fmt.Sprintf(tc.shape, branch))
		edit := compareUsageDocuments(t, left, strings.Replace(left, "silver, bronze", "silver", 1)).GetAllChanges()[0]
		require.Equal(t, tc.want, edit.GetUses()[0].Effect)
	}
	// A cached owner starts a level above the changed type. A scalar
	// cannot prove a replacement of that whole object.
	op := strings.ReplaceAll(usageShared, "schema: {$ref: '#/components/schemas/Widget'}", "schema: {oneOf: [{$ref: '#/components/schemas/Widget'}, {type: object, properties: {b: {type: string}}}]}")
	left := usageSpec(op, "    Widget: {type: object, properties: {b: {type: string}}}")
	edit := compareUsageDocuments(t, left, strings.Replace(left, "Widget: {type: object, properties: {b: {type: string", "Widget: {type: object, properties: {b: {type: integer", 1)).GetAllChanges()[0]
	for _, use := range edit.GetUses() {
		require.NotEqual(t, replaced, use.Effect)
	}
	require.False(t, enumMember{}.typeExcludes(nil, nil, useSite{}, useSite{}))
}

func TestIndependentUnionRoutesThroughContainers(t *testing.T) {
	for _, wrap := range []string{
		"{type: array, items: %s}",
		"{type: array, prefixItems: [%s]}",
		"{type: object, additionalProperties: %s}",
		"{type: object, patternProperties: {'^key$': %s}}",
		"{type: object, properties: {inner: %s}}",
	} {
		field := func(name, value string) string {
			return name + ": " + strings.Replace(wrap, "%s", "{anyOf: [{$ref: '#/components/schemas/Widget'}, {type: string, enum: ["+value+"]}]}", 1)
		}
		a, b := field("a", "silver"), field("b", "bronze")
		for _, fields := range []string{a + ", " + b, b + ", " + a} {
			before := usageSpec(strings.Replace(usageRequestOnly, "Widget", "Outer", 1),
				"    Outer: {type: object, properties: {"+fields+"}}\n    Widget: {type: string, enum: [gold, silver]}")
			ch := compareUsageDocuments(t, before, strings.Replace(before, "gold, silver", "gold", 1)).GetAllChanges()[0]
			uses := ch.GetUses()
			require.Len(t, uses, 2, fields)
			require.Contains(t, uses[0].Identity, "/properties/a")
			require.Contains(t, uses[1].Identity, "/properties/b")
			require.Equal(t, equivalent, uses[0].Effect, fields)
			require.True(t, uses[1].Breaking, fields)
			require.True(t, ch.Breaking)
		}
	}
}

func TestPartialOneOfRivalCannotProveAnUnchangedResponse(t *testing.T) {
	const ref = "{$ref: '#/components/schemas/Widget'}"
	const full = "{type: object, properties: {kind: {enum: [silver]}}}"
	const partial = "{type: object, properties: {kind: {enum: [silver]}, note: {type: integer}}}"
	for _, rivals := range []string{full + ", " + partial, partial + ", " + full} {
		op := strings.ReplaceAll(usageShared, ref, "{oneOf: ["+ref+", "+rivals+"]}")
		before := usageSpec(op, "    Widget: {type: object, properties: {kind: {enum: [gold, silver]}, note: {type: string}}}")
		after := strings.Replace(before, "gold, silver", "gold", 1)
		// {kind: silver, note: hi} matches two branches before, one after.
		for _, tc := range []struct{ a, b, effect string }{{before, after, wider}, {after, before, narrower}} {
			ch := compareUsageDocuments(t, tc.a, tc.b).GetAllChanges()[0]
			require.Len(t, ch.GetUses(), 2)
			require.True(t, ch.Breaking)
			for _, u := range ch.GetUses() {
				require.Equal(t, tc.effect, u.Effect)
				require.Equal(t, (u.Flow == FlowOutput) == (tc.effect == wider), u.Breaking)
			}
		}
		// two unconditional rivals reject the witness in both versions.
		add := func(s string) string { return strings.ReplaceAll(s, rivals, rivals+", "+full) }
		ch := compareUsageDocuments(t, add(before), add(after)).GetAllChanges()[0]
		require.Equal(t, equivalent, ch.GetUses()[0].Effect)
		require.False(t, ch.Breaking)
	}
}

func TestDisjointAlternativeDoesNotChangeSiblingCoverage(t *testing.T) {
	const ref = "{$ref: '#/components/schemas/Widget'}"
	const rival = "{type: object, properties: {kind: {enum: [silver]}, id: {type: string}}}"
	for _, union := range []string{"anyOf", "oneOf"} {
		op := strings.ReplaceAll(usageShared, ref, "{"+union+": ["+ref+", "+rival+", {type: integer}]}")
		a := usageSpec(op, "    Widget: {type: object, properties: {kind: {enum: [gold]}, id: {type: integer}}}")
		b := strings.Replace(a, "[gold]", "[gold, silver]", 1)
		if union == "oneOf" {
			checkUnionEffects(t, a, b, replaced, replaced)
		} else {
			checkUnionEffects(t, a, b, wider, narrower)
		}
	}
}

func TestOverflowNumberIsNotAStringDiscriminator(t *testing.T) {
	before := usageSpec(usageRequestOnly, `    Widget:
      anyOf:
        - type: object
          required: [kind]
          properties: {kind: {enum: [1e400]}, x: {type: string, minLength: 1}}
        - type: object
          required: [kind]
          properties: {kind: {type: string, enum: ["1e400"]}}`)
	ch := compareUsageDocuments(t, before, strings.Replace(before, "minLength: 1", "minLength: 5", 1)).GetAllChanges()[0]
	require.True(t, ch.Breaking)
	require.NotEqual(t, equivalent, ch.GetUses()[0].Effect)
}

func TestIndependentUnionRoutesInReferencedContainers(t *testing.T) {
	const a = "a: {$ref: '#/components/schemas/A'}"
	const b = "b: {$ref: '#/components/schemas/B'}"
	for _, fields := range []string{a + ", " + b, b + ", " + a} {
		before := usageSpec(strings.Replace(usageRequestOnly, "Widget", "Outer", 1), "    Outer: {type: object, properties: {"+fields+"}}"+`
    A: {type: array, items: {anyOf: [{$ref: '#/components/schemas/Widget'}, {enum: [silver]}]}}
    B: {type: array, items: {anyOf: [{$ref: '#/components/schemas/Widget'}, {enum: [bronze]}]}}
    Widget: {type: string, enum: [gold, silver]}`)
		ch := compareUsageDocuments(t, before, strings.Replace(before, "gold, silver", "gold", 1)).GetAllChanges()[0]
		uses := ch.GetUses()
		require.Len(t, uses, 2, fields)
		require.Equal(t, equivalent, uses[0].Effect)
		require.Equal(t, narrower, uses[1].Effect)
		require.True(t, ch.Breaking)
	}
}
