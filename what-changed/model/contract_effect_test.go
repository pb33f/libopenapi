// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pb33f/libopenapi/datamodel"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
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

func TestBooleanExclusiveLimits(t *testing.T) {
	for _, limit := range []string{"Minimum", "Maximum"} {
		for _, flow := range []string{usageRequestOnly, usageResponseOnly} {
			doc := func(flag string) string {
				schema := "    Widget: {type: integer, enum: [1,2,3], " + strings.ToLower(limit) + ": 2"
				if flag != "" {
					schema += ", exclusive" + limit + ": " + flag
				}
				return strings.Replace(usageSpec(flow, schema+"}"), "3.1.0", "3.0.3", 1)
			}
			for _, tc := range []struct{ old, next, effect string }{
				{"", "false", equivalent}, {"false", "", equivalent}, {"false", "true", narrower}, {"true", "false", wider}, {"", "true", narrower}, {"true", "", wider},
			} {
				c := compareUsageDocuments(t, doc(tc.old), doc(tc.next))
				require.NotNil(t, c)
				ch := c.GetAllChanges()[0]
				require.Equal(t, tc.effect, ch.GetUses()[0].Effect)
				require.Equal(t, tc.effect == narrower && flow == usageRequestOnly || tc.effect == wider && flow == usageResponseOnly, ch.Breaking)
			}
		}
	}
}

func TestSharedDisjointBranches(t *testing.T) {
	for _, union := range []string{"oneOf", "anyOf"} {
		doc := usageSpec(usageShared, "    Widget: {"+union+": [{type: string, enum: [east]}, {type: integer}]}")
		c := compareUsageDocuments(t, doc, strings.Replace(doc, "[east]", "[east, west]", 1))
		require.Equal(t, 1, c.TotalBreakingChanges())
		uses := c.GetAllChanges()[0].GetUses()
		require.Len(t, uses, 2)
		for _, u := range uses {
			require.Equal(t, wider, u.Effect)
			require.Equal(t, u.Flow == "output", u.Breaking)
		}
	}
}

func TestTypeUnionEvidence(t *testing.T) {
	for _, mask := range []string{"", ", enum: [A]"} {
		a := usageSpec(usageResponseOnly, "    Widget: {type: string"+mask+"}")
		b := strings.Replace(a, "type: string", "type: [string, boolean]", 1)
		ch := compareUsageDocuments(t, a, b).GetAllChanges()[0]
		require.Equal(t, `["string","boolean"]`, ch.NewEncoded)
		require.Equal(t, mask == "", ch.Breaking)
		rev := compareUsageDocuments(t, b, a).GetAllChanges()[0]
		require.Equal(t, ch.NewEncoded, rev.OriginalEncoded)
	}
}

func TestNestedReferenceMasks(t *testing.T) {
	const first = "primary: {allOf: [{$ref: '#/components/schemas/Status'}, {enum: [X,Y,Z]}]}"
	const second = "secondary: {allOf: [{$ref: '#/components/schemas/Status'}, {enum: [X]}]}"
	for _, order := range []string{first + ", " + second, second + ", " + first} {
		d := usageSpec(usageResponseOnly, "    Widget: {type: object, properties: {"+order+"}}\n    Status: {type: string, enum: [X]}")
		c := compareUsageDocuments(t, d, strings.Replace(d, "type: string, enum: [X]", "type: string, enum: [X,Y,Z]", 1))
		require.Equal(t, 2, c.TotalBreakingChanges())
		for _, ch := range c.GetAllChanges() {
			uses := ch.GetUses()
			require.Len(t, uses, 2)
			require.True(t, uses[0].Breaking)
			require.False(t, uses[1].Breaking)
			require.Contains(t, uses[0].Identity, "/properties/primary")
			require.Contains(t, uses[1].Identity, "/properties/secondary")
		}
	}
}

func TestFixedEnumBoundAtRestrictedUses(t *testing.T) {
	for _, tc := range []struct{ mask, effect string }{
		{"east, west", equivalent},
		{"east, west, north", narrower},
	} {
		op := strings.Replace(usageRequestOnly, "{$ref: '#/components/schemas/Widget'}",
			"{allOf: [{$ref: '#/components/schemas/Widget'}, {enum: ["+tc.mask+"]}]}", 1)
		old := usageSpec(op, "    Widget: {type: string, enum: [east, west, north], maxLength: 5}")
		next := strings.Replace(old, "maxLength: 5", "maxLength: 4", 1)
		changes := compareUsageDocuments(t, old, next).GetAllChanges()
		require.Len(t, changes, 1)
		uses := changes[0].GetUses()
		require.Len(t, uses, 1)
		require.Equal(t, tc.effect, uses[0].Effect)
		require.Equal(t, tc.effect == narrower, changes[0].Breaking)
	}
}

