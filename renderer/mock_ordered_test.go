// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package renderer

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/orderedmap"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

const orderedMockSchema = `type: object
required: [zulu, alpha]
properties:
  zulu:
    type: string
    example: z
  mike:
    type: object
    properties:
      second:
        type: integer
        example: 2
      first:
        type: integer
        example: 1
  alpha:
    type: string
    example: a
  list:
    type: array
    items:
      type: object
      properties:
        yellow:
          type: boolean
        because:
          type: string
          example: b`

func yamlNode(t *testing.T, source string) *yaml.Node {
	t.Helper()
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(source), &node))
	return &node
}

func TestMockGenerator_PropertiesKeepDeclaredOrder(t *testing.T) {
	schema := getSchema([]byte(orderedMockSchema))

	// every property, in the order the schema declares them, at every depth.
	mg := NewMockGenerator(JSON)
	mg.DisableRequiredCheck()
	mock, err := mg.GenerateMock(schema, "")
	require.NoError(t, err)
	assert.Equal(t, `{"zulu":"z","mike":{"second":2,"first":1},"alpha":"a","list":[{"yellow":true,"because":"b"}]}`, string(mock))

	mg.SetPretty()
	mock, err = mg.GenerateMock(schema, "")
	require.NoError(t, err)
	assert.Equal(t, "{\n  \"zulu\": \"z\",\n  \"mike\": {\n    \"second\": 2,\n    \"first\": 1\n  },\n  \"alpha\": \"a\",\n  \"list\": [\n    {\n      \"yellow\": true,\n      \"because\": \"b\"\n    }\n  ]\n}", string(mock))

	// required properties only: still the order they are declared in, not the order required lists them.
	mock, err = NewMockGenerator(JSON).GenerateMock(getSchema([]byte(`type: object
required: [alpha, missing, zulu]
properties:
  zulu:
    type: string
    example: z
  skipped:
    type: string
  alpha:
    type: string
    example: a`)), "")
	require.NoError(t, err)
	assert.Equal(t, `{"zulu":"z","alpha":"a","missing":{}}`, string(mock))

	// YAML keeps the same order.
	yg := NewMockGenerator(YAML)
	yg.DisableRequiredCheck()
	mock, err = yg.GenerateMock(schema, "")
	require.NoError(t, err)
	assert.Equal(t, "zulu: z\nmike:\n    second: 2\n    first: 1\nalpha: a\nlist:\n    - yellow: true\n      because: b\n", string(mock))
}

func TestMockGenerator_CompositionKeepsOrder(t *testing.T) {
	mg := NewMockGenerator(JSON)
	mg.DisableRequiredCheck()

	// own properties, then each allOf member's, then the chosen oneOf and anyOf; a name met twice keeps its
	// first place and takes the later value.
	mock, err := mg.GenerateMock(getSchema([]byte(`type: object
properties:
  own:
    type: string
    example: mine
  shared:
    type: string
    example: first
allOf:
  - type: object
    properties:
      zebra:
        type: string
        example: z
      shared:
        type: string
        example: second
  - type: object
    properties:
      apple:
        type: string
        example: a
oneOf:
  - type: object
    properties:
      one:
        type: string
        example: o
anyOf:
  - type: object
    properties:
      any:
        type: string
        example: y`)), "")
	require.NoError(t, err)
	assert.Equal(t, `{"own":"mine","shared":"second","zebra":"z","apple":"a","one":"o","any":"y"}`, string(mock))

	// a dependent schema adds to the object its property holds, after what is there.
	mock, err = mg.GenerateMock(getSchema([]byte(`type: object
properties:
  card:
    type: object
    properties:
      number:
        type: string
        example: "4111"
  name:
    type: string
    example: n
dependentSchemas:
  card:
    type: object
    properties:
      billing:
        type: string
        example: b
  name:
    type: object
    properties:
      ignored:
        type: string`)), "")
	require.NoError(t, err)
	assert.Equal(t, `{"card":{"number":"4111","billing":"b"},"name":"n"}`, string(mock))
}

