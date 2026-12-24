// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package renderer

import (
	"encoding/json"
	"github.com/pb33f/go-yaml"
	"github.com/pb33f/testify/require"
	"testing"

	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/pb33f/testify/assert"
)

func TestMockValueRendererHandlesNilSchemas(t *testing.T) {
	t.Parallel()

	wr := CreateRendererUsingDefaultDictionary()

	assert.Nil(t, wr.renderMockStringValue(nil, rootType, DefaultMaxGeneratedStringBytes))
	assert.Nil(t, wr.renderMockNumberValue(nil))
}

func TestMockValueRendererCapsIPv4Strings(t *testing.T) {
	t.Parallel()

	wr := emptyDictionarySchemaRenderer(1)
	wr.SetMockGenerationOptions(MockGenerationOptions{MaxGeneratedStringBytes: 4})

	value := wr.renderMockStringValue(&highbase.Schema{
		Type:   []string{stringType},
		Format: ipv4Type,
	}, rootType, wr.effectiveMockGenerationOptions().MaxGeneratedStringBytes)

	rendered, ok := value.(string)
	assert.True(t, ok)
	assert.LessOrEqual(t, len(rendered), 4)
}

func TestMockGeneratorPreservesNullStringExamples(t *testing.T) {
	const fixture = `type: object
required: [expiresAt, revokedAt, lastUsed, literal, values]
properties:
  expiresAt:
    type: [string, 'null']
    format: date-time
    examples: [null]
  revokedAt:
    type: [string, 'null']
    format: date-time
    examples: [null]
  lastUsed:
    type: [string, 'null']
    format: date-time
    examples: [null]
  literal:
    type: [string, 'null']
    examples: ['<nil>']
  values:
    type: array
    items:
      type: [string, 'null']
      examples: [null, '<nil>', actual-string]
`
	for _, format := range []MockType{JSON, YAML} {
		t.Run(map[MockType]string{JSON: "JSON", YAML: "YAML"}[format], func(t *testing.T) {
			mockable := createFakeMockWithoutProxy(fixture, nil, nil)
			payload, err := NewMockGenerator(format).GenerateMock(mockable, "")
			require.NoError(t, err)
			var decoded map[string]any
			if format == JSON {
				require.NoError(t, json.Unmarshal(payload, &decoded))
			} else {
				require.NoError(t, yaml.Unmarshal(payload, &decoded))
			}
			for _, name := range []string{"expiresAt", "revokedAt", "lastUsed"} {
				require.Contains(t, decoded, name)
				assert.Nil(t, decoded[name], name)
			}
			assert.Equal(t, "<nil>", decoded["literal"])
			assert.Equal(t, []any{nil, "<nil>", "actual-string"}, decoded["values"])
		})
	}
}

