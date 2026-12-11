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

// A visited map grown by a large subtree is not returned to the pool; small hashes after it are unchanged.
func TestHashNode_LargeVisitedMapIsNotPooled(t *testing.T) {
	small := &yaml.Node{Kind: yaml.MappingNode, Line: 1, Column: 1}
	for i := 0; i < 40; i++ {
		small.Content = append(small.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "k" + strconv.Itoa(i), Line: i + 2, Column: 1},
			&yaml.Node{Kind: yaml.ScalarNode, Value: "v", Line: i + 2, Column: 5})
	}
	before := HashNode(small)
	ClearHashCache()

	large := &yaml.Node{Kind: yaml.SequenceNode, Line: 1, Column: 1}
	for i := 0; i < 3*maxPooledVisited; i++ {
		large.Content = append(large.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "x", Line: i + 2, Column: 3})
	}
	HashNode(large)
	ClearHashCache()

	assert.Equal(t, before, HashNode(small))
	pooled := visitedPool.Get().(map[*yaml.Node]struct{})
	assert.Empty(t, pooled)
	visitedPool.Put(pooled)
}
