// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"strings"
	"testing"

	"github.com/pb33f/testify/require"
)

func TestSharedExampleCounts(t *testing.T) {
	const doc = `openapi: 3.1.0
info: {title: Products, version: 1.0.0}
paths:
  /products:
    get:
      responses:
        '200':
          description: response
          content:
            application/json:
              examples:
                first: {$ref: '#/components/examples/Parcel'}
                second: {$ref: '#/components/examples/Parcel'}
                single: {value: inline}
components:
  examples:
    Parcel: {value: {weight: 1}}
    Unused: {value: {weight: 1}}
    Other: {value: {weight: 2}}
`
	after := strings.ReplaceAll(doc, "weight: 1", "weight: 3")
	changes := compareUsageDocuments(t, doc, after)
	require.Len(t, changes.GetAllChanges(), 1)
	require.Equal(t, 1, changes.TotalChanges())
	require.Zero(t, changes.TotalBreakingChanges())
	require.Contains(t, changes.ComponentsChanges.GetExampleChanges(), "Parcel")
	require.Equal(t, "value", changes.GetAllChanges()[0].Property)
	require.Nil(t, compareUsageDocuments(t, doc, doc))
	after = strings.Replace(doc, "examples/Parcel", "examples/Other", 1)
	changes = compareUsageDocuments(t, doc, strings.Replace(after, "value: inline", "value: revised", 1))
	require.Len(t, changes.GetAllChanges(), 2)
	require.Equal(t, 2, changes.PathsChanges.TotalChanges())
	require.Empty(t, changes.ComponentsChanges.GetExampleChanges())
}
