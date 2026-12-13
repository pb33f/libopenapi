// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package index

import (
	"strconv"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

func TestCheckHash_RootFieldsDecideBeforeHashing(t *testing.T) {
	node := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "x", Line: 2, Column: 3}
	twin := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "x", Line: 2, Column: 3}
	assert.True(t, checkHash(node, node))
	assert.True(t, checkHash(node, twin), "equal nodes still compare by hash")
	assert.True(t, checkHash(nil, nil))
	assert.False(t, checkHash(node, nil))
	assert.False(t, checkHash(nil, node))
	for _, other := range []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "x", Line: 9, Column: 3},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "x", Line: 2, Column: 9},
		{Kind: yaml.ScalarNode, Tag: "!!int", Value: "x", Line: 2, Column: 3},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "y", Line: 2, Column: 3},
	} {
		assert.False(t, checkHash(node, other))
		assert.NotEqual(t, HashNode(node), HashNode(other), "the pre-check only rejects nodes the hash rejects")
	}
}

// Filling the small map must neither move its entries nor send a repeat to overflow.
func TestHashVisits_Overflow(t *testing.T) {
	visits := hashVisits{small: visitedPool.Get().(map[*yaml.Node]struct{})}
	defer visits.release()
	nodes := make([]yaml.Node, maxPooledVisited+1)
	for i := range nodes[:maxPooledVisited] {
		nodes[i].Line = i + 1
		require.True(t, visits.add(&nodes[i]))
	}
	require.False(t, visits.add(&nodes[0]))
	require.Nil(t, visits.overflow)

	// A different node at the same position still needs its own entry.
	extra := &nodes[maxPooledVisited]
	extra.Line = nodes[0].Line
	require.True(t, visits.add(extra))
	require.Len(t, visits.small, maxPooledVisited)
	require.Len(t, visits.overflow, 1)
	require.False(t, visits.add(extra))
	require.False(t, visits.add(&nodes[maxPooledVisited-1]))
	// Even a saturated filter must defer to the two pointer sets.
	for i := range visits.blocks {
		visits.blocks[i] = ^uint64(0)
	}
	require.True(t, visits.add(&yaml.Node{}))
	require.False(t, visits.add(extra))
}

// The document and sequence count as two nodes. A single-child root bypasses the hash cache.
func hashSequence(t testing.TB, size int) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(strings.Repeat("- item\n", size-2)), &doc))
	require.Len(t, doc.Content[0].Content, size-2)
	return &doc
}

func TestHashNode_StableAcrossThePoolBoundary(t *testing.T) {
	for _, size := range []int{maxPooledVisited - 1, maxPooledVisited, maxPooledVisited + 1, 4 * maxPooledVisited, 32} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			root := hashSequence(t, size)
			seq := root.Content[0]
			// Revisit a shared child from each end, then cycle back to the root.
			seq.Content = append(seq.Content, seq.Content[0], seq.Content[len(seq.Content)-1], root)
			want := frozenUncachedHashNode(root)
			require.Equal(t, want, HashNode(root))
			require.Equal(t, want, HashNode(root))
		})
	}
}

func BenchmarkHashNodeVisitedBoundary(b *testing.B) {
	for _, size := range []int{maxPooledVisited, maxPooledVisited + 1, 2 * maxPooledVisited, 16 * maxPooledVisited} {
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			doc := hashSequence(b, size)
			HashNode(doc)
			b.ReportAllocs()
			for b.Loop() {
				hashNodeFastBenchmarkSink = HashNode(doc)
			}
		})
	}
}

// Exercise a small map after a much larger hash. Leaves and tiny trees stay on the stack.
func BenchmarkHashNodeSmallAfterLarge(b *testing.B) {
	small := hashSequence(b, 32)
	large := hashSequence(b, 16*maxPooledVisited)
	HashNode(large)
	b.ReportAllocs()
	for b.Loop() {
		hashNodeFastBenchmarkSink = HashNode(small)
	}
}
