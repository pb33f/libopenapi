// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel"
	highv3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

func TestRequiredOneOfBranches(t *testing.T) {
	const widget = "{$ref: '#/components/schemas/Widget'}"
	const extra = `
    List: {type: array, items: {$ref: '#/components/schemas/Widget'}}
    Page: {type: object, properties: {item: {$ref: '#/components/schemas/Widget'}}}
    Alias1: {$ref: '#/components/schemas/Alias2'}
    Alias2: {$ref: '#/components/schemas/Alias3'}
    Alias3: {$ref: '#/components/schemas/Alias4'}
    Alias4: {$ref: '#/components/schemas/Alias5'}
    Alias5: {$ref: '#/components/schemas/Alias6'}
    Alias6: {$ref: '#/components/schemas/Alias7'}
    Alias7: {$ref: '#/components/schemas/Alias8'}
    Alias8: {type: string}
    StringOrObject: {type: [string, object]}
    Narrowed: {$ref: '#/components/schemas/StringOrObject', type: string}
    Mismatched: {$ref: '#/components/schemas/Alias8', type: object}
    Untyped: {minLength: 1}
    Anything: {}
    Everything: true
    Nothing: false
    Named: {type: &object string}
    AliasedType: {type: [*object]}`
	for _, tc := range []struct {
		name, schema string
		breaking     bool
	}{
		{"single branch", "oneOf: [" + widget + "]", false},
		{"array or object", "oneOf: [{type: array, items: " + widget + "}, {type: object, properties: {widgets: {type: array, items: " + widget + "}}}]", false},
		{"branches by reference", "oneOf: [{$ref: '#/components/schemas/List'}, {$ref: '#/components/schemas/Page'}]", false},
		{"boolean or object", "oneOf: [{type: boolean}, " + widget + "]", false},
		{"null or object", "oneOf: [{type: 'null'}, " + widget + "]", false},
		{"list of types", "oneOf: [{type: [string, number]}, {type: [array, 'null'], items: " + widget + "}]", false},
		{"two objects", "oneOf: [" + widget + ", {type: object, required: [other], properties: {other: {type: string}}}]", true},
		{"two arrays", "oneOf: [{type: array, items: " + widget + "}, {type: array, items: {type: string}}]", true},
		{"integer and number", "oneOf: [{type: integer}, {type: number}, " + widget + "]", true},
		{"branch without a type", "oneOf: [" + widget + ", {properties: {other: {type: string}}}]", true},
		{"boolean branch", "oneOf: [" + widget + ", true]", true},
		{"type that is not a JSON type", "oneOf: [" + widget + ", {type: Object}]", true},
		{"integer and number in one branch", "oneOf: [{type: [integer, number]}, " + widget + "]", false},
		// The type next to the reference and the type behind it have nothing in common, which is more likely a mistake
		// than a schema that accepts nothing.
		{"reference next to a type", "oneOf: [" + widget + ", {$ref: '#/components/schemas/Page', type: string}]", true},
		// In OpenAPI 3.1 the siblings of $ref apply as well, so a type next to a reference narrows it.
		{"reference next to a narrower type", "oneOf: [{type: object, properties: {item: " + widget + "}}, {$ref: '#/components/schemas/StringOrObject', type: string}]", false},
		{"reference narrowed to the type of another branch", "oneOf: [{type: object, properties: {item: " + widget + "}}, {$ref: '#/components/schemas/StringOrObject', type: object}]", true},
		{"reference without a type next to a type", "oneOf: [{type: object, properties: {item: " + widget + "}}, {$ref: '#/components/schemas/Untyped', type: string}]", false},
		// The schema model reads a schema it reaches through a $ref as the target of its own $ref, without the type next
		// to it, so only the type next to the $ref of the branch itself counts.
		{"type next to a reference along the chain", "oneOf: [{type: object, properties: {item: " + widget + "}}, {$ref: '#/components/schemas/Narrowed'}]", true},
		{"type next to a reference along the chain that has nothing in common with it", "oneOf: [{type: object, properties: {item: " + widget + "}}, {$ref: '#/components/schemas/Mismatched'}]", false},
		{"reference next to a type that is not a JSON type", "oneOf: [{type: object, properties: {item: " + widget + "}}, {$ref: '#/components/schemas/Alias8', type: Object}]", true},
		// The boolean schema true accepts every instance like {}, so the type next to either reference is what counts.
		{"reference to an empty schema next to a type", "oneOf: [{type: object, properties: {item: " + widget + "}}, {$ref: '#/components/schemas/Anything', type: string}]", false},
		{"reference to true next to a type", "oneOf: [{type: object, properties: {item: " + widget + "}}, {$ref: '#/components/schemas/Everything', type: string}]", false},
		// The boolean schema false accepts nothing, which is more likely a mistake than a branch that no instance matches.
		{"reference to false next to a type", "oneOf: [{type: object, properties: {item: " + widget + "}}, {$ref: '#/components/schemas/Nothing', type: string}]", true},
		// An alias in a list of types reads the value it points to, not the name of its anchor.
		{"alias in a list of types", "oneOf: [" + widget + ", {$ref: '#/components/schemas/AliasedType'}]", false},
		// An unquoted null is not a type name: the schema model leaves the type unset, so the branch accepts anything.
		{"type that is a YAML null", "oneOf: [" + widget + ", {type: null}]", true},
		// In OpenAPI 3.1 nullable has no effect, so the object branch does not accept null.
		{"nullable in OpenAPI 3.1", "oneOf: [{type: object, nullable: true, properties: {item: " + widget + "}}, {type: 'null'}]", false},
		// The length of a chain of references does not change the types its end accepts.
		{"chain of eight references", "oneOf: [{type: object, properties: {item: " + widget + "}}, {$ref: '#/components/schemas/Alias1'}]", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			op := strings.Replace(usageResponseOnly, widget, "{"+tc.schema+"}", 1)
			schemas := func(required string) string {
				return usageWidget(required) + extra
			}
			requireEntryBreaking(t, usageSpec(op, schemas("name")), usageSpec(op, schemas("name, id")), tc.breaking)
		})
	}
}