func BenchmarkEnumIntersection(b *testing.B) {
	benchmarkEnumIntersection(b, false)
}

func BenchmarkEnumIntersectionBound(b *testing.B) {
	benchmarkEnumIntersection(b, true)
}

func benchmarkEnumIntersection(b *testing.B, fixedDomain bool) {
	for _, count := range []int{512, 1024} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			var values strings.Builder
			for i := 0; i < count; i++ {
				fmt.Fprintf(&values, ", p%d", i)
			}
			list := "[base" + values.String() + "]"
			op := strings.Replace(usageResponseOnly, "{$ref: '#/components/schemas/Widget'}", "{allOf: [{$ref: '#/components/schemas/Widget'}, {enum: "+list+"}]}", 1)
			left := usageSpec(op, "    Widget: {type: string, enum: [base]}")
			right := strings.Replace(left, "enum: [base]", "enum: "+list, 1)
			expected := count
			if fixedDomain {
				left = usageSpec(op, "    Widget: {type: string, enum: "+list+", maxLength: 10}")
				right = strings.Replace(left, "maxLength: 10", "maxLength: 9", 1)
				expected = 0
			}
			parse := func(src string) *v3.Document {
				info, err := datamodel.ExtractSpecInfo([]byte(src))
				require.NoError(b, err)
				doc, err := v3.CreateDocumentFromConfig(info, datamodel.NewDocumentConfiguration())
				require.NoError(b, err)
				return doc
			}
			l, r := parse(left), parse(right)
			b.ReportAllocs()
			for b.Loop() {
				changes := CompareDocuments(l, r)
				if changes == nil || changes.TotalBreakingChanges() != expected {
					b.Fatalf("expected %d breaks", expected)
				}
			}
		})
	}
}

func TestExternalComponentUses(t *testing.T) {
	load := func(values string) *v3.Document {
		dir := t.TempDir()
		source := usageSpec(usageShared, "    Widget: {$ref: './widget.yaml'}")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "widget.yaml"), []byte("type: object\nproperties:\n  status: {type: string, enum: ["+values+"]}\n"), 0600))
		cfg := datamodel.NewDocumentConfiguration()
		cfg.AllowFileReferences = true
		cfg.BasePath = dir
		cfg.SpecFilePath = filepath.Join(dir, "api.yaml")
		cfg.UseSchemaQuickHash = true
		info, err := datamodel.ExtractSpecInfo([]byte(source))
		require.NoError(t, err)
		doc, err := v3.CreateDocumentFromConfig(info, cfg)
		require.NoError(t, err)
		return doc
	}
	c := CompareDocuments(load("ready"), load("ready, paused"))
	require.NotNil(t, c)
	require.Equal(t, 1, c.TotalChanges())
	for _, ch := range c.GetAllChanges() {
		require.Equal(t, "enum", ch.Property)
		require.True(t, ch.Breaking)
		require.Len(t, ch.GetUses(), 2)
		for _, u := range ch.GetUses() {
			require.Equal(t, u.Flow == "output", u.Breaking)
			require.Equal(t, []string{"#/components/schemas/Widget", "./widget.yaml"}, u.References)
		}
	}
}

func TestSharedPropertyLocationsKeepIndependentConstraints(t *testing.T) {
	const schema = `    Widget:
      type: object
      properties:
        primary: {type: string, maxLength: 3, enum: [old]}
        secondary: {type: string, maxLength: 6, enum: [old]}`
	before := usageSpec(usageShared, schema)
	after := strings.ReplaceAll(before, "[old]", "[old, longer, longerStill]")
	changes := compareUsageDocuments(t, before, after)
	require.Equal(t, 4, changes.TotalChanges())
	require.Equal(t, 1, changes.TotalBreakingChanges())
	for _, ch := range changes.GetAllChanges() {
		uses := ch.GetUses()
		require.Len(t, uses, 2)
		for _, u := range uses {
			require.Equal(t, []string{"#/components/schemas/Widget"}, u.References)
			require.Equal(t, ch.Breaking && u.Flow == "output", u.Breaking)
			require.Equal(t, *u.Context.OriginalLine, *u.Context.NewLine)
			if ch.New == "longerStill" {
				require.Equal(t, equivalent, u.Effect)
			}
		}
	}
}

