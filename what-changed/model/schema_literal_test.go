// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"fmt"
	"testing"

	"github.com/pb33f/libopenapi/datamodel/low/base"
	"github.com/pb33f/testify/require"
)

func TestSchemaLiteralEdits(t *testing.T) {
	proxy := func(schema string) *base.SchemaProxy {
		return buildUsageDocument(t, usageSpec(usageRequestOnly, "    Widget: {"+schema+"}")).Components.Value.FindSchema("Widget").Value
	}
	for _, tt := range []struct{ old, next, oldJSON, newJSON string }{
		{"'true'", "true", `"true"`, "true"},
		{"'null'", "null", `"null"`, "null"},
		{"'1'", "1", `"1"`, "1"},
		{"[1, 2]", "[2, 1]", "[1,2]", "[2,1]"},
		{"{code: [true]}", "{code: ['true']}", `{"code":[true]}`, `{"code":["true"]}`},
		{"18014398509481985", "18014398509481984", "18014398509481985", "18014398509481984"},
	} {
		diff := CompareSchemas(proxy("enum: ["+tt.old+"]"), proxy("enum: ["+tt.next+"]"))
		require.NotNil(t, diff)
		require.Len(t, diff.Changes, 2)
		require.Equal(t, tt.newJSON, diff.Changes[0].NewEncoded)
		require.NotNil(t, diff.Changes[0].Context.NewColumn)
		require.Equal(t, tt.oldJSON, diff.Changes[1].OriginalEncoded)
		require.NotNil(t, diff.Changes[1].Context.OriginalColumn)
	}
	require.Nil(t, CompareSchemas(proxy("enum: [{a: 1, b: false}, 100]"), proxy("enum: [1.0e+2, {b: false, a: 1.0}]")))
	for _, key := range []string{"maximum", "minimum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf"} {
		diff := CompareSchemas(proxy(key+": 18014398509481985"), proxy(key+": 18014398509481984"))
		require.NotNil(t, diff)
		require.Len(t, diff.Changes, 1)
		require.Equal(t, "18014398509481985", diff.Changes[0].Original)
		require.Equal(t, "18014398509481984", diff.Changes[0].New)
		require.Nil(t, CompareSchemas(proxy(key+": 100"), proxy(key+": 1.0e+2")))
		require.Equal(t, 1, CompareSchemas(proxy(key+": 100, description: old"), proxy(key+": 1.0e+2, description: new")).TotalChanges())
	}
}

func TestCompareLargeJSONExponents(t *testing.T) {
	doc := func(value string) string {
		return `{"openapi":"3.1.0","info":{"title":"Metrics","version":"1"},"paths":{"/metrics":{"post":{"requestBody":{"content":{"application/json":{"schema":{"type":"number","maximum":` + value + `}}}},"responses":{"204":{"description":"ok"}}}}}}`
	}
	for _, tt := range []struct{ a, b string }{{"1e310", "1e309"}, {"1e-399", "1e-400"}, {"1e90000000", "1e80000000"}} {
		ch := compareUsageDocuments(t, doc(tt.a), doc(tt.b))
		require.NotNil(t, ch)
		require.Equal(t, 1, ch.TotalBreakingChanges())
		require.Equal(t, tt.a, ch.GetAllChanges()[0].Original)
		require.Equal(t, tt.b, ch.GetAllChanges()[0].New)
	}
}

func TestOverflowTokenIsNumericInSchemaHashes(t *testing.T) {
	for _, field := range []string{`"enum":[%s]`, `"examples":[%s]`, `"const":%s`, `"default":%s`} {
		doc := func(token string) string {
			return fmt.Sprintf(`{"openapi":"3.1.0","info":{"title":"Limits","version":"1"},"paths":{"/item":{"post":{"requestBody":{"content":{"application/json":{"schema":{%s}}}},"responses":{"204":{"description":"ok"}}}}}}`, fmt.Sprintf(field, token))
		}
		require.Nil(t, compareUsageDocuments(t, doc("1e400"), doc("10e399")), field)
		change := compareUsageDocuments(t, doc("1e400"), doc(`"1e400"`))
		require.NotNil(t, change, field)
		require.NotZero(t, change.TotalChanges())
	}
}
