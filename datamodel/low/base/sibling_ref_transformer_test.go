// Copyright 2025 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package base

import (
	"context"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

func TestNewSiblingRefTransformer(t *testing.T) {
	config := index.CreateOpenAPIIndexConfig()
	config.TransformSiblingRefs = true
	var rootNode yaml.Node
	idx := index.NewSpecIndexWithConfig(&rootNode, config)

	transformer := NewSiblingRefTransformer(idx)
	assert.NotNil(t, transformer)
	assert.Equal(t, idx, transformer.index)
}

func TestSiblingRefDetectionDoesNotBuildSiblingMaps(t *testing.T) {
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(`- {type: string, maxLength: 64}
- {$ref: first, $ref: second}
- {description: before, $ref: first, $ref: second, description: after}`), &doc))
	nodes := doc.Content[0].Content
	require.Zero(t, testing.AllocsPerRun(100, func() { _ = siblingRefValue(nodes[0]) }))
	require.Empty(t, siblingRefValue(nodes[1]))
	siblings, ref := new(SiblingRefTransformer).ExtractSiblingProperties(nodes[2])
	require.Equal(t, "second", ref)
	require.Len(t, siblings, 1)
	require.Equal(t, "after", siblings["description"].Value)
}

func TestSiblingRefTransformer_ExtractSiblingProperties(t *testing.T) {
	config := index.CreateOpenAPIIndexConfig()
	config.TransformSiblingRefs = true
	var rootNode yaml.Node
	idx := index.NewSpecIndexWithConfig(&rootNode, config)
	transformer := NewSiblingRefTransformer(idx)

	t.Run("simple sibling properties", func(t *testing.T) {
		yml := `title: "Custom Title"
description: "Custom Description"
$ref: "#/components/schemas/Base"`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		// get the actual content node (document node contains the content)
		actualNode := node.Content[0]

		siblings, refValue := transformer.ExtractSiblingProperties(actualNode)

		assert.Equal(t, "#/components/schemas/Base", refValue)
		assert.Len(t, siblings, 2)
		assert.Contains(t, siblings, "title")
		assert.Contains(t, siblings, "description")
		if siblings["title"] != nil {
			assert.Equal(t, "Custom Title", siblings["title"].Value)
		}
		if siblings["description"] != nil {
			assert.Equal(t, "Custom Description", siblings["description"].Value)
		}
	})

	t.Run("only ref no siblings", func(t *testing.T) {
		yml := `$ref: "#/components/schemas/Base"`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		// get the actual content node (document node contains the content)
		actualNode := node.Content[0]

		siblings, refValue := transformer.ExtractSiblingProperties(actualNode)

		assert.Empty(t, refValue)
		assert.Empty(t, siblings)
	})

	t.Run("no ref only properties", func(t *testing.T) {
		yml := `title: "Custom Title"
description: "Custom Description"`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		// get the actual content node (document node contains the content)
		actualNode := node.Content[0]

		siblings, refValue := transformer.ExtractSiblingProperties(actualNode)

		assert.Empty(t, refValue)
		assert.Empty(t, siblings)
	})

	t.Run("various property types", func(t *testing.T) {
		yml := `title: "String Value"
nullable: true
example: {"key": "value"}
enum: ["one", "two"]
$ref: "#/components/schemas/Base"`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		// get the actual content node (document node contains the content)
		actualNode := node.Content[0]

		siblings, refValue := transformer.ExtractSiblingProperties(actualNode)

		assert.Equal(t, "#/components/schemas/Base", refValue)
		assert.Len(t, siblings, 4)
		assert.Contains(t, siblings, "title")
		assert.Contains(t, siblings, "nullable")
		assert.Contains(t, siblings, "example")
		assert.Contains(t, siblings, "enum")
	})
}

