// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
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
