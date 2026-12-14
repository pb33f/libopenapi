// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package index

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/testify/require"
)

func TestFindSchemaDefinitionOrder(t *testing.T) {
	const key = "external.yaml#/schemas/Pet"
	first := &Reference{FullDefinition: key}
	second := &Reference{FullDefinition: key}
	third := &Reference{FullDefinition: key}
	idx := &SpecIndex{
		allInlineSchemaDefinitions:       []*Reference{{FullDefinition: "other"}, first, second},
		allRefSchemaDefinitions:          []*Reference{second},
		allInlineSchemaObjectDefinitions: []*Reference{third},
	}
	require.Same(t, first, idx.findSchemaDefinition(key))
	idx.allInlineSchemaDefinitions = nil
	require.Same(t, second, idx.findSchemaDefinition(key))
	idx.allRefSchemaDefinitions = nil
	require.Same(t, third, idx.findSchemaDefinition(key))
	require.Nil(t, idx.findSchemaDefinition("other.yaml#/schemas/Pet"))
}

func TestSearchExternalSchemaDefinitionPreservesOwnerAndCaches(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "external.yaml")
	require.NoError(t, os.WriteFile(path, []byte("type: object\n"), 0600))
	config := CreateOpenAPIIndexConfig()
	config.BasePath = dir
	config.SpecAbsolutePath = filepath.Join(dir, "root.yaml")
	rolo := NewRolodex(config)
	local, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: dir, IndexConfig: config})
	require.NoError(t, err)
	rolo.AddLocalFS(dir, local)
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("openapi: 3.1.0\npaths: {}\n"), &root))
	caller := NewSpecIndexWithConfig(&root, config)
	caller.SetRolodex(rolo)
	file, err := rolo.Open(path)
	require.NoError(t, err)
	target := file.GetIndex()
	require.NotNil(t, target)
	ref := path + "#/schemas/only-in-index"
	expected := &Reference{FullDefinition: ref, RemoteLocation: path, Index: target}
	target.allRefSchemaDefinitions = []*Reference{expected}

	found, owner, ctx := caller.SearchIndexForReferenceWithContext(context.Background(), ref)
	require.Same(t, expected, found)
	require.Same(t, target, owner)
	require.Equal(t, path, ctx.Value(CurrentPathKey))
	for _, idx := range []*SpecIndex{caller, target} {
		cached, ok := idx.cache.Load(ref)
		require.True(t, ok)
		require.Same(t, expected, cached)
	}
}

func BenchmarkFindSchemaDefinition(b *testing.B) {
	missing := &Reference{FullDefinition: "other.yaml#/schemas/Pet"}
	refs := make([]*Reference, 4096)
	for i := range refs {
		refs[i] = missing
	}
	idx := &SpecIndex{allInlineSchemaDefinitions: refs, allRefSchemaDefinitions: refs, allInlineSchemaObjectDefinitions: refs}
	b.ReportAllocs()
	for b.Loop() {
		if idx.findSchemaDefinition("missing.yaml#/schemas/Pet") != nil {
			b.Fatal("unexpected match")
		}
	}
}