func TestMockGenerator_WrittenExamplesKeepTheirOrder(t *testing.T) {
	written := `zebra: 1
apple:
  two: 2
  one: 1
mango:
  - y: 1
    x: 2`
	want := `{"zebra":1,"apple":{"two":2,"one":1},"mango":[{"y":1,"x":2}]}`

	// an example on the object that carries the schema.
	fake := createFakeMock(objectFakeMockSchema, nil, yamlNode(t, written))
	mock, err := NewMockGenerator(JSON).GenerateMock(fake, "")
	require.NoError(t, err)
	assert.Equal(t, want, string(mock))

	// a named example.
	fake = createFakeMock(objectFakeMockSchema, map[string]any{"one": yamlNode(t, written)}, nil)
	mock, err = NewMockGenerator(JSON).GenerateMock(fake, "one")
	require.NoError(t, err)
	assert.Equal(t, want, string(mock))

	// the schema's own example, and one of its examples.
	mock, err = NewMockGenerator(JSON).GenerateMock(getSchema([]byte("type: object\nexample:\n  zebra: 1\n  apple: 2")), "")
	require.NoError(t, err)
	assert.Equal(t, `{"zebra":1,"apple":2}`, string(mock))
	mock, err = NewMockGenerator(JSON).GenerateMock(getSchema([]byte("type: object\nexamples:\n  - zebra: 1\n    apple: 2")), "")
	require.NoError(t, err)
	assert.Equal(t, `{"zebra":1,"apple":2}`, string(mock))

	// an example written on a property, inside a mock made from the schema.
	mock, err = NewMockGenerator(JSON).GenerateMock(getSchema([]byte(`type: object
properties:
  outer:
    type: object
    example:
      zebra: 1
      apple: 2`)), "")
	require.NoError(t, err)
	assert.Equal(t, `{"outer":{"zebra":1,"apple":2}}`, string(mock))

	// YAML was already in written order, and stays so.
	fake = createFakeMock(objectFakeMockSchema, nil, yamlNode(t, "zebra: 1\napple: 2"))
	mock, err = NewMockGenerator(YAML).GenerateMock(fake, "")
	require.NoError(t, err)
	assert.Equal(t, "zebra: 1\napple: 2\n", string(mock))

	// XML reads plain maps and orders by the schema, as before.
	xg := NewMockGenerator(XML)
	xg.DisableRequiredCheck()
	mock, err = xg.GenerateMock(getSchema([]byte(orderedMockSchema)), "")
	require.NoError(t, err)
	assert.Contains(t, string(mock), "<zulu>z</zulu><mike><second>2</second><first>1</first></mike><alpha>a</alpha>")
}

func TestRenderSchema_StillReturnsPlainMaps(t *testing.T) {
	wr := createSchemaRenderer()
	wr.DisableRequiredCheck()
	rendered := wr.RenderSchema(getSchema([]byte(orderedMockSchema)))
	object, ok := rendered.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, map[string]any{"second": 2, "first": 1}, object["mike"])
	assert.Equal(t, []any{map[string]any{"yellow": true, "because": "b"}}, object["list"])

	checked, err := wr.RenderSchemaWithError(getSchema([]byte("const:\n  b: 1\n  a: [x]")))
	require.NoError(t, err)
	assert.IsType(t, map[string]any{}, checked)

	// the older entry point does too, for a constant object.
	structure := make(map[string]any)
	require.True(t, wr.DiveIntoSchema(getSchema([]byte("const:\n  b: 1\n  a: 2")), "root", structure, createVisitedMap(), 0))
	assert.IsType(t, map[string]any{}, structure["root"])
}

func TestMockGenerator_ConstObjectKeepsOrder(t *testing.T) {
	mock, err := NewMockGenerator(JSON).GenerateMock(getSchema([]byte("const:\n  zebra: 1\n  apple:\n    b: two\n    a: 1.50")), "")
	require.NoError(t, err)
	assert.Equal(t, `{"zebra":1,"apple":{"b":"two","a":1.50}}`, string(mock))
}

