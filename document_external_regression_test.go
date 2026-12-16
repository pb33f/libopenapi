// Copyright 2026 Dave Shanley / Quobix
// SPDX-License-Identifier: MIT

package libopenapi

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/pb33f/libopenapi/datamodel"
	"github.com/pb33f/testify/require"
)

func TestCompareNamedRootReportsSharedDeclarationOnce(t *testing.T) {
	doc := func(limit int) Document {
		cfg := externalRegressionConfig(t, nil)
		cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
		d, err := NewDocumentWithConfiguration([]byte(fmt.Sprintf(`openapi: 3.1.0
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
`, limit, limit)), cfg)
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
	require.Equal(t, []string{"#/components/schemas/Order", "#/components/schemas/Stock"}, uses[0].References)
	require.False(t, uses[1].Breaking)
	require.Equal(t, []string{"#/components/schemas/Stock"}, uses[1].References)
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
