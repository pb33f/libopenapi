// Copyright 2022 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package what_changed

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/pb33f/libopenapi/datamodel"
	v2 "github.com/pb33f/libopenapi/datamodel/low/v2"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/what-changed/model"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

func TestCompareOpenAPIDocuments(t *testing.T) {
	original, _ := os.ReadFile("../test_specs/burgershop.openapi.yaml")
	modified, _ := os.ReadFile("../test_specs/burgershop.openapi-modified.yaml")
	infoOrig, _ := datamodel.ExtractSpecInfo(original)
	infoMod, _ := datamodel.ExtractSpecInfo(modified)

	origDoc, _ := v3.CreateDocumentFromConfig(infoOrig, datamodel.NewDocumentConfiguration())
	modDoc, _ := v3.CreateDocumentFromConfig(infoMod, datamodel.NewDocumentConfiguration())

	changes := CompareOpenAPIDocuments(origDoc, modDoc)
	// Callbacks are now properly counted as individual expression changes
	assert.Equal(t, 76, changes.TotalChanges())
	// All five extension removals, including the path, operation and schema, are breaking.
	assert.Equal(t, 24, changes.TotalBreakingChanges())
	assert.Equal(t, model.CountBreakingChanges(changes.GetAllChanges()), changes.TotalBreakingChanges())
}

func TestCompareSwaggerDocuments(t *testing.T) {
	original, _ := os.ReadFile("../test_specs/petstorev2-complete.yaml")
	modified, _ := os.ReadFile("../test_specs/petstorev2-complete-modified.yaml")
	infoOrig, _ := datamodel.ExtractSpecInfo(original)
	infoMod, _ := datamodel.ExtractSpecInfo(modified)

	origDoc, _ := v2.CreateDocumentFromConfig(infoOrig, datamodel.NewDocumentConfiguration())
	modDoc, _ := v2.CreateDocumentFromConfig(infoMod, datamodel.NewDocumentConfiguration())

	changes := CompareSwaggerDocuments(origDoc, modDoc)
	assert.Equal(t, 52, changes.TotalChanges())
	assert.Equal(t, 27, changes.TotalBreakingChanges())
}

// TestCacheCollisionSelfReference reproduces the cache collision bug with self-referencing schemas
// This is the key pattern that triggers the QuickHash cache collision issue
// see: https://github.com/pb33f/libopenapi/pull/441
func TestCacheCollisionSelfReference(t *testing.T) {
	// Original spec - TreeNode schema with basic properties
	original := `{
  "openapi": "3.0.3",
  "info": {"title": "Test API", "version": "1.0.0"},
  "paths": {
    "/tree": {
      "get": {
        "responses": {
          "200": {
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/TreeNode"
                }
              }
            }
          }
        }
      }
    }
  },
  "components": {
    "schemas": {
      "TreeNode": {
        "type": "object",
        "additionalProperties": false,
        "properties": {
          "children": {
            "type": "array",
            "items": {
              "$ref": "#/components/schemas/TreeNode"
            }
          },
          "id": {
            "type": "string"
          },
          "name": {
            "type": "string"
          }
        },
        "required": [
          "id",
          "name"
        ]
      }
    }
  }
}`

	// Modified spec - TreeNode schema with additional properties
	modified := `{
  "openapi": "3.0.3",
  "info": {"title": "Test API", "version": "1.0.0"},
  "paths": {
    "/tree": {
      "get": {
        "responses": {
          "200": {
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/TreeNode"
                }
              }
            }
          }
        }
      }
    }
  },
  "components": {
    "schemas": {
      "TreeNode": {
        "type": "object",
        "additionalProperties": false,
        "properties": {
          "children": {
            "type": "array",
            "items": {
              "$ref": "#/components/schemas/TreeNode"
            }
          },
          "id": {
            "type": "string"
          },
          "name": {
            "type": "string"
          },
          "description": {
            "type": "string"
          },
          "metadata": {
            "type": "object"
          }
        },
        "required": [
          "id",
          "name",
          "description"
        ]
      }
    }
  }
}`

	infoOrig, _ := datamodel.ExtractSpecInfo([]byte(original))
	infoMod, _ := datamodel.ExtractSpecInfo([]byte(modified))

	origDoc, _ := v3.CreateDocumentFromConfig(infoOrig, datamodel.NewDocumentConfiguration())
	modDoc, _ := v3.CreateDocumentFromConfig(infoMod, datamodel.NewDocumentConfiguration())

	changes := CompareOpenAPIDocuments(origDoc, modDoc)

	assert.True(t, changes.TotalChanges() >= 3, "Expected at least 3 changes but got %d", changes.TotalChanges())
}

