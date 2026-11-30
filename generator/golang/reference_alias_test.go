// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package golang

import (
	"strings"
	"testing"

	"github.com/pb33f/libopenapi"
)

func TestRenderSchemasPreservesReferenceOnlyComponentName(t *testing.T) {
	document, err := libopenapi.NewDocument([]byte(`openapi: 3.1.0
info: {title: aliases, version: 1.0.0}
paths: {}
components:
  schemas:
    Canonical: {type: object, properties: {id: {type: string}}}
    Public: {$ref: "#/components/schemas/Canonical"}
`))
	if err != nil {
		t.Fatal(err)
	}
	model, err := document.BuildV3Model()
	if err != nil {
		t.Fatal(err)
	}
	generated, err := NewGenerator().RenderSchemas(model.Model.Components.Schemas)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(generated.Source), "type Public = Canonical") {
		t.Fatalf("reference-only component alias was not rendered:\n%s", generated.Source)
	}
}

func TestReferenceAliasSkipsNilAndSelfReferences(t *testing.T) {
	generator := NewGenerator()
	generator.renderReferenceAliasDecl(nil)
	generator.renderReferenceAliasDecl(&SchemaIR{Name: "Canonical", Ref: "#/components/schemas/Canonical", Kind: KindRef})
	generator.renderReferenceAliasDecl(&SchemaIR{Name: "Detached", Kind: KindRef})
	if len(generator.decls) != 0 {
		t.Fatalf("self reference emitted an alias: %v", generator.decls)
	}
}

func TestReferenceAliasTargetsGeneratedUnionName(t *testing.T) {
	document, err := libopenapi.NewDocument([]byte(`openapi: 3.1.0
info: {title: aliases, version: 1.0.0}
paths: {}
components:
  schemas:
    Canonical:
      oneOf: [{type: string}, {type: integer}]
    Public: {$ref: "#/components/schemas/Canonical"}
`))
	if err != nil {
		t.Fatal(err)
	}
	model, err := document.BuildV3Model()
	if err != nil {
		t.Fatal(err)
	}
	generated, err := NewGenerator().RenderSchemas(model.Model.Components.Schemas)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(generated.Source), "type Public = CanonicalUnion") {
		t.Fatalf("reference-only union alias targeted the wrong type:\n%s", generated.Source)
	}
}

// TestRenderSchemasReportsReferenceTypes covers the Go type an emitter uses to
// refer to each rendered key. A root that only wraps a reference is an alias.
// A root that collapses to the referenced type, as a nullable anyOf with
// sibling properties does, declares nothing, so it must not take the
// referenced name or hide that type's kind from the roots rendered after it.
func TestRenderSchemasReportsReferenceTypes(t *testing.T) {
	document, err := libopenapi.NewDocument([]byte(`openapi: 3.1.0
info: {title: references, version: 1.0.0}
paths: {}
components:
  schemas:
    MaybeChoice:
      anyOf: [{$ref: "#/components/schemas/Choice"}, {type: "null"}]
    MaybePet:
      anyOf: [{$ref: "#/components/schemas/Pet"}, {type: "null"}]
    Pet: {type: object, properties: {name: {type: string}, choice: {$ref: "#/components/schemas/Choice"}}}
    Choice:
      oneOf: [{type: string}, {type: integer}]
    Public: {$ref: "#/components/schemas/Pet"}
    LaterChoice:
      anyOf: [{$ref: "#/components/schemas/Choice"}, {type: "null"}]
      properties: {note: {type: string}}
`))
	if err != nil {
		t.Fatal(err)
	}
	model, err := document.BuildV3Model()
	if err != nil {
		t.Fatal(err)
	}
	generated, err := NewGenerator().RenderSchemas(model.Model.Components.Schemas)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"LaterChoice": "ChoiceUnion",
		"Choice":      "ChoiceUnion",
		// A key referred to by its own name has no entry.
		"MaybeChoice": "", "MaybePet": "", "Pet": "", "Public": "",
	}
	for key, reference := range want {
		if got, present := generated.References[key]; got != reference || present != (reference != "") {
			t.Errorf("References[%q] = %q, want %q", key, got, reference)
		}
	}
	source := string(generated.Source)
	for _, expected := range []string{"type Pet struct", "Choice *ChoiceUnion", "type MaybePet = Pet", "type MaybeChoice = ChoiceUnion"} {
		if !strings.Contains(source, expected) {
			t.Fatalf("source does not contain %q:\n%s", expected, source)
		}
	}
	if strings.Contains(source, "LaterChoice") {
		t.Fatalf("a root that collapses to its reference declared a type:\n%s", source)
	}
}
