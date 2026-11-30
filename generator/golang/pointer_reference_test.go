// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package golang

import (
	"strings"
	"testing"

	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
)

func TestTypeReferenceNamesOnlyWholeSchemas(t *testing.T) {
	for ref, named := range map[string]bool{
		"#/components/schemas/Pet":                 true,
		"#/$defs/Pet":                              true,
		"#/definitions/Pet":                        true,
		"other.yaml#/components/schemas/Pet":       true,
		"#/components/schemas/Pet/properties/name": false,
		"#/components/schemas/":                    false,
		"#/components/responses/Problem":           false,
	} {
		if got := TypeReference(ref); got != named {
			t.Errorf("TypeReference(%q) = %v, want %v", ref, got, named)
		}
	}
}

// TestPointerReferencesRenderAtThePointOfUse covers Go rendering of local
// JSON Pointer references. A pointer that leads back to itself renders as any,
// and one whose target cannot be resolved is reported like any other nested
// schema that cannot be built.
func TestPointerReferencesRenderAtThePointOfUse(t *testing.T) {
	generated := renderTestComponents(t, `
    Node:
      type: object
      properties:
        label: {type: string, enum: [a, b]}
        loop:
          type: array
          items: {$ref: "#/components/schemas/Node/properties/loop"}
        next: {$ref: "#/components/schemas/Node/properties/loop"}
    Copy:
      type: object
      properties:
        label: {$ref: "#/components/schemas/Node/properties/label"}
`)
	source := string(generated.Source)
	for _, expected := range []string{"Loop [][]any", "Next []any", "Label *Copy_Label"} {
		if !containsGo(source, expected) {
			t.Errorf("source does not contain %q:\n%s", expected, source)
		}
	}
	found := false
	for _, diagnostic := range generated.Diagnostics {
		found = found || (diagnostic.Code == DiagnosticChildSchema && strings.Contains(diagnostic.Message, "points back to itself"))
	}
	if !found {
		t.Fatalf("a pointer cycle was not reported: %+v", generated.Diagnostics)
	}

	single, err := RenderSchema("Lost", highbase.CreateSchemaProxyRef("#/components/schemas/Gone/properties/name"))
	if err == nil {
		t.Fatalf("an unresolved pointer target rendered:\n%s", single)
	}
	generator := NewGenerator().run()
	generator.inlinePointers = true
	if ir, err := generator.irFromOpenAPI("Lost", highbase.CreateSchemaProxyRef("#/components/schemas/Gone/properties/name"), "Lost"); err == nil || ir != nil {
		t.Fatalf("unresolved pointer = %+v, %v", ir, err)
	}
}

func containsGo(source, expected string) bool {
	return strings.Contains(strings.Join(strings.Fields(source), " "), strings.Join(strings.Fields(expected), " "))
}
