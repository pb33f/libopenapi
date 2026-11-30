// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package golang

import (
	"strings"

	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
)

// TypeReference reports whether ref names a type: an external reference, the
// document root, or a local reference to one named schema such as
// #/components/schemas/Pet, #/$defs/Pet or #/definitions/Pet. Any other local
// JSON Pointer, such as #/components/schemas/Pet/properties/name, points into
// a schema and names no type.
func TypeReference(ref string) bool {
	if !strings.HasPrefix(ref, "#/") {
		return true
	}
	for _, prefix := range []string{"#/components/schemas/", "#/$defs/", "#/definitions/"} {
		if name, ok := strings.CutPrefix(ref, prefix); ok {
			return name != "" && !strings.Contains(name, "/")
		}
	}
	return false
}

// pointerTargetIR builds the schema that a local JSON Pointer reference points
// to as if it were written at the point of use, so it takes its name from
// there. A pointer that leads back to itself while it is built has no finite
// shape and renders as any.
func (g *Generator) pointerTargetIR(seed nameSeed, proxy *highbase.SchemaProxy, ref, path string) (*SchemaIR, error) {
	if _, building := g.pointerTargets[ref]; building {
		g.addDiagnostic(DiagnosticChildSchema, path, "reference "+ref+" points back to itself and was rendered as any")
		return &SchemaIR{Name: seed.name, Kind: KindAny}, nil
	}
	schema := proxy.Schema()
	if schema == nil {
		return nil, wrapPath(ErrNilSchema, path)
	}
	if g.pointerTargets == nil {
		g.pointerTargets = make(map[string]struct{})
	}
	g.pointerTargets[ref] = struct{}{}
	ir := g.irFromSchema(seed, schema, path)
	delete(g.pointerTargets, ref)
	g.openapiCache[proxy] = ir
	return ir, nil
}