func TestRequiredOneOfBranchThatIsAnAlias(t *testing.T) {
	// The schema model does not apply TransformSiblingRefs to an alias in a list, so it reads an aliased branch as the
	// target of its $ref, without the type next to it. The branch then accepts objects, like the other one.
	const widget = "{$ref: '#/components/schemas/Widget'}"
	op := strings.Replace(usageResponseOnly, widget, "{oneOf: [{type: object, properties: {item: "+widget+"}}, *narrowed]}", 1)
	build := func(required string) string {
		spec := usageSpec(op, usageWidget(required)+"\n    StringOrObject: {type: [string, object]}")
		return strings.Replace(spec, "\npaths:", "\nx-narrowed: &narrowed {$ref: '#/components/schemas/StringOrObject', type: string}\npaths:", 1)
	}
	requireEntryBreaking(t, build("name"), build("name, id"), true)
}

// Rendering a document and reading it back must not change whether the branches are exclusive.
func TestRequiredOneOfBranchesAfterRendering(t *testing.T) {
	const widget = "{$ref: '#/components/schemas/Widget'}"
	for _, tc := range []struct{ name, schema, extra string }{
		{"alias in a list of types", "oneOf: [" + widget + ", {$ref: '#/components/schemas/Other'}]", "\n    x-type: &object string\n    Other: {type: [*object]}"},
		{"reference to true next to a type", "oneOf: [{type: object, properties: {item: " + widget + "}}, {$ref: '#/components/schemas/Other', type: string}]", "\n    Other: true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			op := strings.Replace(usageResponseOnly, widget, "{"+tc.schema+"}", 1)
			left, right := usageSpec(op, usageWidget("name")+tc.extra), usageSpec(op, usageWidget("name, id")+tc.extra)
			requireEntryBreaking(t, left, right, false)
			render := func(spec string) string {
				rendered, err := highv3.NewDocument(buildUsageDocument(t, spec)).Render()
				require.NoError(t, err)
				return string(rendered)
			}
			requireEntryBreaking(t, render(left), render(right), false)
		})
	}
}

