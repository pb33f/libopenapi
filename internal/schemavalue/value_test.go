// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package schemavalue

import (
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/testify/require"
)

func TestEncodeYAMLLiterals(t *testing.T) {
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("number: &number 0x2a\nmember: {n: *number, values: [012, 1_000, .25, true, null]}"), &doc))
	require.Equal(t, `{"n":42,"values":[10,1000,0.25,true,null]}`, Encode(doc.Content[0].Content[3]))
	require.Equal(t, "1e900000", Encode(&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: "1e900000"}))
}

func TestEncodeAliasLimits(t *testing.T) {
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("&loop [*loop]"), &doc))
	require.Empty(t, Encode(doc.Content[0]))
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "red"}
	for range 20 {
		ref := &yaml.Node{Kind: yaml.AliasNode, Alias: n}
		n = &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{ref, ref}}
	}
	require.Empty(t, Encode(n))
}