func TestAliasedReferencesKeepBothLocations(t *testing.T) {
	op := strings.Replace(usageShared, "schema: {$ref:", "schema: &body {$ref:", 1)
	op = strings.Replace(op, "schema: {$ref: '#/components/schemas/Widget'}", "schema: *body", 1)
	before := usageSpec(op, "    Widget: {type: string, enum: [east]}")
	changes := compareUsageDocuments(t, before, strings.Replace(before, "[east]", "[east, west]", 1))
	require.Equal(t, 1, changes.TotalBreakingChanges())
	uses := changes.GetAllChanges()[0].GetUses()
	require.Len(t, uses, 2)
	require.Contains(t, uses[0].At, "/requestBody/")
	require.Contains(t, uses[1].At, "/responses/200/")
}

func TestSharedNamedPropertyUses(t *testing.T) {
	const op = usageShared + `
        default:
          description: error
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Widget'}`
	const record = "\n    Record: {type: object, properties: {id: {type: string}}}"
	const ref = "{$ref: '#/components/schemas/Record'}"
	for _, field := range []string{
		"{type: string}", ref, "{allOf: [" + ref + "]}", "{anyOf: [{type: string}, " + ref + "]}",
		"{type: string, readOnly: true}", "{type: string, writeOnly: true}",
	} {
		t.Run(field, func(t *testing.T) {
			for _, extra := range []string{"", ", additionalProperties: true"} {
				build := func(value string) string {
					return usageSpec(op, "    Widget: {type: object"+extra+", properties: {id: {type: string}"+value+"}}"+record)
				}
				l, r := build(""), build(", payment_record: "+field)
				for _, remove := range []bool{false, true} {
					if remove {
						l, r = r, l
					}
					diff := compareUsageDocuments(t, l, r)
					require.NotNil(t, diff)
					require.Equal(t, 1, diff.TotalChanges())
					edit := diff.GetAllChanges()[0]
					require.Equal(t, "payment_record", edit.New+edit.Original)
					require.Equal(t, remove, edit.Breaking)
					uses := edit.GetUses()
					require.Len(t, uses, 3)
					want := map[string]string{
						"/paths/~1widgets/post/requestBody/content/application~1json/schema":       "input",
						"/paths/~1widgets/post/responses/200/content/application~1json/schema":     "output",
						"/paths/~1widgets/post/responses/default/content/application~1json/schema": "output",
					}
					for _, u := range uses {
						require.Equal(t, want[u.At], u.Flow)
						delete(want, u.At)
						require.Equal(t, []string{"#/components/schemas/Widget"}, u.References)
						require.NotNil(t, u.Context.OriginalColumn)
						require.NotNil(t, u.Context.NewColumn)
						hidden := u.Flow == "input" && strings.Contains(field, "readOnly") || u.Flow == "output" && strings.Contains(field, "writeOnly")
						effect := wider
						if hidden {
							effect = equivalent
						} else if (u.Flow == "input") == remove {
							effect = narrower
						}
						require.Equal(t, effect, u.Effect)
						require.Equal(t, remove && !hidden, u.Breaking)
					}
				}
			}
		})
	}
}

func TestNamedPropertyReplacementLocationsAndRules(t *testing.T) {
	defer ResetActiveBreakingRulesConfig()
	rules := new(BreakingRulesConfig)
	rules.Merge(GenerateDefaultBreakingRules())
	rules.Merge(&BreakingRulesConfig{Schema: &SchemaRules{Properties: rule(true, false, false)}})
	SetActiveBreakingRulesConfig(rules)
	build := func(fields string) string {
		return usageSpec(usageResponseOnly, "    Widget: {type: object, properties: {"+fields+"}}")
	}
	diff := compareUsageDocuments(t, build("legacy: {type: string}"), build("first: {type: string}, second: {type: number}"))
	require.Equal(t, 3, diff.TotalChanges())
	for _, ch := range diff.GetAllChanges() {
		require.Len(t, ch.GetUses(), 1)
		removed := ch.ChangeType == ObjectRemoved
		require.Equal(t, !removed, ch.Breaking)
		require.Equal(t, removed, ch.GetUses()[0].Breaking)
		if removed {
			require.Equal(t, "legacy", ch.Original)
			require.NotNil(t, ch.Context.OriginalLine)
			require.Nil(t, ch.Context.NewLine)
		}
	}
}

