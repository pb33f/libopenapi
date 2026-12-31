// Copyright 2023 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package base

import (
	"context"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low"
	lowbase "github.com/pb33f/libopenapi/datamodel/low/base"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/utils"
	"github.com/pb33f/testify/assert"
)

func TestDynamicValue_Render_A(t *testing.T) {
	dv := &DynamicValue[string, int]{N: 0, A: "hello"}
	dvb, _ := dv.Render()
	assert.Equal(t, "hello", strings.TrimSpace(string(dvb)))
}

func TestDynamicValue_Render_B(t *testing.T) {
	dv := &DynamicValue[string, int]{N: 1, B: 12345}
	dvb, _ := dv.Render()
	assert.Equal(t, "12345", strings.TrimSpace(string(dvb)))
}

func TestDynamicValue_Render_Bool(t *testing.T) {
	dv := &DynamicValue[string, bool]{N: 1, B: true}
	dvb, _ := dv.Render()
	assert.Equal(t, "true", strings.TrimSpace(string(dvb)))
}

func TestDynamicValue_Render_Int64(t *testing.T) {
	dv := &DynamicValue[string, int64]{N: 1, B: 12345567810}
	dvb, _ := dv.Render()
	assert.Equal(t, "12345567810", strings.TrimSpace(string(dvb)))
}

func TestDynamicValue_Render_Int32(t *testing.T) {
	dv := &DynamicValue[string, int32]{N: 1, B: 1234567891}
	dvb, _ := dv.Render()
	assert.Equal(t, "1234567891", strings.TrimSpace(string(dvb)))
}

func TestDynamicValue_Render_Float32(t *testing.T) {
	dv := &DynamicValue[string, float32]{N: 1, B: 23456.123}
	dvb, _ := dv.Render()
	assert.Equal(t, "23456.123", strings.TrimSpace(string(dvb)))
}

func TestDynamicValue_Render_Float64(t *testing.T) {
	dv := &DynamicValue[string, float64]{N: 1, B: 23456.1233456778}
	dvb, _ := dv.Render()
	assert.Equal(t, "23456.1233456778", strings.TrimSpace(string(dvb)))
}

func TestDynamicValue_Render_Ptr(t *testing.T) {
	type cake struct {
		Cake string
	}

	dv := &DynamicValue[string, *cake]{N: 1, B: &cake{Cake: "vanilla"}}
	dvb, _ := dv.Render()
	assert.Equal(t, "cake: vanilla", strings.TrimSpace(string(dvb)))
}

func TestDynamicValue_Render_PtrRenderable(t *testing.T) {
	tag := &Tag{
		Name: "cake",
	}

	dv := &DynamicValue[string, *Tag]{N: 1, B: tag}
	dvb, _ := dv.Render()
	assert.Equal(t, "name: cake", strings.TrimSpace(string(dvb)))
}

func TestDynamicValue_RenderInline(t *testing.T) {
	tag := &Tag{
		Name: "cake",
	}

	dv := &DynamicValue[string, *Tag]{N: 1, B: tag}
	dvb, _ := dv.RenderInline()
	assert.Equal(t, "name: cake", strings.TrimSpace(string(dvb)))
}

func TestDynamicValue_MarshalYAMLInline(t *testing.T) {
	const ymlComponents = `components:
    schemas:
     rice:
       type: array
       items:
         $ref: '#/components/schemas/ice'
     nice:
       properties:
         rice:
           $ref: '#/components/schemas/rice'
     ice:
       type: string`

	idx := func() *index.SpecIndex {
		var idxNode yaml.Node
		err := yaml.Unmarshal([]byte(ymlComponents), &idxNode)
		assert.NoError(t, err)
		return index.NewSpecIndexWithConfig(&idxNode, index.CreateOpenAPIIndexConfig())
	}()

	const ref = "#/components/schemas/nice"
	const ymlSchema = `$ref: '` + ref + `'`
	var node yaml.Node
	_ = yaml.Unmarshal([]byte(ymlSchema), &node)

	lowProxy := new(lowbase.SchemaProxy)
	err := lowProxy.Build(context.Background(), nil, node.Content[0], idx)
	assert.NoError(t, err)

	lowRef := low.NodeReference[*lowbase.SchemaProxy]{
		Value: lowProxy,
	}

	sp := NewSchemaProxy(&lowRef)

	rend, _ := sp.MarshalYAMLInline()

	// convert node into yaml
	bits, _ := yaml.Marshal(rend)
	assert.Equal(t, "properties:\n    rice:\n        type: array\n        items:\n            type: string", strings.TrimSpace(string(bits)))
}