func TestSiblingRefTransformer_CreateAllOfStructure(t *testing.T) {
	config := index.CreateOpenAPIIndexConfig()
	config.TransformSiblingRefs = true
	var rootNode yaml.Node
	idx := index.NewSpecIndexWithConfig(&rootNode, config)
	transformer := NewSiblingRefTransformer(idx)

	t.Run("create allOf with title and description", func(t *testing.T) {
		siblings := map[string]*yaml.Node{
			"title":       {Kind: yaml.ScalarNode, Value: "Custom Title"},
			"description": {Kind: yaml.ScalarNode, Value: "Custom Description"},
		}
		refValue := "#/components/schemas/Base"

		result := transformer.CreateAllOfStructure(refValue, siblings)

		assert.NotNil(t, result)
		assert.Equal(t, yaml.MappingNode, result.Kind)
		assert.Len(t, result.Content, 2)

		// check allOf key
		assert.Equal(t, "allOf", result.Content[0].Value)

		// check allOf array
		allOfArray := result.Content[1]
		assert.Equal(t, yaml.SequenceNode, allOfArray.Kind)
		assert.Len(t, allOfArray.Content, 2)

		// check first element (sibling properties)
		siblingSchema := allOfArray.Content[0]
		assert.Equal(t, yaml.MappingNode, siblingSchema.Kind)
		assert.Len(t, siblingSchema.Content, 4) // 2 properties * 2 (key+value)

		// check second element (ref)
		refSchema := allOfArray.Content[1]
		assert.Equal(t, yaml.MappingNode, refSchema.Kind)
		assert.Len(t, refSchema.Content, 2)
		assert.Equal(t, "$ref", refSchema.Content[0].Value)
		assert.Equal(t, "#/components/schemas/Base", refSchema.Content[1].Value)
	})

	t.Run("create allOf with unevaluatedProperties beside it", func(t *testing.T) {
		siblings := map[string]*yaml.Node{
			"title":                 {Kind: yaml.ScalarNode, Value: "Custom Title"},
			"unevaluatedProperties": {Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"},
		}

		result := transformer.CreateAllOfStructure("#/components/schemas/Base", siblings)

		require.Len(t, result.Content, 4)
		assert.Equal(t, "allOf", result.Content[0].Value)
		assert.Equal(t, "unevaluatedProperties", result.Content[2].Value)
		assert.Equal(t, "false", result.Content[3].Value)

		allOfArray := result.Content[1]
		require.Len(t, allOfArray.Content, 2)
		require.Len(t, allOfArray.Content[0].Content, 2)
		assert.Equal(t, "title", allOfArray.Content[0].Content[0].Value)
		assert.Equal(t, "$ref", allOfArray.Content[1].Content[0].Value)
	})

	t.Run("create allOf with empty siblings", func(t *testing.T) {
		siblings := map[string]*yaml.Node{}
		refValue := "#/components/schemas/Base"

		result := transformer.CreateAllOfStructure(refValue, siblings)

		assert.NotNil(t, result)
		// should still create structure but with only ref element
		allOfArray := result.Content[1]
		assert.Len(t, allOfArray.Content, 1) // only ref schema
		assert.Equal(t, "$ref", allOfArray.Content[0].Content[0].Value)
	})
}

func TestSiblingRefTransformer_TransformSiblingRef(t *testing.T) {
	config := index.CreateOpenAPIIndexConfig()
	config.TransformSiblingRefs = true
	var rootNode yaml.Node
	idx := index.NewSpecIndexWithConfig(&rootNode, config)
	transformer := NewSiblingRefTransformer(idx)

	t.Run("transform valid sibling ref", func(t *testing.T) {
		yml := `title: "Custom Title"
description: "Custom Description"
$ref: "#/components/schemas/Base"`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		actualNode := node.Content[0]

		result, err := transformer.TransformSiblingRef(actualNode)

		assert.NoError(t, err)
		assert.NotNil(t, result)
		assert.Equal(t, yaml.MappingNode, result.Kind)

		// verify allOf structure was created
		assert.Equal(t, "allOf", result.Content[0].Value)
		allOfArray := result.Content[1]
		assert.Len(t, allOfArray.Content, 2)

		transformed := transformer.transformSiblingRefWithMetadata(actualNode)
		require.NotNil(t, transformed)
		assert.Equal(t, result.Content[0].Value, transformed.allOfNode.Content[0].Value)
		assert.Equal(t, actualNode, transformed.referenceNode)
		assert.Equal(t, "#/components/schemas/Base", transformed.reference)
		require.NotNil(t, transformed.siblingNode)
		require.Len(t, transformed.siblingNode.Content, 4)
		assert.Equal(t, "title", transformed.siblingNode.Content[0].Value)
		assert.Equal(t, "description", transformed.siblingNode.Content[2].Value)

		assert.Nil(t, transformer.createSiblingSchemaNode(&yaml.Node{Kind: yaml.ScalarNode, Value: "nope"}))
		partial := transformer.createSiblingSchemaNode(&yaml.Node{
			Kind: yaml.MappingNode,
			Content: []*yaml.Node{
				nil,
				{Kind: yaml.ScalarNode, Value: "ignored"},
				{Kind: yaml.ScalarNode, Value: "title"},
				{Kind: yaml.ScalarNode, Value: "kept"},
			},
		})
		require.NotNil(t, partial)
		require.Len(t, partial.Content, 2)
		assert.Equal(t, "title", partial.Content[0].Value)
	})

	t.Run("unevaluated keywords stay beside allOf", func(t *testing.T) {
		yml := `$ref: "#/components/schemas/Base"
unevaluatedProperties: false
required: [id]
unevaluatedItems: false`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		actualNode := node.Content[0]

		transformed := transformer.transformSiblingRefWithMetadata(actualNode)
		require.NotNil(t, transformed)
		result := transformed.allOfNode

		require.Len(t, result.Content, 6)
		assert.Equal(t, "allOf", result.Content[0].Value)
		assert.Equal(t, "unevaluatedProperties", result.Content[2].Value)
		assert.Equal(t, "unevaluatedItems", result.Content[4].Value)

		allOfArray := result.Content[1]
		require.Len(t, allOfArray.Content, 2)
		require.Len(t, allOfArray.Content[0].Content, 2)
		assert.Equal(t, "required", allOfArray.Content[0].Content[0].Value)
		assert.Equal(t, "$ref", allOfArray.Content[1].Content[0].Value)

		// the sibling view still holds every authored sibling.
		require.Len(t, transformed.siblingNode.Content, 6)
		assert.Equal(t, "unevaluatedProperties", transformed.siblingNode.Content[0].Value)
		assert.Equal(t, "required", transformed.siblingNode.Content[2].Value)
		assert.Equal(t, "unevaluatedItems", transformed.siblingNode.Content[4].Value)
	})

	t.Run("resource keywords stay beside allOf", func(t *testing.T) {
		mappingKeys := func(n *yaml.Node) []string {
			var keys []string
			for i := 0; i+1 < len(n.Content); i += 2 {
				keys = append(keys, n.Content[i].Value)
			}
			return keys
		}
		yml := `$ref: "https://example.com/base"
$id: "https://example.com/thing"
$schema: "https://json-schema.org/draft/2020-12/schema"
$vocabulary: {"https://json-schema.org/draft/2020-12/vocab/core": true}
$anchor: thing
$dynamicAnchor: node
title: Thing
$defs: {Extra: {type: string}}
definitions: {Legacy: {type: string}}
unevaluatedProperties: {$ref: "#/$defs/Extra"}`

		var node yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(yml), &node))

		result, err := transformer.TransformSiblingRef(node.Content[0])
		require.NoError(t, err)
		assert.Equal(t, []string{"allOf", "$id", "$schema", "$vocabulary", "$anchor", "$dynamicAnchor",
			"$defs", "definitions", "unevaluatedProperties"}, mappingKeys(result))
		allOf := result.Content[1]
		require.Len(t, allOf.Content, 2)
		assert.Equal(t, []string{"title"}, mappingKeys(allOf.Content[0]))
		assert.Equal(t, []string{"$ref"}, mappingKeys(allOf.Content[1]))
	})

	t.Run("only unevaluated siblings", func(t *testing.T) {
		yml := `$ref: "#/components/schemas/Base"
unevaluatedProperties: false`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)

		result, err := transformer.TransformSiblingRef(node.Content[0])
		require.NoError(t, err)
		require.Len(t, result.Content, 4)
		assert.Equal(t, "allOf", result.Content[0].Value)
		require.Len(t, result.Content[1].Content, 1)
		assert.Equal(t, "$ref", result.Content[1].Content[0].Content[0].Value)
		assert.Equal(t, "unevaluatedProperties", result.Content[2].Value)
		assert.Equal(t, "false", result.Content[3].Value)
	})

	t.Run("no transformation for ref only", func(t *testing.T) {
		yml := `$ref: "#/components/schemas/Base"`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		actualNode := node.Content[0]
		original := actualNode

		result, err := transformer.TransformSiblingRef(actualNode)

		assert.NoError(t, err)
		assert.Equal(t, original, result) // should return original node unchanged
	})

	t.Run("no transformation for non-ref schema", func(t *testing.T) {
		yml := `type: object
properties:
  id:
    type: string`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		actualNode := node.Content[0]
		original := actualNode

		result, err := transformer.TransformSiblingRef(actualNode)

		assert.NoError(t, err)
		assert.Equal(t, original, result) // should return original node unchanged
	})

	t.Run("handle nil node", func(t *testing.T) {
		result, err := transformer.TransformSiblingRef(nil)

		assert.NoError(t, err)
		assert.Nil(t, result)
	})
}

