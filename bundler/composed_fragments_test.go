// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package bundler

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi/datamodel"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/testify/require"
)

// Each API mutates its input, so build a fresh model for each call.
func checkComposedAPIs(t *testing.T, root string, cfg *datamodel.DocumentConfiguration, check func(*testing.T, *v3.Document, ComponentOriginMap)) {
	t.Helper()
	for _, api := range []string{"BundleDocumentComposed", "BundleDocumentComposedWithOrigins"} {
		t.Run(api, func(t *testing.T) {
			doc, err := libopenapi.NewDocumentWithConfiguration([]byte(root), cfg)
			require.NoError(t, err)
			model, err := doc.BuildV3Model()
			require.NoError(t, err)
			if api == "BundleDocumentComposedWithOrigins" {
				result, err := BundleDocumentComposedWithOrigins(&model.Model, nil)
				require.NoError(t, err)
				require.NotNil(t, result.Origins)
				check(t, parseBundledV3Document(t, result.Bytes), result.Origins)
			} else {
				out, err := BundleDocumentComposed(&model.Model, nil)
				require.NoError(t, err)
				check(t, parseBundledV3Document(t, out), nil)
			}
		})
	}
}

func TestComposedReachableFragments(t *testing.T) {
	const root = `openapi: 3.0.3
info: {title: Documents, version: '1'}
paths:
  /pets/options: {$ref: './pets/paths.yaml#/paths/~1pets~1options'}
  /docs/{id}: {$ref: './docs/paths.yaml#/paths/~1docs~1{id}'}
`
	cfg := externalRegressionConfig(t, map[string]string{
		"api/openapi.yaml": root,
		"api/pets/paths.yaml": `paths:
  /pets/options:
    get: {responses: {'200': {description: ok}}}
  /pets:
    get:
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema: {$ref: '../../other/openapi.yaml#/components/schemas/Id'}
`,
		"api/docs/paths.yaml": `paths:
  /docs/{id}:
    parameters: [{$ref: '../common/parameters.yaml#/components/parameters/id'}]
    get: {responses: {'200': {description: ok}}}
`,
		"api/common/parameters.yaml": `components:
  parameters:
    id: {name: id, in: path, required: true, schema: {$ref: './schemas.yaml#/components/schemas/Id'}}
`,
		"api/common/schemas.yaml": "components: {schemas: {Id: {type: string, format: uuid}}}",
		"other/openapi.yaml":      "components: {schemas: {Id: {type: integer}}}",
	})
	cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api", "openapi.yaml")

	checkComposedAPIs(t, root, cfg, func(t *testing.T, doc *v3.Document, origins ComponentOriginMap) {
		schemas := doc.Components.Schemas
		require.Equal(t, []string{"Id"}, slices.Collect(schemas.KeysFromOldest()))
		id := schemas.GetOrZero("Id").Schema()
		require.Equal(t, []string{"string"}, id.Type)
		require.Equal(t, "uuid", id.Format)
		param := doc.Paths.PathItems.GetOrZero("/docs/{id}").Parameters[0]
		require.Equal(t, "#/components/parameters/id", param.GoLow().GetReference())
		require.Equal(t, "#/components/schemas/Id", param.Schema.GetReference())
		if origins != nil {
			require.Len(t, origins, 2)
			origin := origins["#/components/schemas/Id"]
			require.NotNil(t, origin)
			require.Equal(t, filepath.Join(cfg.BasePath, "api", "common", "schemas.yaml"), origin.OriginalFile)
			require.False(t, origin.WasRenamed)
		}
	})
}

