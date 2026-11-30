// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package golang

import (
	"strings"
	"testing"

	"github.com/pb33f/libopenapi"
	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/pb33f/libopenapi/orderedmap"
)

func TestReferenceWrapperMatchesOnlySingleReferences(t *testing.T) {
	ref := func() *highbase.SchemaProxy { return highbase.CreateSchemaProxyRef("#/components/schemas/Target") }
	null := func() *highbase.SchemaProxy {
		return highbase.CreateSchemaProxy(&highbase.Schema{Type: []string{"null"}})
	}
	inline := func() *highbase.SchemaProxy {
		return highbase.CreateSchemaProxy(&highbase.Schema{Type: []string{"string"}})
	}
	properties := orderedmap.New[string, *highbase.SchemaProxy]()
	properties.Set("extra", inline())
	tests := []struct {
		name     string
		schema   *highbase.Schema
		matches  bool
		nullable bool
	}{
		{"allOf reference", &highbase.Schema{AllOf: []*highbase.SchemaProxy{ref()}, Required: []string{"id"}}, true, false},
		{"allOf inline", &highbase.Schema{AllOf: []*highbase.SchemaProxy{inline()}}, false, false},
		{"allOf two members", &highbase.Schema{AllOf: []*highbase.SchemaProxy{ref(), ref()}}, false, false},
		{"oneOf reference and null", &highbase.Schema{OneOf: []*highbase.SchemaProxy{ref(), null()}}, true, true},
		{"anyOf reference", &highbase.Schema{AnyOf: []*highbase.SchemaProxy{ref()}}, true, false},
		{"anyOf two references", &highbase.Schema{AnyOf: []*highbase.SchemaProxy{ref(), ref()}}, false, false},
		{"anyOf null only", &highbase.Schema{AnyOf: []*highbase.SchemaProxy{null()}}, false, false},
		{"anyOf nil member", &highbase.Schema{AnyOf: []*highbase.SchemaProxy{ref(), nil}}, false, false},
		{"anyOf inline", &highbase.Schema{AnyOf: []*highbase.SchemaProxy{inline(), ref()}}, false, false},
		{"allOf and oneOf", &highbase.Schema{AllOf: []*highbase.SchemaProxy{ref()}, OneOf: []*highbase.SchemaProxy{ref()}}, false, false},
		{"typed", &highbase.Schema{Type: []string{"object"}, AllOf: []*highbase.SchemaProxy{ref()}}, false, false},
		{"properties", &highbase.Schema{Properties: properties, AllOf: []*highbase.SchemaProxy{ref()}}, false, false},
		{"no composition", &highbase.Schema{}, false, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reference, nullable, ok := referenceWrapper(test.schema)
			if ok != test.matches || nullable != test.nullable || (ok && reference == nil) {
				t.Fatalf("referenceWrapper = %v, %v, %v; want match %v nullable %v", reference, nullable, ok, test.matches, test.nullable)
			}
			if wrapped, ok := WrappedReference(test.schema); ok != test.matches || (ok && wrapped != reference) {
				t.Fatalf("WrappedReference = %v, %v", wrapped, ok)
			}
		})
	}
	if _, ok := WrappedReference(nil); ok {
		t.Fatal("a nil schema wraps a reference")
	}
	if isNullSchemaProxy(nil) || isNullSchemaProxy(ref()) {
		t.Fatal("a nil or reference proxy is a null schema")
	}
}