func TestRetargetMatchesOnlyChangedFields(t *testing.T) {
	before := usageSpec(usageShared, `    Widget:
      type: object
      properties:
        legacy: {$ref: '#/components/schemas/From'}
        stable: {$ref: '#/components/schemas/To'}
        moved: {$ref: '#/components/schemas/From'}
        movedAgain: {$ref: '#/components/schemas/From'}
    From: {type: object, properties: {obsolete: {type: string}}}
    To: {type: object, properties: {}}`)
	after := strings.ReplaceAll(before, "moved: {$ref: '#/components/schemas/From'", "moved: {$ref: '#/components/schemas/To'")
	after = strings.ReplaceAll(after, "movedAgain: {$ref: '#/components/schemas/From'", "movedAgain: {$ref: '#/components/schemas/To'")
	for _, target := range []string{"To", "From"} {
		var uses []ChangeUse
		for _, ch := range compareUsageDocuments(t, before, after).GetAllChanges() {
			if ch.Property == "properties" {
				uses = append(uses, ch.GetUses()...)
			}
		}
		require.Len(t, uses, 4)
		seen := map[string]bool{}
		for _, u := range uses {
			require.True(t, strings.HasSuffix(u.Identity, "/properties/moved") || strings.HasSuffix(u.Identity, "/properties/movedAgain"), u.Identity)
			require.Equal(t, []string{"#/components/schemas/Widget", "#/components/schemas/" + target}, u.References)
			require.False(t, seen[u.Identity])
			seen[u.Identity] = true
		}
		before, after = after, before
	}
}

func TestRetargetInsideSharedUnionKeepsFieldAndOperation(t *testing.T) {
	before := usageSpec(usageShared, `    Widget:
      type: object
      properties:
        billing: {$ref: '#/components/schemas/Options'}
        shipping: {$ref: '#/components/schemas/Options'}
    Options:
      type: object
      properties:
        stable: {anyOf: [{$ref: '#/components/schemas/From'}, {type: 'null'}]}
        next: {anyOf: [{$ref: '#/components/schemas/To'}, {type: 'null'}]}
        changed: {anyOf: [{$ref: '#/components/schemas/From'}, {type: 'null'}]}
    From: {type: object, properties: {obsolete: {type: string}}}
    To: {type: object, properties: {}}`)
	after := strings.Replace(before, "changed: {anyOf: [{$ref: '#/components/schemas/From'", "changed: {anyOf: [{$ref: '#/components/schemas/To'", 1)
	for _, target := range []string{"To", "From"} {
		var uses []ChangeUse
		for _, ch := range compareUsageDocuments(t, before, after).GetAllChanges() {
			if ch.Property == "properties" {
				uses = append(uses, ch.GetUses()...)
			}
		}
		require.Len(t, uses, 2)
		require.NotEqual(t, uses[0].Flow, uses[1].Flow)
		for _, use := range uses {
			require.Equal(t, use.At+"#/components/schemas/Options/properties/changed/anyOf/0", use.Identity)
			require.Equal(t, []string{"#/components/schemas/Widget", "#/components/schemas/Options", "#/components/schemas/" + target}, use.References)
		}
		before, after = after, before
	}
}

func TestMergeIntoGeneratedRulesPreservesExplicitPolicy(t *testing.T) {
	ResetDefaultBreakingRules()
	defer ResetDefaultBreakingRules()
	defer ResetActiveBreakingRulesConfig()
	defaults := GenerateDefaultBreakingRules()
	defaults.Merge(&BreakingRulesConfig{Schema: &SchemaRules{MinLength: &BreakingChangeRule{Modified: boolPtr(false)}}})
	// A subsequent merge must preserve earlier overrides and the identity of inherited rules.
	defaults.Merge(&BreakingRulesConfig{Schema: &SchemaRules{Enum: &BreakingChangeRule{Added: boolPtr(false)}}})
	SetActiveBreakingRulesConfig(defaults)
	require.False(t, BreakingModified(CompSchema, PropMinLength))
	for _, tc := range []struct {
		op, before, after string
		breaking          bool
	}{
		{usageRequestOnly, "type: string, minLength: 1", "type: string, minLength: 2", false},
		{usageResponseOnly, "enum: [red]", "enum: [red, blue]", false},
		{usageRequestOnly, "type: integer", "type: integer, maximum: 9", true},
	} {
		build := func(body string) string { return usageSpec(tc.op, "    Widget: {"+body+"}") }
		changes := compareUsageDocuments(t, build(tc.before), build(tc.after)).GetAllChanges()
		require.Len(t, changes, 1)
		require.Equal(t, tc.breaking, changes[0].Breaking)
		require.True(t, changes[0].GetUses()[0].Breaking)
	}
}

