// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package renderer

import (
	"testing"

	"github.com/pb33f/go-yaml"
	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/pb33f/libopenapi/utils"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

func TestRenderMockBooleanValue(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		schema   string
		expected any
	}{
		"no limits":                    {"type: boolean", true},
		"enum false":                   {"type: boolean\nenum: [false]", false},
		"enum true":                    {"type: boolean\nenum: [true]", true},
		"enum with both":               {"type: boolean\nenum: [false, true]", true},
		"empty enum":                   {"type: boolean\nenum: []", true},
		"enum null and false":          {"type: [boolean, 'null']\nenum: [null, false]", false},
		"enum null":                    {"type: [boolean, 'null']\nenum: [null]", nil},
		"enum null and nullable":       {"type: boolean\nnullable: true\nenum: [null]", nil},
		"enum null but not nullable":   {"type: boolean\nenum: [null, false]", false},
		"enum of strings":              {"type: boolean\nenum: ['true', 'false']", true},
		"enum string and false":        {"type: boolean\nenum: [x, false]", false},
		"example false":                {"type: boolean\nexamples: [false, true]", false},
		"example null":                 {"type: [boolean, 'null']\nexamples: [null]", nil},
		"example null but not allowed": {"type: boolean\nexamples: [null, false]", false},
		"example of the wrong type":    {"type: boolean\nexamples: ['false']", true},
		"enum wins over examples":      {"type: boolean\nenum: [false]\nexamples: [true]", false},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			schema := getSchema([]byte(test.schema))
			wr := emptyDictionarySchemaRenderer(1)

			value, present, err := wr.renderSchemaWithPresence(schema, true)
			require.NoError(t, err)
			require.True(t, present)
			assert.Equal(t, test.expected, value)

			structure := make(map[string]any)
			require.True(t, wr.DiveIntoSchema(schema, rootType, structure, map[string]bool{}, 0))
			require.Contains(t, structure, rootType)
			assert.Equal(t, test.expected, structure[rootType])
		})
	}

	assert.Nil(t, emptyDictionarySchemaRenderer(1).renderMockBooleanValue(nil))
}

func TestRenderMockBooleanValueSkipsMissingNodes(t *testing.T) {
	t.Parallel()

	schema := &highbase.Schema{
		Type: []string{booleanType},
		Enum: []*yaml.Node{nil, utils.CreateBoolNode("false")},
	}
	assert.Equal(t, false, emptyDictionarySchemaRenderer(1).renderMockBooleanValue(schema))
}

func TestMockGeneratorFollowsBooleanEnum(t *testing.T) {
	t.Parallel()

	schema := getSchema([]byte(`type: object
required: [success, code, flags]
properties:
  success:
    type: boolean
    enum: [false]
  code:
    type: string
    enum: [not_found]
  flags:
    type: array
    minItems: 2
    items:
      type: boolean
      enum: [false]`))

	mock, err := NewMockGenerator(JSON).GenerateMock(schema, "")
	require.NoError(t, err)
	assert.JSONEq(t, `{"success": false, "code": "not_found", "flags": [false, false]}`, string(mock))

	mock, err = NewMockGenerator(YAML).GenerateMock(schema, "")
	require.NoError(t, err)
	assert.YAMLEq(t, "success: false\ncode: not_found\nflags: [false, false]", string(mock))
}
