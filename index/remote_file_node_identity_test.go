// Copyright 2026 Dave Shanley / Quobix / Princess Beef Heavy Industries, LLC
// SPDX-License-Identifier: MIT

package index

import (
	"context"
	"sync"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/testify/require"
)

func TestRemoteFileIndexPreservesPreviouslyReadNodes(t *testing.T) {
	for _, source := range []string{"type: object\nproperties:\n  name:\n    type: string\n", `{"type":"object","properties":{"name":{"type":"string"}}}`} {
		file := &RemoteFile{data: []byte(source), fullPath: "https://example.com/schema.yaml"}
		before, err := file.GetContentAsYAMLNode()
		require.NoError(t, err)
		config := CreateOpenAPIIndexConfig()
		config.AvoidBuildIndex = true
		indexed, err := file.Index(context.Background(), config)
		require.NoError(t, err)
		after, err := file.GetContentAsYAMLNode()
		require.NoError(t, err)
		require.Same(t, before, indexed.GetRootNode())
		require.Same(t, before, after)
		require.Same(t, before, config.SpecInfo.RootNode)
	}
}

func TestRemoteFileConcurrentReadAndIndexShareNodes(t *testing.T) {
	file := &RemoteFile{data: []byte("type: object\nproperties:\n  name:\n    type: string\n"), fullPath: "https://example.com/schema.yaml"}
	start := make(chan struct{})
	nodes := make([]*yaml.Node, 16)
	failures := make([]error, len(nodes))
	var workers sync.WaitGroup
	for i := range nodes {
		workers.Go(func() {
			<-start
			if i%2 == 1 {
				nodes[i], failures[i] = file.GetContentAsYAMLNode()
				return
			}
			config := CreateOpenAPIIndexConfig()
			config.AvoidBuildIndex = true
			var idx *SpecIndex
			if idx, failures[i] = file.Index(context.Background(), config); idx != nil {
				nodes[i] = idx.GetRootNode()
			}
		})
	}
	close(start)
	workers.Wait()
	for i, node := range nodes {
		require.NoError(t, failures[i])
		require.Same(t, file.GetIndex().GetRootNode(), node)
	}
}
