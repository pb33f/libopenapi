// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package gosdk

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi/generator/sdk"
)

// manyComponentsSpec has one operation that uses Used, and unused components
// whose names share no start with it.
func manyComponentsSpec(unused int) string {
	var spec strings.Builder
	spec.WriteString(`openapi: 3.1.0
info: {title: many, version: 1.0.0}
paths:
  /used:
    get:
      operationId: getUsed
      responses:
        '200':
          description: used
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Used'}
components:
  schemas:
    Used:
      type: object
      properties:
        status: {type: string, enum: [open, closed]}
`)
	for index := range unused {
		fmt.Fprintf(&spec, "    Other%d:\n      type: object\n      properties:\n        state: {type: string, enum: [a, b]}\n        items: {type: array, items: {type: object, properties: {name: {type: string}}}}\n", index)
	}
	return spec.String()
}

// TestUnusedComponentsCostLittle covers generating one operation of a large
// document. Components whose names cannot collide with a generated name are
// not built; before this check, each one cost about 6 KB per run.
func TestUnusedComponentsCostLittle(t *testing.T) {
	bytesFor := func(unused int) float64 {
		document, err := libopenapi.NewDocument([]byte(manyComponentsSpec(unused)))
		if err != nil {
			t.Fatal(err)
		}
		model, err := document.BuildV3Model()
		if err != nil {
			t.Fatal(err)
		}
		contract, err := sdk.Prepare(&model.Model, sdk.PrepareOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := GenerateContract(contract, Options{PackageName: "many"}); err != nil {
			t.Fatal(err)
		}
		result := testing.Benchmark(func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				if _, err := GenerateContract(contract, Options{PackageName: "many"}); err != nil {
					b.Fatal(err)
				}
			}
		})
		return float64(result.AllocedBytesPerOp())
	}
	few, many := bytesFor(1), bytesFor(1000)
	t.Logf("bytes per run: 1 unused %.0f, 1000 unused %.0f", few, many)
	// An unused component costs its name, claimed in document order, and no
	// schema build: under 600 bytes each.
	if perComponent := (many - few) / 999; perComponent > 600 {
		t.Fatalf("each unused component costs %.0f bytes per run", perComponent)
	}
}

const documentOrderNameSpec = `openapi: 3.1.0
info: {title: order, version: 1.0.0}
paths:
  /first:
    get:
      operationId: getFirst
      responses:
        '200':
          description: first
          content:
            application/json:
              schema: {$ref: '#/components/schemas/page-item'}
  /second:
    get:
      operationId: getSecond
      responses:
        '200':
          description: second
          content:
            application/json:
              schema: {$ref: '#/components/schemas/PageItem'}
  /events:
    get:
      operationId: watchEvents
      responses:
        '200':
          description: events
          content:
            text/event-stream: {schema: {type: string}}
        '400':
          description: bad
          content:
            application/json: {schema: {$ref: '#/components/schemas/Event'}}
components:
  schemas:
    page-item:
      type: object
      properties: {status: {type: string, enum: [open]}}
    PageItem:
      type: object
      properties: {status: {type: string, enum: [closed]}}
    Event:
      type: object
      properties: {kind: {type: string}}
`

// TestComponentNamesFollowDocumentOrder covers two components with one Go
// name. The component declared first keeps it whatever operations are
// selected, and a component named Event does not meet the SSE runtime's Event.
func TestComponentNamesFollowDocumentOrder(t *testing.T) {
	for _, operations := range [][]string{{"getSecond"}, {"getFirst", "getSecond"}, {"getSecond", "getFirst"}} {
		result, err := generateSpecResult(t, documentOrderNameSpec, sdk.PrepareOptions{Operations: operations})
		if err != nil {
			t.Fatal(err)
		}
		models := generatedFile(t, result.Files, "models.gen.go")
		if !strings.Contains(models, "type PageItemModel struct") || !strings.Contains(models, "type PageItemModelStatus string") {
			t.Errorf("%v: PageItem is not PageItemModel:\n%s", operations, models)
		}
	}
	result := generateSpec(t, documentOrderNameSpec)
	if models := generatedFile(t, result.Files, "models.gen.go"); !strings.Contains(models, "type EventModel struct") {
		t.Fatalf("the Event component was not renamed beside the SSE runtime:\n%s", models)
	}
	compileGeneratedFiles(t, result.Files)
}
