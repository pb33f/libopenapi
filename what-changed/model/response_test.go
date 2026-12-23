// Copyright 2022 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low"
	"github.com/pb33f/libopenapi/datamodel/low/v2"
	"github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/orderedmap"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

func TestCompareResponse_V2(t *testing.T) {
	// Clear hash cache to ensure deterministic results in concurrent test environments
	low.ClearHashCache()
	left := `description: response
schema:
  type: string
headers:
  thing:
    description: a header
examples:
  bam: alam
server:
  url: https://example.com
x-toot: poot`
	right := left

	var lNode, rNode yaml.Node
	_ = yaml.Unmarshal([]byte(left), &lNode)
	_ = yaml.Unmarshal([]byte(right), &rNode)

	// create low level objects
	var lDoc v2.Response
	var rDoc v2.Response
	_ = low.BuildModel(lNode.Content[0], &lDoc)
	_ = low.BuildModel(rNode.Content[0], &rDoc)
	_ = lDoc.Build(context.Background(), nil, lNode.Content[0], nil)
	_ = rDoc.Build(context.Background(), nil, rNode.Content[0], nil)

	extChanges := CompareResponse(&lDoc, &rDoc)
	assert.Nil(t, extChanges)
	assert.Nil(t, CompareResponseV2(&lDoc, &rDoc))
}

func TestCompareResponse_V2_Modify(t *testing.T) {
	// Clear hash cache to ensure deterministic results in concurrent test environments
	low.ClearHashCache()
	left := `description: response
schema:
  type: string
headers:
  thing:
    description: a header
examples:
  bam: alam`

	right := `description: response changed
schema:
  type: int
headers:
  thing:
    description: a header changed
examples:
  bam: alabama
x-toot: poot`

	var lNode, rNode yaml.Node
	_ = yaml.Unmarshal([]byte(left), &lNode)
	_ = yaml.Unmarshal([]byte(right), &rNode)

	// create low level objects
	var lDoc v2.Response
	var rDoc v2.Response
	_ = low.BuildModel(lNode.Content[0], &lDoc)
	_ = low.BuildModel(rNode.Content[0], &rDoc)
	_ = lDoc.Build(context.Background(), nil, lNode.Content[0], nil)
	_ = rDoc.Build(context.Background(), nil, rNode.Content[0], nil)

	extChanges := CompareResponse(&lDoc, &rDoc)
	assert.Equal(t, 5, extChanges.TotalChanges())
	assert.Len(t, extChanges.GetAllChanges(), 5)
	assert.Equal(t, 1, extChanges.TotalBreakingChanges())
}

func TestCompareResponse_V2_Add(t *testing.T) {
	// Clear hash cache to ensure deterministic results in concurrent test environments
	low.ClearHashCache()
	left := `description: response
headers:
  thing:
    description: a header`

	right := `description: response
schema:
  type: int
headers:
  thing:
    description: a header
examples:
  bam: alam`

	var lNode, rNode yaml.Node
	_ = yaml.Unmarshal([]byte(left), &lNode)
	_ = yaml.Unmarshal([]byte(right), &rNode)

	// create low level objects
	var lDoc v2.Response
	var rDoc v2.Response
	_ = low.BuildModel(lNode.Content[0], &lDoc)
	_ = low.BuildModel(rNode.Content[0], &rDoc)
	_ = lDoc.Build(context.Background(), nil, lNode.Content[0], nil)
	_ = rDoc.Build(context.Background(), nil, rNode.Content[0], nil)

	extChanges := CompareResponse(&lDoc, &rDoc)
	assert.Equal(t, 2, extChanges.TotalChanges())
	assert.Len(t, extChanges.GetAllChanges(), 2)
	assert.Equal(t, 1, extChanges.TotalBreakingChanges())
}

