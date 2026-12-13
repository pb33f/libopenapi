// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package golang

import (
	"strings"
	"testing"

	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/pb33f/libopenapi/orderedmap"
)

func TestCompositionConstrainsOnlyMatchesDeclaredPropertyGroups(t *testing.T) {
	props := func(names ...string) *orderedmap.Map[string, *highbase.SchemaProxy] {
		properties := orderedmap.New[string, *highbase.SchemaProxy]()
		for _, name := range names {
			properties.Set(name, highbase.CreateSchemaProxy(&highbase.Schema{Type: []string{"string"}}))
		}
		return properties
	}
	member := func(schema *highbase.Schema) *highbase.SchemaProxy { return highbase.CreateSchemaProxy(schema) }
	parent := func(members ...*highbase.SchemaProxy) *highbase.Schema {
		return &highbase.Schema{Type: []string{"object"}, Properties: props("a", "b"), OneOf: members}
	}
	tests := []struct {
		name    string
		schema  *highbase.Schema
		matches bool
	}{
		{"required groups", parent(member(&highbase.Schema{Required: []string{"a"}}), member(&highbase.Schema{Properties: props("b")})), true},
		{"anyOf groups", &highbase.Schema{Properties: props("a"), AnyOf: []*highbase.SchemaProxy{member(&highbase.Schema{Type: []string{"object"}})}}, true},
		{"nil schema", nil, false},
		{"no members", &highbase.Schema{Properties: props("a")}, false},
		{"no properties", &highbase.Schema{OneOf: []*highbase.SchemaProxy{member(&highbase.Schema{})}}, false},
		{"allOf parent", &highbase.Schema{Properties: props("a"), AllOf: []*highbase.SchemaProxy{member(&highbase.Schema{})}, OneOf: []*highbase.SchemaProxy{member(&highbase.Schema{})}}, false},
		{"string parent", &highbase.Schema{Type: []string{"string"}, Properties: props("a"), OneOf: []*highbase.SchemaProxy{member(&highbase.Schema{})}}, false},
		{"reference member", parent(highbase.CreateSchemaProxyRef("#/components/schemas/A")), false},
		{"nil member", parent(nil), false},
		{"unresolved member", parent(highbase.CreateSchemaProxy(nil)), false},
		{"new property", parent(member(&highbase.Schema{Properties: props("c")})), false},
		{"new required property", parent(member(&highbase.Schema{Required: []string{"email"}})), false},
		{"typed member", parent(member(&highbase.Schema{Type: []string{"string"}})), false},
		{"nested member", parent(member(&highbase.Schema{OneOf: []*highbase.SchemaProxy{member(&highbase.Schema{})}})), false},
		{"items member", parent(member(&highbase.Schema{Items: &highbase.DynamicValue[*highbase.SchemaProxy, bool]{N: 1, B: true}})), false},
		{"additional properties member", parent(member(&highbase.Schema{AdditionalProperties: &highbase.DynamicValue[*highbase.SchemaProxy, bool]{N: 1, B: false}})), false},
		{"pattern properties member", parent(member(&highbase.Schema{PatternProperties: props("^x")})), false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := CompositionConstrainsOnly(test.schema); got != test.matches {
				t.Fatalf("CompositionConstrainsOnly = %v, want %v", got, test.matches)
			}
		})
	}
}

// TestConstrainedObjectRendersDeclaredStruct covers the "send one group of
// fields" pattern. The object renders as its declared struct, and its members
// report only that their validation is not enforced.
func TestConstrainedObjectRendersDeclaredStruct(t *testing.T) {
	generated := renderSpec(t, componentsSpec(`
    Change:
      type: object
      properties:
        settings: {type: array, items: {type: string}}
        deleteId: {type: string}
      anyOf:
        - required: [settings]
          properties: {settings: {minItems: 1}}
        - required: [deleteId]
          not: {required: [settings]}
`))
	source := string(generated.Source)
	if !strings.Contains(source, "type Change struct") || strings.Contains(source, "ChangeUnion") {
		t.Fatalf("constrained object was not rendered as its struct:\n%s", source)
	}
	if len(generated.Diagnostics) != 1 || generated.Diagnostics[0].Code != DiagnosticValidationKeyword || generated.Diagnostics[0].Path != "Change" {
		t.Fatalf("diagnostics = %+v", generated.Diagnostics)
	}
}

// TestNullEnumReportsOnlyLossyShapes covers where a nullable enum's null
// survives. A struct field is a pointer and nil is null. A component, an
// array item, or a field without nullable pointers cannot hold null.
func TestNullEnumReportsOnlyLossyShapes(t *testing.T) {
	const components = `
    Account:
      type: object
      properties:
        source: {type: [string, "null"], enum: [crm, sheet, null]}
        sources:
          type: array
          items: {type: [string, "null"], enum: [crm, null]}
    Tier: {type: [string, "null"], enum: [gold, null]}
`
	paths := func(generated *GeneratedFile) []string {
		var found []string
		for _, diagnostic := range generated.Diagnostics {
			if diagnostic.Code == DiagnosticNullEnum {
				found = append(found, diagnostic.Path)
			}
		}
		return found
	}
	if got := strings.Join(paths(renderSpec(t, componentsSpec(components))), ","); got != "Account.sources.items,Tier" {
		t.Fatalf("nullEnum paths with nullable pointers = %q", got)
	}
	got := strings.Join(paths(renderSpec(t, componentsSpec(components), WithNullableAsPointer(false))), ",")
	if got != "Account.source,Account.sources.items,Tier" {
		t.Fatalf("nullEnum paths without nullable pointers = %q", got)
	}
}

// componentsSpec wraps component schemas in an OpenAPI 3.1 document.
func componentsSpec(components string) string {
	return "openapi: 3.1.0\ninfo: {title: test, version: 1.0.0}\npaths: {}\ncomponents:\n  schemas:" + components
}

// TestSchemaIRsKeepConstraintMembers covers emitters other than Go. They can
// express "one of these groups of fields", so SchemaIRs keeps the members.
func TestSchemaIRsKeepConstraintMembers(t *testing.T) {
	irs, _, err := NewGenerator().SchemaIRs(componentsFromSpec(t, componentsSpec(`
    Contact:
      type: object
      properties:
        email: {type: string}
        phone: {type: string}
      oneOf:
        - required: [email]
        - required: [phone]
`)))
	if err != nil || len(irs) != 1 || irs[0].Kind != KindUnion {
		t.Fatalf("SchemaIRs dropped the constraint members: %+v, %v", irs, err)
	}
}
