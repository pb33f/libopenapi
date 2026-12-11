// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package index

import (
	"strconv"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/testify/assert"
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

// The admission decision: a map holding at most maxPooledVisited nodes goes back to visitedPool, a larger one to
// largeVisitedPool, so a small hash never clears a large map.
func TestVisitedPoolFor_SizeBoundary(t *testing.T) {
	assert.Same(t, &visitedPool, visitedPoolFor(0))
	assert.Same(t, &visitedPool, visitedPoolFor(maxPooledVisited))
	assert.Same(t, &largeVisitedPool, visitedPoolFor(maxPooledVisited+1))
}

func TestGrowVisited_KeepsEveryEntry(t *testing.T) {
	small := make(map[*yaml.Node]struct{}, maxPooledVisited+1)
	nodes := make([]*yaml.Node, maxPooledVisited+1)
	for i := range nodes {
		nodes[i] = &yaml.Node{Kind: yaml.ScalarNode, Value: strconv.Itoa(i)}
		small[nodes[i]] = struct{}{}
	}
	large := growVisited(small)
	assert.Empty(t, small, "the small map is emptied before it is pooled")
	assert.Len(t, large, len(nodes))
	for _, node := range nodes {
		assert.Contains(t, large, node)
	}
	clear(large)
	largeVisitedPool.Put(large)
}

// hashChain returns a chain of n mappings, each holding a key and the next mapping, so a hash visits 2n-1 nodes.
func hashChain(n int) *yaml.Node {
	root := &yaml.Node{Kind: yaml.MappingNode, Line: 1, Column: 1}
	current := root
	for i := 1; i < n; i++ {
		next := &yaml.Node{Kind: yaml.MappingNode, Line: i + 1, Column: 1}
		current.Content = []*yaml.Node{{Kind: yaml.ScalarNode, Value: "k" + strconv.Itoa(i), Line: i + 1, Column: 1}, next}
		current = next
	}
	return root
}

// Hashes on either side of the boundary, and small hashes after a large one, give the same result on every run.
func TestHashNode_StableAcrossThePoolBoundary(t *testing.T) {
	for _, size := range []int{maxPooledVisited / 2, maxPooledVisited, maxPooledVisited + 1, 4 * maxPooledVisited} {
		ClearHashCache()
		first := HashNode(hashChain(size))
		ClearHashCache()
		assert.Equal(t, first, HashNode(hashChain(size)), "chain of %d", size)
	}

	small := hashChain(40)
	ClearHashCache()
	before := HashNode(small)
	ClearHashCache()
	HashNode(hashChain(4 * maxPooledVisited))
	ClearHashCache()
	assert.Equal(t, before, HashNode(small))
}
