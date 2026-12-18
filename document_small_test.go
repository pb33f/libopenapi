// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package libopenapi

import (
	"strings"
	"testing"

	"github.com/pb33f/testify/require"
)

const smallOrderAPI = `openapi: 3.1.0
info: {title: Orders, version: '1'}
paths:
  /orders:
    get:
      operationId: listOrders
      parameters:
        - $ref: '#/components/parameters/limit'
      responses:
        '200': {description: OK}
    post:
      operationId: placeOrder
      responses:
        '201': {description: Created}
components:
  parameters:
    limit:
      name: limit
      in: query
      schema: {type: integer, minimum: 1}
  schemas:
    Order: {type: object}
`

func TestSmallAndPaddedDocumentBuildSameModel(t *testing.T) {
	for _, padding := range []int{0, 8192} {
		doc, err := NewDocument([]byte(smallOrderAPI + "#" + strings.Repeat(" ", padding)))
		require.NoError(t, err)
		t.Cleanup(doc.Release)
		model, err := doc.BuildV3Model()
		require.NoError(t, err)
		idx := model.Model.GoLow().Index
		require.Equal(t, 2, idx.GetOperationCount())
		require.Equal(t, 1, idx.GetComponentSchemaCount())
		require.Equal(t, 1, idx.GetComponentParameterCount())
		require.Len(t, idx.GetMappedReferences(), 1)
		item := model.Model.Paths.PathItems.GetOrZero("/orders")
		require.Nil(t, item.Put)
		require.Equal(t, "listOrders", item.Get.OperationId)
		require.Equal(t, "placeOrder", item.Post.OperationId)
		require.Len(t, item.Get.Parameters, 1)
		require.Equal(t, "limit", item.Get.Parameters[0].Name)
		require.Equal(t, 1, model.Model.Components.Schemas.Len())
		require.Equal(t, 1, model.Model.Components.Parameters.Len())
	}
}

func BenchmarkBuildSmallOrderAPI(b *testing.B) {
	src := []byte(smallOrderAPI)
	b.ReportAllocs()
	for b.Loop() {
		doc, err := NewDocument(src)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := doc.BuildV3Model(); err != nil {
			b.Fatal(err)
		}
		doc.Release()
	}
}
