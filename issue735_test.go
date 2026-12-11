// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package libopenapi

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pb33f/libopenapi/datamodel"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

// https://github.com/pb33f/libopenapi/issues/735
func TestIssue735_RelativeRefOutsideBasePath(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"api/openapi.yaml": `openapi: 3.0.3
info: {title: root, version: '1'}
paths:
  /events:
    get:
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '../other/events.yaml#/components/schemas/Event'
`,
		"other/events.yaml": `components:
  schemas:
    Event:
      type: object
      properties:
        pet:
          $ref: './openapi.yaml#/components/schemas/Pet'
`,
		"other/openapi.yaml": `openapi: 3.0.3
info: {title: other, version: '1'}
paths: {}
components:
  schemas:
    Pet:
      type: object
      properties:
        name: {type: string}
`,
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}

	specPath := filepath.Join(dir, "api", "openapi.yaml")
	spec, err := os.ReadFile(specPath)
	require.NoError(t, err)

	doc, err := NewDocumentWithConfiguration(spec, &datamodel.DocumentConfiguration{
		SpecFilePath: specPath,
		BasePath:     filepath.Join(dir, "api"),
	})
	require.NoError(t, err)

	model, err := doc.BuildV3Model()
	require.NoError(t, err)

	media := model.Model.Paths.PathItems.GetOrZero("/events").Get.Responses.Codes.
		GetOrZero("200").Content.GetOrZero("application/json")
	pet := media.Schema.Schema().Properties.GetOrZero("pet").Schema()
	require.NotNil(t, pet)
	assert.NotNil(t, pet.Properties.GetOrZero("name"))
}

// the root document's own refs keep preferring BasePath, however SpecFilePath is spelled.
func TestIssue735_RootDocumentPrefersBasePath(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"spec.yaml": `openapi: 3.0.3
info: {title: root, version: '1'}
paths:
  /pets:
    get:
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: './common.yaml#/components/schemas/Pet'
`,
		"common.yaml": `components:
  schemas:
    Pet: {type: object, description: next to the root spec}
`,
		"schemas/common.yaml": `components:
  schemas:
    Pet: {type: object, description: under BasePath}
`,
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	spec, err := os.ReadFile(filepath.Join(dir, "spec.yaml"))
	require.NoError(t, err)
	t.Chdir(dir)

	for name, config := range map[string]datamodel.DocumentConfiguration{
		"absolute": {SpecFilePath: filepath.Join(dir, "spec.yaml"), BasePath: filepath.Join(dir, "schemas")},
		"relative": {SpecFilePath: "spec.yaml", BasePath: "schemas"},
	} {
		t.Run(name, func(t *testing.T) {
			doc, err := NewDocumentWithConfiguration(spec, &config)
			require.NoError(t, err)

			model, err := doc.BuildV3Model()
			require.NoError(t, err)

			media := model.Model.Paths.PathItems.GetOrZero("/pets").Get.Responses.Codes.
				GetOrZero("200").Content.GetOrZero("application/json")
			require.NotNil(t, media.Schema.Schema())
			assert.Equal(t, "under BasePath", media.Schema.Schema().Description)
		})
	}
}

// A file beside the root spec is not the root spec. With an absolute SpecFilePath,
// its relative refs use the sibling. The root spec itself still prefers BasePath.
func TestIssue735_SiblingBesideRootUsesOwnFile(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"spec.yaml": `openapi: 3.0.3
info: {title: root, version: '1'}
paths:
  /events:
    get:
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: './events.yaml#/components/schemas/Event'
`,
		"events.yaml": `components:
  schemas:
    Event:
      type: object
      properties:
        id:
          $ref: './common.yaml#/components/schemas/Id'
`,
		"common.yaml": `components:
  schemas:
    Id: {type: string}
`,
		"schemas/common.yaml": `components:
  schemas:
    Id: {type: integer}
`,
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	specPath := filepath.Join(dir, "spec.yaml")
	spec, err := os.ReadFile(specPath)
	require.NoError(t, err)

	doc, err := NewDocumentWithConfiguration(spec, &datamodel.DocumentConfiguration{
		SpecFilePath: specPath,
		BasePath:     filepath.Join(dir, "schemas"),
	})
	require.NoError(t, err)

	model, err := doc.BuildV3Model()
	require.NoError(t, err)

	media := model.Model.Paths.PathItems.GetOrZero("/events").Get.Responses.Codes.
		GetOrZero("200").Content.GetOrZero("application/json")
	id := media.Schema.Schema().Properties.GetOrZero("id").Schema()
	require.NotNil(t, id)
	assert.Equal(t, []string{"string"}, id.Type)
}
