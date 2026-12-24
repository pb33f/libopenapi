package utils

import (
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/testify/require"
)

func TestJSONValueIDs(t *testing.T) {
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(`[1,"1",1.0,{"a":1,"b":2},{"b":2,"a":1},null]`), &doc))
	values := doc.Content[0].Content
	ids := JSONValueIDs(append(values, nil))
	require.Equal(t, ids[0], ids[2])
	require.NotEqual(t, ids[0], ids[1])
	require.Equal(t, ids[3], ids[4])
	require.NotZero(t, ids[5])
	require.Zero(t, ids[6])
}

func TestParseBoundedRat(t *testing.T) {
	value, ok := ParseBoundedRat("1.50")
	require.True(t, ok)
	require.Equal(t, "3/2", value.RatString())
	for _, literal := range []string{"1e401", "1e-401", strings.Repeat("9", 1025), "one"} {
		_, ok = ParseBoundedRat(literal)
		require.False(t, ok, literal)
	}
}

func TestCheckEnumForDuplicates_OversizedNumbers(t *testing.T) {
	for _, tc := range []struct {
		name  string
		tag   string
		value string
	}{
		{"positive exponent", "!!float", "1e401"},
		{"negative exponent", "!!float", "1e-401"},
		{"huge positive exponent", "!!float", "1e999999"},
		{"huge negative exponent", "!!float", "1e-999999"},
		{"uppercase exponent", "!!float", "1E+401"},
		{"separated exponent", "!!float", "1e4_01"},
		{"binary exponent", "!!float", "0x1p401"},
		{"negative binary exponent", "!!float", "0x1P-401"},
		{"decimal mantissa binary exponent", "!!float", "1p401"},
		{"long integer", "!!int", strings.Repeat("9", 1025)},
		{"long prefixed integer", "!!int", "0x" + strings.Repeat("f", 1023)},
		{"long mantissa", "!!float", "1." + strings.Repeat("0", 1023)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := &yaml.Node{Kind: yaml.ScalarNode, Tag: tc.tag, Value: tc.value}
			second := &yaml.Node{Kind: yaml.ScalarNode, Tag: tc.tag, Value: tc.value}
			require.Empty(t, CheckEnumForDuplicates([]*yaml.Node{first, second}))
		})
	}
}

func TestCheckEnumForDuplicates_BoundedNumbers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		tag    string
		first  string
		second string
	}{
		{"positive exponent boundary", "!!float", "1e400", "10e399"},
		{"negative exponent boundary", "!!float", "1e-400", "0.1e-399"},
		{"uppercase signed exponent", "!!float", "1E+400", "10e399"},
		{"separated exponent", "!!float", "1e4_00", "1e400"},
		{"zero padded exponent", "!!float", "1e000400", "1e400"},
		{"binary exponent boundary", "!!float", "0x1p400", "0x2p399"},
		{"hexadecimal mantissa", "!!float", "0xdead", "57005.0"},
		{"integer length boundary", "!!int", strings.Repeat("9", 1024), strings.Repeat("9", 1024)},
		{"mantissa length boundary", "!!float", "1." + strings.Repeat("0", 1022), "1.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := &yaml.Node{Kind: yaml.ScalarNode, Tag: tc.tag, Value: tc.first}
			second := &yaml.Node{Kind: yaml.ScalarNode, Tag: tc.tag, Value: tc.second}
			duplicates := CheckEnumForDuplicates([]*yaml.Node{first, second})
			require.Len(t, duplicates, 1)
			require.Same(t, second, duplicates[0])
		})
	}
}