// The schema model finds a keyword by the text of its key, so an alias used as a key is not the keyword it points to.
// The branches are then not exclusive, before and after rendering and reading the document back.
func TestRequiredOneOfBranchWithAnAliasAsKeyword(t *testing.T) {
	const widget = "{$ref: '#/components/schemas/Widget'}"
	for _, tc := range []struct{ name, branch, extra string }{
		{"type", "{$ref: '#/components/schemas/Other'}", "\n    Other: {*kind: string}"},
		{"reference", "{*ref: '#/components/schemas/Text'}", "\n    Text: {type: string}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			op := strings.Replace(usageResponseOnly, widget, "{oneOf: [{type: array, items: "+widget+"}, "+tc.branch+"]}", 1)
			build := func(required string) string {
				spec := usageSpec(op, usageWidget(required)+tc.extra)
				return strings.Replace(spec, "\npaths:", "\nx-label: &kind type\nx-ref: &ref $ref\npaths:", 1)
			}
			requireEntryBreaking(t, build("name"), build("name, id"), true)
			render := func(spec string) string {
				rendered, err := highv3.NewDocument(buildUsageDocument(t, spec)).Render()
				require.NoError(t, err)
				return string(rendered)
			}
			requireEntryBreaking(t, render(build("name")), render(build("name, id")), true)
		})
	}
}

func TestRequiredOneOfBranchesKeepTheirDirection(t *testing.T) {
	const widget = "{$ref: '#/components/schemas/Widget'}"
	union := "oneOf: [{type: array, items: " + widget + "}, {type: object, properties: {widgets: {type: array, items: " + widget + "}}}]"
	// The same union in a request makes the schema shared with the response, so it must stay breaking.
	op := strings.Replace(usageShared, widget, "{"+union+"}", 1)
	requireEntryBreaking(t, usageSpec(op, usageWidget("name")), usageSpec(op, usageWidget("name, id")), true)
	// A removed requirement is only safe for a request, so a union used by a response alone must stay breaking.
	op = strings.Replace(usageResponseOnly, widget, "{"+union+"}", 1)
	requireEntryBreaking(t, usageSpec(op, usageWidget("name, id")), usageSpec(op, usageWidget("name")), true)
}

func TestRequiredOneOfBranchesOpenAPI30(t *testing.T) {
	const widget = "{$ref: '#/components/schemas/Widget'}"
	const other = "\n    Other: {type: object, properties: {other: {type: string}}}\n    Untyped: {minLength: 1}"
	for _, tc := range []struct {
		name, schema string
		breaking     bool
	}{
		// OpenAPI 3.0 ignores the siblings of $ref, so the second branch is an object like Widget.
		{"reference next to a type", "oneOf: [" + widget + ", {$ref: '#/components/schemas/Other', type: string}]", true},
		{"reference without a type next to a type", "oneOf: [{type: object, properties: {item: " + widget + "}}, {$ref: '#/components/schemas/Untyped', type: string}]", true},
		{"nullable object or string", "oneOf: [{type: object, nullable: true, properties: {item: " + widget + "}}, {type: string}]", false},
		{"nullable branches", "oneOf: [{type: object, nullable: true, properties: {item: " + widget + "}}, {type: string, nullable: true}]", true},
		// YAML resolves True and TRUE to the same boolean as true, and the schema model reads them as nullable.
		{"nullable branches spelled True", "oneOf: [{type: object, nullable: true, properties: {item: " + widget + "}}, {type: string, nullable: True}]", true},
		{"nullable branches spelled TRUE", "oneOf: [{type: object, nullable: true, properties: {item: " + widget + "}}, {type: string, nullable: TRUE}]", true},
		// A quoted 'true' is a string, which the schema model does not read as nullable.
		{"nullable that is a string", "oneOf: [{type: object, nullable: true, properties: {item: " + widget + "}}, {type: string, nullable: 'true'}]", false},
		// An empty list of types cannot be compared, and nullable does not change that.
		{"nullable empty list of types", "oneOf: [" + widget + ", {type: [], nullable: true}]", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			op := strings.Replace(usageResponseOnly, widget, "{"+tc.schema+"}", 1)
			build := func(required string) string {
				return strings.Replace(usageSpec(op, usageWidget(required)+other), "openapi: 3.1.0", "openapi: 3.0.3", 1)
			}
			requireEntryBreaking(t, build("name"), build("name, id"), tc.breaking)
		})
	}
}

