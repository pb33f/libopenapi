// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"math/big"
	"math/bits"
)

// pairing equal stable keys in source order minimizes the position tie-break
// but is globally optimal only if every pair also scores zero edits.
func (c *schemaComparison) unchangedCompositionPairs(left, right []schemaCompositionEntry) []schemaCompositionPair {
	byKey := make(map[string][]int, len(right))
	for i := range right {
		k := right[i].stableKey
		byKey[k] = append(byKey[k], i)
	}
	pairs := make([]schemaCompositionPair, 0, len(left))
	for _, l := range left {
		indices := byKey[l.stableKey]
		if len(indices) == 0 {
			return nil
		}
		r := right[indices[0]]
		if c.score(l.proxy, r.proxy).total != 0 {
			return nil
		}
		byKey[l.stableKey] = indices[1:]
		pairs = append(pairs, schemaCompositionPair{left: l, right: r})
	}
	return pairs
}

// pairCompositionEntriesInOrder pairs entries without comparing them: those that share a stable key first, then
// the rest, each in source order. As with a scored pairing, only the longer side has entries left over.
func pairCompositionEntriesInOrder(left, right []schemaCompositionEntry) []schemaCompositionPair {
	byKey := make(map[string][]int, len(right))
	for i := range right {
		byKey[right[i].stableKey] = append(byKey[right[i].stableKey], i)
	}
	match := make([]int, len(left))
	taken := make([]bool, len(right))
	for i := range left {
		match[i] = -1
		if indexes := byKey[left[i].stableKey]; len(indexes) > 0 {
			match[i] = indexes[0]
			taken[indexes[0]] = true
			byKey[left[i].stableKey] = indexes[1:]
		}
	}
	next := 0
	pairs := make([]schemaCompositionPair, 0, min(len(left), len(right)))
	for i := range left {
		if match[i] < 0 {
			for next < len(right) && taken[next] {
				next++
			}
			if next == len(right) {
				continue
			}
			match[i] = next
			next++
		}
		pairs = append(pairs, schemaCompositionPair{left: left[i], right: right[match[i]]})
	}
	return pairs
}

// minimumCompositionAssignment uses the rectangular Hungarian algorithm
// to match each row once. Using the smaller side as rows bounds the search
// to O(rows² * columns) edge visits with per-row and per-column scratch space.
func minimumCompositionAssignment(matrix [][]schemaCompositionPairCandidate) []schemaCompositionPairCandidate {
	rows, cols := len(matrix), len(matrix[0])
	// both axes are in source order, even after exact matches are removed.
	swapped := matrix[0][0].left.position != matrix[0][1].left.position
	left, right := rows, cols
	if swapped {
		left, right = cols, rows
	}
	maxBreaks := 0
	for _, row := range matrix {
		for j := range row {
			maxBreaks = max(maxBreaks, row[j].breakingChanges)
		}
	}
	mismatchBits := uint(bits.Len(uint(rows)))
	breakBits := mismatchBits + uint(bits.Len(uint(maxBreaks)))
	positionBits := uint(bits.Len(uint(right)))

	// pack the same priorities as schemaCompositionPairingIsBetter. Each
	// field can hold its sum over all pairs. The last field rewards earlier
	// left positions, then earlier right positions. A missing left position
	// earns zero. Arbitrary precision keeps even very wide ties exact.
	var tmp big.Int
	cost := func(dst *big.Int, i, j int) {
		x := &matrix[i][j]
		dst.SetInt64(int64(x.totalChanges))
		dst.Lsh(dst, mismatchBits)
		if !x.stableKeyMatch {
			dst.Add(dst, tmp.SetInt64(1))
		}
		dst.Lsh(dst, breakBits)
		dst.Add(dst, tmp.SetInt64(int64(x.breakingChanges)))
		dst.Lsh(dst, positionBits*uint(left))
		if swapped {
			i, j = j, i
		}
		tmp.SetInt64(int64(right - j))
		tmp.Lsh(&tmp, positionBits*uint(left-1-i))
		dst.Sub(dst, &tmp)
	}

	// column zero is the root of the augmenting path. Index zero in
	// owner represents a free column.
	u, v := make([]big.Int, rows+1), make([]big.Int, cols+1)
	best := make([]big.Int, cols+1)
	owner, prev := make([]int, cols+1), make([]int, cols+1)
	seen := make([]bool, cols+1)
	var reduced, delta big.Int
	for row := 1; row <= rows; row++ {
		clear(seen)
		owner[0] = row
		col := 0
		for owner[col] != 0 {
			seen[col] = true
			i, next := owner[col], 0
			for j := 1; j <= cols; j++ {
				if seen[j] {
					continue
				}
				cost(&reduced, i-1, j-1)
				reduced.Sub(&reduced, &u[i])
				reduced.Sub(&reduced, &v[j])
				if col == 0 || reduced.Cmp(&best[j]) < 0 {
					best[j].Set(&reduced)
					prev[j] = col
				}
				if next == 0 || best[j].Cmp(&best[next]) < 0 {
					next = j
				}
			}
			delta.Set(&best[next])
			for j := 0; j <= cols; j++ {
				if seen[j] {
					u[owner[j]].Add(&u[owner[j]], &delta)
					v[j].Sub(&v[j], &delta)
				} else {
					best[j].Sub(&best[j], &delta)
				}
			}
			col = next
		}
		for col != 0 {
			owner[col] = owner[prev[col]]
			col = prev[col]
		}
	}
	result := make([]schemaCompositionPairCandidate, rows)
	for col := 1; col <= cols; col++ {
		if i := owner[col]; i != 0 {
			result[i-1] = matrix[i-1][col-1]
		}
	}
	return result
}