func TestCompareResponse_V2_Remove(t *testing.T) {
	// Clear hash cache to ensure deterministic results in concurrent test environments
	low.ClearHashCache()
	left := `description: response
headers:
  thing:
    description: a header`

	right := `description: response
schema:
  type: int
headers:
  thing:
    description: a header
examples:
  bam: alabama`

	var lNode, rNode yaml.Node
	_ = yaml.Unmarshal([]byte(left), &lNode)
	_ = yaml.Unmarshal([]byte(right), &rNode)

	// create low level objects
	var lDoc v2.Response
	var rDoc v2.Response
	_ = low.BuildModel(lNode.Content[0], &lDoc)
	_ = low.BuildModel(rNode.Content[0], &rDoc)
	_ = lDoc.Build(context.Background(), nil, lNode.Content[0], nil)
	_ = rDoc.Build(context.Background(), nil, rNode.Content[0], nil)

	extChanges := CompareResponse(&rDoc, &lDoc)
	assert.Equal(t, 2, extChanges.TotalChanges())
	assert.Len(t, extChanges.GetAllChanges(), 2)
	assert.Equal(t, 1, extChanges.TotalBreakingChanges())
}

// a change to a single header is a change to the response, x- prefixed header names included.
func TestCompareResponse_V2_HeaderOnly(t *testing.T) {
	cases := map[string][2]string{
		"header modified":    {"thing:\n    type: string", "thing:\n    type: integer"},
		"x- header modified": {"x-rate-limit:\n    type: integer", "x-rate-limit:\n    type: string"},
	}
	for name, headers := range cases {
		t.Run(name, func(t *testing.T) {
			low.ClearHashCache()
			var lNode, rNode yaml.Node
			_ = yaml.Unmarshal([]byte("description: response\nheaders:\n  "+headers[0]), &lNode)
			_ = yaml.Unmarshal([]byte("description: response\nheaders:\n  "+headers[1]), &rNode)

			var lDoc v2.Response
			var rDoc v2.Response
			_ = low.BuildModel(lNode.Content[0], &lDoc)
			_ = low.BuildModel(rNode.Content[0], &rDoc)
			_ = lDoc.Build(context.Background(), nil, lNode.Content[0], nil)
			_ = rDoc.Build(context.Background(), nil, rNode.Content[0], nil)

			extChanges := CompareResponse(&lDoc, &rDoc)
			require.NotNil(t, extChanges)
			assert.Equal(t, 1, extChanges.TotalChanges())
			assert.Len(t, extChanges.HeadersChanges, 1)
		})
	}
}