// Without TransformSiblingRefs the schema model reads only the reference, so a type next to it narrows nothing.
func TestRequiredOneOfBranchesWithoutSiblingTransform(t *testing.T) {
	const widget = "{$ref: '#/components/schemas/Widget'}"
	union := "oneOf: [{type: object, properties: {item: " + widget + "}}, {$ref: '#/components/schemas/StringOrObject', type: string}]"
	op := strings.Replace(usageResponseOnly, widget, "{"+union+"}", 1)
	build := func(required string) *v3.Document {
		info, err := datamodel.ExtractSpecInfo([]byte(usageSpec(op, usageWidget(required)+"\n    StringOrObject: {type: [string, object]}")))
		require.NoError(t, err)
		config := datamodel.NewDocumentConfiguration()
		config.TransformSiblingRefs = false
		doc, err := v3.CreateDocumentFromConfig(info, config)
		require.NoError(t, err)
		return doc
	}
	changes := CompareDocuments(build("name"), build("name, id"))
	require.NotNil(t, changes)
	for _, ch := range changes.GetAllChanges() {
		if ch.Property == v3.RequiredLabel {
			assert.True(t, ch.Breaking)
			return
		}
	}
	t.Fatal("missing required change")
}

func TestRequiredOneOfBranchesInKeywordsTheModelDrops(t *testing.T) {
	// The union only reaches Widget through the keywords next to a $ref. The schema model reads them only with
	// TransformSiblingRefs, and only where the schema is written: when it reaches a schema through a $ref, or an alias
	// in a list, it follows the $ref of that schema and drops the rest. There the branches stay shared, as before.
	const widget = "{$ref: '#/components/schemas/Widget'}"
	const union = "oneOf: [{type: object, properties: {item: " + widget + "}}, {type: string}]"
	const other = "\n    Other: {type: object}"
	holder := strings.Replace(usageResponseOnly, "Widget", "Holder", 1)
	for _, tc := range []struct {
		name, operation, schemas string
		// breaking is the result with the transform on and then off.
		breaking [2]bool
	}{
		{"oneOf written next to a reference",
			strings.Replace(usageResponseOnly, widget, "{$ref: '#/components/schemas/Other', "+union+"}", 1),
			other, [2]bool{false, true}},
		{"oneOf next to a reference, reached through a reference", holder,
			other + "\n    Holder: {$ref: '#/components/schemas/Other', " + union + "}", [2]bool{true, true}},
		{"oneOf in the properties next to a reference, reached through a reference", holder,
			other + "\n    Holder: {$ref: '#/components/schemas/Other', properties: {p: {" + union + "}}}", [2]bool{true, true}},
		{"oneOf next to a reference in an alias",
			"      x-holder: &holder {$ref: '#/components/schemas/Other', " + union + "}\n" +
				strings.Replace(usageResponseOnly, widget, "{anyOf: [*holder]}", 1),
			other, [2]bool{true, true}},
		// The keywords the model drops inside an exclusive branch are shared as well.
		{"keywords next to a reference in an exclusive branch, reached through a reference",
			strings.Replace(usageResponseOnly, widget, "{oneOf: [{type: object, properties: {item: {$ref: '#/components/schemas/Holder'}}}, {type: string}]}", 1),
			other + "\n    Holder: {$ref: '#/components/schemas/Other', properties: {w: " + widget + "}}", [2]bool{true, true}},
		{"keywords next to a reference written in an exclusive branch",
			strings.Replace(usageResponseOnly, widget, "{oneOf: [{$ref: '#/components/schemas/Other', type: object, properties: {item: "+widget+"}}, {type: string}]}", 1),
			other, [2]bool{false, true}},
	} {
		for i, transform := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, TransformSiblingRefs %v", tc.name, transform), func(t *testing.T) {
				build := func(required string) *v3.Document {
					info, err := datamodel.ExtractSpecInfo([]byte(usageSpec(tc.operation, usageWidget(required)+tc.schemas)))
					require.NoError(t, err)
					config := datamodel.NewDocumentConfiguration()
					config.TransformSiblingRefs = transform
					doc, err := v3.CreateDocumentFromConfig(info, config)
					require.NoError(t, err)
					return doc
				}
				changes := CompareDocuments(build("name"), build("name, id"))
				require.NotNil(t, changes)
				for _, ch := range changes.GetAllChanges() {
					if ch.Property == v3.RequiredLabel {
						assert.Equal(t, tc.breaking[i], ch.Breaking)
						return
					}
				}
				t.Fatal("missing required change")
			})
		}
	}
}

