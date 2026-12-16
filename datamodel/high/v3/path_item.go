// Copyright 2022 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package v3

import (
	"context"
	"reflect"
	"slices"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/high"
	"github.com/pb33f/libopenapi/datamodel/low"
	lowmodel "github.com/pb33f/libopenapi/datamodel/low"
	lowV3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/orderedmap"
	"github.com/pb33f/libopenapi/utils"
)

// buildLowPathItem builds a low-level PathItem from a resolved YAML node.
func buildLowPathItem(node *yaml.Node, idx *index.SpecIndex) (*lowV3.PathItem, error) {
	var pi lowV3.PathItem
	lowmodel.BuildModel(node, &pi)
	if err := pi.Build(context.Background(), nil, node, idx); err != nil {
		return nil, err
	}
	return &pi, nil
}

// PathItem represents a high-level OpenAPI 3+ PathItem object backed by a low-level one.
//
// Describes the operations available on a single path. A Path Item MAY be empty, due to ACL constraints.
// The path itself is still exposed to the documentation viewer but they will not know which operations and parameters
// are available.
//   - https://spec.openapis.org/oas/v3.1.0#path-item-object
type PathItem struct {
	Reference            string                              `json:"$ref,omitempty" yaml:"$ref,omitempty"`
	Description          string                              `json:"description,omitempty" yaml:"description,omitempty"`
	Summary              string                              `json:"summary,omitempty" yaml:"summary,omitempty"`
	Get                  *Operation                          `json:"get,omitempty" yaml:"get,omitempty"`
	Put                  *Operation                          `json:"put,omitempty" yaml:"put,omitempty"`
	Post                 *Operation                          `json:"post,omitempty" yaml:"post,omitempty"`
	Delete               *Operation                          `json:"delete,omitempty" yaml:"delete,omitempty"`
	Options              *Operation                          `json:"options,omitempty" yaml:"options,omitempty"`
	Head                 *Operation                          `json:"head,omitempty" yaml:"head,omitempty"`
	Patch                *Operation                          `json:"patch,omitempty" yaml:"patch,omitempty"`
	Trace                *Operation                          `json:"trace,omitempty" yaml:"trace,omitempty"`
	Query                *Operation                          `json:"query,omitempty" yaml:"query,omitempty"`
	AdditionalOperations *orderedmap.Map[string, *Operation] `json:"additionalOperations,omitempty" yaml:"additionalOperations,omitempty"` // OpenAPI 3.2+ additional operations
	Servers              []*Server                           `json:"servers,omitempty" yaml:"servers,omitempty"`
	Parameters           []*Parameter                        `json:"parameters,omitempty" yaml:"parameters,omitempty"`
	Extensions           *orderedmap.Map[string, *yaml.Node] `json:"-" yaml:"-"`
	low                  *lowV3.PathItem
}

// NewPathItem creates a new high-level PathItem instance from a low-level one.
func NewPathItem(pathItem *lowV3.PathItem) *PathItem {
	pi := new(PathItem)
	pi.low = pathItem
	pi.Description = pathItem.Description.Value
	pi.Summary = pathItem.Summary.Value
	pi.Extensions = high.ExtractExtensions(pathItem.Extensions)
	var servers []*Server
	for _, ser := range pathItem.Servers.Value {
		servers = append(servers, NewServer(ser.Value))
	}
	pi.Servers = servers

	// Paths are already translated in parallel. Build only the operations present.
	build := func(op *lowV3.Operation) *Operation {
		if op == nil {
			return nil
		}
		return NewOperation(op)
	}
	pi.Get = build(pathItem.Get.Value)
	pi.Put = build(pathItem.Put.Value)
	pi.Post = build(pathItem.Post.Value)
	pi.Delete = build(pathItem.Delete.Value)
	pi.Options = build(pathItem.Options.Value)
	pi.Head = build(pathItem.Head.Value)
	pi.Patch = build(pathItem.Patch.Value)
	pi.Trace = build(pathItem.Trace.Value)
	pi.Query = build(pathItem.Query.Value)

	if !pathItem.Parameters.IsEmpty() {
		params := make([]*Parameter, len(pathItem.Parameters.Value))
		for i := range pathItem.Parameters.Value {
			params[i] = NewParameter(pathItem.Parameters.Value[i].Value)
		}
		pi.Parameters = params
	}

	// build additional operations if present
	if !pathItem.AdditionalOperations.IsEmpty() && pathItem.AdditionalOperations.Value.Len() > 0 {
		pi.AdditionalOperations = orderedmap.New[string, *Operation]()
		for k, v := range pathItem.AdditionalOperations.Value.FromOldest() {
			pi.AdditionalOperations.Set(k.Value, NewOperation(v.Value))
		}
	}

	return pi
}

// GoLow returns the low level instance of PathItem, used to build the high-level one.
func (p *PathItem) GoLow() *lowV3.PathItem {
	return p.low
}

// GoLowUntyped will return the low-level PathItem instance that was used to create the high-level one, with no type
func (p *PathItem) GoLowUntyped() any {
	return p.low
}

// IsReference returns true if this PathItem is a reference to another PathItem definition.
func (p *PathItem) IsReference() bool {
	return p.Reference != ""
}

// GetReference returns the reference string if this is a reference PathItem.
func (p *PathItem) GetReference() string {
	return p.Reference
}

