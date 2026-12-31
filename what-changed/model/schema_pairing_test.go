// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pb33f/libopenapi/datamodel"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/testify/require"
)

// Exhaustive enumeration is practical as an independent oracle on small
// matrices. Compare the actual pair positions, including ties and removals.
func TestCompositionAssignmentMatchesExhaustiveSearch(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 781))
	for _, swapped := range []bool{false, true} {
		for trial := 0; trial < 120; trial++ {
			cols := 4 + rng.IntN(3)
			rows := 2 + rng.IntN(cols-1)
			m := make([][]schemaCompositionPairCandidate, rows)
			for i := range m {
				for j := range cols {
					l, r := i, j
					if swapped {
						l, r = r, l
					}
					x := schemaCompositionPairCandidate{left: schemaCompositionEntry{position: 2*l + 1}, right: schemaCompositionEntry{position: 3 * r}}
					if trial%5 != 0 {
						x.stableKeyMatch = rng.IntN(2) == 0
						x.totalChanges = rng.IntN(4)
						x.breakingChanges = rng.IntN(x.totalChanges + 1)
					}
					m[i] = append(m[i], x)
				}
			}
			var best []schemaCompositionPairCandidate
			path := make([]schemaCompositionPairCandidate, rows)
			var visit func(int, int)
			visit = func(i, used int) {
				if i == rows {
					if schemaCompositionPairingIsBetter(path, best) {
						best = slices.Clone(path)
					}
					return
				}
				for j := range cols {
					if used&(1<<j) == 0 {
						path[i] = m[i][j]
						visit(i+1, used|1<<j)
					}
				}
			}
			visit(0, 0)
			require.Equal(t, best, selectBestSchemaCompositionPairCandidates(m), "trial %d, swapped %v", trial, swapped)
		}
	}
}

func TestQuickHashSharedCompositionEdit(t *testing.T) {
	var members []string
	for i := range 32 {
		members = append(members, "{type: object, properties: {code: {$ref: '#/components/schemas/Code'}, key"+strconv.Itoa(i)+": {type: string}}}")
	}
	raw := strings.Replace(usageSpec(usageRequestOnly, "    Code: {type: number, maximum: 10}"), "{$ref: '#/components/schemas/Widget'}", "{anyOf: ["+strings.Join(members, ",")+"]}", 1)
	parse := func(raw string) *v3.Document {
		cfg := datamodel.NewDocumentConfiguration()
		cfg.UseSchemaQuickHash = true
		info, err := datamodel.ExtractSpecInfo([]byte(raw))
		require.NoError(t, err)
		doc, err := v3.CreateDocumentFromConfig(info, cfg)
		require.NoError(t, err)
		return doc
	}
	c := CompareDocuments(parse(raw), parse(strings.Replace(raw, "maximum: 10", "maximum: 9", 1)))
	require.NotNil(t, c)
	require.Equal(t, 1, c.TotalChanges())
	require.Equal(t, 1, c.TotalBreakingChanges())
	require.Len(t, c.GetAllChanges()[0].GetUses(), len(members))
}

func TestCompositionZeroScoreRequiresMatchingKeysAndNoChanges(t *testing.T) {
	makeEntry := func(key, body string) schemaCompositionEntry {
		return schemaCompositionEntry{proxy: buildSchemaProxyFromYAML(t, body), stableKey: key}
	}
	a := makeEntry("string", "type: string")
	b := makeEntry("number", "type: number")
	left := []schemaCompositionEntry{a, b}
	c := new(schemaComparison)
	require.Nil(t, c.unchangedCompositionPairs(left, []schemaCompositionEntry{a, a}))
	require.Nil(t, c.unchangedCompositionPairs(left, []schemaCompositionEntry{a, makeEntry("number", "type: number\nminimum: 4")}))
	pairs := c.unchangedCompositionPairs(left, []schemaCompositionEntry{b, a})
	require.Len(t, pairs, 2)
	require.Equal(t, "string", pairs[0].right.stableKey)
}