func TestEffectiveBoundAtEachUse(t *testing.T) {
	const ref = "{$ref: '#/components/schemas/Widget'}"
	for _, tc := range []struct{ schema, extra, bound string }{
		{"type: integer", "maximum: 5", "maximum: 9"},
		{"type: number", "exclusiveMinimum: 4", "minimum: 4"},
		{"type: number", "minimum: -3", "exclusiveMinimum: -3.1"},
		{"type: string", "maxLength: 3", "maxLength: 9"},
		{"type: array", "minItems: 3", "minItems: 2"},
		{"type: object", "maxProperties: 2", "maxProperties: 9"},
	} {
		for _, op := range []string{usageRequestOnly, usageResponseOnly} {
			build := func(extra string) string {
				operation := strings.Replace(op, ref, "{type: object, properties: {loose: "+ref+", strict: {allOf: ["+ref+", {"+tc.extra+"}]}}}", 1)
				return usageSpec(operation, "    Widget: {"+tc.schema+extra+"}")
			}
			before, after := build(""), build(", "+tc.bound)
			for _, removing := range []bool{false, true} {
				c := compareUsageDocuments(t, before, after)
				require.Equal(t, 1, c.TotalChanges())
				ch := c.GetAllChanges()[0]
				uses := ch.GetUses()
				require.Len(t, uses, 2)
				require.Contains(t, uses[0].At, "loose")
				require.Equal(t, constraintEffect(!removing), uses[0].Effect, tc.bound)
				require.Equal(t, removing == (op == usageResponseOnly), ch.Breaking)
				require.Equal(t, ch.Breaking, uses[0].Breaking)
				require.Contains(t, uses[1].At, "strict")
				require.Equal(t, equivalent, uses[1].Effect, tc.bound)
				require.False(t, uses[1].Breaking)
				before, after = after, before
			}
		}
	}
}

func TestRedundantLimitsKeepTheAuthoredEdit(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		masked        bool
	}{
		{"const: 4", "const: 4, maximum: 9", true},
		{"const: 10", "const: 10, maximum: 9", false},
		{"type: string", "type: string, maximum: 9", true},
		{"type: [integer, 'null'], maximum: 9.8", "type: [integer, 'null'], maximum: 9.700000000000001", true},
		{"exclusiveMaximum: 5", "exclusiveMaximum: 5, maximum: 9", true},
		{"maximum: 5", "maximum: 5, exclusiveMaximum: 5", false},
		{"maximum: 9", "maximum: 9, exclusiveMaximum: 5", false},
		{"allOf: [{maximum: 5}], maximum: 10", "allOf: [{maximum: 5}], maximum: 9", true},
		{"allOf: [{maximum: 5}], maximum: 10", "allOf: [{maximum: 5}], maximum: 4", false},
		{"allOf: [{maximum: 5}]", "allOf: [{maximum: 5}], maximum: 9", true},
		{"allOf: [{maximum: 5}]", "allOf: [{maximum: 5}], maximum: 4", false},
	} {
		build := func(s string) string { return usageSpec(usageShared, "    Widget: {"+s+"}") }
		changes := compareUsageDocuments(t, build(tc.before), build(tc.after)).GetAllChanges()
		require.Len(t, changes, 1)
		require.Equal(t, !tc.masked, changes[0].Breaking, tc.after)
		uses := changes[0].GetUses()
		require.Len(t, uses, 2)
		for _, u := range uses {
			require.Equal(t, tc.masked, u.Effect == equivalent, tc.after)
		}
	}
}

func TestDirectOverrideOnGeneratedRules(t *testing.T) {
	for _, replace := range []bool{false, true} {
		ResetDefaultBreakingRules()
		defer ResetDefaultBreakingRules()
		defer ResetActiveBreakingRulesConfig()
		cfg := GenerateDefaultBreakingRules()
		if replace {
			cfg.Schema.MinLength.Modified = boolPtr(false)
		} else {
			*cfg.Schema.MinLength.Modified = false
		}
		SetActiveBreakingRulesConfig(cfg)
		require.False(t, BreakingModified(CompSchema, PropMinLength))
		a := usageSpec(usageRequestOnly, "    Widget: {type: string, minLength: 1}")
		b := strings.Replace(a, "minLength: 1", "minLength: 2", 1)
		c := compareUsageDocuments(t, a, b)
		require.Zero(t, c.TotalBreakingChanges())
		require.True(t, c.GetAllChanges()[0].GetUses()[0].Breaking)
	}
}

