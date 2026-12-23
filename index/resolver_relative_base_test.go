// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package index

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/utils"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

// Two files share the name policy.yml, one in responses/ and one in models/. The response refers to
// models/policy_record.yml, and the record refers to its sibling models/policy.yml. Once in-place resolution has copied
// the record into the response, a walk of the response reaches the record's relative $refs. They were written in
// models/, so they must resolve to models/policy.yml, not to responses/policy.yml, which is the file being walked.
// sameNameFilesRolodex indexes a spec where responses/policy.yml and models/policy.yml share a name, and returns the
// rolodex with a lookup of its indexes by path suffix.
func sameNameFilesRolodex(t *testing.T, recordID string) (*Rolodex, func(string) *SpecIndex) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "My Specs")
	files := map[string]string{
		"openapi.yaml": `openapi: 3.0.3
info:
  title: same-name files
  version: 1.0.0
paths:
  /policy:
    get:
      $ref: 'droplets/get_policy.yml'
`,
		"droplets/get_policy.yml": `operationId: getPolicy
responses:
  '200':
    $ref: 'responses/policy.yml'
`,
		"droplets/responses/policy.yml": `description: a response
content:
  application/json:
    schema:
      properties:
        policy:
          $ref: '../models/policy_record.yml'
`,
		"droplets/models/policy_record.yml": `type: object
properties:
  backup_policy:
    allOf:
      - $ref: 'policy.yml'
      - description: the policy
  current_policy:
    $ref: 'policy.yml'
`,
		"droplets/models/policy.yml": `type: object
properties:
  plan:
    type: string
`,
	}
	if recordID != "" {
		files["openapi.yaml"] = strings.Replace(files["openapi.yaml"], "3.0.3", "3.1.0", 1)
		const record = "droplets/models/policy_record.yml"
		files[record] = "$id: " + recordID + "\n" + files[record]
	}
	for name, body := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o644))
	}

	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(files["openapi.yaml"]), &root))
	fileFS, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: dir, DirFS: os.DirFS(dir)})
	require.NoError(t, err)
	config := CreateOpenAPIIndexConfig()
	config.BasePath = dir
	config.SpecFilePath = filepath.Join(dir, "openapi.yaml")
	rolodex := NewRolodex(config)
	rolodex.AddLocalFS(dir, fileFS)
	rolodex.SetRootNode(&root)
	require.NoError(t, rolodex.IndexTheRolodex(context.Background()))

	return rolodex, func(suffix string) *SpecIndex {
		for _, idx := range rolodex.GetIndexes() {
			if strings.HasSuffix(filepath.ToSlash(idx.GetSpecAbsolutePath()), suffix) {
				return idx
			}
		}
		t.Fatalf("no index for %s", suffix)
		return nil
	}
}

func TestResolver_RelativeRefInCopiedContentUsesItsOwnFile(t *testing.T) {
	_, indexFor := sameNameFilesRolodex(t, "")

	// The rolodex runs one resolver per file in load order, which changes between runs. Run the response's resolver
	// first, so it copies the record into the response, then walk the response from the operation that refers to it.
	NewResolver(indexFor("droplets/responses/policy.yml")).Resolve()
	operation := NewResolver(indexFor("droplets/get_policy.yml"))
	operation.Resolve()

	assert.Empty(t, operation.GetCircularReferences(), "no file refers back to itself")
	assert.Empty(t, operation.GetResolvingErrors())
}

func TestResolver_CopiedRelativeSchemaID(t *testing.T) {
	for _, first := range []string{"operation", "response"} {
		t.Run(first, func(t *testing.T) {
			_, indexFor := sameNameFilesRolodex(t, "policy_record.yml")
			if first == "response" {
				response := NewResolver(indexFor("droplets/responses/policy.yml"))
				response.Resolve()
				require.Empty(t, response.GetResolvingErrors())
			}
			operation := NewResolver(indexFor("droplets/get_policy.yml"))
			operation.Resolve()
			assert.Empty(t, operation.GetCircularReferences())
			assert.Empty(t, operation.GetResolvingErrors())
		})
	}
}

