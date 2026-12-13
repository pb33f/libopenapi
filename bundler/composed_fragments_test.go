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
      example: {discriminator: {mapping: {wolf: './breeds.yaml#/components/schemas/Wolf'}}}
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
		var example struct {
			Discriminator struct{ Mapping map[string]string }
		}
		require.NoError(t, schemas.GetOrZero("Pet").Schema().Example.Decode(&example))
		require.Equal(t, "./breeds.yaml#/components/schemas/Wolf", example.Discriminator.Mapping["wolf"])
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
	require.Nil(t, resolveComposedReference(root, missing, path, map[string]*index.SpecIndex{path: external}))
}

func TestComposedDiscriminatorInRequestBody(t *testing.T) {
	const root = `openapi: 3.1.0
info: {title: Animals, version: '1'}
paths:
  /pets:
    post:
      requestBody: {$ref: '#/components/requestBodies/Request'}
      responses: {'200': {description: ok}}
components:
  requestBodies:
    Request: {$ref: './requests.yaml#/components/requestBodies/Pet'}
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

func TestComposedDiscriminatorInNamedComponents(t *testing.T) {
	const root = `openapi: 3.1.0
info: {title: Animals, version: '1'}
paths: {}
components:
  schemas:
    example: {$ref: './animals.yaml#/Animal'}
  responses:
    RESPONSE_NAME:
      description: ok
      content:
        application/json:
          schema: {type: object, discriminator: {propertyName: kind, mapping: {dog: './dog.yaml'}}}
`
	cfg := externalRegressionConfig(t, map[string]string{
		"animals.yaml": "Animal: {type: object, discriminator: {propertyName: kind, mapping: {cat: './cat.yaml'}}}",
		"cat.yaml":     "type: string", "dog.yaml": "type: integer",
	})
	for _, name := range []string{"example", "examples", "schema", "x-pet"} {
		t.Run(name, func(t *testing.T) {
			checkComposedAPIs(t, strings.ReplaceAll(root, "RESPONSE_NAME", name), cfg, func(t *testing.T, doc *v3.Document, _ ComponentOriginMap) {
				s := doc.Components.Schemas
				require.Equal(t, []string{"string"}, s.GetOrZero("cat").Schema().Type)
				require.Equal(t, []string{"integer"}, s.GetOrZero("dog").Schema().Type)
				require.Equal(t, "#/components/schemas/cat", s.GetOrZero("example").Schema().Discriminator.Mapping.GetOrZero("cat"))
				response := doc.Components.Responses.GetOrZero(name)
				require.Equal(t, "#/components/schemas/dog", response.Content.GetOrZero("application/json").Schema.Schema().Discriminator.Mapping.GetOrZero("dog"))
			})
		})
	}
}

func TestComposedMappingThroughRootPointer(t *testing.T) {
	const root = `openapi: 3.1.0
info: {title: Animals, version: '1'}
paths: {}
components:
  schemas:
    Species: {$ref: '#/x-species'}
x-species:
  type: object
  discriminator: {propertyName: kind, mapping: {feline: '#/x-feline', unknown: '#/missing'}}
x-feline:
  type: object
  discriminator: {propertyName: breed, mapping: {cat: './cat.yaml'}}
x-unused:
  discriminator: {propertyName: kind, mapping: {dog: './dog.yaml'}}
`
	cfg := externalRegressionConfig(t, map[string]string{"cat.yaml": "type: string", "dog.yaml": "type: integer"})
	checkComposedAPIs(t, root, cfg, func(t *testing.T, doc *v3.Document, origins ComponentOriginMap) {
		s := doc.Components.Schemas
		require.ElementsMatch(t, []string{"Species", "cat"}, slices.Collect(s.KeysFromOldest()))
		require.Equal(t, "#/x-species", s.GetOrZero("Species").GetReference())
		require.Equal(t, "#/missing", s.GetOrZero("Species").Schema().Discriminator.Mapping.GetOrZero("unknown"))
		var feline struct {
			Discriminator struct{ Mapping map[string]string }
		}
		require.NoError(t, doc.Extensions.GetOrZero("x-feline").Decode(&feline))
		require.Equal(t, "#/components/schemas/cat", feline.Discriminator.Mapping["cat"])
		if origins != nil {
			require.Len(t, origins, 1)
		}
	})
}

func TestComposedInvalidMappingInNamedResponse(t *testing.T) {
	document := parseYAMLNode(t, []byte(`components:
  responses:
    examples:
      description: ok
      content:
        application/json:
          schema: {discriminator: {propertyName: kind, mapping: {cat: [invalid]}}}
`))
	_, err := (&fragmentIndex{schemas: make(map[*yaml.Node]struct{})}).collectMappings(compositionFragment{node: document})
	require.ErrorContains(t, err, "discriminator.mapping.cat")
}

func TestComposedDiscriminatorScalarAlias(t *testing.T) {
	const root = `openapi: 3.1.0
info: {title: Animals, version: '1'}
paths: {}
x-original-url: &file './cat.yaml'
components:
  schemas:
    Pet:
      description: *file
      type: object
      discriminator: {propertyName: kind, mapping: {cat: *file}}
`
	cfg := externalRegressionConfig(t, map[string]string{"cat.yaml": "type: string"})
	checkComposedAPIs(t, root, cfg, func(t *testing.T, doc *v3.Document, _ ComponentOriginMap) {
		pet := doc.Components.Schemas.GetOrZero("Pet").Schema()
		require.Equal(t, "./cat.yaml", doc.Extensions.GetOrZero("x-original-url").Value)
		require.Equal(t, "./cat.yaml", pet.Description)
		require.Equal(t, "#/components/schemas/cat", pet.Discriminator.Mapping.GetOrZero("cat"))
	})
}

func TestComposedDiscriminatorMappingAliasKeepsLiteral(t *testing.T) {
	const root = `openapi: 3.1.0
info: {title: Animals, version: '1'}
paths: {}
components:
  schemas:
    Literal:
      type: object
      example: {lookup: &value LITERAL}
    Pet: SCHEMA
`
	const table = "{cat: './cat.yaml'}"
	const discriminator = "{propertyName: kind, mapping: " + table + "}"
	cfg := externalRegressionConfig(t, map[string]string{"cat.yaml": "type: string"})
	for _, tc := range []struct{ name, literal, schema string }{
		{"mapping alias", table, "{type: object, discriminator: {propertyName: kind, mapping: *value}}"},
		{"mapping merge", table, "{type: object, discriminator: {propertyName: kind, mapping: {<<: *value}}}"},
		{"discriminator alias", discriminator, "{type: object, discriminator: *value}"},
		{"discriminator merge", discriminator, "{type: object, discriminator: {<<: *value}}"},
		{"schema merge", "{type: object, discriminator: " + discriminator + "}", "{<<: *value}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := strings.NewReplacer("LITERAL", tc.literal, "SCHEMA", tc.schema).Replace(root)
			checkComposedAPIs(t, spec, cfg, func(t *testing.T, doc *v3.Document, _ ComponentOriginMap) {
				s := doc.Components.Schemas
				example, err := yaml.Marshal(s.GetOrZero("Literal").Schema().Example)
				require.NoError(t, err)
				require.Contains(t, string(example), "./cat.yaml")
				require.Equal(t, "#/components/schemas/cat", s.GetOrZero("Pet").Schema().Discriminator.Mapping.GetOrZero("cat"))
			})
		})
	}
}

func TestInlineLiteralMappingAlias(t *testing.T) {
	const root = `openapi: 3.1.0
info: {title: Examples, version: '1'}
paths: {}
x-doc-example:
  values: &values {cat: './types.yaml#/components/schemas/Cat'}
  discriminator: {propertyName: sample, mapping: *values}
`
	cfg := externalRegressionConfig(t, map[string]string{"types.yaml": "components: {schemas: {Cat: {type: string}}}"})
	out, err := BundleBytesWithConfig([]byte(root), cfg, &BundleInlineConfig{ResolveDiscriminatorExternalRefs: true})
	require.NoError(t, err)
	doc := parseBundledV3Document(t, out)
	require.Nil(t, doc.Components)
	var literal struct {
		Discriminator struct{ Mapping map[string]string }
	}
	require.NoError(t, doc.Extensions.GetOrZero("x-doc-example").Decode(&literal))
	require.Equal(t, "./types.yaml#/components/schemas/Cat", literal.Discriminator.Mapping["cat"])
}

func TestComposedBytesStrictValidationIgnoresUnusedFragment(t *testing.T) {
	const root = `openapi: 3.0.3
info: {title: Animals, version: '1'}
paths: {}
components:
  schemas:
    Animal: {$ref: './models.yaml#/components/schemas/Pet'}
`
	cfg := externalRegressionConfig(t, map[string]string{
		"models.yaml": `openapi: 3.0.3
info: {title: Models, version: '1'}
paths: {}
components:
  schemas:
    Pet: {type: object, discriminator: {propertyName: kind, mapping: {cat: './cat.yaml'}}}
    Unused: {$ref: './dog.yaml', description: invalid sibling in OpenAPI 3.0}
`,
		"cat.yaml": "type: string", "dog.yaml": "type: integer",
	})
	composition := &BundleCompositionConfig{StrictValidation: true}
	check := func(t *testing.T, out []byte) {
		t.Helper()
		schemas := parseBundledV3Document(t, out).Components.Schemas
		require.ElementsMatch(t, []string{"Animal", "Pet", "cat"}, slices.Collect(schemas.KeysFromOldest()))
		require.Equal(t, "#/components/schemas/cat", schemas.GetOrZero("Pet").Schema().Discriminator.Mapping.GetOrZero("cat"))
	}
	t.Run("BundleBytesComposed", func(t *testing.T) {
		out, err := BundleBytesComposed([]byte(root), cfg, composition)
		require.NoError(t, err)
		check(t, out)
	})
	t.Run("BundleBytesComposedWithOrigins", func(t *testing.T) {
		result, err := BundleBytesComposedWithOrigins([]byte(root), cfg, composition)
		require.NoError(t, err)
		check(t, result.Bytes)
		require.Len(t, result.Origins, 2)
	})
}