// TestReferenceWrapperRendersAsTheReferencedType covers OpenAPI 3.0 wrappers
// that annotate a reference. A nested wrapper is the referenced type with the
// wrapper's annotations. A component wrapper is an alias with its own name.
func TestReferenceWrapperRendersAsTheReferencedType(t *testing.T) {
	document, err := libopenapi.NewDocument([]byte(`openapi: 3.0.3
info: {title: wrappers, version: 1.0.0}
paths: {}
components:
  schemas:
    Owner:
      title: Account owner
      description: The owner under its public name.
      allOf: [{$ref: "#/components/schemas/Person"}]
    Account:
      type: object
      properties:
        owner:
          title: Owner
          nullable: true
          readOnly: true
          deprecated: true
          x-note: kept
          allOf: [{$ref: "#/components/schemas/Person"}]
        backup:
          writeOnly: true
          allOf: [{$ref: "#/components/schemas/Person"}]
    Person:
      type: object
      properties: {name: {type: string}}
`))
	if err != nil {
		t.Fatal(err)
	}
	model, err := document.BuildV3Model()
	if err != nil {
		t.Fatal(err)
	}
	schemas := model.Model.Components.Schemas
	generated, err := NewGenerator().RenderSchemas(schemas)
	if err != nil {
		t.Fatal(err)
	}
	source := string(generated.Source)
	for _, expected := range []string{"// Owner is the owner under its public name.\ntype Owner = Person", "Owner *Person", "Backup *Person"} {
		if !strings.Contains(source, expected) {
			t.Errorf("source does not contain %q:\n%s", expected, source)
		}
	}
	if strings.Contains(source, "Account_Owner") || strings.Contains(source, "Account_Backup") {
		t.Fatalf("a nested wrapper declared its own type:\n%s", source)
	}
	irs, _, err := NewGenerator().SchemaIRs(schemas)
	if err != nil {
		t.Fatal(err)
	}
	root, account := irs[0], irs[1]
	if root.Name != "Owner" || root.Kind != KindRef || root.Title != "Account owner" || root.Description == "" {
		t.Fatalf("root wrapper IR = %+v", root)
	}
	owner, _ := account.Properties.Get("owner")
	if owner.Kind != KindRef || owner.Name != "Person" || owner.Title != "Owner" || !owner.Nullable ||
		!owner.ReadOnly || !owner.Deprecated || owner.Extensions == nil || owner.Extensions.Len() != 1 {
		t.Fatalf("nested wrapper IR = %+v", owner)
	}
	backup, _ := account.Properties.Get("backup")
	if backup.Kind != KindRef || !backup.WriteOnly || backup.Nullable {
		t.Fatalf("write-only wrapper IR = %+v", backup)
	}
}

// TestNamingSchemasClaimNestedNamesInDocumentOrder covers rendering a subset
// of a document's components. Every component claims its nested names in
// document order, so the subset does not change them. A component that is
// not rendered writes nothing and reports nothing.
func TestNamingSchemasClaimNestedNamesInDocumentOrder(t *testing.T) {
	document, err := libopenapi.NewDocument([]byte(`openapi: 3.1.0
info: {title: naming, version: 1.0.0}
paths: {}
components:
  schemas:
    Job:
      type: object
      properties:
        originKind: {type: string, enum: [manual, api], minLength: 1}
    JobOrigin:
      type: object
      properties:
        kind: {type: string, enum: [manual, api, coach]}
`))
	if err != nil {
		t.Fatal(err)
	}
	model, err := document.BuildV3Model()
	if err != nil {
		t.Fatal(err)
	}
	components := model.Model.Components.Schemas
	jobOrigin, _ := components.Get("JobOrigin")
	naming := orderedmap.New[string, *highbase.SchemaProxy]()
	naming.Set("Missing", nil)
	for name, proxy := range components.FromOldest() {
		naming.Set(name, proxy)
	}
	naming.Set("Broken", highbase.CreateSchemaProxyRef("#/components/schemas/Absent"))
	naming.Set("Unbuildable", highbase.CreateSchemaProxy(nil))
	rendered := orderedmap.New[string, *highbase.SchemaProxy]()
	rendered.Set("JobOrigin", jobOrigin)
	generated, err := NewGenerator(WithNameStyle(NameStyleIdiomatic), WithNamingSchemas(naming)).RenderSchemas(rendered)
	if err != nil {
		t.Fatal(err)
	}
	source := string(generated.Source)
	if !strings.Contains(source, "type JobOriginKind2 string") || strings.Contains(source, "type Job struct") ||
		strings.Contains(source, "type JobOriginKind string") {
		t.Fatalf("the rendered subset did not keep the document-order names:\n%s", source)
	}
	for _, diagnostic := range generated.Diagnostics {
		if strings.HasPrefix(diagnostic.Path, "Job.") {
			t.Fatalf("a component that is not rendered reported %s at %s", diagnostic.Code, diagnostic.Path)
		}
	}
	if len(generated.Diagnostics) != 1 || generated.Diagnostics[0].Code != DiagnosticTypeNameCollision {
		t.Fatalf("diagnostics = %+v", generated.Diagnostics)
	}
}