func TestConjunctiveNumericDomains(t *testing.T) {
	for _, tc := range []struct {
		version, left, right, sibling string
		breaking                      bool
	}{
		{"3.0.3", "type: number, maximum: 10", "type: number, maximum: 10, exclusiveMaximum: true", "type: number, maximum: 5", false},
		{"3.0.3", "type: number, maximum: 10", "type: number, maximum: 10, exclusiveMaximum: true", "type: number, maximum: 10", true},
		{"3.0.3", "type: integer, maximum: 9.5", "type: integer, maximum: 9.5, exclusiveMaximum: true", "type: integer", false},
		{"3.0.3", "type: integer, minimum: -9.5", "type: integer, minimum: -9.5, exclusiveMinimum: true", "type: integer", false},
		{"3.0.3", "type: number, minimum: -10", "type: number, minimum: -10, exclusiveMinimum: true", "type: number, minimum: -5", false},
		{"3.0.3", "type: number", "type: number, exclusiveMinimum: true", "type: number", false},
		{"3.1.0", "type: array", "type: array, maxItems: 2", "const: [a,b]", false},
		{"3.1.0", "type: object", "type: object, maxProperties: 2", "const: {a: 1, b: 2}", false},
		{"3.1.0", "type: integer", "type: integer, maximum: 9", "enum: [1,4,'hi']", false},
		{"3.0.3", "type: number, maximum: 10, exclusiveMaximum: true", "type: number, maximum: 9, exclusiveMaximum: true", "type: number, maximum: 9", true},
		{"3.0.3", "type: number, maximum: 10, exclusiveMaximum: true", "type: number, maximum: 9, exclusiveMaximum: true", "type: number, maximum: 9, exclusiveMaximum: true", false},
		{"3.0.3", "type: number, minimum: 8, exclusiveMinimum: true", "type: number, minimum: 9, exclusiveMinimum: true", "type: number, minimum: 9", true},
		{"3.1.0", "type: integer", "type: integer, maximum: 9", "maximum: 9.5", false},
		{"3.1.0", "type: integer, maximum: 9", "type: integer, maximum: 8", "multipleOf: 5", false},
		{"3.1.0", "type: integer, maximum: 10", "type: integer, maximum: 9", "multipleOf: 5", true},
		{"3.1.0", "type: integer, minimum: -4", "type: integer, minimum: -2", "multipleOf: 2.5", false},
		{"3.1.0", "type: number, minimum: -4", "type: number, minimum: -2", "multipleOf: 2.5", true},
		{"3.1.0", "type: number, maximum: 1.29", "type: number, maximum: 1.20", "multipleOf: 0.1", false},
		{"3.1.0", "type: number, maximum: 1.29", "type: number, maximum: 1.19", "multipleOf: 0.1", true},
		{"3.1.0", "type: integer", "type: integer, maximum: 9", "exclusiveMaximum: 10", false},
		{"3.1.0", "type: integer", "type: integer, maximum: 9", "maximum: 10", true},
		{"3.1.0", "type: integer", "type: integer, minimum: -9", "exclusiveMinimum: -10", false},
		{"3.1.0", "type: integer", "type: integer, maximum: 9", "enum: [1,4,9]", false},
		{"3.1.0", "type: integer", "type: integer, maximum: 9", "enum: [1,4,10]", true},
		{"3.1.0", "type: string", "type: string, maxLength: 2", "enum: [aa,x]", false},
		{"3.1.0", "maximum: 9.999", "maximum: 9.05", "type: [integer,'null']", false},
	} {
		const ref = "{$ref: '#/components/schemas/Widget'}"
		for _, op := range []string{usageRequestOnly, usageResponseOnly} {
			build := func(body string) string {
				raw := usageSpec(strings.Replace(op, ref, "{allOf: ["+ref+", {"+tc.sibling+"}]}", 1), "    Widget: {"+body+"}")
				return strings.Replace(raw, "3.1.0", tc.version, 1)
			}
			a, b := build(tc.left), build(tc.right)
			if op == usageResponseOnly {
				a, b = b, a
			}
			c := compareUsageDocuments(t, a, b)
			require.Equal(t, 1, c.TotalChanges(), tc)
			require.Equal(t, tc.breaking, c.GetAllChanges()[0].Breaking, tc)
		}
	}
}