func TestComposedReachableDiscriminatorMappings(t *testing.T) {
	const root = `openapi: 3.1.0
info: {title: Animals, version: '1'}
paths: {}
components:
  schemas:
    Pet:
      oneOf:
        - {$ref: './animals.yaml#/components/schemas/Feline'}
        - {$ref: './animals.yaml#/components/schemas/Canine'}
`
	cfg := externalRegressionConfig(t, map[string]string{
		"animals.yaml": `x-feline: &feline
  discriminator: {propertyName: kind, mapping: {cat: './breeds.yaml#/components/schemas/Cat', other: 'urn:example:other'}}
components:
  schemas:
    Feline:
      <<: *feline
      type: object
    Canine:
      type: object
      discriminator: {propertyName: kind, mapping: {dog: './breeds.yaml#/components/schemas/Dog'}}
    Unused:
      type: object
      discriminator: {propertyName: kind, mapping: {wolf: './breeds.yaml#/components/schemas/Wolf'}}
    InvalidUnused:
      discriminator: {propertyName: kind, mapping: {bad: [invalid]}}
`,
		"breeds.yaml": `components:
  schemas:
    Cat:
      type: object
      discriminator: {propertyName: breed, mapping: {tabby: '#/components/schemas/Tabby'}}
    Tabby:
      type: object
      properties: {id: {$ref: './id.yaml'}}
    Dog: {type: object}
    Wolf: {type: object}
`,
		"id.yaml": "type: integer",
	})
	cfg.SpecFilePath = filepath.Join(cfg.BasePath, "root.yaml")

	checkComposedAPIs(t, root, cfg, func(t *testing.T, doc *v3.Document, origins ComponentOriginMap) {
		schemas := doc.Components.Schemas
		require.ElementsMatch(t, []string{"Pet", "Feline", "Canine", "Cat", "Dog", "Tabby", "id"}, slices.Collect(schemas.KeysFromOldest()))
		for _, m := range []struct{ schema, tag, target string }{
			{"Feline", "cat", "Cat"}, {"Canine", "dog", "Dog"}, {"Cat", "tabby", "Tabby"},
		} {
			mapping := schemas.GetOrZero(m.schema).Schema().Discriminator.Mapping
			require.Equal(t, "#/components/schemas/"+m.target, mapping.GetOrZero(m.tag))
		}
		require.Equal(t, "#/components/schemas/id", schemas.GetOrZero("Tabby").Schema().Properties.GetOrZero("id").GetReference())
		require.Equal(t, "urn:example:other", schemas.GetOrZero("Feline").Schema().Discriminator.Mapping.GetOrZero("other"))
		if origins != nil {
			require.Len(t, origins, schemas.Len()-1) // Pet is declared in the root.
			require.Contains(t, origins, "#/components/schemas/Tabby")
			require.NotContains(t, origins, "#/components/schemas/Wolf")
		}
	})
}

func TestComposedAliasInUnusedFragment(t *testing.T) {
	const root = `openapi: 3.1.0
info: {title: Responses, version: '1'}
paths:
  /used: {$ref: './paths.yaml#/entries/0'}
  /health: {$ref: './paths.yaml#/health'}
  /ready: {$ref: './paths.yaml#/ready'}
components:
  schemas:
    Wrapper: {type: object, properties: {thing: {$ref: './parts.yaml#/Thing'}}}
`
	cfg := externalRegressionConfig(t, map[string]string{
		"paths.yaml": `entries:
  - get:
      responses:
        '200': &shared {$ref: './parts.yaml#/Thing'}
  - get:
      responses:
        '200': {description: ok, content: {application/json: {schema: *shared}}}
health: {get: &probe {responses: {'200': {description: healthy}}}}
ready: {get: *probe}
`,
		"parts.yaml": "Thing: {description: answer}",
	})
	checkComposedAPIs(t, root, cfg, func(t *testing.T, doc *v3.Document, origins ComponentOriginMap) {
		wrapper := doc.Components.Schemas.GetOrZero("Wrapper").Schema()
		require.Equal(t, "#/components/schemas/Thing", wrapper.Properties.GetOrZero("thing").GetReference())
		require.Equal(t, "answer", doc.Components.Responses.GetOrZero("Thing").Description)
		response := doc.Paths.PathItems.GetOrZero("/used").Get.Responses.Codes.GetOrZero("200")
		require.Equal(t, "#/components/responses/Thing", response.GoLow().GetReference())
		for _, path := range []string{"/health", "/ready"} {
			require.Equal(t, "healthy", doc.Paths.PathItems.GetOrZero(path).Get.Responses.Codes.GetOrZero("200").Description)
		}
	})
}

func TestComposedDiscriminatorCollisionOrder(t *testing.T) {
	const root = `openapi: 3.1.0
info: {title: Animals, version: '1'}
paths: {}
components:
  schemas:
    Pet:
      oneOf:
        - {$ref: './animals.yaml#/components/schemas/Canine'}
        - {$ref: './animals.yaml#/components/schemas/Feline'}
`
	cfg := externalRegressionConfig(t, map[string]string{
		"animals.yaml": `components:
  schemas:
    Feline: {type: object, discriminator: {propertyName: kind, mapping: {cat: './cats.yaml#/components/schemas/Id'}}}
    Canine: {type: object, discriminator: {propertyName: kind, mapping: {dog: './dogs.yaml#/components/schemas/Id'}}}
`,
		"cats.yaml":    "components: {schemas: {Id: {type: string, format: uuid, allOf: [{$ref: './cats-id.yaml#/components/schemas/Limit'}]}}}",
		"dogs.yaml":    "components: {schemas: {Id: {type: integer, allOf: [{$ref: './dogs-id.yaml#/components/schemas/Limit'}]}}}",
		"cats-id.yaml": "components: {schemas: {Limit: {type: string, maxLength: 36}}}",
		"dogs-id.yaml": "components: {schemas: {Limit: {type: integer, maximum: 42}}}",
	})
	checkComposedAPIs(t, root, cfg, func(t *testing.T, doc *v3.Document, origins ComponentOriginMap) {
		s := doc.Components.Schemas
		require.Equal(t, "#/components/schemas/Id", s.GetOrZero("Feline").Schema().Discriminator.Mapping.GetOrZero("cat"))
		require.Equal(t, "#/components/schemas/Id__dogs", s.GetOrZero("Canine").Schema().Discriminator.Mapping.GetOrZero("dog"))
		require.Equal(t, "uuid", s.GetOrZero("Id").Schema().Format)
		require.Equal(t, []string{"integer"}, s.GetOrZero("Id__dogs").Schema().Type)
		require.Equal(t, "#/components/schemas/Limit", s.GetOrZero("Id").Schema().AllOf[0].GetReference())
		require.Equal(t, "#/components/schemas/Limit__dogs-id", s.GetOrZero("Id__dogs").Schema().AllOf[0].GetReference())
		require.Equal(t, []string{"string"}, s.GetOrZero("Limit").Schema().Type)
		require.Equal(t, []string{"integer"}, s.GetOrZero("Limit__dogs-id").Schema().Type)
	})
}