func TestPairCompositionEntriesInOrder(t *testing.T) {
	entries := func(keys ...string) (list []schemaCompositionEntry) {
		for i, key := range keys {
			list = append(list, schemaCompositionEntry{stableKey: key, position: i})
		}
		return list
	}
	for name, tc := range map[string]struct {
		left, right []schemaCompositionEntry
		want        [][2]int
	}{
		"keys before position": {entries("a", "b", "c"), entries("x", "a", "b"), [][2]int{{0, 1}, {1, 2}, {2, 0}}},
		"repeated keys":        {entries("a", "a", "a"), entries("a", "b", "a"), [][2]int{{0, 0}, {1, 2}, {2, 1}}},
		"longer left":          {entries("a", "b", "c"), entries("c"), [][2]int{{2, 0}}},
		"longer right":         {entries("a"), entries("x", "y"), [][2]int{{0, 0}}},
	} {
		var got [][2]int
		for _, pair := range pairCompositionEntriesInOrder(tc.left, tc.right) {
			got = append(got, [2]int{pair.left.position, pair.right.position})
		}
		require.Equal(t, tc.want, got, name)
	}
}

// Scoring every entry on one side against every entry on the other took minutes for a document of 30 KB, and
// each doubling of it took far more than twice as long. The first case alone took over two.
func TestCompositionScoringIsBounded(t *testing.T) {
	var nest func(depth, width, leaf, side int) string
	nest = func(depth, width, leaf, side int) string {
		if depth == 0 {
			return "{type: string, maxLength: " + strconv.Itoa(leaf+side*1_000_000) + "}"
		}
		members := make([]string, width)
		for i := range members {
			members[i] = nest(depth-1, width, leaf*width+i, side)
		}
		return "{oneOf: [" + strings.Join(members, ", ") + "]}"
	}
	for name, tc := range map[string]struct{ depth, width, leaves int }{
		"wide":   {1, 1024, 1024},
		"nested": {6, 4, 4096},
	} {
		t.Run(name, func(t *testing.T) {
			l, r := buildSchemaProxyFromYAML(t, nest(tc.depth, tc.width, 0, 0)), buildSchemaProxyFromYAML(t, nest(tc.depth, tc.width, 0, 1))

			var c schemaComparison
			c.compareSchemaPair(l, r, false)
			require.False(t, c.scores.within(0), "this many entries are not scored")
			// scoring stops with the list that passes the limit, whatever is left to do.
			require.Less(t, len(c.scores.values), maxScoredPairs)

			// nothing is left out of the report, and it is the same every time.
			describe := func(changes *SchemaChanges) (lines []string) {
				for _, change := range changes.GetAllChanges() {
					lines = append(lines, change.Property+" "+change.Original+" "+change.New)
				}
				return lines
			}
			changes := CompareSchemas(l, r)
			require.Equal(t, tc.leaves, changes.TotalChanges())
			require.Equal(t, describe(changes), describe(CompareSchemas(l, r)))
			require.Equal(t, describe(changes), describe(schemaComparison{inOrder: true}.compareFromStart(l, r, false)))
		})
	}
}

// An ordinary number of entries is still scored, so an entry that moved is found by what changed in it.
func TestCompositionScoringFindsMovedEntries(t *testing.T) {
	member := func(i, side int) string {
		return "{type: string, pattern: p" + strconv.Itoa(i) + ", maxLength: " + strconv.Itoa(i+side*1000) + "}"
	}
	const total = 69
	var left, right []string
	for i := range total {
		left = append(left, member(i, 0))
		right = append(right, member(total-1-i, 1))
	}
	l := buildSchemaProxyFromYAML(t, "{oneOf: ["+strings.Join(left, ", ")+"]}")
	r := buildSchemaProxyFromYAML(t, "{oneOf: ["+strings.Join(right, ", ")+"]}")
	require.Equal(t, total, CompareSchemas(l, r).TotalChanges(), "only maxLength changed in each")
}

