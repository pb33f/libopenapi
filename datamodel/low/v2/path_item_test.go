// Copyright 2022 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package v2

import (
	"context"
	"errors"
	"runtime"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/orderedmap"
	"github.com/pb33f/libopenapi/utils"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

func TestPathItem_Build_Params(t *testing.T) {
	yml := `parameters:
  $ref: break`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var n PathItem
	err := low.BuildModel(&idxNode, &n)
	assert.NoError(t, err)

	err = n.Build(context.Background(), nil, idxNode.Content[0], idx)
	assert.Error(t, err)
}

func TestPathItem_Build_SkippedExternalReferenceAndSiblingOperation(t *testing.T) {
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(`swagger: '2.0'
info: {title: Pets, version: '1'}
paths:
  /pets:
    $ref: './shared.yaml#/paths/~1pets'
    get:
      operationId: listPets
      responses:
        '200': {description: Pet list}
`), &root))
	cfg := index.CreateOpenAPIIndexConfig()
	cfg.SkipExternalRefResolution = true
	idx := index.NewSpecIndexWithConfig(&root, cfg)
	_, paths := utils.FindKeyNodeTop("paths", root.Content[0].Content)
	_, source := utils.FindKeyNodeTop("/pets", paths.Content)
	var item PathItem
	require.NoError(t, item.Build(context.Background(), nil, source, idx))
	assert.Equal(t, "./shared.yaml#/paths/~1pets", item.Ref.Value)
	assert.Same(t, source.Content[0], item.Ref.KeyNode)
	assert.Same(t, source.Content[1], item.Ref.ValueNode)
	assert.Empty(t, item.Parameters.Value)
	require.NotNil(t, item.Get.Value)
	assert.Equal(t, "listPets", item.Get.Value.OperationId.Value)
}

func TestPathItem_Build_MethodFail(t *testing.T) {
	yml := `post:
  $ref: break`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var n PathItem
	err := low.BuildModel(&idxNode, &n)
	assert.NoError(t, err)

	err = n.Build(context.Background(), nil, idxNode.Content[0], idx)
	assert.Error(t, err)
}

func TestPathItem_Build_MethodModelBuildFail(t *testing.T) {
	origBuildFn := buildPathItemOperationModel
	buildPathItemOperationModel = func(_ *yaml.Node, _ interface{}) error {
		return errors.New("model boom")
	}
	defer func() {
		buildPathItemOperationModel = origBuildFn
	}()

	yml := `get:
  description: hi`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var n PathItem
	err := low.BuildModel(&idxNode, &n)
	assert.NoError(t, err)

	err = n.Build(context.Background(), nil, idxNode.Content[0], idx)
	assert.Error(t, err)
	assert.ErrorContains(t, err, "model boom")
}

func TestPathItem_Build_NonMappingOperations(t *testing.T) {
	yml := `get: null
put:
post: ~
delete: nope
head: []
options: ''
patch: {}`

	var idxNode yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(yml), &idxNode))
	idx := index.NewSpecIndex(&idxNode)

	var n PathItem
	require.NoError(t, low.BuildModel(idxNode.Content[0], &n))
	require.NoError(t, n.Build(context.Background(), nil, idxNode.Content[0], idx))

	assert.True(t, n.Get.IsEmpty())
	assert.True(t, n.Put.IsEmpty())
	assert.True(t, n.Post.IsEmpty())
	assert.True(t, n.Delete.IsEmpty())
	assert.True(t, n.Head.IsEmpty())
	assert.True(t, n.Options.IsEmpty())

	// an empty mapping is an operation, just an empty one.
	require.False(t, n.Patch.IsEmpty())
	assert.NotNil(t, n.Patch.Value)
}

func TestPathItem_Hash(t *testing.T) {
	yml := `get:
  description: get me up
put:
  description: put me out
post:
  description: post me there
delete:
  description: delete me please
options:
  description: whats on the menu
parameters:
  - name: fishy
    location: sea
head:
  description: meta me up
patch:
  description: I got a boo boo
x-winter: is coming`

	var idxNode yaml.Node
	_ = yaml.Unmarshal([]byte(yml), &idxNode)
	idx := index.NewSpecIndex(&idxNode)

	var n PathItem
	_ = low.BuildModel(idxNode.Content[0], &n)
	_ = n.Build(context.Background(), nil, idxNode.Content[0], idx)

	yml2 := `post:
  description: post me there
put:
  description: put me out
delete:
  description: delete me please
options:
  description: whats on the menu
patch:
  description: I got a boo boo
head:
  description: meta me up
x-winter: is coming
get:
  description: get me up
parameters:
  - name: fishy
    location: sea`

	var idxNode2 yaml.Node
	_ = yaml.Unmarshal([]byte(yml2), &idxNode2)
	idx2 := index.NewSpecIndex(&idxNode2)

	var n2 PathItem
	_ = low.BuildModel(idxNode2.Content[0], &n2)
	_ = n2.Build(context.Background(), nil, idxNode2.Content[0], idx2)

	// hash
	assert.Equal(t, n.Hash(), n2.Hash())
	assert.Equal(t, 1, orderedmap.Len(n.GetExtensions()))
}

// a value that starts with `x-`, or mentions `$ref`, is not a key. It must not skip the entry
// after it, be read as the path item's `$ref`, or index past the end of the mapping.
func TestPathItem_Build_ValueThatLooksLikeAKey_KeepsNextEntry(t *testing.T) {
	cases := map[string]string{
		"extension value first":         "x-note: x-internal\nget:\n  description: kept",
		"extension value after a field": "parameters: []\nx-a: X-b\nget:\n  description: kept",
		"extension value mentions $ref": "x-note: see $ref\nget:\n  description: kept",
		"last value mentions $ref":      "get:\n  description: kept\nx-note: see $ref",
	}
	for name, yml := range cases {
		t.Run(name, func(t *testing.T) {
			var idxNode yaml.Node
			require.NoError(t, yaml.Unmarshal([]byte(yml), &idxNode))
			idx := index.NewSpecIndex(&idxNode)

			var n PathItem
			require.NoError(t, low.BuildModel(idxNode.Content[0], &n))
			require.NoError(t, n.Build(context.Background(), nil, idxNode.Content[0], idx))

			require.NotNil(t, n.Get.Value)
			assert.Equal(t, "kept", n.Get.Value.Description.Value)
			assert.Empty(t, n.Ref.Value)
		})
	}
}

// One bad operation ends the build. The others being built at the time must still be able to finish.
func TestPathItem_Build_Error_LeavesNoGoroutines(t *testing.T) {
	const bad = "{parameters: [{$ref: break}]}"
	yml := "get: " + bad + "\nput: " + bad + "\npost: " + bad + "\ndelete: {description: ok}\nhead: {description: ok}"

	var idxNode yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(yml), &idxNode))
	idx := index.NewSpecIndex(&idxNode)

	before := runtime.NumGoroutine()
	require.Error(t, new(PathItem).Build(context.Background(), nil, idxNode.Content[0], idx))
	waitForGoroutines(t, before)
}
