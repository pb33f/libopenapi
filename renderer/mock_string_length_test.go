// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package renderer

import (
	"testing"

	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

func TestMockStringsStayWithinTheirLength(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		schema   string
		min, max int
	}{
		"country code":      {"type: string\nminLength: 2\nmaxLength: 2", 2, 2},
		"only a short max":  {"type: string\nmaxLength: 2", 1, 2},
		"max of one":        {"type: string\nmaxLength: 1", 1, 1},
		"max of zero":       {"type: string\nmaxLength: 0", 0, 0},
		"min of zero":       {"type: string\nminLength: 0\nmaxLength: 2", 0, 2},
		"negative max":      {"type: string\nmaxLength: -1", 3, DefaultMaxGeneratedStringBytes},
		"long identifier":   {"type: string\nminLength: 36\nmaxLength: 36", 36, 36},
		"only a long min":   {"type: string\nminLength: 40", 40, 40},
		"wide range":        {"type: string\nminLength: 50\nmaxLength: 100", 50, 100},
		"password":          {"type: string\nformat: password\nminLength: 32", 32, 32},
		"ordinary defaults": {"type: string", 3, 10},
	}

	dictionary := CreateRendererUsingDefaultDictionary()
	dictionary.SetSeed(1)
	renderers := map[string]*SchemaRenderer{
		"dictionary":    dictionary,
		"no dictionary": emptyDictionarySchemaRenderer(1),
	}
	for rendererName, wr := range renderers {
		for name, test := range tests {
			t.Run(rendererName+"/"+name, func(t *testing.T) {
				schema := getSchema([]byte(test.schema))
				for range 50 {
					value, ok := wr.RenderSchema(schema).(string)
					require.True(t, ok)
					assert.GreaterOrEqual(t, len(value), test.min)
					assert.LessOrEqual(t, len(value), test.max)
					assert.NotContains(t, value, "no-word-found")
				}
			})
		}
	}
}

func TestMockStringFormatsKeepTheirShape(t *testing.T) {
	t.Parallel()

	wr := emptyDictionarySchemaRenderer(1)
	for schema, pattern := range map[string]string{
		"type: string\nformat: email\nmaxLength: 0":    `^\w+@\w+\.com$`,
		"type: string\nformat: hostname\nmaxLength: 2": `^\w+\.com$`,
	} {
		assert.Regexp(t, pattern, wr.RenderSchema(getSchema([]byte(schema))))
	}
}
