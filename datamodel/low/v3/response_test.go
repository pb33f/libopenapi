// Copyright 2022 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package v3

import (
	"context"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/orderedmap"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

// cleanHashCacheForTest clears the hash cache and sets up cleanup for individual tests
func cleanHashCacheForTest(t *testing.T) {
	low.ClearHashCache()
	t.Cleanup(func() {
		low.ClearHashCache()
	})
}

func TestResponses_Build(t *testing.T) {
	cleanHashCacheForTest(t)

	yml := `"200":
  summary: success response
  description: some response
  headers:
    header1:
      description: some header
  content:
    nice/rice:
      schema:
        type: string
        description: this is some content.
  links:
    someLink:
      description: a link
  x-gut: rot
x-shoes: old
default:
  summary: default summary
  description: default response`

	var idxNode yaml.Node
	_ = yaml.Unmarshal([]byte(yml), &idxNode)
	idx := index.NewSpecIndex(&idxNode)

	var n Responses
	err := low.BuildModel(&idxNode, &n)
	assert.NoError(t, err)

	err = n.Build(context.Background(), nil, idxNode.Content[0], idx)

	assert.NotNil(t, n.GetRootNode())
	assert.Nil(t, n.GetKeyNode())
	assert.NotNil(t, n.GetIndex())
	assert.NotNil(t, n.GetContext())

	assert.NoError(t, err)
	assert.Equal(t, "default summary", n.Default.Value.Summary.Value)
	assert.Equal(t, "default response", n.Default.Value.Description.Value)

	ok := n.FindResponseByCode("200")
	assert.NotNil(t, ok.Value)
	assert.Equal(t, "success response", ok.Value.Summary.Value)
	assert.Equal(t, "some response", ok.Value.Description.Value)
	assert.NotNil(t, ok.Value.GetKeyNode())

	var xGut string
	_ = ok.Value.FindExtension("x-gut").Value.Decode(&xGut)
	assert.Equal(t, "rot", xGut)

	con := ok.Value.FindContent("nice/rice")
	assert.NotNil(t, con.Value)
	assert.Equal(t, "this is some content.", con.Value.Schema.Value.Schema().Description.Value)

	head := ok.Value.FindHeader("header1")
	assert.NotNil(t, head.Value)
	assert.Equal(t, "some header", head.Value.Description.Value)

	link := ok.Value.FindLink("someLink")
	assert.NotNil(t, link.Value)
	assert.Equal(t, "a link", link.Value.Description.Value)

	// check hash - updated to include summary fields
	// Hash will be different now that summary is included
	hashString := low.GenerateHashString(&n)
	assert.NotEmpty(t, hashString)
	// Verify hash is consistent
	assert.Equal(t, hashString, low.GenerateHashString(&n))
}

func TestResponse_OpenAPI32_Summary(t *testing.T) {
	cleanHashCacheForTest(t)

	// Test OpenAPI 3.2 Response with summary field
	yml := `summary: Success response summary
description: Detailed description of the response
headers:
  X-Rate-Limit:
    description: Rate limit header
content:
  application/json:
    schema:
      type: object
      properties:
        message:
          type: string`

	var idxNode yaml.Node
	_ = yaml.Unmarshal([]byte(yml), &idxNode)
	idx := index.NewSpecIndex(&idxNode)

	var response Response
	err := low.BuildModel(idxNode.Content[0], &response)
	assert.NoError(t, err)

	err = response.Build(context.Background(), nil, idxNode.Content[0], idx)
	assert.NoError(t, err)

	// Verify summary field is populated
	assert.Equal(t, "Success response summary", response.Summary.Value)
	assert.Equal(t, "Detailed description of the response", response.Description.Value)
	assert.NotNil(t, response.Summary.ValueNode)
	assert.NotNil(t, response.Description.ValueNode)

	// Verify summary is included in hash
	hash1 := response.Hash()
	response.Summary.Value = "Modified summary"
	hash2 := response.Hash()
	assert.NotEqual(t, hash1, hash2, "Hash should change when summary changes")
}

func TestResponse_Build_ScalarRoot(t *testing.T) {
	var scalar yaml.Node
	_ = yaml.Unmarshal([]byte("hello"), &scalar)

	var r Response
	err := low.BuildModel(scalar.Content[0], &r)
	assert.NoError(t, err)

	err = r.Build(context.Background(), nil, scalar.Content[0], nil)
	assert.NoError(t, err)

	nodes := r.GetNodes()
	assert.Len(t, nodes[scalar.Content[0].Line], 1)
	assert.Equal(t, "hello", nodes[scalar.Content[0].Line][0].Value)
}

func TestResponse_Build_PreservesMergeOverrides(t *testing.T) {
	cleanHashCacheForTest(t)

	yml := `getServer: &getServer
  description: "Get one specific server"
  content:
    application/json:
      schema:
        type: string
updateServer:
  <<: *getServer
  description: "Original response has a description that I expected to be overrode by this"
  headers:
    X-RateLimit-Limit:
      schema:
        type: integer
      description: This header will not appear.`

	var idxNode yaml.Node
	_ = yaml.Unmarshal([]byte(yml), &idxNode)
	idx := index.NewSpecIndex(&idxNode)

	updateKeyNode := idxNode.Content[0].Content[2]
	updateValueNode := idxNode.Content[0].Content[3]

	var response Response
	err := low.BuildModel(updateValueNode, &response)
	require.NoError(t, err)
	assert.Equal(t, "Original response has a description that I expected to be overrode by this", response.Description.Value)

	err = response.Build(context.Background(), updateKeyNode, updateValueNode, idx)
	require.NoError(t, err)
	assert.Equal(t, "Original response has a description that I expected to be overrode by this", response.Description.Value)

	header := response.FindHeader("X-RateLimit-Limit")
	require.NotNil(t, header)
	require.NotNil(t, header.Value)
	assert.Equal(t, "This header will not appear.", header.Value.Description.Value)

	content := response.FindContent("application/json")
	require.NotNil(t, content)
	require.NotNil(t, content.Value)
}

func TestResponses_NoDefault(t *testing.T) {
	cleanHashCacheForTest(t)
	yml := `"200":
  description: some response
  headers:
    header1: 
      description: some header
  content: 
    nice/rice:
      schema:
        type: string
        description: this is some content.
  links:
    someLink:
      description: a link
  x-gut: rot    
x-shoes: old`

	var idxNode yaml.Node
	_ = yaml.Unmarshal([]byte(yml), &idxNode)
	idx := index.NewSpecIndex(&idxNode)

	var n Responses
	err := low.BuildModel(&idxNode, &n)
	assert.NoError(t, err)

	err = n.Build(context.Background(), nil, idxNode.Content[0], idx)
	assert.NoError(t, err)

	// check hash - maphash uses random seed per process, so just test non-empty
	assert.NotEmpty(t, low.GenerateHashString(&n))

	assert.Equal(t, 1, orderedmap.Len(n.FindResponseByCode("200").Value.GetExtensions()))
	assert.Equal(t, 1, orderedmap.Len(n.GetExtensions()))
}

func TestResponses_Build_FailCodes_WrongType(t *testing.T) {
	cleanHashCacheForTest(t)
	yml := `- "200":
  $ref: #bork`

	var idxNode yaml.Node
	_ = yaml.Unmarshal([]byte(yml), &idxNode)
	idx := index.NewSpecIndex(&idxNode)

	var n Responses
	err := low.BuildModel(&idxNode, &n)
	assert.NoError(t, err)

	err = n.Build(context.Background(), nil, idxNode.Content[0], idx)
	assert.Error(t, err)
}

func TestResponses_Build_FailCodes(t *testing.T) {
	cleanHashCacheForTest(t)
	yml := `"200":
  $ref: #bork`

	var idxNode yaml.Node
	_ = yaml.Unmarshal([]byte(yml), &idxNode)
	idx := index.NewSpecIndex(&idxNode)

	var n Responses
	err := low.BuildModel(&idxNode, &n)
	assert.NoError(t, err)

	err = n.Build(context.Background(), nil, idxNode.Content[0], idx)
	assert.Error(t, err)
}

func TestResponses_Build_FailDefault(t *testing.T) {
	cleanHashCacheForTest(t)
	yml := `- default`

	var idxNode yaml.Node
	_ = yaml.Unmarshal([]byte(yml), &idxNode)
	idx := index.NewSpecIndex(&idxNode)

	var n Responses
	err := low.BuildModel(&idxNode, &n)
	assert.NoError(t, err)

	err = n.Build(context.Background(), nil, idxNode.Content[0], idx)
	assert.Error(t, err)
}

func TestResponses_Build_FailBadHeader(t *testing.T) {
	cleanHashCacheForTest(t)
	yml := `"200":
  headers:
    header1: 
      $ref: borko`

	var idxNode yaml.Node
	_ = yaml.Unmarshal([]byte(yml), &idxNode)
	idx := index.NewSpecIndex(&idxNode)

	var n Responses
	err := low.BuildModel(&idxNode, &n)
	assert.NoError(t, err)

	err = n.Build(context.Background(), nil, idxNode.Content[0], idx)
	assert.Error(t, err)
}

func TestResponses_Build_FailBadContent(t *testing.T) {
	cleanHashCacheForTest(t)
	yml := `"200":
  content:
    flim/flam: 
      $ref: borko`

	var idxNode yaml.Node
	_ = yaml.Unmarshal([]byte(yml), &idxNode)
	idx := index.NewSpecIndex(&idxNode)

	var n Responses
	err := low.BuildModel(&idxNode, &n)
	assert.NoError(t, err)

	err = n.Build(context.Background(), nil, idxNode.Content[0], idx)
	assert.Error(t, err)
}

func TestResponses_Build_FailBadLinks(t *testing.T) {
	cleanHashCacheForTest(t)
	yml := `"200":
  links:
    aLink: 
      $ref: borko`

	var idxNode yaml.Node
	_ = yaml.Unmarshal([]byte(yml), &idxNode)
	idx := index.NewSpecIndex(&idxNode)

	var n Responses
	err := low.BuildModel(&idxNode, &n)
	assert.NoError(t, err)

	err = n.Build(context.Background(), nil, idxNode.Content[0], idx)
	assert.Error(t, err)
}

func TestResponses_Build_ScalarRoot(t *testing.T) {
	var scalar yaml.Node
	_ = yaml.Unmarshal([]byte("hello"), &scalar)

	var n Responses
	err := low.BuildModel(scalar.Content[0], &n)
	assert.NoError(t, err)

	err = n.Build(context.Background(), nil, scalar.Content[0], nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "vn node is not a map")

	nodes := n.GetNodes()
	assert.Len(t, nodes[scalar.Content[0].Line], 1)
	assert.Equal(t, "hello", nodes[scalar.Content[0].Line][0].Value)
}

func TestResponses_Build_AllowXPrefixHeader(t *testing.T) {
	cleanHashCacheForTest(t)
	yml := `"200":
  headers:
    x-header1:
      schema:
        type: string`

	var idxNode yaml.Node
	_ = yaml.Unmarshal([]byte(yml), &idxNode)
	idx := index.NewSpecIndex(&idxNode)

	var n Responses
	err := low.BuildModel(&idxNode, &n)
	assert.NoError(t, err)

	err = n.Build(context.Background(), nil, idxNode.Content[0], idx)
	assert.NoError(t, err)

	assert.Equal(t, "string",
		n.FindResponseByCode("200").Value.FindHeader("x-header1").Value.Schema.Value.Schema().Type.Value.A)
	assert.NotNil(t, n.FindResponseByCode("200").GetValue().GetRootNode())
}

func TestResponse_Hash(t *testing.T) {

	cleanHashCacheForTest(t)

	yml := `description: nice toast
headers:
  heady:
    description: a header
  handy:
    description: a handy
content:
  nice/toast:
    schema: 
      type: int
  nice/roast:
    schema: 
      type: int
x-jam: toast
x-ham: jam
links: 
  linky:
    operationId: one two toast`

	var idxNode yaml.Node
	_ = yaml.Unmarshal([]byte(yml), &idxNode)
	idx := index.NewSpecIndex(&idxNode)

	var n Response
	_ = low.BuildModel(idxNode.Content[0], &n)
	_ = n.Build(context.Background(), nil, idxNode.Content[0], idx)

	yml2 := `description: nice toast
x-ham: jam
headers:
  heady:
    description: a header
  handy:
    description: a handy
content:
  nice/toast:
    schema: 
      type: int
  nice/roast:
    schema: 
      type: int
x-jam: toast
links: 
  linky:
    operationId: one two toast`

	var idxNode2 yaml.Node
	_ = yaml.Unmarshal([]byte(yml2), &idxNode2)
	idx2 := index.NewSpecIndex(&idxNode2)

	var n2 Response
	_ = low.BuildModel(idxNode2.Content[0], &n2)
	_ = n2.Build(context.Background(), nil, idxNode2.Content[0], idx2)

	// hash
	assert.Equal(t, n.Hash(), n2.Hash())
	assert.NotNil(t, n.GetIndex())
	assert.NotNil(t, n.GetContext())
}

//
//func TestResponses_Default(t *testing.T) {
//
//	yml := `"200":
//  description: some response
//  headers:
//    header1:
//      description: some header
//  content:
//    nice/rice:
//      schema:
//        type: string
//        description: this is some content.
//  links:
//    someLink:
//      description: a link
//  x-gut: rot
//default:
//  description: default response`
//
//	var idxNode yaml.Node
//	_ = yaml.Unmarshal([]byte(yml), &idxNode)
//	idx := index.NewSpecIndex(&idxNode)
//
//	var n Responses
//	err := low.BuildModel(&idxNode, &n)
//	assert.NoError(t, err)
//
//	err = n.Build(idxNode.Content[0], idx)
//	assert.NoError(t, err)
//	assert.Equal(t, "default response", n.Default.Value.Description.Value)
//
//	ok := n.FindResponseByCode("200")
//	assert.NotNil(t, ok.Value)
//	assert.Equal(t, "some response", ok.Value.Description.Value)
//	assert.Equal(t, "rot", ok.Value.FindExtension("x-gut").Value)
//
//	con := ok.Value.FindContent("nice/rice")
//	assert.NotNil(t, con.Value)
//	assert.Equal(t, "this is some content.", con.Value.Schema.Value.Schema().Description.Value)
//
//	head := ok.Value.FindHeader("header1")
//	assert.NotNil(t, head.Value)
//	assert.Equal(t, "some header", head.Value.Description.Value)
//
//	link := ok.Value.FindLink("someLink")
//	assert.NotNil(t, link.Value)
//	assert.Equal(t, "a link", link.Value.Description.Value)
//
//}

func TestResponses_Build_AliasedCodeKeepsAuthoredLocation(t *testing.T) {
	cleanHashCacheForTest(t)
	yml := `x-keys:
  names:
    &code '200': anchor
responses:
  '404':
    description: not found
  # aliased response code
  *code :
    description: ok`

	var idxNode yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(yml), &idxNode))
	idx := index.NewSpecIndex(&idxNode)
	root := idxNode.Content[0].Content[3]

	var n Responses
	require.NoError(t, low.BuildModel(root, &n))
	require.NoError(t, n.Build(context.Background(), nil, root, idx))

	resp := n.FindResponseByCode("200")
	require.NotNil(t, resp)
	assert.Equal(t, "ok", resp.Value.Description.Value)
	// the alias key resolves to the anchored code, but locations point at the authored key
	assert.Equal(t, 8, resp.Value.GetKeyNode().Line)

	var found bool
	for k := range n.Codes.KeysFromOldest() {
		if k.Value == "200" {
			found = true
			assert.Equal(t, 8, k.KeyNode.Line)
		}
	}
	assert.True(t, found)
}