func TestPathParameterInheritance(t *testing.T) {
	const api = `openapi: 3.2.0
info: {title: Ledger, version: '1'}
x-parameters: {name: &amount other, same: &alias amount, location: &where query}
paths:
  /ledger:
    parameters:
      - {in: query, name: amount, schema: {type: integer, maximum: 10}}
    post:
      parameters: [%s]
      responses: {'204': {description: OK}}
%s
components:
  parameters:
    Amount: {name: amount, in: query, schema: {type: integer}}
`
	const override = "{in: query, name: amount, schema: {type: integer}}"
	const ref = "{$ref: '#/components/parameters/Amount'}"
	for _, tc := range []struct {
		name, param, additional string
		inherits                bool
	}{
		{"all", override, "", false},
		{"alias same name", "{in: *where, name: *alias, schema: {type: integer}}", "", false},
		{"alias other name", "{in: query, name: *amount, schema: {type: integer}}", "", true},
		{"ref", ref, "    get: {parameters: [" + override + "], responses: {'200': {description: OK}}}", false},
		{"header", "{in: header, name: amount, schema: {type: integer}}", "", true},
		{"other", "{in: query, name: currency, schema: {type: string}}", "", true},
		{"inherited", ref, "    get: {responses: {'200': {description: OK}}}", true},
		{"query", ref, "    query: {responses: {'200': {description: OK}}}", true},
		{"extra", ref, "    additionalOperations: {LOCK: {responses: {'200': {description: OK}}}}", true},
		{"extra overridden", ref, "    additionalOperations: {LOCK: {parameters: [" + ref + "], responses: {'200': {description: OK}}}}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := fmt.Sprintf(api, tc.param, tc.additional)
			after := strings.Replace(before, "maximum: 10", "maximum: 9", 1)
			c := compareUsageDocuments(t, before, after)
			require.NotNil(t, c)
			require.Equal(t, 1, c.TotalChanges())
			ch := c.GetAllChanges()[0]
			require.Equal(t, tc.inherits, ch.Breaking)
			require.Len(t, ch.GetUses(), 1)
			u := ch.GetUses()[0]
			require.Equal(t, tc.inherits, u.Breaking)
			require.Equal(t, "/paths/~1ledger/parameters/query=amount/schema", u.Identity)
			want := equivalent
			if tc.inherits {
				want = narrower
			}
			require.Equal(t, want, u.Effect)
		})
	}
}

func BenchmarkSingleEnumEditInWideUnion(b *testing.B) {
	for _, count := range []int{128, 256, 512} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			var values, others strings.Builder
			for i := 0; i < count; i++ {
				fmt.Fprintf(&values, "%d,", i)
				fmt.Fprintf(&others, ", {const: %d}", count+i)
			}
			parse := func(extra string) *v3.Document {
				src := usageSpec(usageRequestOnly, "    Widget: {oneOf: [{enum: ["+values.String()+extra+"]}"+others.String()+"]}")
				info, err := datamodel.ExtractSpecInfo([]byte(src))
				require.NoError(b, err)
				doc, err := v3.CreateDocumentFromConfig(info, datamodel.NewDocumentConfiguration())
				require.NoError(b, err)
				return doc
			}
			left, right := parse(""), parse(fmt.Sprint(count))
			b.ReportAllocs()
			for b.Loop() {
				changes := CompareDocuments(left, right)
				if changes == nil || changes.TotalChanges() != 1 || changes.TotalBreakingChanges() != 1 {
					b.Fatal("adding a second match must reject one request value")
				}
			}
		})
	}
}

func TestMergeSelectedDefaultRules(t *testing.T) {
	var defaults BreakingRulesConfig
	defaults.Merge(GenerateDefaultBreakingRules())
	defaults.Schema = nil
	var selected BreakingRulesConfig
	selected.Merge(&defaults)
	require.Nil(t, selected.Schema)
	require.NotNil(t, selected.Encoding)
}

func TestUnknownEnumMemberCannotProveEquivalence(t *testing.T) {
	for _, tc := range []struct{ before, after string }{
		{"type: number, enum: [1e10000, 1]", "type: number, enum: [1e10000, 1], maximum: 10"},
		{"type: number, enum: [.inf]", "type: string, enum: [.inf]"},
	} {
		build := func(body string) string { return usageSpec(usageRequestOnly, "    Widget: {"+body+"}") }
		ch := compareUsageDocuments(t, build(tc.before), build(tc.after)).GetAllChanges()[0]
		require.NotEqual(t, equivalent, ch.GetUses()[0].Effect)
		require.True(t, ch.Breaking)
	}
}

func TestMergedMediaReferencesKeepBothFlows(t *testing.T) {
	const media = `      requestBody:
        <<: &media
          content: {application/json: {schema: {$ref: '#/components/schemas/Widget'}}}
      responses: {'204': {description: ok}}
  /lookup:
    get:
      responses:
        '200':
          description: ok
          <<: *media`
	before := usageSpec(media, "    Widget: {type: string, enum: [gold]}")
	changes := compareUsageDocuments(t, before, strings.Replace(before, "[gold]", "[gold, silver]", 1))
	require.Equal(t, 1, changes.TotalBreakingChanges())
	uses := changes.GetAllChanges()[0].GetUses()
	require.Len(t, uses, 2)
	require.Contains(t, uses[0].At, "/~1lookup/get/responses/200/")
	require.Equal(t, FlowOutput, uses[0].Flow)
	require.True(t, uses[0].Breaking)
	require.Contains(t, uses[1].At, "/~1widgets/post/requestBody/")
	require.Equal(t, FlowInput, uses[1].Flow)
	require.False(t, uses[1].Breaking)
}