func Benchmark_CompareOpenAPIDocuments(b *testing.B) {
	original, _ := os.ReadFile("../test_specs/burgershop.openapi.yaml")
	modified, _ := os.ReadFile("../test_specs/burgershop.openapi-modified.yaml")

	infoOrig, _ := datamodel.ExtractSpecInfo(original)
	infoMod, _ := datamodel.ExtractSpecInfo(modified)
	origDoc, _ := v3.CreateDocumentFromConfig(infoOrig, datamodel.NewDocumentConfiguration())
	modDoc, _ := v3.CreateDocumentFromConfig(infoMod, datamodel.NewDocumentConfiguration())

	for i := 0; i < b.N; i++ {
		CompareOpenAPIDocuments(origDoc, modDoc)
	}
}

func Benchmark_CompareSwaggerDocuments(b *testing.B) {
	original, _ := os.ReadFile("../test_specs/petstorev2-complete.yaml")
	modified, _ := os.ReadFile("../test_specs/petstorev2-complete-modified.yaml")
	infoOrig, _ := datamodel.ExtractSpecInfo(original)
	infoMod, _ := datamodel.ExtractSpecInfo(modified)

	origDoc, _ := v2.CreateDocumentFromConfig(infoOrig, datamodel.NewDocumentConfiguration())
	modDoc, _ := v2.CreateDocumentFromConfig(infoMod, datamodel.NewDocumentConfiguration())

	for i := 0; i < b.N; i++ {
		CompareSwaggerDocuments(origDoc, modDoc)
	}
}

func Benchmark_CompareOpenAPIDocuments_NoChange(b *testing.B) {
	original, _ := os.ReadFile("../test_specs/burgershop.openapi.yaml")
	modified, _ := os.ReadFile("../test_specs/burgershop.openapi.yaml")

	infoOrig, _ := datamodel.ExtractSpecInfo(original)
	infoMod, _ := datamodel.ExtractSpecInfo(modified)
	origDoc, _ := v3.CreateDocumentFromConfig(infoOrig, datamodel.NewDocumentConfiguration())
	modDoc, _ := v3.CreateDocumentFromConfig(infoMod, datamodel.NewDocumentConfiguration())

	for i := 0; i < b.N; i++ {
		CompareOpenAPIDocuments(origDoc, modDoc)
	}
}

func Benchmark_CompareK8s(b *testing.B) {
	original, _ := os.ReadFile("../test_specs/k8s.json")
	modified, _ := os.ReadFile("../test_specs/k8s.json")

	infoOrig, _ := datamodel.ExtractSpecInfo(original)
	infoMod, _ := datamodel.ExtractSpecInfo(modified)
	origDoc, _ := v2.CreateDocumentFromConfig(infoOrig, datamodel.NewDocumentConfiguration())
	modDoc, _ := v2.CreateDocumentFromConfig(infoMod, datamodel.NewDocumentConfiguration())

	for i := 0; i < b.N; i++ {
		CompareSwaggerDocuments(origDoc, modDoc)
	}
}

func Benchmark_CompareStripe(b *testing.B) {
	original, _ := os.ReadFile("../test_specs/stripe.yaml")
	modified, _ := os.ReadFile("../test_specs/stripe.yaml")

	infoOrig, _ := datamodel.ExtractSpecInfo(original)
	infoMod, _ := datamodel.ExtractSpecInfo(modified)
	origDoc, _ := v3.CreateDocumentFromConfig(infoOrig, datamodel.NewDocumentConfiguration())
	modDoc, _ := v3.CreateDocumentFromConfig(infoMod, datamodel.NewDocumentConfiguration())

	for i := 0; i < b.N; i++ {
		CompareOpenAPIDocuments(origDoc, modDoc)
	}
}

func ExampleCompareOpenAPIDocuments() {
	// Read in a 'left' (original) OpenAPI specification
	original, _ := os.ReadFile("../test_specs/burgershop.openapi.yaml")

	// Read in a 'right' (modified) OpenAPI specification
	modified, _ := os.ReadFile("../test_specs/burgershop.openapi-modified.yaml")

	// Extract SpecInfo from bytes
	infoOriginal, _ := datamodel.ExtractSpecInfo(original)
	infoModified, _ := datamodel.ExtractSpecInfo(modified)

	// Build OpenAPI Documents from SpecInfo
	origDocument, _ := v3.CreateDocumentFromConfig(infoOriginal, datamodel.NewDocumentConfiguration())
	modDocDocument, _ := v3.CreateDocumentFromConfig(infoModified, datamodel.NewDocumentConfiguration())

	// Compare OpenAPI Documents and extract to *DocumentChanges
	changes := CompareOpenAPIDocuments(origDocument, modDocDocument)

	// Extract SchemaChanges from components changes.
	schemaChanges := changes.ComponentsChanges.SchemaChanges

	// Print out some interesting stats.
	fmt.Printf("There are %d changes, of which %d are breaking. %v schemas have changes.",
		changes.TotalChanges(), changes.TotalBreakingChanges(), len(schemaChanges))
	// Output: There are 76 changes, of which 24 are breaking. 6 schemas have changes.
}

