// Copyright 2022-2026 Dave Shanley / Quobix
// SPDX-License-Identifier: MIT

package index

import "github.com/pb33f/go-yaml"

type relativeWalkState struct {
	foundRelatives map[string]bool
	journey        []*Reference
	resolve        bool
	depth          int
	schemaIDBase   string
}

func newRelativeWalkState(
	foundRelatives map[string]bool,
	journey []*Reference,
	resolve bool,
	depth int,
	schemaIDBase string,
) relativeWalkState {
	return relativeWalkState{
		foundRelatives: foundRelatives,
		journey:        journey,
		resolve:        resolve,
		depth:          depth,
		schemaIDBase:   schemaIDBase,
	}
}

func (state relativeWalkState) withNodeBase(resolver *Resolver, ref *Reference, node *yaml.Node) relativeWalkState {
	// A registry lookup already resolved the resource root's $id. A fragment
	// within that resource still needs to apply its own relative $id.
	if state.depth == 0 && state.schemaIDBase != "" && ref != nil && ref.Index != nil {
		if entry := ref.Index.GetSchemaById(state.schemaIDBase); entry != nil && entry.SchemaNode == node {
			return state
		}
	}
	state.schemaIDBase = resolver.resolveSchemaIdBase(state.schemaIDBase, node, ref)
	return state
}

func (state relativeWalkState) descend() relativeWalkState {
	state.depth++
	return state
}