func TestRequiredOneOfBranchesElsewhereWithKeywordsTheModelDrops(t *testing.T) {
	// Widget is only reached through the properties next to the $ref of Holder, which the model drops. One response
	// refers to Holder directly and another through an exclusive union, in either order. Before this PR every oneOf was
	// shared, so following keywords the model drops did not matter there. Widget keeps the direction it had then, because
	// the union leads to the keywords the model drops.
	const union = "{oneOf: [{type: object, properties: {item: {$ref: '#/components/schemas/Holder'}}}, {type: string}]}"
	const others = `
  /others:
    get:
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema: %s`
	holder := strings.Replace(usageResponseOnly, "Widget", "Holder", 1)
	const dropped = "\n    Other: {type: object}\n    Holder: {$ref: '#/components/schemas/Other', properties: {w: {$ref: '#/components/schemas/Widget'}}}"
	for _, tc := range []struct {
		name, first, second, schemas string
		breaking                     bool
	}{
		{"reference before the union", holder, fmt.Sprintf(others, union), dropped, true},
		{"union before the reference", strings.Replace(holder, "{$ref: '#/components/schemas/Holder'}", union, 1), fmt.Sprintf(others, "{$ref: '#/components/schemas/Holder'}"), dropped, true},
		{"no keywords next to a reference", holder, fmt.Sprintf(others, union), "\n    Holder: {type: object, properties: {w: {$ref: '#/components/schemas/Widget'}}}", false},
	} {
		for _, transform := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, TransformSiblingRefs %v", tc.name, transform), func(t *testing.T) {
				build := func(required string) *v3.Document {
					spec := usageSpec(tc.first, usageWidget(required)+tc.schemas)
					spec = strings.Replace(spec, "\ncomponents:", tc.second+"\ncomponents:", 1)
					info, err := datamodel.ExtractSpecInfo([]byte(spec))
					require.NoError(t, err)
					config := datamodel.NewDocumentConfiguration()
					config.TransformSiblingRefs = transform
					doc, err := v3.CreateDocumentFromConfig(info, config)
					require.NoError(t, err)
					return doc
				}
				changes := CompareDocuments(build("name"), build("name, id"))
				require.NotNil(t, changes)
				for _, ch := range changes.GetAllChanges() {
					if ch.Property == v3.RequiredLabel {
						assert.Equal(t, tc.breaking, ch.Breaking)
						return
					}
				}
				t.Fatal("missing required change")
			})
		}
	}
}

func TestRequiredOneOfBranchesNextToTheReferenceOfAResponseOrPathItem(t *testing.T) {
	// The model reads a response or path item with a $ref as the one it refers to, and drops the rest. The union next
	// to that $ref is the only one that reaches Widget, so its branches stay shared, as before.
	const union = "{oneOf: [{type: object, properties: {item: {$ref: '#/components/schemas/Widget'}}}, {type: string}]}"
	const content = "content: {application/json: {schema: " + union + "}}"
	for _, tc := range []struct {
		name, path string
		breaking   bool
	}{
		{"response", "    get:\n      responses:\n        '200': {$ref: '#/components/responses/Empty', " + content + "}", true},
		{"path item", "    $ref: '#/components/pathItems/Empty'\n    get:\n      responses:\n        '200': {description: ok, " + content + "}", true},
		{"no reference", "    get:\n      responses:\n        '200': {description: ok, " + content + "}", false},
	} {
		for _, transform := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, TransformSiblingRefs %v", tc.name, transform), func(t *testing.T) {
				build := func(required string) *v3.Document {
					spec := "openapi: 3.1.0\ninfo: {title: Direction, version: 1.0.0}\npaths:\n  /widgets:\n" + tc.path +
						"\ncomponents:\n  responses:\n    Empty: {description: ok}\n  pathItems:\n    Empty: {}\n  schemas:\n" + usageWidget(required)
					info, err := datamodel.ExtractSpecInfo([]byte(spec))
					require.NoError(t, err)
					config := datamodel.NewDocumentConfiguration()
					config.TransformSiblingRefs = transform
					doc, err := v3.CreateDocumentFromConfig(info, config)
					require.NoError(t, err)
					return doc
				}
				changes := CompareDocuments(build("name"), build("name, id"))
				require.NotNil(t, changes)
				for _, ch := range changes.GetAllChanges() {
					if ch.Property == v3.RequiredLabel {
						assert.Equal(t, tc.breaking, ch.Breaking)
						return
					}
				}
				t.Fatal("missing required change")
			})
		}
	}
}

