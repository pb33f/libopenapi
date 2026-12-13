// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package base

import (
	"context"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low"
	lowbase "github.com/pb33f/libopenapi/datamodel/low/base"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

// Property maps stay nil when the source has none, and hold every entry when it has some.
func TestNewSchema_PropertyMapsOnlyWhenPresent(t *testing.T) {
	build := func(yml string) *Schema {
		var root yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(yml), &root))
		var lowSchema lowbase.Schema
		require.NoError(t, low.BuildModel(root.Content[0], &lowSchema))
		require.NoError(t, lowSchema.Build(context.Background(), root.Content[0], nil))
		return NewSchema(&lowSchema)
	}

	empty := build("type: string\n")
	assert.Nil(t, empty.Properties)
	assert.Nil(t, empty.DependentSchemas)
	assert.Nil(t, empty.PatternProperties)

	full := build(`type: object
properties:
  a:
    type: string
  b:
    type: integer
dependentSchemas:
  a:
    required: [b]
patternProperties:
  '^x-':
    type: string
`)
	require.NotNil(t, full.Properties)
	assert.Equal(t, 2, full.Properties.Len())
	require.NotNil(t, full.DependentSchemas)
	assert.Equal(t, 1, full.DependentSchemas.Len())
	require.NotNil(t, full.PatternProperties)
	assert.Equal(t, 1, full.PatternProperties.Len())
}
