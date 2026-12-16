// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pb33f/testify/require"
)

func TestProviderConstraintDirection(t *testing.T) {
	for _, tc := range []struct{ narrow, wide string }{
		{"type: string, enum: [gold]", "type: string, enum: [gold, silver]"},
		{"type: string, enum: [gold]", "type: string"},
		{"type: string, maxLength: 4", "type: string"},
		{"type: string, minLength: 2", "type: string, minLength: 1"},
		{"maximum: -18014398509481985", "maximum: -18014398509481984"},
		{"minimum: 18014398509481985", "minimum: 18014398509481984"},
		{"exclusiveMinimum: 5", "exclusiveMinimum: 4"},
		{"exclusiveMaximum: 4", "exclusiveMaximum: 5"},
		{"maxItems: 1", "maxItems: 2"},
		{"minItems: 2", "minItems: 1"},
		{"uniqueItems: true", "uniqueItems: false"},
		{"maxProperties: 2", "maxProperties: 4"},
		{"minProperties: 1", "minProperties: 0"},
		{"additionalProperties: false", "additionalProperties: true"},
		{"type: string", "type: [string, 'null']"},
		{"type: string, not: {enum: [red, blue]}", "type: string, not: {enum: [red]}"},
	} {
		t.Run(tc.narrow, func(t *testing.T) {
			for _, use := range []struct{ op, flow string }{{usageRequestOnly, "input"}, {usageResponseOnly, "output"}, {usageCallback, "output"}} {
				build := func(body string) string { return usageSpec(use.op, "    Widget: {"+body+"}") }
				check := func(left, right, effect string) {
					c := compareUsageDocuments(t, build(left), build(right))
					require.NotNil(t, c)
					require.Equal(t, 1, c.TotalChanges())
					ch := c.GetAllChanges()[0]
					require.Len(t, ch.GetUses(), 1)
					site := ch.GetUses()[0]
					require.Equal(t, effect, site.Effect)
					require.Equal(t, use.flow, site.Flow)
					require.Equal(t, (effect == wider) == (use.flow == "output"), ch.Breaking)
					require.Equal(t, ch.Breaking, site.Breaking)
				}
				check(tc.narrow, tc.wide, wider)
				check(tc.wide, tc.narrow, narrower)
			}
		})
	}
}

func TestSharedEnumEffectiveUses(t *testing.T) {
	const op = `      parameters:
        - {in: query, name: tier, content: {application/json: {schema: {$ref: '#/components/schemas/Widget'}}}}
      responses:
        '200':
          description: ok
          headers:
            X-Tier:
              schema:
                allOf: [{$ref: '#/components/schemas/Widget'}, {enum: [bronze, %s]}]`
	const webhook = `
webhooks:
  delivery:
    post:
      requestBody:
        content:
          application/json:
            schema:
              allOf: [{$ref: '#/components/schemas/Widget'}, {enum: [bronze, %s]}]
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Widget'}`
	for _, header := range []string{"gold", "silver"} {
		hook := "gold"
		if header == "gold" {
			hook = "silver"
		}
		build := func(values string) string {
			return usageSpec(fmt.Sprintf(op, header), "    Widget: {type: string, enum: ["+values+"]}") + fmt.Sprintf(webhook, hook)
		}
		left, right := build("bronze"), build("bronze, gold, silver")
		for _, reverse := range []bool{false, true} {
			if reverse {
				left, right = right, left
			}
			c := compareUsageDocuments(t, left, right)
			require.Equal(t, 2, c.TotalChanges())
			require.Equal(t, 2, c.TotalBreakingChanges())
			for _, ch := range c.GetAllChanges() {
				require.Len(t, ch.GetUses(), 4)
				v := ch.New + ch.Original
				for _, u := range ch.GetUses() {
					require.NotNil(t, u.Context.OriginalLine)
					require.NotNil(t, u.Context.NewColumn)
					require.Equal(t, []string{"#/components/schemas/Widget"}, u.References)
					switch u.At {
					case "/paths/~1widgets/post/parameters/0/content/application~1json/schema", "/webhooks/delivery/post/responses/200/content/application~1json/schema":
						require.Equal(t, "input", u.Flow)
						require.Equal(t, reverse, u.Breaking)
					case "/paths/~1widgets/post/responses/200/headers/X-Tier/schema", "/webhooks/delivery/post/requestBody/content/application~1json/schema":
						require.Equal(t, "output", u.Flow)
						selected := strings.HasPrefix(u.At, "/paths/") == (v == header)
						require.Equal(t, !selected, u.Effect == equivalent)
						require.Equal(t, selected && !reverse, u.Breaking)
					default:
						t.Fatalf("unexpected use %s", u.At)
					}
				}
			}
		}
	}
}

func TestSchemaConstraintMasks(t *testing.T) {
	for _, tt := range []struct{ old, next string }{
		{"maxLength: 1, enum: [A]", "maxLength: 1, enum: [A, AB]"},
		{"type: string, enum: [A]", "type: [string, 'null'], enum: [A]"},
		{"minimum: 2, enum: [3]", "minimum: 2, enum: [1, 3]"},
		{"type: object", "type: object, additionalProperties: true"},
		{"type: number, enum: [1]", "type: number, enum: [1, '1']"},
	} {
		build := func(v string) string { return usageSpec(usageResponseOnly, "    Widget: {"+v+"}") }
		c := compareUsageDocuments(t, build(tt.old), build(tt.next))
		require.Equal(t, 1, c.TotalChanges())
		require.Zero(t, c.TotalBreakingChanges(), tt.next)
		require.Equal(t, equivalent, c.GetAllChanges()[0].GetUses()[0].Effect)
	}
}

