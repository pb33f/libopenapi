// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package overlay

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

// The paths in an overlay can be written to run for hours. The caller's context ends
// them, and whatever else the actions do.
func TestApplyWithContext_Stops(t *testing.T) {
	hostile := "$" + strings.Repeat("..*", 12) + "[?@.z]"
	deep := "openapi: 3.1.0\nx: " + strings.Repeat(`{"a":[1,`, 40) + "1" + strings.Repeat("]}", 40) + "\n"
	doubling := strings.Repeat("  - {target: $.x, copy: $.x}\n", 64)
	wide := "openapi: 3.1.0\nx: [" + strings.Repeat("{a: 1, b: 2, c: 3},", 5000) + "{}]\n"

	for name, test := range map[string]struct{ document, actions string }{
		"update target":       {deep, fmt.Sprintf("  - {target: '%s', update: {b: 1}}\n", hostile)},
		"remove target":       {deep, fmt.Sprintf("  - {target: '%s', remove: true}\n", hostile)},
		"copy source":         {deep, fmt.Sprintf("  - {target: $.x, copy: '%s'}\n", hostile)},
		"a later action":      {deep, fmt.Sprintf("  - {target: $.x, update: {b: 1}}\n  - {target: '%s', update: {b: 1}}\n", hostile)},
		"growing copies":      {"openapi: 3.1.0\nx: [1, 2]\n", doubling},
		"many targets":        {wide, "  - {target: '$.x[*]', copy: $}\n"},
		"nothing left to run": {deep, "  - {target: $.x, update: {b: 1}}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			ov := parseOverlay(t, "overlay: 1.1.0\ninfo: {title: t, version: 1.0.0}\nactions:\n"+test.actions)
			limit := 50 * time.Millisecond
			if name == "nothing left to run" {
				limit = 0
			}
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			defer cancel()
			started := time.Now()
			result, err := ApplyWithContext(ctx, []byte(test.document), ov)
			assert.Nil(t, result)
			assert.ErrorIs(t, err, context.DeadlineExceeded)
			assert.NotErrorIs(t, err, ErrCopyTypeMismatch)
			var overlayErr *OverlayError
			require.ErrorAs(t, err, &overlayErr)
			assert.Contains(t, ov.Actions, overlayErr.Action)
			assert.Less(t, time.Since(started), 5*time.Second)
		})
	}
}

func TestApplyWithContext_SameAsApply(t *testing.T) {
	document := []byte("openapi: 3.1.0\ninfo: {title: a, version: 1.0.0}\nx: [{id: 1}, {id: 2, y: true}]\n")
	for name, actions := range map[string]string{
		"update":        "  - {target: $.info, update: {title: b}}\n",
		"remove":        "  - {target: '$.x[?@.y]', remove: true}\n",
		"copy":          "  - {target: '$.x[0]', copy: '$.x[1]'}\n",
		"zero nodes":    "  - {target: $.nope, update: {title: b}}\n",
		"wrong path":    "  - {target: '$.x[', update: {title: b}}\n",
		"copy mismatch": "  - {target: $.info, copy: $.x}\n",
		"copy nothing":  "  - {target: $.info, copy: $.nope}\n",
	} {
		t.Run(name, func(t *testing.T) {
			ov := parseOverlay(t, "overlay: 1.1.0\ninfo: {title: t, version: 1.0.0}\nactions:\n"+actions)
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			want, wantErr := Apply(document, ov)
			got, err := ApplyWithContext(ctx, document, ov)
			assert.Equal(t, wantErr, err)
			assert.Equal(t, want, got)
			if name == "copy mismatch" {
				assert.ErrorIs(t, err, ErrCopyTypeMismatch)
				assert.ErrorIs(t, err, ErrIncompatibleUpdate)
			}
		})
	}
}

// countedContext ends when it is asked for the last time that it allows.
type countedContext struct {
	context.Context
	asked, allowed int
}

func (c *countedContext) Err() error {
	if c.asked++; c.asked > c.allowed {
		return context.DeadlineExceeded
	}
	return nil
}

// Whenever time runs out, also while the result is being written, there is no result.
func TestApplyWithContext_NoResultAfterTheDeadline(t *testing.T) {
	ov := parseOverlay(t, "overlay: 1.1.0\ninfo: {title: t, version: 1.0.0}\nactions:\n  - {target: $.x, update: {b: 1}}\n  - {target: $.x.b, remove: true}\n")
	document := []byte("openapi: 3.1.0\nx: {a: 1}\n")
	enough := &countedContext{Context: context.Background(), allowed: 1 << 20}
	_, err := ApplyWithContext(enough, document, ov)
	require.NoError(t, err)
	require.Greater(t, enough.asked, 2)
	for allowed := range enough.asked {
		result, err := ApplyWithContext(&countedContext{Context: context.Background(), allowed: allowed}, document, ov)
		assert.Nil(t, result)
		assert.ErrorIs(t, err, context.DeadlineExceeded)
	}
}