func TestMockGenerator_ReusedSchemaKeepsOrder(t *testing.T) {
	// a schema rendered twice comes from the cache the second time; the copy keeps its order.
	schema := componentSchemaForMockTest(t, "Pair", `openapi: 3.1.0
info:
  title: order
  version: "1"
paths: {}
components:
  schemas:
    Point:
      type: object
      properties:
        y:
          type: integer
          example: 2
        x:
          type: integer
          example: 1
    Pair:
      type: object
      properties:
        to:
          $ref: '#/components/schemas/Point'
        from:
          $ref: '#/components/schemas/Point'
`)
	mg := NewMockGenerator(JSON)
	mg.DisableRequiredCheck()
	mock, err := mg.GenerateMock(schema, "")
	require.NoError(t, err)
	assert.Equal(t, `{"to":{"y":2,"x":1},"from":{"y":2,"x":1}}`, string(mock))
}

func TestOrderedExampleValue(t *testing.T) {
	// what yaml alone can read is decoded by yaml, whole: an alias, a merge key, a name that is not a scalar.
	for name, source := range map[string]string{
		"alias":     "base: &b\n  z: 1\n  a: 2\ncopy: *b",
		"merge":     "base: &b\n  z: 1\nuse:\n  <<: *b\n  a: 2",
		"complex":   "? [a, b]\n: 1",
		"twoInADoc": "",
	} {
		t.Run(name, func(t *testing.T) {
			node := yamlNode(t, source)
			if name == "twoInADoc" {
				node = &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: "a"}, {Kind: yaml.ScalarNode, Value: "b"}}}
			}
			var want any
			_ = node.Decode(&want)
			assert.Equal(t, want, orderedExampleValue(node))
		})
	}

	// a name given twice, an odd mapping, a scalar yaml cannot decode and a kind yaml does not have.
	twice := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "a"}, {Kind: yaml.ScalarNode, Tag: "!!int", Value: "1"},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "a"}, {Kind: yaml.ScalarNode, Tag: "!!int", Value: "2"},
	}}
	_, ok := orderedNodeValue(twice, 0)
	assert.False(t, ok)
	_, ok = orderedNodeValue(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: "a"}}}, 0)
	assert.False(t, ok)
	_, ok = orderedNodeValue(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{nil, {Kind: yaml.ScalarNode, Value: "a"}}}, 0)
	assert.False(t, ok)
	_, ok = orderedNodeValue(&yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!int", Value: "nope"}}}, 0)
	assert.False(t, ok)
	_, ok = orderedNodeValue(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: "a"}, {Kind: 255}}}, 0)
	assert.False(t, ok)
	_, ok = orderedNodeValue(&yaml.Node{Kind: yaml.ScalarNode, Value: "deep"}, maxOrderedExampleDepth+1)
	assert.False(t, ok)
	assert.Nil(t, orderedExampleValue(nil))

	// a whole-number name is a name like any other, and keeps its place.
	object, isObject := orderedExampleValue(yamlNode(t, "ok: true\n200: fine\n10: ten")).(mockObject)
	require.True(t, isObject)
	var names []string
	for name := range object.KeysFromOldest() {
		names = append(names, name)
	}
	assert.Equal(t, []string{"ok", "200", "10"}, names)
}

func TestPlainMockValues(t *testing.T) {
	inner := newMockObject()
	inner.Set("b", 1)
	inner.Set("a", []any{map[string]any{"k": "v"}})
	outer := newMockObject()
	outer.Set("inner", inner)

	assert.Equal(t, map[string]any{"inner": map[string]any{"b": 1, "a": []any{map[string]any{"k": "v"}}}}, plainMockValue(outer))
	assert.Nil(t, plainMockValue(mockObject(nil)))
	assert.Equal(t, "scalar", plainMockValue("scalar"))

	assert.Equal(t, 2+2*4, estimatedMockValueBytes(inner))
	assert.Equal(t, 2+1*4, estimatedMockValueBytes(map[string]any{"k": 1}))
	assert.Equal(t, []string{"a", "b"}, sortedMockKeys(map[string]any{"b": 1, "a": 2}))
}