func TestSiblingRefTransformer_ShouldTransform(t *testing.T) {
	t.Run("should transform when enabled and has siblings", func(t *testing.T) {
		config := index.CreateOpenAPIIndexConfig()
		config.TransformSiblingRefs = true
		var rootNode yaml.Node
		idx := index.NewSpecIndexWithConfig(&rootNode, config)
		transformer := NewSiblingRefTransformer(idx)

		yml := `title: "Custom Title"
$ref: "#/components/schemas/Base"`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		actualNode := node.Content[0]

		should := transformer.ShouldTransform(actualNode)
		assert.True(t, should)
	})

	t.Run("should not transform when disabled", func(t *testing.T) {
		config := index.CreateOpenAPIIndexConfig()
		config.TransformSiblingRefs = false
		var rootNode yaml.Node
		idx := index.NewSpecIndexWithConfig(&rootNode, config)
		transformer := NewSiblingRefTransformer(idx)

		yml := `title: "Custom Title"
$ref: "#/components/schemas/Base"`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		actualNode := node.Content[0]

		should := transformer.ShouldTransform(actualNode)
		assert.False(t, should)
	})

	t.Run("should not transform when no siblings", func(t *testing.T) {
		config := index.CreateOpenAPIIndexConfig()
		config.TransformSiblingRefs = true
		var rootNode yaml.Node
		idx := index.NewSpecIndexWithConfig(&rootNode, config)
		transformer := NewSiblingRefTransformer(idx)

		yml := `$ref: "#/components/schemas/Base"`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		actualNode := node.Content[0]

		should := transformer.ShouldTransform(actualNode)
		assert.False(t, should)
	})

	t.Run("should handle nil index", func(t *testing.T) {
		transformer := NewSiblingRefTransformer(nil)

		yml := `title: "Custom Title"
$ref: "#/components/schemas/Base"`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		actualNode := node.Content[0]

		should := transformer.ShouldTransform(actualNode)
		assert.False(t, should)
	})

	t.Run("should handle odd Content length", func(t *testing.T) {
		// test that line 91 in sibling_ref_transformer.go is covered (break on odd content)
		transformer := NewSiblingRefTransformer(nil)

		// create a node with odd number of content items (malformed YAML mapping)
		node := &yaml.Node{
			Kind: yaml.MappingNode,
			Content: []*yaml.Node{
				{Kind: yaml.ScalarNode, Value: "$ref"},
				{Kind: yaml.ScalarNode, Value: "#/components/schemas/Base"},
				{Kind: yaml.ScalarNode, Value: "title"}, // odd item without value
			},
		}

		// this should trigger the break at line 91
		siblings, _ := transformer.ExtractSiblingProperties(node)

		// should extract ref but not the incomplete title property
		assert.Empty(t, siblings)
	})
}

