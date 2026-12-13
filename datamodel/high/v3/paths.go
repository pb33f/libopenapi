// Copyright 2022 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package v3

import (
	"fmt"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel"
	"github.com/pb33f/libopenapi/datamodel/high"
	"github.com/pb33f/libopenapi/datamodel/low"
	v3low "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/orderedmap"
	"github.com/pb33f/libopenapi/utils"
)

// Paths represents a high-level OpenAPI 3+ Paths object, that is backed by a low-level one.
//
// Holds the relative paths to the individual endpoints and their operations. The path is appended to the URL from the
// Server Object in order to construct the full URL. The Paths MAY be empty, due to Access Control List (ACL)
// constraints.
//   - https://spec.openapis.org/oas/v3.1.0#paths-object
type Paths struct {
	PathItems  *orderedmap.Map[string, *PathItem]  `json:"-" yaml:"-"`
	Extensions *orderedmap.Map[string, *yaml.Node] `json:"-" yaml:"-"`
	low        *v3low.Paths
}

// NewPaths creates a new high-level instance of Paths from a low-level one.
func NewPaths(paths *v3low.Paths) *Paths {
	p := new(Paths)
	p.low = paths
	p.Extensions = high.ExtractExtensions(paths.Extensions)
	items := orderedmap.New[string, *PathItem]()

	type pathItemResult struct {
		key   string
		value *PathItem
	}

	translateFunc := func(pair orderedmap.Pair[low.KeyReference[string], low.ValueReference[*v3low.PathItem]]) (pathItemResult, error) {
		return pathItemResult{key: pair.Key().Value, value: NewPathItem(pair.Value().Value)}, nil
	}
	resultFunc := func(value pathItemResult) error {
		items.Set(value.key, value.value)
		return nil
	}
	_ = datamodel.TranslateMapParallel[low.KeyReference[string], low.ValueReference[*v3low.PathItem], pathItemResult](
		paths.PathItems, translateFunc, resultFunc,
	)
	p.PathItems = items
	return p
}

// GoLow returns the low-level Paths instance used to create the high-level one.
func (p *Paths) GoLow() *v3low.Paths {
	return p.low
}

// GoLowUntyped will return the low-level Paths instance that was used to create the high-level one, with no type
func (p *Paths) GoLowUntyped() any {
	return p.low
}

// Render will return a YAML representation of the Paths object as a byte slice.
func (p *Paths) Render() ([]byte, error) {
	return yaml.Marshal(p)
}

func (p *Paths) RenderInline() ([]byte, error) {
	d, _ := p.MarshalYAMLInline()
	return yaml.Marshal(d)
}

// MarshalYAML will create a ready to render YAML representation of the Paths object.
func (p *Paths) MarshalYAML() (interface{}, error) {
	return p.renderPathItems(false, nil)
}

func (p *Paths) MarshalYAMLInline() (interface{}, error) {
	return p.marshalYAMLInlineWithContext(nil)
}

// MarshalYAMLInlineWithContext renders paths with a shared inline render context.
func (p *Paths) MarshalYAMLInlineWithContext(ctx any) (interface{}, error) {
	return p.marshalYAMLInlineWithContext(ctx)
}

func (p *Paths) marshalYAMLInlineWithContext(ctx any) (interface{}, error) {
	return p.renderPathItems(true, ctx)
}

func (p *Paths) renderPathItems(inline bool, ctx any) (*yaml.Node, error) {
	var root *yaml.Node
	if p.low != nil {
		root = p.low.RootNode
	}
	nb := high.NewNodeBuilder(p, p.low)
	nb.Resolve = inline
	nb.RenderContext = ctx
	return renderPathMapping(root, p.PathItems, nb.Render(), inline, ctx, "path")
}

// renderPathMapping follows the parsed mapping order, including extensions and
// merged keys, then renders added entries in their respective maps' order.
func renderPathMapping(root *yaml.Node, items *orderedmap.Map[string, *PathItem], extensions *yaml.Node, inline bool, ctx any, label string) (*yaml.Node, error) {
	type entry struct {
		key       *yaml.Node
		item      *PathItem
		extension *yaml.Node
	}

	var entries []entry
	byKey := make(map[string][]int)
	for i := 0; i+1 < len(extensions.Content); i += 2 {
		key, value := extensions.Content[i], extensions.Content[i+1]
		byKey[key.Value] = append(byKey[key.Value], len(entries))
		entries = append(entries, entry{key: key, extension: value})
	}
	for key, item := range items.FromOldest() {
		if item != nil {
			byKey[key] = append(byKey[key], len(entries))
			entries = append(entries, entry{key: utils.CreateStringNode(key), item: item})
		}
	}

	m := utils.CreateEmptyMapNode()
	appendEntry := func(e entry) error {
		value := e.extension
		if e.item != nil {
			var rendered any
			var err error
			if inline && ctx != nil {
				rendered, err = e.item.MarshalYAMLInlineWithContext(ctx)
			} else if inline {
				rendered, err = e.item.MarshalYAMLInline()
			} else {
				rendered, err = e.item.MarshalYAML()
			}
			if err != nil {
				return fmt.Errorf("failed to render %s %q: %w", label, e.key.Value, err)
			}
			value = rendered.(*yaml.Node)
		}
		m.Content = append(m.Content, e.key, value)
		return nil
	}

	if root != nil {
		for i := 0; i+1 < len(root.Content); i += 2 {
			key := root.Content[i]
			for _, index := range byKey[key.Value] {
				e := entries[index]
				e.key.Style = key.Style
				if err := appendEntry(e); err != nil {
					return nil, err
				}
				entries[index] = entry{}
			}
			delete(byKey, key.Value)
		}
	}
	for _, e := range entries {
		if e.key != nil {
			if err := appendEntry(e); err != nil {
				return nil, err
			}
		}
	}
	return m, nil
}