func (p *PathItem) GetOperations() *orderedmap.Map[string, *Operation] {
	o := orderedmap.New[string, *Operation]()

	// TODO: this is a bit of a hack, but it works for now. We might just want to actually pull the data out of the document as a map and split it into the individual operations

	type op struct {
		name string
		op   *Operation
		line int
	}

	getLine := func(field string, idx int) int {
		if p.GoLow() == nil {
			return idx
		}

		l, ok := reflect.ValueOf(p.GoLow()).Elem().FieldByName(field).Interface().(low.NodeReference[*lowV3.Operation])
		if !ok || l.GetKeyNode() == nil {
			return idx
		}

		return l.GetKeyNode().Line
	}

	ops := []op{}

	if p.Get != nil {
		ops = append(ops, op{name: lowV3.GetLabel, op: p.Get, line: getLine("Get", -8)})
	}
	if p.Put != nil {
		ops = append(ops, op{name: lowV3.PutLabel, op: p.Put, line: getLine("Put", -7)})
	}
	if p.Post != nil {
		ops = append(ops, op{name: lowV3.PostLabel, op: p.Post, line: getLine("Post", -6)})
	}
	if p.Delete != nil {
		ops = append(ops, op{name: lowV3.DeleteLabel, op: p.Delete, line: getLine("Delete", -5)})
	}
	if p.Options != nil {
		ops = append(ops, op{name: lowV3.OptionsLabel, op: p.Options, line: getLine("Options", -4)})
	}
	if p.Head != nil {
		ops = append(ops, op{name: lowV3.HeadLabel, op: p.Head, line: getLine("Head", -3)})
	}
	if p.Patch != nil {
		ops = append(ops, op{name: lowV3.PatchLabel, op: p.Patch, line: getLine("Patch", -2)})
	}
	if p.Trace != nil {
		ops = append(ops, op{name: lowV3.TraceLabel, op: p.Trace, line: getLine("Trace", -1)})
	}
	if p.Query != nil {
		ops = append(ops, op{name: lowV3.QueryLabel, op: p.Query, line: getLine("Query", 0)})
	}

	// add additional operations if present - get line numbers from low-level KeyNodes
	if p.AdditionalOperations != nil && p.AdditionalOperations.Len() > 0 {
		if p.GoLow() != nil && !p.GoLow().AdditionalOperations.IsEmpty() {
			for k := range p.GoLow().AdditionalOperations.Value.KeysFromOldest() {
				// find the corresponding high-level operation
				if highOp := p.AdditionalOperations.GetOrZero(k.Value); highOp != nil {
					line := k.KeyNode.Line
					ops = append(ops, op{name: k.Value, op: highOp, line: line})
				}
			}
		}
	}

	slices.SortStableFunc(ops, func(a op, b op) int {
		return a.line - b.line
	})

	for _, op := range ops {
		o.Set(op.name, op.op)
	}

	return o
}

// Render will return a YAML representation of the PathItem object as a byte slice.
func (p *PathItem) Render() ([]byte, error) {
	return yaml.Marshal(p)
}

func (p *PathItem) RenderInline() ([]byte, error) {
	d, _ := p.MarshalYAMLInline()
	return yaml.Marshal(d)
}

// MarshalYAML will create a ready to render YAML representation of the PathItem object.
func (p *PathItem) MarshalYAML() (interface{}, error) {
	// Handle reference-only path item
	if p.Reference != "" {
		return utils.CreateRefNode(p.Reference), nil
	}
	nb := high.NewNodeBuilder(p, p.low)
	return nb.Render(), nil
}

// MarshalYAMLInline will create a ready to render YAML representation of the PathItem object,
// with all references resolved inline.
func (p *PathItem) MarshalYAMLInline() (interface{}, error) {
	// reference-only objects render as $ref nodes
	if p.Reference != "" {
		return utils.CreateRefNode(p.Reference), nil
	}

	// resolve external reference if present
	if p.low != nil {
		rendered, err := high.RenderExternalRef(p.low, buildLowPathItem, NewPathItem)
		if err != nil || rendered != nil {
			return rendered, err
		}
	}

	return high.RenderInline(p, p.low)
}

// MarshalYAMLInlineWithContext will create a ready to render YAML representation of the PathItem object,
// resolving any references inline where possible. Uses the provided context for cycle detection.
// The ctx parameter should be *base.InlineRenderContext but is typed as any to satisfy the
// high.RenderableInlineWithContext interface without import cycles.
func (p *PathItem) MarshalYAMLInlineWithContext(ctx any) (interface{}, error) {
	if p.Reference != "" {
		return utils.CreateRefNode(p.Reference), nil
	}

	// resolve external reference if present
	if p.low != nil {
		rendered, err := high.RenderExternalRefWithContext(p.low, buildLowPathItem, NewPathItem, ctx)
		if err != nil || rendered != nil {
			return rendered, err
		}
	}

	return high.RenderInlineWithContext(p, p.low, ctx)
}

// CreatePathItemRef creates a PathItem that renders as a $ref to another path item definition.
// This is useful when building OpenAPI specs programmatically and you want to reference
// a path item defined in components/pathItems rather than inlining the full definition.
//
// Example:
//
//	pi := v3.CreatePathItemRef("#/components/pathItems/CommonPathItem")
//
// Renders as:
//
//	$ref: '#/components/pathItems/CommonPathItem'
func CreatePathItemRef(ref string) *PathItem {
	return &PathItem{Reference: ref}
}