// The same pair of schemas is met in many places, and is scored and counted once.
func TestCompositionScoresAreCountedOnce(t *testing.T) {
	l := buildSchemaProxyFromYAML(t, "{oneOf: [{type: string, maxLength: 1}, {type: string, maxLength: 2}]}")
	r := buildSchemaProxyFromYAML(t, "{oneOf: [{type: string, maxLength: 3}, {type: string, maxLength: 4}]}")
	var c schemaComparison
	first := c.score(l, r)
	require.Equal(t, 2, first.total)
	require.Equal(t, 4, c.scores.pairs)
	require.Equal(t, first, c.score(l, r))
	require.Equal(t, 4, c.scores.pairs)
}

// A pair of entries is scored with everything in it, so a few that refer to a large schema were as much work as many:
// 42 KB took ten seconds, and four times that when four operations referred to the list.
func TestCompositionScoringIsBoundedByWork(t *testing.T) {
	document := func(operations, entries, fields, side int) *v3.Document {
		var paths, members, properties []string
		for i := range operations {
			paths = append(paths, fmt.Sprintf("/p%d: {get: {responses: {'200': {description: a, content: {application/json: {schema: {$ref: '#/components/schemas/List%d'}}}}}}}", i, side))
		}
		for i := range entries {
			members = append(members, fmt.Sprintf("{type: object, description: %d, properties: {large: {$ref: '#/components/schemas/Large%d'}}}", i+side*1000, side))
		}
		for i := range fields {
			properties = append(properties, fmt.Sprintf("f%d: {type: string, maxLength: %d}", i, i+side*1000))
		}
		raw := fmt.Sprintf("openapi: 3.1.0\ninfo: {title: a, version: '1'}\npaths: {%s}\ncomponents: {schemas: {List%d: {oneOf: [%s]}, Large%d: {type: object, properties: {%s}}}}\n",
			strings.Join(paths, ", "), side, strings.Join(members, ", "), side, strings.Join(properties, ", "))
		info, err := datamodel.ExtractSpecInfo([]byte(raw))
		require.NoError(t, err)
		doc, err := v3.CreateDocumentFromConfig(info, datamodel.NewDocumentConfiguration())
		require.NoError(t, err)
		return doc
	}
	t.Run("one list", func(t *testing.T) {
		const entries = 60
		l, r := document(1, entries, 300, 0), document(1, entries, 300, 1)
		var c schemaComparison
		c.compareSchemaPair(l.Components.Value.FindSchema("List0").Value, r.Components.Value.FindSchema("List1").Value, false)
		require.True(t, c.spent(0))
		require.Less(t, len(c.scores.values), entries*entries, "scoring goes on after the limit")

		// a comparison counts for its limit and no more, and the document has room for others.
		scores := &documentScores{limit: maxDocumentScoredSchemas}
		changes := compareDocuments(l, r, ComparisonOptions{}, scores)
		require.Equal(t, int64(maxScoredSchemas), scores.compared.Load())
		require.True(t, scores.within(0))
		require.Equal(t, compareDocuments(l, r, ComparisonOptions{}, nil).TotalChanges(), changes.TotalChanges())
	})
	t.Run("many operations", func(t *testing.T) {
		const operations = 5
		l, r := document(operations, 8, 40, 0), document(operations, 8, 40, 1)
		scores := &documentScores{limit: maxDocumentScoredSchemas}
		changes := compareDocuments(l, r, ComparisonOptions{}, scores)
		require.True(t, scores.within(0))
		require.Equal(t, int64(operations*8*8*42), scores.compared.Load())
		require.GreaterOrEqual(t, changes.TotalChanges(), operations*(1+8+40))

		// with less room, the whole document is paired in order.
		limited := &documentScores{limit: 5_000}
		compareDocuments(l, r, ComparisonOptions{}, limited)
		require.False(t, limited.within(0))
		// Schemas that were added or removed are listed in no set order.
		edits := func(changes *DocumentChanges) (list []string) {
			for _, change := range changes.GetAllChanges() {
				edit, err := json.Marshal(change)
				require.NoError(t, err)
				list = append(list, string(edit))
			}
			return list
		}
		require.ElementsMatch(t, edits(compareDocuments(l, r, ComparisonOptions{}, nil)),
			edits(compareDocumentsWithin(l, r, ComparisonOptions{}, 5_000)))
	})
}
