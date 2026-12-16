// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"fmt"
	"strings"
	"testing"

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