func TestMockValueRendererRespectsNumberBounds(t *testing.T) {
	t.Parallel()

	f64 := func(v float64) *float64 { return &v }

	t.Run("float respects minimum and maximum", func(t *testing.T) {
		wr := CreateRendererUsingDefaultDictionary()
		schema := &highbase.Schema{
			Type:    []string{numberType},
			Format:  floatType,
			Minimum: f64(10.5),
			Maximum: f64(20.5),
		}
		for range 50 {
			val := wr.renderMockNumberValue(schema)
			f, ok := val.(float32)
			require.True(t, ok, "expected float32, got %T", val)
			assert.GreaterOrEqual(t, float64(f), 10.5)
			assert.LessOrEqual(t, float64(f), 20.5)
		}
	})

	t.Run("double respects minimum and maximum", func(t *testing.T) {
		wr := CreateRendererUsingDefaultDictionary()
		schema := &highbase.Schema{
			Type:    []string{numberType},
			Format:  doubleType,
			Minimum: f64(10.5),
			Maximum: f64(20.5),
		}
		for range 50 {
			val := wr.renderMockNumberValue(schema)
			f, ok := val.(float64)
			require.True(t, ok, "expected float64, got %T", val)
			assert.GreaterOrEqual(t, f, 10.5)
			assert.LessOrEqual(t, f, 20.5)
		}
	})

	t.Run("decimal respects negative minimum and maximum", func(t *testing.T) {
		wr := CreateRendererUsingDefaultDictionary()
		schema := &highbase.Schema{
			Type:    []string{numberType},
			Format:  decimalType,
			Minimum: f64(-50.5),
			Maximum: f64(-10.25),
		}
		for range 50 {
			val := wr.renderMockNumberValue(schema)
			f, ok := val.(float64)
			require.True(t, ok, "expected float64, got %T", val)
			assert.GreaterOrEqual(t, f, -50.5)
			assert.LessOrEqual(t, f, -10.25)
		}
	})

	t.Run("unformatted number respects fractional bounds", func(t *testing.T) {
		wr := CreateRendererUsingDefaultDictionary()
		schema := &highbase.Schema{
			Type:    []string{numberType},
			Minimum: f64(0.1),
			Maximum: f64(0.9),
		}
		for range 50 {
			val := wr.renderMockNumberValue(schema)
			f, ok := val.(float64)
			require.True(t, ok, "expected float64, got %T", val)
			assert.GreaterOrEqual(t, f, 0.1)
			assert.LessOrEqual(t, f, 0.9)
		}
	})

	t.Run("unformatted number respects a fractional maximum with a whole minimum", func(t *testing.T) {
		wr := CreateRendererUsingDefaultDictionary()
		schema := &highbase.Schema{
			Type:    []string{numberType},
			Minimum: f64(0),
			Maximum: f64(0.5),
		}
		for range 50 {
			val := wr.renderMockNumberValue(schema)
			f, ok := val.(float64)
			require.True(t, ok, "expected float64, got %T", val)
			assert.GreaterOrEqual(t, f, 0.0)
			assert.LessOrEqual(t, f, 0.5)
		}
	})

	t.Run("minimum above maximum returns the minimum", func(t *testing.T) {
		wr := CreateRendererUsingDefaultDictionary()
		for range 20 {
			assert.Equal(t, int64(20), wr.renderMockNumberValue(&highbase.Schema{
				Type:    []string{integerType},
				Minimum: f64(20),
				Maximum: f64(10),
			}))
			assert.Equal(t, 20.5, wr.renderMockNumberValue(&highbase.Schema{
				Type:    []string{numberType},
				Format:  doubleType,
				Minimum: f64(20.5),
				Maximum: f64(10.5),
			}))
		}
	})

	t.Run("integer respects fractional bounds without truncation", func(t *testing.T) {
		wr := CreateRendererUsingDefaultDictionary()
		schema := &highbase.Schema{
			Type:    []string{integerType},
			Minimum: f64(1.5),
			Maximum: f64(3.5),
		}
		for range 50 {
			val := wr.renderMockNumberValue(schema)
			n, ok := val.(int64)
			require.True(t, ok, "expected int64, got %T", val)
			assert.GreaterOrEqual(t, float64(n), 1.5)
			assert.LessOrEqual(t, float64(n), 3.5)
		}
	})

	t.Run("only minimum above default max adjusts upper bound", func(t *testing.T) {
		wr := CreateRendererUsingDefaultDictionary()
		for _, schema := range []*highbase.Schema{
			{Type: []string{integerType}, Minimum: f64(200)},
			{Type: []string{numberType}, Format: doubleType, Minimum: f64(200.5)},
		} {
			for range 20 {
				val := wr.renderMockNumberValue(schema)
				switch v := val.(type) {
				case int64:
					assert.GreaterOrEqual(t, float64(v), *schema.Minimum)
				case float64:
					assert.GreaterOrEqual(t, v, *schema.Minimum)
				default:
					t.Fatalf("unexpected type %T", val)
				}
			}
		}
	})

	t.Run("only maximum below default min adjusts lower bound", func(t *testing.T) {
		wr := CreateRendererUsingDefaultDictionary()
		for _, schema := range []*highbase.Schema{
			{Type: []string{integerType}, Maximum: f64(-5)},
			{Type: []string{integerType}, Maximum: f64(0)},
			{Type: []string{numberType}, Format: floatType, Maximum: f64(-5.5)},
		} {
			for range 20 {
				val := wr.renderMockNumberValue(schema)
				switch v := val.(type) {
				case int64:
					assert.LessOrEqual(t, float64(v), *schema.Maximum)
				case float32:
					assert.LessOrEqual(t, float64(v), *schema.Maximum)
				default:
					t.Fatalf("unexpected type %T", val)
				}
			}
		}
	})
}

func TestMockGeneratorRespectsNumberBounds(t *testing.T) {
	const fixture = `type: object
required: [ratio, price, temperature, score, offset]
properties:
  ratio:
    type: number
    minimum: 0.1
    maximum: 0.9
  price:
    type: number
    format: float
    minimum: 10.5
    maximum: 20.5
  temperature:
    type: number
    format: double
    minimum: -40.5
    maximum: -10.5
  score:
    type: integer
    minimum: 200
  offset:
    type: integer
    maximum: -5
`
	mockable := createFakeMockWithoutProxy(fixture, nil, nil)
	payload, err := NewMockGenerator(JSON).GenerateMock(mockable, "")
	require.NoError(t, err)

	var decoded map[string]float64
	require.NoError(t, json.Unmarshal(payload, &decoded))

	assert.GreaterOrEqual(t, decoded["ratio"], 0.1)
	assert.LessOrEqual(t, decoded["ratio"], 0.9)
	assert.GreaterOrEqual(t, decoded["price"], 10.5)
	assert.LessOrEqual(t, decoded["price"], 20.5)
	assert.GreaterOrEqual(t, decoded["temperature"], -40.5)
	assert.LessOrEqual(t, decoded["temperature"], -10.5)
	assert.GreaterOrEqual(t, decoded["score"], 200.0)
	assert.LessOrEqual(t, decoded["offset"], -5.0)
}