func TestCheckExplodedFileCheck(t *testing.T) {
	original, _ := os.ReadFile("../test_specs/a.yaml")
	modified, _ := os.ReadFile("../test_specs/a-alt.yaml")
	infoOrig, _ := datamodel.ExtractSpecInfo(original)
	infoMod, _ := datamodel.ExtractSpecInfo(modified)

	// set the basepath:
	config := datamodel.NewDocumentConfiguration()
	config.BasePath = "../test_specs"
	config.AllowFileReferences = true
	config.UseSchemaQuickHash = true

	origDoc, _ := v3.CreateDocumentFromConfig(infoOrig, config)
	modDoc, _ := v3.CreateDocumentFromConfig(infoMod, config)

	changes := CompareOpenAPIDocuments(origDoc, modDoc)
	assert.Equal(t, 3, changes.TotalChanges())
	assert.Equal(t, 0, changes.TotalBreakingChanges())

	// both references changed, and the files they now point to are compared: c-alt.yaml has a new description.
	allChanges := changes.GetAllChanges()
	assert.Len(t, allChanges, 3)
	assert.Equal(t, "b.yaml#/components/schemas/SchemaB", allChanges[0].OriginalObject)
	assert.Equal(t, "b-alt.yaml#/components/schemas/SchemaB", allChanges[0].NewObject)
	assert.Equal(t, "c.yaml", allChanges[1].OriginalObject)
	assert.Equal(t, "c-alt.yaml", allChanges[1].NewObject)
	assert.Equal(t, "description", allChanges[2].Property)
	assert.Equal(t, "object C, but this has a changed description", allChanges[2].New)

}

func TestCheckExplodedFileCheck_IdenticalRefNames(t *testing.T) {
	original, _ := os.ReadFile("../test_specs/ref_test/orig/a.yaml")
	modified, _ := os.ReadFile("../test_specs/ref_test/mod/a.yaml")
	infoOrig, _ := datamodel.ExtractSpecInfo(original)
	infoMod, _ := datamodel.ExtractSpecInfo(modified)

	origDoc, _ := v3.CreateDocumentFromConfig(infoOrig, &datamodel.DocumentConfiguration{
		BasePath:            "../test_specs/ref_test/orig",
		AllowFileReferences: true,
		UseSchemaQuickHash:  true,
	})
	modDoc, _ := v3.CreateDocumentFromConfig(infoMod, &datamodel.DocumentConfiguration{
		BasePath:            "../test_specs/ref_test/mod",
		AllowFileReferences: true,
		UseSchemaQuickHash:  true,
	})

	changes := CompareOpenAPIDocuments(origDoc, modDoc)
	assert.Equal(t, 1, changes.TotalChanges())
	assert.Equal(t, 0, changes.TotalBreakingChanges())

	allChanges := changes.GetAllChanges()
	assert.Len(t, allChanges, 1)

}

// https://github.com/pb33f/libopenapi/issues/662
func TestCompareOpenAPIDocuments_UnrelatedCircularReference(t *testing.T) {
	original := `openapi: 3.0.3
info:
  title: Pets
  version: "1"
paths: {}
components:
  schemas:
    Owner:
      type: object
      properties:
        pet:
          type: object
          properties:
            name:
              type: string
    A:
      type: object
      properties:
        b:
          $ref: '#/components/schemas/B'
        c:
          $ref: '#/components/schemas/C'
    B:
      type: object
      properties:
        a:
          $ref: '#/components/schemas/A'
    C:
      type: object
      properties:
        a:
          $ref: '#/components/schemas/A'`
	modified := strings.Replace(original, "name:\n              type: string", "name:\n              type: integer", 1)

	config := datamodel.NewDocumentConfiguration()
	config.UseSchemaQuickHash = true
	infoOrig, _ := datamodel.ExtractSpecInfo([]byte(original))
	infoMod, _ := datamodel.ExtractSpecInfo([]byte(modified))
	origDoc, err := v3.CreateDocumentFromConfig(infoOrig, config)
	require.NoError(t, err)
	modDoc, err := v3.CreateDocumentFromConfig(infoMod, config)
	require.NoError(t, err)

	// two loops share A, and only one of them is recorded: hashing C still stops at A.
	changes := CompareOpenAPIDocuments(origDoc, modDoc)
	require.NotNil(t, changes)
	assert.Equal(t, 1, changes.TotalChanges())
	assert.Equal(t, 1, changes.TotalBreakingChanges())
}