func TestSchemaExplicitOverrideAfterClassification(t *testing.T) {
	defer ResetActiveBreakingRulesConfig()
	for _, setting := range []*bool{nil, boolPtr(false), boolPtr(true)} {
		rules := new(BreakingRulesConfig)
		rules.Merge(GenerateDefaultBreakingRules())
		rules.Merge(&BreakingRulesConfig{Schema: &SchemaRules{Enum: &BreakingChangeRule{Added: setting}, Maximum: rule(true, true, true)}})
		SetActiveBreakingRulesConfig(rules)
		c := compareUsageDocuments(t, usageSpec(usageResponseOnly, "    Widget: {enum: [red]}"), usageSpec(usageResponseOnly, "    Widget: {enum: [red, blue]}"))
		ch := c.GetAllChanges()[0]
		require.Equal(t, setting == nil || *setting, ch.Breaking)
		require.True(t, ch.GetUses()[0].Breaking)
	}
}

func TestRetainedUses(t *testing.T) {
	const widen = "    Widget: {type: string, enum: [east, west]}"
	const initial = "    Widget: {type: string, enum: [east]}"
	const param = "        - {name: region, in: query, schema: {$ref: '#/components/schemas/Widget'}}"
	const unrelated = "        - {name: hint, in: query, schema: {type: string}}"
	for _, extra := range []string{"", "\n    Unused: {$id: 'https://example.org/schema'}"} {
		left := usageSpec(usageResponseOnly, initial+extra)
		right := usageSpec("      parameters:\n"+param+"\n"+usageResponseOnly, widen+extra)
		c := compareUsageDocuments(t, left, right)
		var seen bool
		for _, ch := range c.GetAllChanges() {
			if ch.Property == "enum" {
				require.True(t, ch.Breaking)
				require.Len(t, ch.GetUses(), 1)
				seen = true
			}
		}
		require.True(t, seen)
	}
	a := usageSpec("      parameters:\n"+param+"\n"+unrelated+"\n"+usageUnused, widen)
	b := usageSpec("      parameters:\n"+unrelated+"\n"+param+"\n"+usageUnused, initial)
	uses := compareUsageDocuments(t, a, b).GetAllChanges()[0].GetUses()
	require.Len(t, uses, 1)
	require.Equal(t, "/paths/~1widgets/post/parameters/query=region/schema", uses[0].Identity)
	require.Equal(t, "/paths/~1widgets/post/parameters/0/schema", uses[0].OriginalAt)
	require.Equal(t, "/paths/~1widgets/post/parameters/1/schema", uses[0].At)
	require.True(t, uses[0].Breaking)
}

func TestCompactSharedUseTraversal(t *testing.T) {
	var graph strings.Builder
	for i := 0; i < 24; i++ {
		ref := fmt.Sprintf("{$ref: '#/components/schemas/P%d'}", i+1)
		fmt.Fprintf(&graph, "    P%d: {type: object, properties: {origin: %s, destination: %s}}\n", i, ref, ref)
	}
	spec := usageSpec(strings.Replace(usageResponseOnly, "Widget", "P0", 1), graph.String()+"    P24: {enum: [east]}")
	c := compareUsageDocuments(t, spec, strings.Replace(spec, "[east]", "[east, west]", 1))
	require.Equal(t, 1, c.TotalBreakingChanges())
	require.Len(t, c.GetAllChanges()[0].GetUses(), 1)
}

func TestEffectiveConstraintInteractions(t *testing.T) {
	for _, tt := range []struct {
		before, after string
		input, output bool
	}{
		{"type: string", "type: string, minLength: 0", false, false},
		{"type: integer, maximum: 1.1", "type: integer, maximum: 1.9", false, false},
		{"type: integer, minimum: -1.1", "type: integer, minimum: -1.9", false, false},
		{"enum: [x], maxLength: 2", "enum: [x], maxLength: 1", false, false},
		{"enum: [xx], maxLength: 2", "enum: [xx], maxLength: 1", true, false},
		{"not: {properties: {code: {maxLength: 2}}}", "not: {properties: {code: {maxLength: 3}}}", true, false},
		{"type: object, additionalProperties: {type: number}", "type: object, additionalProperties: {type: number}, properties: {x: {type: integer}}", true, false},
		{"properties: {ID: {type: string, readOnly: true}, id: {type: string}}", "properties: {ID: {type: string, readOnly: true}, id: {type: string}}, required: [id]", true, false},
		{"properties: {id: {type: string, readOnly: true}}", "properties: {id: {type: string, readOnly: true}}, required: [id]", false, false},
	} {
		for op, want := range map[string]bool{usageRequestOnly: tt.input, usageResponseOnly: tt.output} {
			build := func(v string) string { return usageSpec(op, "    Widget: {"+v+"}") }
			d := compareUsageDocuments(t, build(tt.before), build(tt.after))
			require.Equal(t, 1, d.TotalChanges(), tt.before)
			require.Equal(t, want, d.GetAllChanges()[0].Breaking, tt.after)
		}
	}
}