func TestRequiredOneOfBranchesInARequest(t *testing.T) {
	const widget = "{$ref: '#/components/schemas/Widget'}"
	for _, tc := range []struct {
		name, schema string
		breaking     bool
	}{
		// A request may now leave out the property, and no instance can match the other branch as well.
		{"branches that accept different types", "oneOf: [" + widget + ", {type: array}]", false},
		{"two objects", "oneOf: [" + widget + ", {type: object, required: [other], properties: {other: {type: string}}}]", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			op := strings.Replace(usageRequestOnly, widget, "{"+tc.schema+"}", 1)
			requireEntryBreaking(t, usageSpec(op, usageWidget("name, id")), usageSpec(op, usageWidget("name")), tc.breaking)
		})
	}
}

func TestSchemaUsageOneOfBranchesWithAReferenceThatIsAnAlias(t *testing.T) {
	// The model does not resolve a $ref whose value is an alias, so it cannot tell what such a branch accepts, and
	// the walk following such a $ref elsewhere reaches what the model does not. Both keep the union shared, as before.
	const widget = "{$ref: '#/components/schemas/Widget'}"
	const others = "\n  /others: {get: {responses: {'200': {description: ok, content: {application/json: {schema: {$ref: *other}}}}}}}"
	for _, tc := range []struct {
		name, schema, paths string
		direction           schemaDirection
	}{
		{"branch that is such a reference", "{oneOf: [" + widget + ", {$ref: *text}]}", "", sharedSchema},
		{"such a reference elsewhere", "{oneOf: [" + widget + ", {type: string}]}", others, sharedSchema},
		{"no such reference", "{oneOf: [" + widget + ", {type: string}]}", "", responseSchema},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root yaml.Node
			require.NoError(t, yaml.Unmarshal([]byte(`openapi: 3.1.0
x-refs: {text: &text '#/components/schemas/Text', other: &other '#/components/schemas/Other'}
paths:
  /widgets: {get: {responses: {'200': {description: ok, content: {application/json: {schema: `+tc.schema+`}}}}}}`+tc.paths+`
components:
  schemas:
    Widget: {type: object}
    Text: {type: string}
    Other: {type: object}`), &root))
			idx := index.NewSpecIndexWithConfig(&root, index.CreateClosedAPIIndexConfig())
			usage := buildSchemaUsage(idx)
			require.NotNil(t, usage)
			widget := idx.FindComponentInRoot(context.Background(), "#/components/schemas/Widget")
			require.NotNil(t, widget)
			assert.Equal(t, tc.direction, usage[widget.Node])
		})
	}
}

// widgetUsage returns the direction of Widget in a document whose only response schema is the given YAML. The second
// result is false when the usage of the document is unknown.
func widgetUsage(t *testing.T, schema string) (schemaDirection, bool) {
	t.Helper()
	spec := `openapi: 3.1.0
info: {title: Direction, version: 1.0.0}
paths:
  /widgets:
    get:
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema: ` + schema + `
components:
  schemas:
    Widget: {type: object}
    Loop: {$ref: '#/components/schemas/Loop'}
    LoopA: {$ref: '#/components/schemas/LoopB'}
    LoopB: {$ref: '#/components/schemas/LoopA'}
    Untyped: {minLength: 1}`
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(spec), &root))
	idx := index.NewSpecIndexWithConfig(&root, index.CreateClosedAPIIndexConfig())
	usage := buildSchemaUsage(idx)
	if usage == nil {
		return 0, false
	}
	widget := idx.FindComponentInRoot(context.Background(), "#/components/schemas/Widget")
	require.NotNil(t, widget)
	return usage[widget.Node], true
}

