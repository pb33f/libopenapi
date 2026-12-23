// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package schemavalue

import (
	"math"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/testify/require"
)

func TestParseDecimalInt64(t *testing.T) {
	for _, tc := range []struct {
		input    string
		value    int64
		integral bool
	}{
		{"0.0e-100000", 0, true}, {"1e-100000", 0, false}, {"1e100000", math.MaxInt64, true},
		{"-1e100000", math.MinInt64, true}, {"1.005", 0, false}, {"-001.500e1", -15, true},
		{"1_000.20e+2", 100020, true}, {"9223372036854775808", math.MaxInt64, true},
		{"-9223372036854775809", math.MinInt64, true}, {"1e19", math.MaxInt64, true}, {"1.25e3", 1250, true},
	} {
		n, ok := ParseDecimalInt64(tc.input)
		require.Equal(t, tc.integral, ok, tc.input)
		require.Equal(t, tc.value, n, tc.input)
	}
}

func TestEncodeYAMLLiterals(t *testing.T) {
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("number: &number 0x2a\nmember: {n: *number, values: [012, 1_000, .25, true, null]}"), &doc))
	require.Equal(t, `{"n":42,"values":[10,1000,0.25,true,null]}`, Encode(doc.Content[0].Content[3]))
	require.Equal(t, "1e900000", Encode(&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: "1e900000"}))
}

func TestCompoundLiteralIdentity(t *testing.T) {
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(`- &name alpha
- &renamed alpha
- {*name: 1, x: .inf}
- {*renamed: 1, x: .inf}
- {alpha: 1, x: .inf}
- {d: 2026-01-01, s: "2026-01-01"}
- {d: "2026-01-01", s: 2026-01-01}
- {d: !custom abc}
- {d: !!binary abc}
`), &doc))
	values := doc.Content[0].Content
	ids := IDs(values)
	require.Equal(t, ids[2], ids[3])
	require.Equal(t, ids[2], ids[4])
	require.NotEqual(t, ids[5], ids[6])
	require.NotEqual(t, ids[7], ids[8])
	require.JSONEq(t, `{"d":"abc"}`, Encode(values[7]))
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

func TestIDsSeparateUnsupportedAndOutOfRangeLiterals(t *testing.T) {
	float := func(token string) *yaml.Node {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: token}
	}
	missing := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Value: "n"}}}
	nonJSON := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: "n"}, float(".inf")}}
	require.Empty(t, Encode(missing))
	require.Empty(t, Encode(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.SequenceNode}, float("1")}}))
	require.Empty(t, Encode(nonJSON))
	ids := IDs([]*yaml.Node{float("1.0"), float("1e0"), float("1e401"), float("1e401"), float("2e401"), nil, nil, nonJSON})
	require.Equal(t, ids[0], ids[1])
	require.Equal(t, ids[2], ids[3])
	require.Greater(t, ids[0], 0)
	require.Negative(t, ids[2])
	require.NotEqual(t, ids[2], ids[4])
	require.NotEqual(t, ids[5], ids[6])
	require.NotEqual(t, ids[6], ids[7])
	require.NotEqual(t, ids[4], ids[7])
}

func TestNumericOrderUsesExactBounds(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
		ok   bool
	}{
		{"9007199254740992", "9007199254740993", 1, true},
		{"0.10000000000000001", "0.1", -1, true},
		{"1e-3", "0.001", 0, true},
		{"1e401", "2e401", 0, false},
	} {
		got, ok := NumericOrder(tc.a, tc.b)
		require.Equal(t, tc.ok, ok)
		require.Equal(t, tc.want, got)
	}
}

func TestYAMLNonFiniteIDsAndQuotedNumbers(t *testing.T) {
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(`[.inf, -.inf, .nan, '.inf', [.nan], 1e400, "1e400", 10e399]`), &doc))
	nodes := doc.Content[0].Content
	ids := IDs(append(nodes, nodes...))
	require.Equal(t, ids[:len(nodes)], ids[len(nodes):])
	for i := range 7 {
		require.NotContains(t, ids[:i], ids[i])
	}
	require.Equal(t, ids[5], ids[7])
	require.Equal(t, "1e400", Encode(nodes[5]))
	require.Equal(t, `"1e400"`, Encode(nodes[6]))
	require.Empty(t, Encode(nodes[4]))
}