func TestCheckEnumForDuplicates_Values(t *testing.T) {
	for _, tc := range []struct {
		name       string
		yaml       string
		duplicates []int
	}{
		{"distinct arrays", `[[a], [b], [a, b], [b, a], []]`, nil},
		{"duplicate arrays", `[[a], [b], [a], [a]]`, []int{2, 3}},
		{"distinct objects", `[{a: 1}, {a: 2}, {b: 1}, {}]`, nil},
		{"object order", `[{a: 1, b: [2, 3]}, {b: [2.0, 3], a: 1.0}]`, []int{1}},
		{"nested types", `[{a: [1]}, {a: ["1"]}]`, nil},
		{"scalar types", `[1, "1", true, "true", null, "null", "", [], {}]`, nil},
		{"octal integers", `[012, 10, 12, -012, -10, 0o12, 10.0]`, []int{1, 4, 5, 6}},
		{"numbers", `[1, 1.0, 1e0, -0, 0.0, 0, 0.1, 1e-1]`, []int{1, 2, 4, 5, 7}},
		{"precision", `[9007199254740992, 9007199254740993, 9007199254740993.0]`, []int{2}},
		{"yaml scalars", `[true, TRUE, null, ~, 0x10, 16]`, []int{1, 3, 5}},
		{"aliases", `[&a {x: [1]}, *a, {x: [1.0]}]`, []int{1, 2}},
		{"repeated aliases", `[&a [1], [*a, *a], [[1], [1]]]`, []int{2}},
		{"delimiters", `[["a,b", c], [a, "b,c"], {"a:b": c}, {a: "b:c"}]`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root yaml.Node
			require.NoError(t, yaml.Unmarshal([]byte(tc.yaml), &root))
			values := root.Content[0].Content
			duplicates := CheckEnumForDuplicates(values)
			require.Len(t, duplicates, len(tc.duplicates))
			for i, index := range tc.duplicates {
				require.Same(t, values[index], duplicates[i])
			}
		})
	}
}

func TestCheckEnumForDuplicates_NonJSONValues(t *testing.T) {
	for _, source := range []string{
		`[&a [*a], &b [*b]]`,
		`[{1: a}, {1: a}]`,
		`[{a: 1, a: 2}, {a: 1, a: 2}]`,
		`[.inf, .inf, .nan, .nan]`,
		`[!custom a, !custom a]`,
		`[!custom [], []]`,
		`[!custom {}, {}]`,
		`[{x: !custom a}, {x: !custom a}]`,
	} {
		t.Run(source, func(t *testing.T) {
			var root yaml.Node
			require.NoError(t, yaml.Unmarshal([]byte(source), &root))
			require.Empty(t, CheckEnumForDuplicates(root.Content[0].Content))
		})
	}
	for _, node := range []*yaml.Node{
		nil,
		{Kind: yaml.AliasNode},
		{Kind: yaml.MappingNode, Content: []*yaml.Node{nil}},
		{Kind: yaml.MappingNode, Content: []*yaml.Node{nil, nil}},
		{Kind: yaml.SequenceNode, Content: []*yaml.Node{nil}},
		{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "invalid"},
		{Kind: yaml.ScalarNode, Tag: "!!int", Value: "invalid"},
		{Kind: yaml.DocumentNode},
	} {
		require.Empty(t, CheckEnumForDuplicates([]*yaml.Node{node, node}))
	}
}

func TestCheckEnumForDuplicates_SharedAliases(t *testing.T) {
	value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "1"}
	// The graph is linear in size; expanding its aliases would create 2^128 leaves.
	for range 128 {
		value = &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{
			{Kind: yaml.AliasNode, Alias: value},
			{Kind: yaml.AliasNode, Alias: value},
		}}
	}
	alias := &yaml.Node{Kind: yaml.AliasNode, Alias: value}
	duplicates := CheckEnumForDuplicates([]*yaml.Node{value, alias})
	require.Len(t, duplicates, 1)
	require.Same(t, alias, duplicates[0])
}

func TestJSONValueIDsOverflowingExponent(t *testing.T) {
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(`[1e400, 10e399, "1e400", 1e9999999, !!str 1e400, 01e400]`), &doc))
	values := doc.Content[0].Content
	ids := JSONValueIDs(values)
	require.NotZero(t, ids[0])
	require.Equal(t, ids[0], ids[1])
	require.NotEqual(t, ids[0], ids[2])
	require.Zero(t, ids[3])
	require.Equal(t, ids[2], ids[4])
	require.False(t, IsNodeStringValue(values[0]))
	require.True(t, IsNodeNumberValue(values[0]))
	require.True(t, IsNodeStringValue(values[2]))
	require.True(t, IsNodeStringValue(values[4]))
	require.False(t, IsNodeFloatValue(values[5]), "invalid JSON numbers must stay text")
}