func TestDynamicValue_MarshalYAMLInline_Error(t *testing.T) {
	const ymlComponents = `components:
    schemas:
     rice:
       type: array
       items:
         $ref: '#/components/schemas/bork'
     nice:
       properties:
         rice:
           $ref: '#/components/schemas/berk'
     ice:
       type: string`

	idx := func() *index.SpecIndex {
		var idxNode yaml.Node
		err := yaml.Unmarshal([]byte(ymlComponents), &idxNode)
		assert.NoError(t, err)
		return index.NewSpecIndexWithConfig(&idxNode, index.CreateOpenAPIIndexConfig())
	}()

	const ref = "#/components/schemas/nice"
	const ymlSchema = `$ref: '` + ref + `'`
	var node yaml.Node
	_ = yaml.Unmarshal([]byte(ymlSchema), &node)

	lowProxy := new(lowbase.SchemaProxy)
	err := lowProxy.Build(context.Background(), nil, node.Content[0], idx)
	assert.NoError(t, err)

	lowRef := low.NodeReference[*lowbase.SchemaProxy]{
		Value: lowProxy,
	}

	sp := NewSchemaProxy(&lowRef)

	rend, er := sp.MarshalYAMLInline()
	assert.Nil(t, rend)
	assert.Error(t, er)
}

// Tests for MarshalYAMLInlineWithContext

func TestDynamicValue_MarshalYAMLInlineWithContext_PassesContextToSchemaProxy(t *testing.T) {
	// Test that context is properly passed through DynamicValue to nested SchemaProxy
	const ymlComponents = `components:
    schemas:
     rice:
       type: string`

	idx := func() *index.SpecIndex {
		var idxNode yaml.Node
		err := yaml.Unmarshal([]byte(ymlComponents), &idxNode)
		assert.NoError(t, err)
		return index.NewSpecIndexWithConfig(&idxNode, index.CreateOpenAPIIndexConfig())
	}()

	const ymlSchema = `type: string`
	var node yaml.Node
	_ = yaml.Unmarshal([]byte(ymlSchema), &node)

	lowProxy := new(lowbase.SchemaProxy)
	err := lowProxy.Build(context.Background(), nil, node.Content[0], idx)
	assert.NoError(t, err)

	lowRef := low.NodeReference[*lowbase.SchemaProxy]{
		Value: lowProxy,
	}

	sp := NewSchemaProxy(&lowRef)

	dv := &DynamicValue[*SchemaProxy, bool]{N: 0, A: sp}

	// Test with validation context
	ctx := NewInlineRenderContextForValidation()
	result, err := dv.MarshalYAMLInlineWithContext(ctx)
	assert.NoError(t, err)
	assert.NotNil(t, result)
}

func TestDynamicValue_MarshalYAMLInlineWithContext_NilContextFallsBack(t *testing.T) {
	// Test that nil context falls back to MarshalYAMLInline behavior
	const ymlComponents = `components:
    schemas:
     rice:
       type: string`

	idx := func() *index.SpecIndex {
		var idxNode yaml.Node
		err := yaml.Unmarshal([]byte(ymlComponents), &idxNode)
		assert.NoError(t, err)
		return index.NewSpecIndexWithConfig(&idxNode, index.CreateOpenAPIIndexConfig())
	}()

	const ymlSchema = `type: string`
	var node yaml.Node
	_ = yaml.Unmarshal([]byte(ymlSchema), &node)

	lowProxy := new(lowbase.SchemaProxy)
	err := lowProxy.Build(context.Background(), nil, node.Content[0], idx)
	assert.NoError(t, err)

	lowRef := low.NodeReference[*lowbase.SchemaProxy]{
		Value: lowProxy,
	}

	sp := NewSchemaProxy(&lowRef)

	dv := &DynamicValue[*SchemaProxy, bool]{N: 0, A: sp}

	// Test with nil context
	result, err := dv.MarshalYAMLInlineWithContext(nil)
	assert.NoError(t, err)
	assert.NotNil(t, result)
}

func TestDynamicValue_MarshalYAMLInlineWithContext_BoolValue(t *testing.T) {
	// Test that bool values work correctly with context
	dv := &DynamicValue[*SchemaProxy, bool]{N: 1, B: true}

	ctx := NewInlineRenderContextForValidation()
	result, err := dv.MarshalYAMLInlineWithContext(ctx)
	assert.NoError(t, err)
	assert.NotNil(t, result)
}