func TestMatchHeaderNames(t *testing.T) {
	headers := func(names ...string) *orderedmap.Map[low.KeyReference[string], low.ValueReference[string]] {
		m := orderedmap.New[low.KeyReference[string], low.ValueReference[string]]()
		for _, name := range names {
			m.Set(low.KeyReference[string]{Value: name}, low.ValueReference[string]{Value: name})
		}
		return m
	}
	tests := []struct {
		name        string
		left, right []string
		want        []string
	}{
		{"case only", []string{"X-Foo"}, []string{"x-foo"}, []string{"X-Foo"}},
		{"new name kept", []string{"X-Foo"}, []string{"X-Bar", "x-foo"}, []string{"X-Bar", "X-Foo"}},
		{"second right spelling", []string{"X-Foo"}, []string{"X-Foo", "x-foo"}, []string{"X-Foo", "x-foo"}},
		{"second left spelling", []string{"X-Foo", "x-foo"}, []string{"x-foo"}, []string{"x-foo"}},
		{"second left spelling, reversed", []string{"x-foo", "X-Foo"}, []string{"x-foo"}, []string{"x-foo"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for k := range matchHeaderNames(headers(tt.left...), headers(tt.right...)).KeysFromOldest() {
				got = append(got, k.Value)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestCompareResponse_HeaderNameCase(t *testing.T) {
	build := func(t *testing.T, swagger bool, headers ...string) any {
		var spec strings.Builder
		spec.WriteString("description: ok\nheaders:\n")
		for _, h := range headers {
			name, typ, _ := strings.Cut(h, ":")
			if swagger {
				fmt.Fprintf(&spec, "  %s: {type: %s}\n", name, typ)
			} else {
				fmt.Fprintf(&spec, "  %s: {schema: {type: %s}}\n", name, typ)
			}
		}
		var node yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(spec.String()), &node))
		if swagger {
			var r v2.Response
			require.NoError(t, low.BuildModel(node.Content[0], &r))
			require.NoError(t, r.Build(context.Background(), nil, node.Content[0], nil))
			return &r
		}
		var r v3.Response
		require.NoError(t, low.BuildModel(node.Content[0], &r))
		require.NoError(t, r.Build(context.Background(), nil, node.Content[0], nil))
		return &r
	}
	tests := []struct {
		name        string
		left, right []string
		changes     int
	}{
		{"case only", []string{"X-Foo:string"}, []string{"x-foo:string"}, 0},
		{"two spellings, types swapped", []string{"X-Foo:string", "x-foo:integer"}, []string{"x-foo:string", "X-Foo:integer"}, 2},
	}
	for _, swagger := range []bool{true, false} {
		for _, tt := range tests {
			t.Run(fmt.Sprintf("swagger=%v/%s", swagger, tt.name), func(t *testing.T) {
				low.ClearHashCache()
				changes := CompareResponse(build(t, swagger, tt.left...), build(t, swagger, tt.right...))
				if tt.changes == 0 {
					assert.Nil(t, changes)
					return
				}
				require.NotNil(t, changes)
				assert.Equal(t, tt.changes, changes.TotalChanges())
			})
		}
	}
}

func TestCompareResponse_V3(t *testing.T) {
	// Clear hash cache to ensure deterministic results in concurrent test environments
	low.ClearHashCache()
	left := `description: response
content:
  application/json:
    schema:
      type: string
headers:
  thing:
    description: a header
links:
  aLink:
    operationId: oneTwoThree
x-toot: poot`
	right := left

	var lNode, rNode yaml.Node
	_ = yaml.Unmarshal([]byte(left), &lNode)
	_ = yaml.Unmarshal([]byte(right), &rNode)

	// create low level objects
	var lDoc v3.Response
	var rDoc v3.Response
	_ = low.BuildModel(lNode.Content[0], &lDoc)
	_ = low.BuildModel(rNode.Content[0], &rDoc)
	_ = lDoc.Build(context.Background(), nil, lNode.Content[0], nil)
	_ = rDoc.Build(context.Background(), nil, rNode.Content[0], nil)

	extChanges := CompareResponse(&lDoc, &rDoc)
	assert.Nil(t, extChanges)
}

func TestCompareResponse_V3_OpenAPI32_Summary(t *testing.T) {
	// Clear hash cache to ensure deterministic results in concurrent test environments
	low.ClearHashCache()

	// Test OpenAPI 3.2 summary field changes
	left := `summary: Original summary
description: response description
content:
  application/json:
    schema:
      type: object`

	right := `summary: Updated summary
description: response description
content:
  application/json:
    schema:
      type: object`

	var lNode, rNode yaml.Node
	_ = yaml.Unmarshal([]byte(left), &lNode)
	_ = yaml.Unmarshal([]byte(right), &rNode)

	// create low level objects
	var lDoc v3.Response
	var rDoc v3.Response
	_ = low.BuildModel(lNode.Content[0], &lDoc)
	_ = low.BuildModel(rNode.Content[0], &rDoc)
	_ = lDoc.Build(context.Background(), nil, lNode.Content[0], nil)
	_ = rDoc.Build(context.Background(), nil, rNode.Content[0], nil)

	changes := CompareResponse(&lDoc, &rDoc)

	assert.NotNil(t, changes)
	assert.Equal(t, 1, changes.TotalChanges())
	assert.Equal(t, 0, changes.TotalBreakingChanges()) // Summary changes are non-breaking

	// Verify it's a summary field change
	allChanges := changes.GetAllChanges()
	assert.Len(t, allChanges, 1)
	assert.Equal(t, "summary", allChanges[0].Property)
	assert.Equal(t, Modified, allChanges[0].ChangeType)
	assert.Equal(t, "Original summary", allChanges[0].Original)
	assert.Equal(t, "Updated summary", allChanges[0].New)
}

func TestCompareResponse_V3_OpenAPI32_Summary_Add(t *testing.T) {
	// Clear hash cache to ensure deterministic results in concurrent test environments
	low.ClearHashCache()

	// Test adding summary field
	left := `description: response description
content:
  application/json:
    schema:
      type: object`

	right := `summary: New summary added
description: response description
content:
  application/json:
    schema:
      type: object`

	var lNode, rNode yaml.Node
	_ = yaml.Unmarshal([]byte(left), &lNode)
	_ = yaml.Unmarshal([]byte(right), &rNode)

	// create low level objects
	var lDoc v3.Response
	var rDoc v3.Response
	_ = low.BuildModel(lNode.Content[0], &lDoc)
	_ = low.BuildModel(rNode.Content[0], &rDoc)
	_ = lDoc.Build(context.Background(), nil, lNode.Content[0], nil)
	_ = rDoc.Build(context.Background(), nil, rNode.Content[0], nil)

	changes := CompareResponse(&lDoc, &rDoc)

	assert.NotNil(t, changes)
	assert.Equal(t, 1, changes.TotalChanges())
	assert.Equal(t, 0, changes.TotalBreakingChanges()) // Adding summary is non-breaking

	// Verify it's a summary field addition
	allChanges := changes.GetAllChanges()
	assert.Len(t, allChanges, 1)
	assert.Equal(t, "summary", allChanges[0].Property)
	assert.Equal(t, PropertyAdded, allChanges[0].ChangeType)
	assert.Equal(t, "", allChanges[0].Original) // Empty string when field doesn't exist
	assert.Equal(t, "New summary added", allChanges[0].New)
}

func TestCompareResponse_V3_Modify(t *testing.T) {
	// Clear hash cache to ensure deterministic results in concurrent test environments
	low.ClearHashCache()
	left := `description: response
content:
  application/json:
    schema:
      type: string
headers:
  thing:
    description: a header
links:
  aLink:
    operationId: oneTwoThree
server:
  url: https://pb33f.io
x-toot: poot`

	right := `links:
  aLink:
    operationId: oneTwoThreeFour
content:
  application/json:
    schema:
      type: int
description: response change
headers:
  thing:
    description: a header changed
x-toot: pooty`

	var lNode, rNode yaml.Node
	_ = yaml.Unmarshal([]byte(left), &lNode)
	_ = yaml.Unmarshal([]byte(right), &rNode)

	// create low level objects
	var lDoc v3.Response
	var rDoc v3.Response
	_ = low.BuildModel(lNode.Content[0], &lDoc)
	_ = low.BuildModel(rNode.Content[0], &rDoc)
	_ = lDoc.Build(context.Background(), nil, lNode.Content[0], nil)
	_ = rDoc.Build(context.Background(), nil, rNode.Content[0], nil)

	extChanges := CompareResponse(&lDoc, &rDoc)

	assert.Equal(t, 5, extChanges.TotalChanges())
	assert.Len(t, extChanges.GetAllChanges(), 5)
	assert.Equal(t, 2, extChanges.TotalBreakingChanges())
}

func TestCompareResponse_V3_BreakingExtensionRemovalCounted(t *testing.T) {
	low.ClearHashCache()

	left := `description: response
x-summary: legacy summary
content:
  application/json:
    schema:
      type: string`

	right := `description: response
content:
  application/json:
    schema:
      type: string`

	var lNode, rNode yaml.Node
	_ = yaml.Unmarshal([]byte(left), &lNode)
	_ = yaml.Unmarshal([]byte(right), &rNode)

	var lDoc v3.Response
	var rDoc v3.Response
	_ = low.BuildModel(lNode.Content[0], &lDoc)
	_ = low.BuildModel(rNode.Content[0], &rDoc)
	_ = lDoc.Build(context.Background(), nil, lNode.Content[0], nil)
	_ = rDoc.Build(context.Background(), nil, rNode.Content[0], nil)

	changes := CompareResponse(&lDoc, &rDoc)
	assert.NotNil(t, changes)
	assert.Equal(t, 1, changes.TotalChanges())
	assert.Equal(t, 1, changes.TotalBreakingChanges())
	assert.NotNil(t, changes.ExtensionChanges)
	assert.Equal(t, 1, changes.ExtensionChanges.TotalBreakingChanges())
}
