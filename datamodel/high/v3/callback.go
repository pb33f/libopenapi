// Copyright 2022 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package v3

import (
	"context"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/high"
	"github.com/pb33f/libopenapi/datamodel/low"
	lowmodel "github.com/pb33f/libopenapi/datamodel/low"
	lowv3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/orderedmap"
	"github.com/pb33f/libopenapi/utils"
)

// buildLowCallback builds a low-level Callback from a resolved YAML node.
func buildLowCallback(node *yaml.Node, idx *index.SpecIndex) (*lowv3.Callback, error) {
	var cb lowv3.Callback
	_ = lowmodel.BuildModel(node, &cb)
	if err := cb.Build(context.Background(), nil, node, idx); err != nil {
		return nil, err
	}
	return &cb, nil
}

// Callback represents a high-level Callback object for OpenAPI 3+.
//
// A map of possible out-of band callbacks related to the parent operation. Each value in the map is a
// PathItem Object that describes a set of requests that may be initiated by the API provider and the expected
// responses. The key value used to identify the path item object is an expression, evaluated at runtime,
// that identifies a URL to use for the callback operation.
//   - https://spec.openapis.org/oas/v3.1.0#callback-object
type Callback struct {
	Reference  string                              `json:"$ref,omitempty" yaml:"$ref,omitempty"`
	Expression *orderedmap.Map[string, *PathItem]  `json:"-" yaml:"-"`
	Extensions *orderedmap.Map[string, *yaml.Node] `json:"-" yaml:"-"`
	low        *lowv3.Callback
}

// NewCallback creates a new high-level callback from a low-level one.
func NewCallback(lowCallback *lowv3.Callback) *Callback {
	n := new(Callback)
	n.low = lowCallback
	n.Expression = low.FromReferenceMapWithFunc(lowCallback.Expression, NewPathItem)
	n.Extensions = high.ExtractExtensions(lowCallback.Extensions)
	return n
}

// GoLow returns the low-level Callback instance used to create the high-level one.
func (c *Callback) GoLow() *lowv3.Callback {
	return c.low
}

// GoLowUntyped will return the low-level Callback instance that was used to create the high-level one, with no type
func (c *Callback) GoLowUntyped() any {
	return c.low
}

// IsReference returns true if this Callback is a reference to another Callback definition.
func (c *Callback) IsReference() bool {
	return c.Reference != ""
}

// GetReference returns the reference string if this is a reference Callback.
func (c *Callback) GetReference() string {
	return c.Reference
}

// Render will return a YAML representation of the Callback object as a byte slice.
func (c *Callback) Render() ([]byte, error) {
	return yaml.Marshal(c)
}

// RenderInline will return an YAML representation of the Callback object as a byte slice with references resolved.
func (c *Callback) RenderInline() ([]byte, error) {
	d, _ := c.MarshalYAMLInline()
	return yaml.Marshal(d)
}

// MarshalYAML will create a ready to render YAML representation of the Paths object.
func (c *Callback) MarshalYAML() (interface{}, error) {
	// Handle reference-only callback
	if c.Reference != "" {
		return utils.CreateRefNode(c.Reference), nil
	}
	return c.renderPathItems(false, nil)
}

// MarshalYAMLInline will create a ready to render YAML representation of the Callback object,
// with all references resolved inline.
func (c *Callback) MarshalYAMLInline() (interface{}, error) {
	return c.marshalYAMLInlineInternal(nil)
}

// MarshalYAMLInlineWithContext will create a ready to render YAML representation of the Callback object,
// resolving any references inline where possible. Uses the provided context for cycle detection.
// The ctx parameter should be *base.InlineRenderContext but is typed as any to satisfy the
// high.RenderableInlineWithContext interface without import cycles.
func (c *Callback) MarshalYAMLInlineWithContext(ctx any) (interface{}, error) {
	return c.marshalYAMLInlineInternal(ctx)
}

func (c *Callback) marshalYAMLInlineInternal(ctx any) (interface{}, error) {
	// reference-only objects render as $ref nodes
	if c.Reference != "" {
		return utils.CreateRefNode(c.Reference), nil
	}

	// resolve external reference if present
	if c.low != nil {
		result, err := high.ResolveExternalRef(c.low, buildLowCallback, NewCallback)
		if err != nil {
			return nil, err
		}
		if result.Resolved {
			// recursively render the resolved callback
			return result.High.marshalYAMLInlineInternal(ctx)
		}
	}

	return c.renderPathItems(true, ctx)
}

func (c *Callback) renderPathItems(inline bool, ctx any) (*yaml.Node, error) {
	var root *yaml.Node
	if c.low != nil {
		root = c.low.RootNode
	}
	nb := high.NewNodeBuilder(c, c.low)
	nb.Resolve = inline
	nb.RenderContext = ctx
	return renderPathMapping(root, c.Expression, nb.Render(), inline, ctx, "callback path")
}

// CreateCallbackRef creates a Callback that renders as a $ref to another callback definition.
// This is useful when building OpenAPI specs programmatically and you want to reference
// a callback defined in components/callbacks rather than inlining the full definition.
//
// Example:
//
//	cb := v3.CreateCallbackRef("#/components/callbacks/WebhookCallback")
//
// Renders as:
//
//	$ref: '#/components/callbacks/WebhookCallback'
func CreateCallbackRef(ref string) *Callback {
	return &Callback{Reference: ref}
}