func TestMockRenderContext_MergeComposition(t *testing.T) {
	ctx := newMockRenderContext(emptyDictionarySchemaRenderer(1))
	into := newMockObject()
	into.Set("first", 1)

	// a plain map, as yaml decodes an example it alone can read, is merged with its names sorted.
	merged, ok := ctx.mergeComposition(into, map[string]any{"z": 1, "a": 2})
	assert.True(t, merged)
	assert.True(t, ok)
	var names []string
	for name := range into.KeysFromOldest() {
		names = append(names, name)
	}
	assert.Equal(t, []string{"first", "a", "z"}, names)

	// a value that is not an object is not merged.
	merged, ok = ctx.mergeComposition(into, "scalar")
	assert.False(t, merged)
	assert.True(t, ok)

	// a budget stops the merge, for either kind of object.
	ordered := orderedmap.New[string, any]()
	ordered.Set("more", 1)
	for _, value := range []any{ordered, map[string]any{"more": 1}} {
		ctx = newMockRenderContext(emptyDictionarySchemaRenderer(1))
		ctx.props = 1
		ctx.options.MaxMockProperties = 1
		merged, ok = ctx.mergeComposition(newMockObject(), value)
		assert.True(t, merged)
		assert.False(t, ok)
		assert.ErrorIs(t, ctx.err, ErrMockGenerationBudgetExceeded)
	}
}

func TestMockRenderContext_CompositionBudgets(t *testing.T) {
	// each kind of composition stops when a property takes the mock over its budget.
	for _, keyword := range []string{"allOf", "oneOf", "anyOf"} {
		t.Run(keyword, func(t *testing.T) {
			schema := getSchema([]byte(keyword + `:
  - type: object
    properties:
      a:
        type: string
        example: a
      b:
        type: string
        example: b`))
			mg := NewMockGenerator(JSON)
			mg.DisableRequiredCheck()
			mg.SetMockGenerationOptions(MockGenerationOptions{MaxMockProperties: 3})
			_, err := mg.GenerateMock(schema, "")
			assert.ErrorIs(t, err, ErrMockGenerationBudgetExceeded)
		})
	}
}

func TestMockGenerator_DependentSchemasMergeWithPlainExamples(t *testing.T) {
	mg := NewMockGenerator(JSON)
	mg.DisableRequiredCheck()

	// an example with an alias is decoded by yaml into a plain map; a dependent schema still adds to it.
	mock, err := mg.GenerateMock(getSchema([]byte(`type: object
properties:
  card:
    type: object
    example:
      base: &b
        z: 1
      copy: *b
dependentSchemas:
  card:
    type: object
    properties:
      billing:
        type: string
        example: b`)), "")
	require.NoError(t, err)
	assert.Equal(t, `{"card":{"base":{"z":1},"copy":{"z":1},"billing":"b"}}`, string(mock))

	// and a dependent schema whose own example is a plain map adds what it holds.
	mock, err = mg.GenerateMock(getSchema([]byte(`type: object
properties:
  card:
    type: object
    properties:
      number:
        type: string
        example: "4111"
dependentSchemas:
  card:
    type: object
    example:
      base: &b
        z: 1
      copy: *b`)), "")
	require.NoError(t, err)
	assert.Equal(t, `{"card":{"number":"4111","base":{"z":1},"copy":{"z":1}}}`, string(mock))
}