func TestComposedDiscriminatorRelativeToEachSource(t *testing.T) {
	const root = `openapi: 3.1.0
info: {title: Animals, version: '1'}
paths: {}
components:
  schemas:
    Pet: {oneOf: [{$ref: './cats/pet.yaml#/Cat'}, {$ref: './dogs/pet.yaml#/Dog'}]}
`
	const mapped = "{type: object, discriminator: {propertyName: kind, mapping: {id: './types.yaml#/components/schemas/Id'}}}"
	cfg := externalRegressionConfig(t, map[string]string{
		"cats/pet.yaml": "Cat: " + mapped, "cats/types.yaml": "components: {schemas: {Id: {type: string}}}",
		"dogs/pet.yaml": "Dog: " + mapped, "dogs/types.yaml": "components: {schemas: {Id: {type: integer}}}",
	})
	checkComposedAPIs(t, root, cfg, func(t *testing.T, doc *v3.Document, origins ComponentOriginMap) {
		schemas := doc.Components.Schemas
		for _, item := range []struct{ schema, kind, dir string }{{"Cat", "string", "cats"}, {"Dog", "integer", "dogs"}} {
			target := schemas.GetOrZero(item.schema).Schema().Discriminator.Mapping.GetOrZero("id")
			name, ok := strings.CutPrefix(target, "#/components/schemas/")
			require.True(t, ok)
			require.Equal(t, []string{item.kind}, schemas.GetOrZero(name).Schema().Type)
			if origins != nil {
				require.Equal(t, filepath.Join(cfg.BasePath, item.dir, "types.yaml"), origins[target].OriginalFile)
			}
		}
	})
}

func TestComposedFragmentSourcePath(t *testing.T) {
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(`Lists: {"200": [{"/a~b": {type: object}}]}`), &root))
	for _, tc := range []struct {
		pointer string
		want    []string
	}{
		{"#/Lists/200/0/~1a~0b", []string{"Lists", "200", "~1a~b"}},
		{"#/lists/200/0", nil}, // JSON Pointer keys are case-sensitive.
		{"#/Lists/200/1", nil},
		{"#/Lists/200/unknown", nil},
	} {
		require.Equal(t, tc.want, fragmentSourcePath(&root, tc.pointer), tc.pointer)
	}
}

func TestComposedMissingFragment(t *testing.T) {
	root, rolodex := buildResolveRefContext(t)
	external := rolodex.GetIndexes()[0]
	path := external.GetSpecAbsolutePath()
	missing := &index.Reference{FullDefinition: path + "#/missing"}
	require.Nil(t, resolveComposedReference(root, missing, root, map[string]*index.SpecIndex{path: external}))
}

func TestComposedDiscriminatorInRequestBody(t *testing.T) {
	const root = `openapi: 3.1.0
info: {title: Animals, version: '1'}
paths:
  /pets:
    post:
      requestBody: {$ref: './requests.yaml#/components/requestBodies/Pet'}
      responses: {'200': {description: ok}}
`
	cfg := externalRegressionConfig(t, map[string]string{
		"requests.yaml": `components:
  requestBodies:
    Pet:
      required: true
      content:
        application/json:
          schema:
            type: object
            discriminator: {propertyName: kind, mapping: {cat: './cat.yaml'}}
`,
		"cat.yaml": "type: object",
	})
	checkComposedAPIs(t, root, cfg, func(t *testing.T, doc *v3.Document, origins ComponentOriginMap) {
		body := doc.Components.RequestBodies.GetOrZero("Pet")
		mapping := body.Content.GetOrZero("application/json").Schema.Schema().Discriminator.Mapping
		require.Equal(t, "#/components/schemas/cat", mapping.GetOrZero("cat"))
		require.NotNil(t, doc.Components.Schemas.GetOrZero("cat"))
	})
}
