// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package golang

import highbase "github.com/pb33f/libopenapi/datamodel/high/base"

// CompositionConstrainsOnly reports whether the oneOf and anyOf members of an
// object schema only constrain the properties the object declares, as in
// "send exactly one of these groups of fields". Each member is then an inline
// object schema that names no property the parent does not declare, in
// properties or required, and adds no shape of its own: it can set not and
// validation keywords and narrow a declared property. Go rendering renders
// such a schema as the declared object and does not walk its members.
func CompositionConstrainsOnly(schema *highbase.Schema) bool {
	if schema == nil || len(schema.AllOf) > 0 || (len(schema.OneOf) == 0 && len(schema.AnyOf) == 0) ||
		schema.Properties == nil || schema.Properties.Len() == 0 || !objectOrUntyped(schema) {
		return false
	}
	for _, members := range [][]*highbase.SchemaProxy{schema.OneOf, schema.AnyOf} {
		for _, member := range members {
			if !constrainsDeclaredProperties(member, schema) {
				return false
			}
		}
	}
	return true
}

func constrainsDeclaredProperties(member *highbase.SchemaProxy, parent *highbase.Schema) bool {
	if member == nil || member.IsReference() {
		return false
	}
	schema := member.Schema()
	if schema == nil || !objectOrUntyped(schema) || len(schema.AllOf) > 0 || len(schema.OneOf) > 0 ||
		len(schema.AnyOf) > 0 || schema.Items != nil || len(schema.PrefixItems) > 0 ||
		schema.AdditionalProperties != nil || len(schema.Enum) > 0 || schema.Const != nil ||
		(schema.PatternProperties != nil && schema.PatternProperties.Len() > 0) {
		return false
	}
	if schema.Properties != nil {
		for name := range schema.Properties.KeysFromOldest() {
			if _, declared := parent.Properties.Get(name); !declared {
				return false
			}
		}
	}
	for _, name := range schema.Required {
		if _, declared := parent.Properties.Get(name); !declared {
			return false
		}
	}
	return true
}

func objectOrUntyped(schema *highbase.Schema) bool {
	types := nonNullTypes(schema.Type)
	return len(types) == 0 || (len(types) == 1 && types[0] == "object")
}