func TestSchemaUsageOneOfBranches(t *testing.T) {
	const widget = "{$ref: '#/components/schemas/Widget'}"
	for _, tc := range []struct {
		name, schema string
		direction    schemaDirection
		known        bool
	}{
		{"branches that accept different types", "{oneOf: [" + widget + ", {type: array}]}", responseSchema, true},
		{"oneOf that is not a list", "{oneOf: {first: " + widget + "}}", sharedSchema, true},
		{"type that is not a name", "{oneOf: [" + widget + ", {type: [string, {a: b}]}]}", sharedSchema, true},
		{"type that is not a name or a list", "{oneOf: [" + widget + ", {type: {a: b}}]}", sharedSchema, true},
		{"reference that cannot be resolved next to a type", "{oneOf: [" + widget + ", {$ref: '#/components/schemas/Missing', type: string}]}", 0, false},
		{"empty list of types", "{oneOf: [" + widget + ", {type: []}]}", sharedSchema, true},
		{"reference cycle", "{oneOf: [" + widget + ", {$ref: '#/components/schemas/Loop'}]}", sharedSchema, true},
		{"reference cycle through two schemas", "{oneOf: [" + widget + ", {$ref: '#/components/schemas/LoopA'}]}", sharedSchema, true},
		{"empty list of types that is nullable", "{oneOf: [" + widget + ", {type: [], nullable: true}]}", sharedSchema, true},
		// Without a known version, the siblings of $ref may be ignored, so only the reference counts.
		{"reference without a type next to a type in an unknown version", "{oneOf: [" + widget + ", {$ref: '#/components/schemas/Untyped', type: string}]}", sharedSchema, true},
		{"reference to nothing", "{oneOf: [" + widget + ", {$ref: '#/components/schemas/Missing'}]}", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			direction, known := widgetUsage(t, tc.schema)
			assert.Equal(t, tc.known, known)
			assert.Equal(t, tc.direction, direction)
		})
	}
}

func BenchmarkBuildSchemaUsageOneOfProperties(b *testing.B) {
	benchmarkOneOfUsage(b, false)
}

func BenchmarkIndexContractOneOfProperties(b *testing.B) {
	benchmarkOneOfUsage(b, true)
}

func benchmarkOneOfUsage(b *testing.B, indexUses bool) {
	var properties strings.Builder
	for i := 0; i < 128; i++ {
		fmt.Fprintf(&properties, "\n        p%d: {oneOf: [{$ref: '#/components/schemas/Text'}, {$ref: '#/components/schemas/Count'}]}", i)
	}
	spec := usageSpec(strings.Replace(usageResponseOnly, "Widget", "Page", 1),
		"    Page:\n      type: object\n      properties:"+properties.String()+"\n    Text: {type: string}\n    Count: {type: integer}")
	info, err := datamodel.ExtractSpecInfo([]byte(spec))
	require.NoError(b, err)
	doc, err := v3.CreateDocumentFromConfig(info, datamodel.NewDocumentConfiguration())
	require.NoError(b, err)
	idx := doc.Index
	require.NotNil(b, buildSchemaUsage(idx))
	b.ReportAllocs()
	b.ResetTimer()
	if indexUses {
		for i := 0; i < b.N; i++ {
			indexContract(idx)
		}
		return
	}
	for i := 0; i < b.N; i++ {
		buildSchemaUsage(idx)
	}
}

// A schema can be reached where the model reads the keywords next to its $ref and through a reference where it drops
// them. The result must not depend on which path comes first.
func TestRequiredOneOfBranchesReachedInPlaceAndThroughAReference(t *testing.T) {
	const union = "{oneOf: [{type: object, properties: {item: {$ref: '#/components/schemas/Widget'}}}, {type: string}]}"
	const inlinePath = `
  /inline:
    get:
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema: &inline {$ref: '#/components/schemas/Other', properties: {w: ` + union + `}}`
	for _, tc := range []struct{ name, pointer string }{
		{"reference", "{$ref: '#/paths/~1inline/get/responses/200/content/application~1json/schema'}"},
		{"alias", "*inline"},
	} {
		pointerPath := `
  /pointer:
    get:
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema: ` + tc.pointer
		for _, inlineFirst := range []bool{true, false} {
			// An alias comes after its anchor.
			if tc.pointer == "*inline" && !inlineFirst {
				continue
			}
			t.Run(fmt.Sprintf("%s, in place first %v", tc.name, inlineFirst), func(t *testing.T) {
				paths := pointerPath + inlinePath
				if inlineFirst {
					paths = inlinePath + pointerPath
				}
				build := func(required string) *v3.Document {
					spec := "openapi: 3.1.0\ninfo: {title: Direction, version: 1.0.0}\npaths:" + paths +
						"\ncomponents:\n  schemas:\n    Other: {type: object}\n" + usageWidget(required)
					info, err := datamodel.ExtractSpecInfo([]byte(spec))
					require.NoError(t, err)
					config := datamodel.NewDocumentConfiguration()
					config.TransformSiblingRefs = true
					doc, err := v3.CreateDocumentFromConfig(info, config)
					require.NoError(t, err)
					return doc
				}
				changes := CompareDocuments(build("name"), build("name, id"))
				require.NotNil(t, changes)
				for _, ch := range changes.GetAllChanges() {
					if ch.Property == v3.RequiredLabel {
						assert.True(t, ch.Breaking)
						return
					}
				}
				t.Fatal("missing required change")
			})
		}
	}
}

