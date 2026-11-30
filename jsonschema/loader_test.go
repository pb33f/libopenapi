// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package jsonschema

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pb33f/libopenapi/datamodel"
	"github.com/pb33f/testify/require"
)

func TestLoadInputBoundaries(t *testing.T) {
	for _, tc := range []struct {
		input    string
		explicit bool
		want     string
	}{
		{`{"$vocabulary":{"urn:unsupported":true}}`, true, "unsupported required vocabulary"},
		{"{}", false, "expected a Draft 2020-12 JSON Schema declaration"}, {`{"$schema":"https://example.org/app"}`, false, "unsupported"},
		{"null", true, "object or boolean"}, {"type: object\ntype: string", true, "already defined"},
		{`{"openapi":"3.1.0","$schema":"https://json-schema.org/draft/2020-12/schema"}`, true, "conflicting"},
		{`{"$defs":{"a":{"$id":"urn:money"},"b":{"$id":"urn:money"}}}`, true, "duplicate"},
		{`{"$dynamicAnchor":"scope","$dynamicRef":"#scope"}`, true, "dynamic scope"}, {`{"$ref":"#/missing"}`, true, "no schema"},
		{"true\n---\nfalse", true, "one schema"},
	} {
		_, err := Load([]byte(tc.input), "schema.yaml", nil, tc.explicit)
		require.ErrorContains(t, err, tc.want)
	}
	d, err := Load([]byte(`{"$schema":"https://json-schema.org/draft/2020-12/schema","examples":[{"$ref":"missing","$id":"urn:x"},{"$id":"urn:x"}]}`), "schema.json", nil, false)
	require.NoError(t, err)
	d.Release()
}

func TestCollectionMemberErrorNamesTheSource(t *testing.T) {
	_, err := LoadCollection(map[string][]byte{"bad.json": []byte(`null`)}, ".", nil)
	var member *MemberError
	require.ErrorAs(t, err, &member)
	require.Equal(t, "bad.json", member.Name)
	require.ErrorIs(t, err, member.Err)
	require.True(t, strings.HasPrefix(err.Error(), "bad.json:"), err.Error())
}

func TestNativeFilePathsResolveThroughFileURIs(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "my root.json")
	want := filepath.Join(dir, "amount.json")
	require.NoError(t, os.WriteFile(want, []byte("true"), 0o600))
	root := fileURL(name)
	require.Equal(t, name, filePath(root))
	require.Equal(t, want, filePath(root.ResolveReference(&url.URL{Path: "amount.json"})))
	config := datamodel.NewDocumentConfiguration()
	config.AllowFileReferences = true
	doc, err := Load([]byte(`{"$ref":"amount.json"}`), name, config, true)
	require.NoError(t, err)
	defer doc.Release()
	require.Len(t, doc.Sources, 2)
	require.Same(t, doc.Sources["amount.json"].Node, doc.References[0].To)
}

func TestRelativeIDOmitsRetrievalCredentials(t *testing.T) {
	d, err := Load([]byte(`{"$id":"customer?version=2","$ref":"#"}`), "https://name:private@schemas.example.test/draft/root.json?token=secret", nil, true)
	require.NoError(t, err)
	defer d.Release()
	require.Equal(t, "https://schemas.example.test/draft/customer?version=2", d.Root.ID)
	require.NotContains(t, d.Root.Source.Name, "private")
	require.NotContains(t, d.Root.Source.Name, "secret")
	require.Same(t, d.Root.Node, d.References[0].To)
}

func TestDynamicRefWithStaticTarget(t *testing.T) {
	d, err := Load([]byte(`{"$defs":{"a":{"$anchor":"static"}},"$dynamicRef":"#static","$ref":"#static"}`), "a.json", nil, true)
	require.NoError(t, err)
	defer d.Release()
	require.Len(t, d.References, 2)
	require.ElementsMatch(t, []string{"$ref", "$dynamicRef"}, []string{d.References[0].Keyword, d.References[1].Keyword})
	require.Same(t, d.References[0].To, d.References[1].To)
	require.NotNil(t, d.References[0].To)
}