// https://github.com/pb33f/libopenapi/issues/662
func TestCompareOpenAPIDocuments_CrossFileCircularReference(t *testing.T) {
	load := func(dir string) *v3.Document {
		spec, err := os.ReadFile(dir + "/root.yaml")
		require.NoError(t, err)
		info, err := datamodel.ExtractSpecInfo(spec)
		require.NoError(t, err)
		doc, err := v3.CreateDocumentFromConfig(info, &datamodel.DocumentConfiguration{
			BasePath:            dir,
			AllowFileReferences: true,
			UseSchemaQuickHash:  true,
		})
		require.NoError(t, err)
		return doc
	}

	// hashing has to stop at the loop, although the relative references don't match the journey as written.
	changes := CompareOpenAPIDocuments(load("../test_specs/circular_cross_file/orig"), load("../test_specs/circular_cross_file/mod"))
	require.NotNil(t, changes)
	assert.Equal(t, 1, changes.TotalChanges())
	assert.Equal(t, 1, changes.TotalBreakingChanges())
}

// Many references to one schema in a document with a reference loop: with quick hash, references after the
// first reuse the cached hash of the schema they point to rather than building it again. The result must be the
// same as without quick hash.
func TestCompareOpenAPIDocuments_QuickHashCyclicSharedRefs(t *testing.T) {
	spec := func(nameType string) []byte {
		return []byte(`openapi: 3.1.0
info:
  title: shared refs
  version: '1'
paths: {}
components:
  schemas:
    Pet:
      type: object
      properties:
        name:
          type: ` + nameType + `
    Owner:
      type: object
      properties:
        pet:
          $ref: '#/components/schemas/Pet'
        pets:
          type: array
          items:
            $ref: '#/components/schemas/Pet'
    Shop:
      type: object
      properties:
        featured:
          $ref: '#/components/schemas/Pet'
        owner:
          $ref: '#/components/schemas/Owner'
    Node:
      type: object
      properties:
        next:
          $ref: '#/components/schemas/Link'
    Link:
      type: object
      properties:
        node:
          $ref: '#/components/schemas/Node'`)
	}
	compare := func(quick bool) *model.DocumentChanges {
		config := datamodel.NewDocumentConfiguration()
		config.UseSchemaQuickHash = quick
		load := func(b []byte) *v3.Document {
			info, err := datamodel.ExtractSpecInfo(b)
			require.NoError(t, err)
			doc, err := v3.CreateDocumentFromConfig(info, config)
			require.NoError(t, err)
			return doc
		}
		return CompareOpenAPIDocuments(load(spec("string")), load(spec("integer")))
	}

	withQuickHash, without := compare(true), compare(false)
	require.NotNil(t, withQuickHash)
	require.NotNil(t, without)
	assert.Equal(t, without.TotalChanges(), withQuickHash.TotalChanges())
	assert.Equal(t, without.TotalBreakingChanges(), withQuickHash.TotalBreakingChanges())
	assert.Equal(t, 1, withQuickHash.TotalBreakingChanges()) // Pet.name: string -> integer
}