func TestResolver_BaseReferenceForNode(t *testing.T) {
	rolodex, indexFor := sameNameFilesRolodex(t, "")
	response := indexFor("droplets/responses/policy.yml")
	record := indexFor("droplets/models/policy_record.yml")
	resolver := NewResolver(response)
	responseRef := &Reference{FullDefinition: response.GetSpecAbsolutePath()}
	recordValue := utils.GetRefValueNode(findMappingWithRef(record.GetRootNode(), "policy.yml"))
	require.NotNil(t, recordValue)
	responseValue := utils.GetRefValueNode(findMappingWithRef(response.GetRootNode(), "../models/policy_record.yml"))
	require.NotNil(t, responseValue)

	// a $ref written by the walked file keeps the walked reference
	assert.Same(t, responseRef, resolver.baseReferenceForNode(responseRef, responseValue))

	// a $ref written by another file resolves against that file
	base := resolver.baseReferenceForNode(responseRef, recordValue)
	assert.Equal(t, record.GetSpecAbsolutePath(), base.FullDefinition)

	// a URL parent also resolves against the file that wrote the $ref
	remote := &Reference{FullDefinition: "https://example.com/responses/policy.yml"}
	assert.Equal(t, record.GetSpecAbsolutePath(), resolver.baseReferenceForNode(remote, recordValue).FullDefinition)

	// a node no index holds, a fragment-only parent and missing inputs keep the walked reference
	loose := &yaml.Node{Kind: yaml.ScalarNode, Value: "policy.yml", Line: 5, Column: 15}
	assert.Same(t, responseRef, resolver.baseReferenceForNode(responseRef, loose))
	assert.Same(t, remote, resolver.baseReferenceForNode(remote, loose))
	fragment := &Reference{FullDefinition: "#/components/schemas/Policy"}
	assert.Same(t, fragment, resolver.baseReferenceForNode(fragment, recordValue))
	assert.Same(t, responseRef, resolver.baseReferenceForNode(responseRef, nil))
	assert.Nil(t, resolver.baseReferenceForNode(nil, recordValue))
	assert.Nil(t, rolodex.indexHoldingNode(nil, response.GetSpecAbsolutePath()))
	assert.False(t, (*SpecIndex)(nil).holdsNode(recordValue))

	// a node in the root document is found even when the hinted file does not hold it
	rootValue := utils.GetRefValueNode(findMappingWithRef(rolodex.GetRootIndex().GetRootNode(), "droplets/get_policy.yml"))
	require.NotNil(t, rootValue)
	assert.Same(t, rolodex.GetRootIndex(), rolodex.indexHoldingNode(rootValue, response.GetSpecAbsolutePath()))

	// an index without a rolodex keeps the walked reference
	var standalone yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("type: object\n"), &standalone))
	loneResolver := NewResolver(NewSpecIndexWithConfig(&standalone, CreateClosedAPIIndexConfig()))
	assert.Same(t, responseRef, loneResolver.baseReferenceForNode(responseRef, recordValue))
}

// findMappingWithRef returns the mapping node under node whose $ref is ref.
func findMappingWithRef(node *yaml.Node, ref string) *yaml.Node {
	if node == nil {
		return nil
	}
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == "$ref" && node.Content[i+1].Value == ref {
				return node
			}
		}
	}
	for _, child := range node.Content {
		if found := findMappingWithRef(child, ref); found != nil {
			return found
		}
	}
	return nil
}

func TestResolver_RelativeSchemaIDUsesMappedIndex(t *testing.T) {
	_, indexFor := sameNameFilesRolodex(t, "policy_record.yml")
	response := indexFor("droplets/responses/policy.yml")
	record := indexFor("droplets/models/policy_record.yml")
	resolver := NewResolver(response)
	node := record.GetRootNode()
	if node.Kind == yaml.DocumentNode {
		node = node.Content[0]
	}
	for _, hint := range []*SpecIndex{record, response} {
		base := resolver.resolveSchemaIdBase("", node, &Reference{Index: hint})
		assert.Equal(t, record.GetSpecAbsolutePath(), base)
	}
}

func TestResolver_EscapedDirectoryWithUnicodeSibling(t *testing.T) {
	const spec = `openapi: 3.1.0
info: {title: Tariffs, version: "1"}
paths: {}
components:
  schemas:
    Quote:
      $id: plans%23v1/quote.json
      properties:
        choice: {$ref: caf%C3%A9.json}
    Plan:
      $id: plans%23v1/caf%C3%A9.json
      type: string
`
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(spec), &root))
	cfg := CreateClosedAPIIndexConfig()
	cfg.SpecAbsolutePath = filepath.Join(t.TempDir(), "openapi.yaml")
	idx := NewSpecIndexWithConfig(&root, cfg)
	quote, err := ResolveSchemaId("plans%23v1/quote.json", cfg.SpecAbsolutePath)
	require.NoError(t, err)
	ref := idx.ResolveRefViaSchemaId(quote)
	require.NotNil(t, ref)
	resolver := NewResolver(idx)
	relatives := resolver.collectReferenceRelatives(ref, map[string]bool{}, nil, false)
	require.Empty(t, resolver.GetResolvingErrors())
	require.Len(t, relatives, 1)
	assert.Equal(t, "#/components/schemas/Plan", relatives[0].Definition)
}

func TestResolver_RegisteredRelativeIDAppliedOnce(t *testing.T) {
	const spec = `openapi: 3.1.0
components:
  schemas:
    Record:
      $id: models/record.json
      properties:
        current:
          $ref: policy.json
        nested:
          $id: child/item.json
          properties:
            current:
              $ref: policy.json
    Policy:
      $id: https://example.com/models/policy.json
      type: string
    ChildPolicy:
      $id: https://example.com/models/child/policy.json
      type: integer
`
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(spec), &root))
	cfg := CreateClosedAPIIndexConfig()
	cfg.SpecAbsolutePath = "https://example.com/openapi.yaml"
	idx := NewSpecIndexWithConfig(&root, cfg)
	const record = "https://example.com/models/record.json"
	for _, tc := range []struct {
		fragment string
		want     []string
	}{
		{"", []string{"#/components/schemas/Policy", "#/components/schemas/ChildPolicy"}},
		{"#/properties/nested", []string{"#/components/schemas/ChildPolicy"}},
	} {
		ref := idx.ResolveRefViaSchemaId(record + tc.fragment)
		require.NotNil(t, ref)
		resolver := NewResolver(idx)
		relatives := resolver.collectReferenceRelatives(ref, map[string]bool{}, nil, false)
		require.Empty(t, resolver.GetResolvingErrors())
		var got []string
		for _, rel := range relatives {
			got = append(got, rel.Definition)
		}
		assert.ElementsMatch(t, tc.want, got)
	}
}