// Keywords the model drops only matter for the schemas they reach. A response that has some, and never reaches the
// schema that changes, must not share the unions elsewhere in the document.
func TestRequiredOneOfBranchesAwayFromKeywordsTheModelDrops(t *testing.T) {
	const union = "{oneOf: [{type: object, properties: {item: {$ref: '#/components/schemas/Widget'}}}, {type: string}]}"
	const notes = `
  /notes:
    get:
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema: %s`
	for _, tc := range []struct{ name, schema, extra string }{
		{"keywords next to a reference written in place", "{$ref: '#/components/schemas/Other', properties: {note: {type: string}}}", ""},
		{"keywords next to a reference reached through a reference", "{$ref: '#/components/schemas/Notes'}",
			"\n    Notes: {$ref: '#/components/schemas/Other', properties: {note: {type: string}}}"},
	} {
		for _, transform := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, TransformSiblingRefs %v", tc.name, transform), func(t *testing.T) {
				build := func(required string) *v3.Document {
					spec := usageSpec(strings.Replace(usageResponseOnly, "{$ref: '#/components/schemas/Widget'}", union, 1),
						usageWidget(required)+"\n    Other: {type: object}"+tc.extra)
					spec = strings.Replace(spec, "\ncomponents:", fmt.Sprintf(notes, tc.schema)+"\ncomponents:", 1)
					info, err := datamodel.ExtractSpecInfo([]byte(spec))
					require.NoError(t, err)
					config := datamodel.NewDocumentConfiguration()
					config.TransformSiblingRefs = transform
					doc, err := v3.CreateDocumentFromConfig(info, config)
					require.NoError(t, err)
					return doc
				}
				changes := CompareDocuments(build("name"), build("name, id"))
				require.NotNil(t, changes)
				for _, ch := range changes.GetAllChanges() {
					if ch.Property == v3.RequiredLabel {
						assert.False(t, ch.Breaking)
						return
					}
				}
				t.Fatal("missing required change")
			})
		}
	}
}

// The model fails to resolve a $ref whose value is an alias, and then leaves out parts of the operation that has it,
// such as its responses. A union there may never be read, so the unions stay shared, as before.
func TestRequiredOneOfBranchesNextToAReferenceThatIsAnAlias(t *testing.T) {
	const union = "{oneOf: [{type: object, properties: {item: {$ref: '#/components/schemas/Widget'}}}, {type: string}]}"
	for _, tc := range []struct {
		name, paths string
		breaking    bool
	}{
		{"same operation", `
  /w:
    post:
      requestBody: {content: {application/json: {schema: {$ref: *rv}}}}
      responses: {'200': {description: ok, content: {application/json: {schema: ` + union + `}}}}`, true},
		{"other path item", `
  /w:
    post:
      responses: {'200': {description: ok, content: {application/json: {schema: ` + union + `}}}}
  /other:
    post:
      requestBody: {content: {application/json: {schema: {$ref: *rv}}}}
      responses: {'204': {description: ok}}`, true},
		{"no such reference", `
  /w:
    post:
      responses: {'200': {description: ok, content: {application/json: {schema: ` + union + `}}}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			build := func(required string) string {
				return "openapi: 3.1.0\ninfo: {title: Direction, version: 1.0.0}\nx-rv: &rv '#/components/schemas/Other'\npaths:" + tc.paths +
					"\ncomponents:\n  schemas:\n    Other: {type: object}\n" + usageWidget(required)
			}
			// The model reports the reference it cannot resolve, and still returns the document.
			compile := func(spec string) *v3.Document {
				info, err := datamodel.ExtractSpecInfo([]byte(spec))
				require.NoError(t, err)
				doc, _ := v3.CreateDocumentFromConfig(info, datamodel.NewDocumentConfiguration())
				require.NotNil(t, doc)
				return doc
			}
			changes := CompareDocuments(compile(build("name")), compile(build("name, id")))
			require.NotNil(t, changes)
			for _, ch := range changes.GetAllChanges() {
				if ch.Property == v3.RequiredLabel {
					assert.Equal(t, tc.breaking, ch.Breaking)
					return
				}
			}
			t.Fatal("missing required change")
		})
	}
}