func TestCompareDocuments_ResponseHeaderNameCase(t *testing.T) {
	const swagger = `swagger: "2.0"
info: {title: t, version: "1"}
paths:
  /a:
    get:
      responses:
        "200":
          description: ok
          headers:
%s`
	const openapi = `openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /a:
    get:
      responses:
        "200":
          description: ok
          headers:
%s`
	v2Header := func(name, typ string) string { return fmt.Sprintf("            %s: {type: %s}\n", name, typ) }
	v3Header := func(name, typ string) string {
		return fmt.Sprintf("            %s: {schema: {type: %s}}\n", name, typ)
	}
	load := func(b []byte) *datamodel.SpecInfo {
		info, err := datamodel.ExtractSpecInfo(b)
		require.NoError(t, err)
		return info
	}
	compare := func(swaggerDoc bool, left, right string) *model.DocumentChanges {
		if swaggerDoc {
			l, err := v2.CreateDocumentFromConfig(load([]byte(fmt.Sprintf(swagger, left))), datamodel.NewDocumentConfiguration())
			require.NoError(t, err)
			r, err := v2.CreateDocumentFromConfig(load([]byte(fmt.Sprintf(swagger, right))), datamodel.NewDocumentConfiguration())
			require.NoError(t, err)
			return CompareSwaggerDocuments(l, r)
		}
		l, err := v3.CreateDocumentFromConfig(load([]byte(fmt.Sprintf(openapi, left))), datamodel.NewDocumentConfiguration())
		require.NoError(t, err)
		r, err := v3.CreateDocumentFromConfig(load([]byte(fmt.Sprintf(openapi, right))), datamodel.NewDocumentConfiguration())
		require.NoError(t, err)
		return CompareOpenAPIDocuments(l, r)
	}

	for _, swaggerDoc := range []bool{true, false} {
		h := v3Header
		if swaggerDoc {
			h = v2Header
		}
		tests := []struct {
			name        string
			left, right string
			changes     []string // in any order
			breaking    int
		}{
			{"case only", h("X-Foo", "string"), h("x-foo", "string"), nil, 0},
			{"rename", h("X-Foo", "string"), h("X-Bar", "string"), []string{"added X-Bar", "removed X-Foo"}, 1},
			{"case and type", h("X-Foo", "string"), h("x-foo", "integer"), []string{"modified string -> integer"}, 1},
			{"second spelling", h("X-Foo", "string"), h("X-Foo", "string") + h("x-foo", "integer"), []string{"added x-foo"}, 0},
			{"old second spelling removed", h("X-Foo", "string") + h("x-foo", "integer"), h("x-foo", "integer"), []string{"removed X-Foo"}, 1},
			{"old second spelling removed, reversed", h("x-foo", "integer") + h("X-Foo", "string"), h("x-foo", "integer"), []string{"removed X-Foo"}, 1},
		}
		for _, tt := range tests {
			t.Run(fmt.Sprintf("swagger=%v/%s", swaggerDoc, tt.name), func(t *testing.T) {
				changes := compare(swaggerDoc, tt.left, tt.right)
				if tt.changes == nil {
					assert.Nil(t, changes)
					return
				}
				require.NotNil(t, changes)
				var got []string
				for _, c := range changes.GetAllChanges() {
					switch c.ChangeType {
					case model.ObjectAdded:
						got = append(got, "added "+c.New)
					case model.ObjectRemoved:
						got = append(got, "removed "+c.Original)
					case model.Modified:
						got = append(got, "modified "+c.Original+" -> "+c.New)
					default:
						got = append(got, fmt.Sprint("change type ", c.ChangeType))
					}
				}
				assert.ElementsMatch(t, tt.changes, got)
				assert.Equal(t, tt.breaking, changes.TotalBreakingChanges())
			})
		}
	}
}

func TestCompareDocuments_ResponseHeaderNameCase_OtherResponseChanged(t *testing.T) {
	const swagger = `swagger: "2.0"
info: {title: t, version: "1"}
paths:
  /a:
    get:
      responses:
        "200":
          description: ok
          headers:
            %s: {type: string}
        "201":
          description: %s`
	const openapi = `openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /a:
    get:
      responses:
        "200":
          description: ok
          headers:
            %s: {schema: {type: string}}
        "201":
          description: %s`
	load := func(spec, header, description string) *datamodel.SpecInfo {
		info, err := datamodel.ExtractSpecInfo([]byte(fmt.Sprintf(spec, header, description)))
		require.NoError(t, err)
		return info
	}
	for _, swaggerDoc := range []bool{true, false} {
		t.Run(fmt.Sprintf("swagger=%v", swaggerDoc), func(t *testing.T) {
			var changes *model.DocumentChanges
			if swaggerDoc {
				l, err := v2.CreateDocumentFromConfig(load(swagger, "X-Foo", "made"), datamodel.NewDocumentConfiguration())
				require.NoError(t, err)
				r, err := v2.CreateDocumentFromConfig(load(swagger, "x-foo", "created"), datamodel.NewDocumentConfiguration())
				require.NoError(t, err)
				changes = CompareSwaggerDocuments(l, r)
			} else {
				l, err := v3.CreateDocumentFromConfig(load(openapi, "X-Foo", "made"), datamodel.NewDocumentConfiguration())
				require.NoError(t, err)
				r, err := v3.CreateDocumentFromConfig(load(openapi, "x-foo", "created"), datamodel.NewDocumentConfiguration())
				require.NoError(t, err)
				changes = CompareOpenAPIDocuments(l, r)
			}
			require.NotNil(t, changes)
			assert.Equal(t, 1, changes.TotalChanges())
			out, err := json.Marshal(changes)
			require.NoError(t, err)
			assert.Contains(t, string(out), `"201"`)
			assert.NotContains(t, string(out), `"200"`)
		})
	}
}
