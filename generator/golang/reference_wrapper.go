// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package golang

import highbase "github.com/pb33f/libopenapi/datamodel/high/base"

// referenceWrapper returns the reference that schema only wraps: an allOf with
// one $ref member, or a oneOf or anyOf whose members are one $ref and any
// number of null schemas. The second result reports whether a null member
// makes the wrapper nullable. Annotations beside the wrapper do not stop the
// match; required does, because it changes which fields the reference needs.
// OpenAPI 3.0 documents use such a wrapper to annotate a reference.
func referenceWrapper(schema *highbase.Schema) (*highbase.SchemaProxy, bool, bool) {
	if len(nonNullTypes(schema.Type)) > 0 || len(schema.Required) > 0 || len(schema.Enum) > 0 ||
		schema.Const != nil || schema.Discriminator != nil || schema.Items != nil || len(schema.PrefixItems) > 0 ||
		schema.AdditionalProperties != nil || (schema.Properties != nil && schema.Properties.Len() > 0) ||
		(schema.PatternProperties != nil && schema.PatternProperties.Len() > 0) {
		return nil, false, false
	}
	switch {
	case len(schema.AllOf) == 1 && len(schema.OneOf) == 0 && len(schema.AnyOf) == 0:
		if schema.AllOf[0] != nil && schema.AllOf[0].IsReference() {
			return schema.AllOf[0], false, true
		}
		return nil, false, false
	case len(schema.AllOf) == 0 && len(schema.OneOf) > 0 && len(schema.AnyOf) == 0:
		return singleReference(schema.OneOf)
	case len(schema.AllOf) == 0 && len(schema.OneOf) == 0 && len(schema.AnyOf) > 0:
		return singleReference(schema.AnyOf)
	}
	return nil, false, false
}

// WrappedReference returns the reference that schema only wraps, as an allOf
// with one $ref member or a oneOf or anyOf of one $ref and null members do.
// The generator renders such a nested schema as the referenced type, so an
// emitter can use that type directly. The second result reports whether a
// null member makes the wrapper nullable.
func WrappedReference(schema *highbase.Schema) (*highbase.SchemaProxy, bool, bool) {
	if schema == nil {
		return nil, false, false
	}
	return referenceWrapper(schema)
}

func singleReference(members []*highbase.SchemaProxy) (*highbase.SchemaProxy, bool, bool) {
	var reference *highbase.SchemaProxy
	nullable := false
	for _, member := range members {
		switch {
		case member != nil && member.IsReference() && reference == nil:
			reference = member
		case isNullSchemaProxy(member):
			nullable = true
		default:
			return nil, false, false
		}
	}
	if reference == nil {
		return nil, false, false
	}
	return reference, nullable, true
}

func isNullSchemaProxy(proxy *highbase.SchemaProxy) bool {
	return proxy != nil && !proxy.IsReference() && schemaOnlyAllowsNull(proxy.Schema())
}

// referenceWrapperIR builds a schema that only wraps reference. A nested
// wrapper is the referenced type itself, so it claims no name and declares
// nothing. A root wrapper keeps its own name as an alias of the referenced
// type. The wrapper's annotations stay on the result.
func (g *Generator) referenceWrapperIR(seed nameSeed, schema *highbase.Schema, reference *highbase.SchemaProxy, nullable bool, path string) *SchemaIR {
	target := g.childIR(seed, reference, path)
	ir := *target
	if !seed.nested && target.Kind == KindRef {
		ir.Name, _ = g.openapiSchemaTypeName(seed, schema, path)
	}
	ir.Nullable = target.Nullable || nullable || (schema.Nullable != nil && *schema.Nullable) || len(schema.Type) > 0
	if schema.Description != "" {
		ir.Description = schema.Description
	}
	if schema.Title != "" {
		ir.Title = schema.Title
	}
	ir.ReadOnly = target.ReadOnly || (schema.ReadOnly != nil && *schema.ReadOnly)
	ir.WriteOnly = target.WriteOnly || (schema.WriteOnly != nil && *schema.WriteOnly)
	ir.Deprecated = target.Deprecated || (schema.Deprecated != nil && *schema.Deprecated)
	if ir.Extensions == nil {
		ir.Extensions = schema.Extensions
	}
	ir.SourceSchema = schema
	return &ir
}
