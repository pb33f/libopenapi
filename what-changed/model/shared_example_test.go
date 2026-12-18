// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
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
	require.Nil(t, changes.PathsChanges)
	withSibling := strings.Replace(doc, "  /products:", "  /other: {get: {responses: {'200': {description: old}}}}\n  /products:", 1)
	other := strings.Replace(strings.ReplaceAll(withSibling, "weight: 1", "weight: 3"), "description: old", "description: next", 1)
	together := compareUsageDocuments(t, withSibling, other)
	require.Len(t, together.PathsChanges.PathItemsChanges, 1)
	require.Contains(t, together.PathsChanges.PathItemsChanges, "/other")
	require.Equal(t, 2, together.TotalChanges())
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

func TestExampleMapRulesAndSharedParents(t *testing.T) {
	defer ResetActiveBreakingRulesConfig()
	rules := new(BreakingRulesConfig)
	rules.Merge(GenerateDefaultBreakingRules())
	rules.Merge(&BreakingRulesConfig{MediaType: &MediaTypeRules{Examples: rule(true, true, true)}})
	SetActiveBreakingRulesConfig(rules)
	before := usageSpec(usageResponseOnly, "    Widget: {}\n  examples:\n    Box: {value: 1}")
	left, right := buildUsageDocument(t, before), buildUsageDocument(t, strings.Replace(before, "value: 1", "value: 2", 1))
	a, b := left.Components.Value.Examples.Value, right.Components.Value.Examples.Value
	var rows []*Change
	edits := CheckExampleMapForChangesWithRules(a, b, &rows, PropExamples, CompMediaType, PropExamples)
	require.Equal(t, 1, edits["Box"].TotalBreakingChanges())
	edits = CheckExampleMapForChangesWithNilSupportAndRules(a, nil, &rows, PropExamples, CompMediaType, PropExamples)
	require.Equal(t, 1, edits["Box"].TotalBreakingChanges())
	d := newDocumentComparison(left, right)
	defer d.release()
	old, next := a.First().Value().Value, b.First().Value().Value
	require.Nil(t, d.compareExample(CompParameter)(old, next))
	owned := d.indexes.examples.changes["Box"]
	require.Zero(t, owned.TotalBreakingChanges())
	require.Nil(t, d.compareExample(CompMediaType)(old, next))
	require.Equal(t, 1, owned.TotalBreakingChanges())
	require.Equal(t, 1, d.compareExample(CompMediaType)(nil, next).TotalChanges())
	require.Equal(t, "17", toString(17))
}

func TestSharedExampleWithChangedCallbackSibling(t *testing.T) {
	const left = `openapi: 3.1.0
info: {title: Ledger, version: '1'}
paths:
  /subscribe:
    post:
      callbacks:
        refresh:
          '{$request.body#/a}':
            post:
              requestBody:
                content:
                  application/json:
                    examples:
                      sample: {$ref: '#/components/examples/Box'}
              responses: {'204': {description: done}}
          '{$request.body#/b}':
            post:
              responses: {'204': {description: first}}
      responses: {'204': {description: ok}}
components:
  examples:
    Box: {value: 1}
`
	right := strings.NewReplacer("value: 1", "value: 3", "description: first", "description: next").Replace(left)
	changes := compareUsageDocuments(t, left, right)
	require.Equal(t, 2, changes.TotalChanges())
	require.Zero(t, changes.TotalBreakingChanges())
	callbacks := changes.PathsChanges.PathItemsChanges["/subscribe"].PostChanges.CallbackChanges["refresh"]
	require.Len(t, callbacks.ExpressionChanges, 1)
	require.Contains(t, callbacks.ExpressionChanges, "{$request.body#/b}")
}

func TestDelegatedHeaderAndParameterExamplesLeaveNoPathEdits(t *testing.T) {
	before := usageSpec(`      parameters:
        - name: cursor
          in: query
          schema: {type: string}
          examples: {sample: {$ref: '#/components/examples/Cursor'}}
      responses:
        '200':
          description: ok
          headers:
            X-Cursor:
              schema: {type: string}
              examples: {sample: {$ref: '#/components/examples/Cursor'}}`, `    Widget: {}
  examples:
    Cursor: {value: abc}`)
	report := compareUsageDocuments(t, before, strings.Replace(before, "value: abc", "value: def", 1))
	require.Nil(t, report.PathsChanges)
	require.Equal(t, 1, report.TotalChanges())
	require.Contains(t, report.ComponentsChanges.GetExampleChanges(), "Cursor")
}
