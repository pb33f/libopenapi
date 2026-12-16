// Copyright 2026 Dave Shanley / Quobix
// SPDX-License-Identifier: MIT

package libopenapi

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pb33f/libopenapi/datamodel"
	"github.com/pb33f/testify/require"
)

func TestCompareNamedRootReportsSharedDeclarationOnce(t *testing.T) {
	for _, alias := range []bool{false, true} {
		for _, quick := range []bool{false, true} {
			t.Run(fmt.Sprintf("alias=%t/quick=%t", alias, quick), func(t *testing.T) {
				doc := func(limit int) Document {
					cfg := externalRegressionConfig(t, nil)
					cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
					cfg.UseSchemaQuickHash = quick
					source := fmt.Sprintf(`openapi: 3.1.0
info: {title: Stock, version: '1'}
paths:
  /order:
    post:
      requestBody:
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Order'}
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Stock'}
components:
  schemas:
    Order:
      description: Order with a %d character code
      allOf:
        - $ref: '#/components/schemas/Stock'
    Stock:
      type: object
      properties:
        code: {type: string, maxLength: %d}
`, limit, limit)
					if alias {
						source = strings.Replace(source, "    Stock:", "    Alias: {$ref: '#/components/schemas/Stock'}\n    Stock:", 1)
						source = strings.Replace(source, "- $ref: '#/components/schemas/Stock'", "- $ref: '#/components/schemas/Alias'", 1)
					}
					d, err := NewDocumentWithConfiguration([]byte(source), cfg)
					require.NoError(t, err)
					t.Cleanup(d.Release)
					return d
				}
				changes, err := CompareDocuments(doc(10), doc(8))
				require.NoError(t, err)
				require.Len(t, changes.GetAllChanges(), 2)
				require.Equal(t, 1, changes.TotalBreakingChanges())
				schemas := changes.ComponentsChanges.SchemaChanges
				require.Len(t, schemas["Order"].GetAllChanges(), 1)
				require.Equal(t, "description", schemas["Order"].GetAllChanges()[0].Property)
				change := schemas["Stock"].GetAllChanges()[0]
				require.Equal(t, "maxLength", change.Property)
				uses := change.GetUses()
				require.Len(t, uses, 2)
				require.True(t, uses[0].Breaking)
				refs := []string{"#/components/schemas/Order"}
				if alias {
					refs = append(refs, "#/components/schemas/Alias")
				}
				require.Equal(t, append(refs, "#/components/schemas/Stock"), uses[0].References)
				require.False(t, uses[1].Breaking)
				require.Equal(t, []string{"#/components/schemas/Stock"}, uses[1].References)
			})
		}
	}
}

func externalRegressionConfig(t *testing.T, files map[string]string) *datamodel.DocumentConfiguration {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0600))
	}
	return &datamodel.DocumentConfiguration{BasePath: dir, AllowFileReferences: true}
}

func TestCompareNamedRootItemSchemaAndPartialComponents(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprintf("partial=%t", partial), func(t *testing.T) {
			doc := func(n int) Document {
				cfg := externalRegressionConfig(t, nil)
				cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
				other, field := "", "itemSchema"
				if partial {
					other, field = "  examples: []\n", "schema"
				}
				source := fmt.Sprintf(`openapi: 3.2.0
info: {title: Stock, version: '1'}
paths:
  /item:
    post:
      requestBody:
        content:
          application/jsonl:
            example: item-%d
            %s: {$ref: '#/components/schemas/Stock'}
      responses:
        '200': {description: OK}
components:
%s  schemas:
    Stock:
      type: string
      maxLength: %d
`, n, field, other, n)
				d, err := NewDocumentWithConfiguration([]byte(source), cfg)
				require.NoError(t, err)
				t.Cleanup(d.Release)
				return d
			}
			changes, err := CompareDocuments(doc(10), doc(8))
			if partial {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.NotNil(t, changes)
			require.Len(t, changes.GetAllChanges(), 2)
			require.Equal(t, 1, changes.TotalBreakingChanges())
			var fields []string
			for _, change := range changes.GetAllChanges() {
				fields = append(fields, change.Property)
			}
			require.ElementsMatch(t, []string{"example", "maxLength"}, fields)
		})
	}
}

func TestCompareNamedRootMergedItemSchema(t *testing.T) {
	for _, quick := range []bool{false, true} {
		t.Run(fmt.Sprintf("quick=%t", quick), func(t *testing.T) {
			doc := func(example, values string) Document {
				cfg := externalRegressionConfig(t, nil)
				cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
				cfg.UseSchemaQuickHash = quick
				source := fmt.Sprintf(`openapi: 3.2.0
info: {title: Stock, version: '1'}
x-base: &base {type: string}
paths:
  /items:
    get:
      responses:
        '200':
          description: OK
          content:
            application/jsonl:
              example: %s
              itemSchema: {$ref: '#/components/schemas/Stock'}
components:
  schemas:
    Stock:
      <<: *base
      enum: [%s]
`, example, values)
				d, err := NewDocumentWithConfiguration([]byte(source), cfg)
				require.NoError(t, err)
				t.Cleanup(d.Release)
				return d
			}
			changes, err := CompareDocuments(doc("ready", "ready"), doc("late", "ready, late"))
			require.NoError(t, err)
			require.Len(t, changes.GetAllChanges(), 2)
			edits := changes.ComponentsChanges.SchemaChanges["Stock"].GetAllChanges()
			require.Len(t, edits, 1)
			require.Equal(t, "enum", edits[0].Property)
			uses := edits[0].GetUses()
			require.Len(t, uses, 1)
			use := uses[0]
			require.Equal(t, "/paths/~1items/get/responses/200/content/application~1jsonl/itemSchema", use.At)
			require.Equal(t, []string{"#/components/schemas/Stock"}, use.References)
			require.Equal(t, 13, *use.Context.OriginalLine)
			require.Equal(t, 13, *use.Context.NewLine)
			require.Equal(t, "output", use.Flow)
			require.Equal(t, "widened", use.Effect)
			require.True(t, use.Breaking)
			require.Equal(t, 1, changes.TotalBreakingChanges())
		})
	}
}