func TestResponses_Build_AliasedExtensionAndMergeOverride(t *testing.T) {
	cleanHashCacheForTest(t)
	yml := `x-keys:
  names:
    &ext x-thing: anchor
    &code '200': anchor
x-base: &base
  '200':
    description: merged
responses:
  <<: *base
  *ext : extension
  *code :
    description: local`

	var idxNode yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(yml), &idxNode))
	idx := index.NewSpecIndex(&idxNode)
	root := idxNode.Content[0].Content[5]

	var n Responses
	require.NoError(t, low.BuildModel(root, &n))
	require.NoError(t, n.Build(context.Background(), nil, root, idx))

	// the aliased x- key is an extension, not a response code
	var exts []string
	for k, v := range n.GetExtensions().FromOldest() {
		exts = append(exts, k.Value+"="+v.Value.Value)
	}
	assert.Equal(t, []string{"x-thing=extension"}, exts)

	// the local aliased code overrides the merged one, leaving a single 200
	var codes []string
	for k := range n.Codes.KeysFromOldest() {
		codes = append(codes, k.Value)
	}
	assert.Equal(t, []string{"200"}, codes)
	assert.Equal(t, "local", n.FindResponseByCode("200").Value.Description.Value)
}

func BenchmarkResponse_Hash(b *testing.B) {
	names := []string{"X-Rate-Limit", "X-Rate-Limit-Remaining", "X-Rate-Limit-Reset", "ETag", "Location", "Retry-After"}
	headers := "headers:\n"
	for _, name := range names {
		headers += "  " + name + ":\n    schema:\n      type: string\n"
	}

	for _, bm := range []struct{ name, yml string }{
		{"mixed case headers", headers},
		{"lower case headers", strings.ToLower(headers)},
		{"no headers", "description: ok"},
	} {
		b.Run(bm.name, func(b *testing.B) {
			var rootNode yaml.Node
			if err := yaml.Unmarshal([]byte(bm.yml), &rootNode); err != nil {
				b.Fatal(err)
			}
			root := rootNode.Content[0]
			var r Response
			if err := low.BuildModel(root, &r); err != nil {
				b.Fatal(err)
			}
			if err := r.Build(context.Background(), nil, root, index.NewSpecIndex(&rootNode)); err != nil {
				b.Fatal(err)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = r.Hash()
			}
		})
	}
}