func TestMockYAMLNode(t *testing.T) {
	// every kind of value a mock holds, written exactly as the ordered map's own encoding writes it.
	inner := newMockObject()
	inner.Set("y", "2020-01-01")
	inner.Set("no", "no")
	inner.Set("", "")
	inner.Set("lines", "one\ntwo\n")
	inner.Set(" lead: #x", " lead: #x")
	object := newMockObject()
	object.Set("zulu", "123")
	object.Set("200", 200)
	object.Set("float", 1.0)
	object.Set("big", 1e21)
	object.Set("truth", true)
	object.Set("nothing", nil)
	object.Set("none", mockObject(nil))
	object.Set("empty", newMockObject())
	object.Set("emptyList", []any{})
	object.Set("list", []any{inner, []any{"a", 1}, []any{}, nil, newMockObject()})
	object.Set("plain", map[string]any{"z": 1, "a": []any{"x"}})
	object.Set("constString", mockConstString("1.50"))
	object.Set("constNumber", mockConstNumber("1.50"))
	object.Set("alpha", inner)

	node, ok := mockYAMLNode(object)
	require.True(t, ok)
	got, err := yaml.Marshal(node)
	require.NoError(t, err)
	want, err := yaml.Marshal(object)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
	assert.Equal(t, string(want), string(NewMockGenerator(YAML).renderMockYAML(object)))

	// a list of objects at the root.
	node, ok = mockYAMLNode([]any{inner, "text"})
	require.True(t, ok)
	got, err = yaml.Marshal(node)
	require.NoError(t, err)
	want, err = yaml.Marshal([]any{inner, "text"})
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))

	// an empty object.
	node, ok = mockYAMLNode(newMockObject())
	require.True(t, ok)
	got, err = yaml.Marshal(node)
	require.NoError(t, err)
	assert.Equal(t, "{}\n", string(got))

	// a value with no ordered object in it is left to yaml.
	for _, value := range []any{"text", 1, nil, []any{"a", "b"}, map[string]any{"a": 1}, mockObject(nil)} {
		_, ok = mockYAMLNode(value)
		assert.False(t, ok)
	}

	// so is one yaml cannot encode.
	broken := newMockObject()
	broken.Set("fn", func() {})
	_, ok = mockYAMLNode(broken)
	assert.False(t, ok)
	assert.Empty(t, NewMockGenerator(YAML).renderMockYAML(broken))
}

func TestMockGenerator_YAMLListOfObjectsKeepsOrder(t *testing.T) {
	yg := NewMockGenerator(YAML)
	yg.DisableRequiredCheck()
	mock, err := yg.GenerateMock(getSchema([]byte(`type: array
items:
  type: object
  properties:
    zebra:
      type: string
      example: z
    apple:
      type: object
      properties:
        two:
          type: integer
          example: 2
        one:
          type: string
          example: "1"`)), "")
	require.NoError(t, err)
	assert.Equal(t, "- zebra: z\n  apple:\n    two: 2\n    one: \"1\"\n", string(mock))
}

func TestMockJSONMatchesTheEncoderOfTheOrderedMap(t *testing.T) {
	object := func(pairs ...any) mockObject {
		built := newMockObject()
		for i := 0; i < len(pairs); i += 2 {
			built.Set(pairs[i].(string), pairs[i+1])
		}
		return built
	}
	for name, value := range map[string]any{
		"empty":       object(),
		"no object":   mockObject(nil),
		"no list":     []any(nil),
		"empty list":  object("list", []any{}, "none", nil),
		"nested":      object("b", object("z", 1, "a", []any{object("q", 1.5), "x", true}), "a", object()),
		"escaped":     object("<a & \"b\">\u2028\n", "<\u00e9\xff>", "", []any{"\\"}),
		"plain map":   map[string]any{"b": object("z", 1, "a", 2), "a": 1},
		"plain below": object("m", map[string]any{"b": object("z", 1, "a", 2)}, "s", []string{"x"}),
		"no JSON":     object("a", []any{math.NaN()}),
	} {
		t.Run(name, func(t *testing.T) {
			compact, _ := json.Marshal(value)
			assert.Equal(t, string(compact), string(mockJSON(value)))

			indented, _ := json.MarshalIndent(value, "", "  ")
			pretty := NewMockGenerator(JSON)
			pretty.SetPretty()
			assert.Equal(t, string(indented), string(pretty.renderMock(value)))
		})
	}
}