func TestDynamicValue_MarshalYAMLInline_WithSchemaProxy(t *testing.T) {
	// Test MarshalYAMLInline directly (covers lines 109-112)
	// This tests the code path where renderCtx is explicitly set to nil
	const ymlComponents = `components:
    schemas:
     rice:
       type: string`

	idx := func() *index.SpecIndex {
		var idxNode yaml.Node
		err := yaml.Unmarshal([]byte(ymlComponents), &idxNode)
		assert.NoError(t, err)
		return index.NewSpecIndexWithConfig(&idxNode, index.CreateOpenAPIIndexConfig())
	}()

	const ymlSchema = `type: string`
	var node yaml.Node
	_ = yaml.Unmarshal([]byte(ymlSchema), &node)

	lowProxy := new(lowbase.SchemaProxy)
	err := lowProxy.Build(context.Background(), nil, node.Content[0], idx)
	assert.NoError(t, err)

	lowRef := low.NodeReference[*lowbase.SchemaProxy]{
		Value: lowProxy,
	}

	sp := NewSchemaProxy(&lowRef)

	dv := &DynamicValue[*SchemaProxy, bool]{N: 0, A: sp}

	// Call MarshalYAMLInline directly - this sets inline=true, renderCtx=nil
	result, err := dv.MarshalYAMLInline()
	assert.NoError(t, err)
	assert.NotNil(t, result)

	// Verify it rendered correctly
	bits, _ := yaml.Marshal(result)
	assert.Contains(t, string(bits), "type: string")
}

func TestDynamicValue_MarshalYAMLInline_PtrNotRenderableInline(t *testing.T) {
	// Test the else branch at line 78 - pointer type that does NOT implement RenderableInline
	// This covers the fallback path where we call n.Encode(value) directly
	type simpleStruct struct {
		Name  string `yaml:"name"`
		Value int    `yaml:"value"`
	}

	dv := &DynamicValue[*simpleStruct, bool]{N: 0, A: &simpleStruct{Name: "test", Value: 42}}

	// Call MarshalYAMLInline - simpleStruct doesn't implement RenderableInline
	// so it should fall through to the else branch and use n.Encode()
	result, err := dv.MarshalYAMLInline()
	assert.NoError(t, err)
	assert.NotNil(t, result)

	// Verify it rendered correctly via the fallback path
	bits, _ := yaml.Marshal(result)
	assert.Contains(t, string(bits), "name: test")
	assert.Contains(t, string(bits), "value: 42")
}

// nestedRefItems builds a schema whose items are a $ref with more items beside it, and so on, depth times.
func nestedRefItems(t *testing.T, depth int) *SchemaProxy {
	t.Helper()
	schema := "{type: string}"
	for range depth {
		schema = "{$ref: '#/components/schemas/Leaf', items: " + schema + "}"
	}
	var root yaml.Node
	assert.NoError(t, yaml.Unmarshal([]byte("components: {schemas: {Leaf: {type: array}, Root: "+schema+"}}"), &root))
	config := index.CreateOpenAPIIndexConfig()
	config.TransformSiblingRefs = true
	idx := index.NewSpecIndexWithConfig(&root, config)

	lowProxy := new(lowbase.SchemaProxy)
	_, schemas := utils.FindKeyNodeTop("schemas", root.Content[0].Content[1].Content)
	_, node := utils.FindKeyNodeTop("Root", schemas.Content)
	assert.NoError(t, lowProxy.Build(context.Background(), nil, node, idx))
	return NewSchemaProxy(&low.NodeReference[*lowbase.SchemaProxy]{Value: lowProxy, ValueNode: node})
}

// Rendering inline used to be remembered, so every later render of the same model did the inline work again at each
// level of nesting, twice over: 2^depth renders. Allocations stand in for the work, so this does not depend on speed.
func TestDynamicValue_InlineRenderIsNotRemembered_Work(t *testing.T) {
	work := func(depth int, render func(*SchemaProxy) (any, error)) float64 {
		proxy := nestedRefItems(t, depth)
		_, err := proxy.MarshalYAMLInline()
		assert.NoError(t, err)
		return testing.AllocsPerRun(1, func() { _, _ = render(proxy) })
	}
	for name, render := range map[string]func(*SchemaProxy) (any, error){
		"inline": (*SchemaProxy).MarshalYAMLInline,
		"plain":  (*SchemaProxy).MarshalYAML,
	} {
		// twice the depth is at most four times the work. It was sixty four times.
		assert.Less(t, work(12, render), 8*work(6, render), name)
	}
}

// Rendering inline used to be remembered, so a plain render that came after lost its references.
func TestDynamicValue_InlineRenderIsNotRemembered_References(t *testing.T) {
	dv := &DynamicValue[*SchemaProxy, bool]{A: nestedRefItems(t, 1)}
	before, err := dv.Render()
	assert.NoError(t, err)
	assert.Contains(t, string(before), "$ref")

	inline, err := dv.RenderInline()
	assert.NoError(t, err)
	assert.NotContains(t, string(inline), "$ref")

	after, err := yaml.Marshal(dv)
	assert.NoError(t, err)
	assert.Equal(t, string(before), string(after))
}

func TestDynamicValue_RenderInline_Error(t *testing.T) {
	// a proxy with nothing behind it cannot be rendered inline.
	rendered, err := (&DynamicValue[*SchemaProxy, bool]{A: CreateSchemaProxyRef("#/nowhere")}).RenderInline()
	assert.Error(t, err)
	assert.Nil(t, rendered)
}