func TestSiblingRefTransformer_IntegrationWorks(t *testing.T) {
	t.Run("transformation creates valid allOf structure", func(t *testing.T) {
		yml := `title: "Custom Title"
description: "Custom Description"
$ref: "#/components/schemas/Base"`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		actualNode := node.Content[0]

		config := index.CreateOpenAPIIndexConfig()
		config.TransformSiblingRefs = true
		var testRootNode yaml.Node
		idx := index.NewSpecIndexWithConfig(&testRootNode, config)

		transformer := NewSiblingRefTransformer(idx)

		// verify transformation creates correct structure
		transformed, err := transformer.TransformSiblingRef(actualNode)
		assert.NoError(t, err)
		assert.Equal(t, "allOf", transformed.Content[0].Value)

		// verify allOf array structure
		allOfArray := transformed.Content[1]
		assert.Equal(t, yaml.SequenceNode, allOfArray.Kind)
		assert.Len(t, allOfArray.Content, 2)

		// verify first element has sibling properties
		firstElement := allOfArray.Content[0]
		assert.Equal(t, yaml.MappingNode, firstElement.Kind)
		hasTitle := false
		hasDescription := false
		for i := 0; i < len(firstElement.Content); i += 2 {
			if firstElement.Content[i].Value == "title" {
				hasTitle = true
				assert.Equal(t, "Custom Title", firstElement.Content[i+1].Value)
			}
			if firstElement.Content[i].Value == "description" {
				hasDescription = true
				assert.Equal(t, "Custom Description", firstElement.Content[i+1].Value)
			}
		}
		assert.True(t, hasTitle)
		assert.True(t, hasDescription)

		// verify second element is the reference
		secondElement := allOfArray.Content[1]
		assert.Equal(t, yaml.MappingNode, secondElement.Kind)
		assert.Len(t, secondElement.Content, 2)
		assert.Equal(t, "$ref", secondElement.Content[0].Value)
		assert.Equal(t, "#/components/schemas/Base", secondElement.Content[1].Value)
	})

	t.Run("verify transformation integration point works", func(t *testing.T) {
		yml := `title: "Integration Test"
$ref: "#/components/schemas/Base"`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		actualNode := node.Content[0]

		config := index.CreateOpenAPIIndexConfig()
		config.TransformSiblingRefs = true
		var testRootNode yaml.Node
		idx := index.NewSpecIndexWithConfig(&testRootNode, config)

		// verify transformation occurs at SchemaProxy.Build level
		schemaProxy := &SchemaProxy{}
		err := schemaProxy.Build(context.Background(), nil, actualNode, idx)
		assert.NoError(t, err)

		// verify the transformation occurred in the value node
		assert.NotNil(t, schemaProxy.vn)
		if len(schemaProxy.vn.Content) > 0 {
			assert.Equal(t, "allOf", schemaProxy.vn.Content[0].Value, "value node should be transformed to allOf structure")
		}

		// verify transformation flag is set
		assert.NotNil(t, schemaProxy.TransformedRef, "TransformedRef should be set for transformed schemas")
	})

	t.Run("verify no transformation when disabled", func(t *testing.T) {
		yml := `title: "Custom Title"
$ref: "#/components/schemas/Base"`

		var node yaml.Node
		_ = yaml.Unmarshal([]byte(yml), &node)
		actualNode := node.Content[0] // get content node from document

		config := index.CreateOpenAPIIndexConfig()
		config.TransformSiblingRefs = false
		var testRootNode yaml.Node
		idx := index.NewSpecIndexWithConfig(&testRootNode, config)

		// verify transformer correctly detects disabled state
		transformer := NewSiblingRefTransformer(idx)
		shouldTransform := transformer.ShouldTransform(actualNode)
		assert.False(t, shouldTransform, "should not transform when disabled")

		// when disabled, ShouldTransform should return false, so TransformSiblingRef should return original
		result, err := transformer.TransformSiblingRef(actualNode)
		assert.NoError(t, err)
		assert.Equal(t, actualNode, result, "should return original node when transformation disabled")
	})
}

func TestSiblingRefTransformer_ChecBreak(t *testing.T) {
	transformer := NewSiblingRefTransformer(nil)
	result, str := transformer.ExtractSiblingProperties(&yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
		Content: []*yaml.Node{
			{
				Kind:  yaml.ScalarNode,
				Value: "cake",
			},
			{
				Kind:  yaml.ScalarNode,
				Value: "burgers",
			},
			{
				Kind:  yaml.ScalarNode,
				Value: "beer",
			},
			{
				Kind:  yaml.ScalarNode,
				Value: "ice cream",
			},
			{
				Kind:  yaml.ScalarNode,
				Value: "hot dogs",
			},
		},
	})
	assert.Equal(t, str, "")
	assert.Len(t, result, 0)
}
