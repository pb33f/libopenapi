// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/testify/require"
)

func TestTraceSeparatesLocalConstraintsAndPolarity(t *testing.T) {
	start, other := &yaml.Node{}, &yaml.Node{}
	v := &useVertex{}
	scratch := traceScratch{marks: make([]traceMark, 1)}
	for _, r := range []contractRoute{
		{scope: start, nested: true},
		{scope: start, nested: true, uncertain: true},
		{scope: start, nested: true, negated: true},
		{scope: other, nested: true},
		{scope: start},
	} {
		require.False(t, scratch.seen(v, start, r))
		require.True(t, scratch.seen(v, start, r))
	}
	require.Equal(t, []int{0}, scratch.touched)
}

func TestReferencedPropertiesRetainAllUses(t *testing.T) {
	doc := func(bound int) string {
		var b strings.Builder
		b.WriteString("openapi: 3.1.0\ninfo: {title: Inventory, version: '1'}\npaths:\n")
		for i := 0; i < 16; i++ {
			fmt.Fprintf(&b, `  /stocks/%02d:
    post:
      requestBody:
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Stock'}
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Stock'}
`, i)
		}
		fmt.Fprintf(&b, `components:
  schemas:
    Stock:
      type: object
      properties:
        count: {type: integer, maximum: %d}
        location: {$ref: '#/components/schemas/Location'}
    Location:
      type: object
      properties:
        code: {type: string, maxLength: %d}
`, bound, bound)
		return b.String()
	}
	left, right := buildUsageDocument(t, doc(10)), buildUsageDocument(t, doc(8))
	changes := CompareDocuments(left, right).GetAllChanges()
	require.Len(t, changes, 2)
	for _, ch := range changes {
		uses := ch.GetUses()
		require.Len(t, uses, 32)
		want := []string{"#/components/schemas/Stock"}
		if ch.Property == "maxLength" {
			want = append(want, "#/components/schemas/Location")
		}
		for i, u := range uses {
			require.Contains(t, u.At, fmt.Sprintf("/paths/~1stocks~1%02d/post/", i/2))
			require.Equal(t, want, u.References)
			require.Equal(t, len(u.References), cap(u.References))
			require.Equal(t, narrower, u.Effect)
			require.Equal(t, i%2 == 0, u.Breaking)
			require.Equal(t, *u.Context.OriginalLine, *u.Context.NewLine)
			if i > 0 {
				require.Greater(t, *u.Context.NewLine, *uses[i-1].Context.NewLine)
			}
		}
	}
	// Reuse the inputs and mutate the new report. Previous results must
	// still own their locations and complete reference chains.
	again := CompareDocuments(left, right).GetAllChanges()
	for _, ch := range again {
		for _, u := range ch.GetUses() {
			u.References[0] = "modified"
			*u.Context.NewLine = -1
		}
	}
	for _, ch := range changes {
		for _, u := range ch.GetUses() {
			require.Equal(t, "#/components/schemas/Stock", u.References[0])
			require.Positive(t, *u.Context.NewLine)
		}
	}
}
