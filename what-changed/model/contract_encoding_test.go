// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/testify/require"
)

func TestMultipartContentTypes(t *testing.T) {
	const op = `      requestBody:
        content:
          multipart/form-data:
            schema: {type: object, required: [notes], properties: {notes: {type: string}}}
            encoding:
              notes: {%s}
      responses:
        '204': {description: ok}`
	field := func(s string) string { return "contentType: '" + s + "'" }
	build := func(s string) string {
		return strings.Replace(usageSpec(fmt.Sprintf(op, s), "    Widget: {}"), "3.1.0", "3.1.1", 1)
	}
	for _, tc := range []struct{ old, next, change string }{
		{field("text/plain"), field("text/*"), wider},
		{field("text/plain, text/csv"), field("text/plain"), narrower},
		{field("text/plain, text/csv"), field("TEXT/CSV, text/plain"), equivalent},
		{field("text/plain"), "", equivalent},
		{field("text/plain"), field("application/json"), replaced},
		{field("text/plain; charset=utf-8"), field("text/plain; charset=UTF-8"), equivalent},
		{field("text/plain"), field(`text/plain; name="a,b"`), narrower},
		{field("*/*"), field("image/*"), narrower},
		{field("text/plain"), field("invalid"), unknownEffect},
	} {
		c := compareUsageDocuments(t, build(tc.old), build(tc.next))
		require.Equal(t, 1, c.TotalChanges())
		ch := c.GetAllChanges()[0]
		require.Len(t, ch.GetUses(), 1)
		u := ch.GetUses()[0]
		require.Equal(t, "/paths/~1widgets/post/requestBody/content/multipart~1form-data/encoding/notes", u.At)
		require.Equal(t, tc.change, u.Effect)
		require.Equal(t, tc.change == narrower || tc.change == replaced || tc.change == unknownEffect, ch.Breaking)
	}
	for _, s := range []string{"style: form, ", "explode: false, ", "allowReserved: false, "} {
		c := compareUsageDocuments(t, build(s+field("text/*")), build(s+field("text/plain")))
		require.Equal(t, 1, c.TotalChanges())
		require.Zero(t, c.TotalBreakingChanges())
	}
}

func TestStreamedResponseParts(t *testing.T) {
	const op = `      responses:
        '200':
          description: ok
          content:
            application/x-ndjson:
              itemSchema: {type: string, enum: [east%s]}
            multipart/mixed:
              itemSchema: {type: string}
              itemEncoding: {contentType: 'text/%s'}`
	build := func(extra, part string) string {
		return strings.Replace(usageSpec(fmt.Sprintf(op, extra, part), "    Widget: {}"), "3.1.0", "3.2.0", 1)
	}
	a, b := build("", "plain"), build(", west", "*")
	c := compareUsageDocuments(t, a, b)
	require.Equal(t, 2, c.TotalBreakingChanges())
	for _, ch := range c.GetAllChanges() {
		require.Len(t, ch.GetUses(), 1)
		require.Equal(t, "output", ch.GetUses()[0].Flow)
		require.Equal(t, wider, ch.GetUses()[0].Effect)
	}
	require.Zero(t, compareUsageDocuments(t, b, a).TotalBreakingChanges())
}

func TestMultipartDefaultBehindReferences(t *testing.T) {
	const op = `      requestBody:
        content:
          multipart/form-data:
            schema: {$ref: '#/components/schemas/Widget'}
            encoding:
              notes: {contentType: text/plain}
      responses:
        '204': {description: ok}`
	const defs = `    Widget:
      type: object
      properties:
        notes: {$ref: '#/components/schemas/Notes'}
    Notes: {type: array, items: {$ref: '#/components/schemas/Note'}}
    Note: {type: string}`
	a := usageSpec(op, defs)
	b := strings.Replace(a, "contentType: text/plain", "", 1)
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		c := compareUsageDocuments(t, pair[0], pair[1])
		require.Equal(t, 1, c.TotalChanges())
		require.Equal(t, equivalent, c.GetAllChanges()[0].GetUses()[0].Effect)
		require.Zero(t, c.TotalBreakingChanges())
	}
}

func TestPartMediaDefaults(t *testing.T) {
	for _, tc := range []struct{ key, name, content, want string }{
		{"encoding", "note", "schema: {properties: {note: {type: array, items: {type: string, contentEncoding: base64}}}}", "application/octet-stream"},
		{"encoding", "note", "schema: {properties: {note: {type: object}}}", "application/json"},
		{"encoding", "note", "schema: {properties: {note: {enum: [a,b]}}}", ""},
		{"encoding", "note", "schema: {properties: {note: {type: 'null'}}}", ""},
		{"encoding", "note", "schema: {properties: {note: {$ref: '#/Widget', type: string}}}", ""},
		{"encoding", "missing", "schema: {type: object}", ""},
		{"itemEncoding", "", "itemSchema: {type: number}", "text/plain"},
		{"itemEncoding", "", "schema: {items: {type: object}}", "application/json"},
		{"prefixEncoding", "1", "schema: {prefixItems: [{type: number}, {type: array}]}", "application/json"},
		{"prefixEncoding", "2", "schema: {prefixItems: [{type: number}]}", ""},
	} {
		site := useSite{useOrigin: &useOrigin{graph: &contractIndex{}, part: useEdge{parent: &useVertex{node: contractNode(t, tc.content)}, key: tc.key, name: tc.name}}}
		require.Equal(t, parseMediaRanges(tc.want), site.partTypes(&v3.Encoding{}), tc.content)
	}
}

func TestPartMediaConservativeDefaults(t *testing.T) {
	ref := contractNode(t, "{$ref: '#/Widget'}")
	graph := &contractIndex{targets: map[*yaml.Node]*yaml.Node{ref.Content[1]: ref}}
	a := useSite{useOrigin: &useOrigin{graph: graph, media: "multipart/form-data"}}
	require.Nil(t, a.partSchema(ref))
	require.Empty(t, a.partTypes(&v3.Encoding{}))
	b := useSite{useOrigin: &useOrigin{graph: graph, media: "application/json"}}
	require.Empty(t, encodingEffect(a, b, nil, nil))
	var explicit v3.Encoding
	explicit.Explode.ValueNode = contractNode(t, "false")
	require.Equal(t, unknownEffect, encodingEffect(a, a, &explicit, &v3.Encoding{}))
	types := parseMediaRanges(`text/plain; name="a\",b", text/csv`)
	require.Len(t, types, 2)
	require.Equal(t, `a",b`, types[0].parameters["name"])
}