func TestMergedSchemaRetainsUnsafeScope(t *testing.T) {
	for _, assertion := range []string{"discriminator: {propertyName: kind}", "unevaluatedProperties: false", "$dynamicRef: '#fallback'"} {
		before := usageSpec(usageResponseOnly, "    Derived: &base {"+assertion+"}\n    Widget:\n      <<: *base\n      minProperties: 1")
		ch := compareUsageDocuments(t, before, strings.Replace(before, "minProperties: 1", "minProperties: 2", 1)).GetAllChanges()[0]
		require.Equal(t, unknownEffect, ch.GetUses()[0].Effect, assertion)
	}
}

func TestUnchangedSiblingPreservesFiniteDomain(t *testing.T) {
	for _, sibling := range []string{"format: int32", "readOnly: false", "multipleOf: 1", "pattern: p"} {
		before := usageSpec(usageRequestOnly, "    Widget: {type: number, enum: [1,2], "+sibling+"}")
		ch := compareUsageDocuments(t, before, strings.Replace(before, "type: number", "type: integer", 1)).GetAllChanges()[0]
		require.Equal(t, equivalent, ch.GetUses()[0].Effect, sibling)
		require.False(t, ch.Breaking)
	}
}

func TestRequiredSharedHiddenFields(t *testing.T) {
	for _, tc := range []struct{ flag, input, output string }{
		{"readOnly", equivalent, narrower}, {"writeOnly", wider, equivalent},
	} {
		left := usageSpec(usageShared, "    Widget: {type: object, properties: {id: {type: integer, "+tc.flag+": true}}}")
		right := strings.Replace(left, "properties:", "required: [id], properties:", 1)
		if tc.flag == "writeOnly" {
			left, right = right, left
		}
		for _, omit := range []bool{true, false} {
			doc := CompareDocumentsWithOptions(buildUsageDocument(t, left), buildUsageDocument(t, right), ComparisonOptions{OmitUses: omit})
			require.Zero(t, doc.TotalBreakingChanges(), tc.flag)
			ch := doc.GetAllChanges()[0]
			require.False(t, ch.Breaking)
			if !omit {
				uses := ch.GetUses()
				require.Len(t, uses, 2)
				require.Equal(t, tc.input, uses[0].Effect)
				require.Equal(t, tc.output, uses[1].Effect)
				require.False(t, uses[0].Breaking || uses[1].Breaking)
			}
			require.Equal(t, 1, compareUsageDocuments(t, right, left).TotalBreakingChanges())
		}
	}
}

func TestWholeEnumAgainstFiniteUse(t *testing.T) {
	const ref = "{$ref: '#/components/schemas/Widget'}"
	for _, tc := range []struct {
		typ, values, sibling string
		unchanged            bool
	}{
		{"string", "a,b,c", "enum: [a,b]", true},
		{"string", "a,b,c", "enum: [a,d]", false},
		{"string", "a,b", "enum: [a,b,3]", true},
		{"string", "a,b", "const: a", true},
		{"boolean", "true,false", "", true},
		{"boolean", "true", "", false},
		{"boolean", "'true',false", "", false},
		{"[boolean, 'null']", "true,false", "", false},
		{"[boolean, 'null']", "true,false,null", "", true},
		{"'null'", "null", "", true},
		{"string", "a,b", "", false},
	} {
		op := usageShared
		if tc.sibling != "" {
			op = strings.ReplaceAll(op, ref, "{allOf: ["+ref+", {"+tc.sibling+"}]}")
		}
		left := usageSpec(op, "    Widget: {type: "+tc.typ+"}")
		right := usageSpec(op, "    Widget: {type: "+tc.typ+", enum: ["+tc.values+"]}")
		for _, effect := range []string{narrower, wider} {
			changes := compareUsageDocuments(t, left, right).GetAllChanges()
			require.Len(t, changes, strings.Count(tc.values, ",")+1)
			for _, ch := range changes {
				require.Equal(t, !tc.unchanged, ch.Breaking, tc)
				require.Len(t, ch.GetUses(), 2)
				for _, use := range ch.GetUses() {
					want := effect
					if tc.unchanged {
						want = equivalent
					}
					require.Equal(t, want, use.Effect, tc)
				}
			}
			left, right = right, left
		}
	}
}
