// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package overlay

import (
	"fmt"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/go-yaml/plugin/loaderlimits"
	"github.com/pb33f/libopenapi/utils"
)

// An overlay addresses the JSON data model of a document, where every value
// belongs to one place. A YAML anchor shares one node between every alias and
// merge key that names it. Left shared, an action on one place changes the
// others, and removing the node that defines an anchor leaves its aliases
// naming nothing, so the result does not parse. Documents and update values
// are made plain trees before any action applies.

// aliasLimits is yaml's own alias expansion limit, with its defaults.
var aliasLimits loaderlimits.Plugin

const (
	aliasExpanding uint8 = iota + 1
	aliasExpanded
)

type aliasExpansion struct {
	// state holds only the nodes an alias can name. No other node is visited twice.
	state      map[*yaml.Node]uint8
	nodes      int
	aliasNodes int
}

// expandAliases replaces every alias under root with its own copy of the node
// it names, applies merge keys, and drops anchor names. A tree with none of
// these keeps every node it has.
func expandAliases(root *yaml.Node) error {
	return (&aliasExpansion{}).expand(root, false)
}

// plainUpdate returns an update value with no alias, anchor or merge key. The
// overlay is the caller's, so a value that has any is copied before expansion.
func plainUpdate(update *yaml.Node) (*yaml.Node, error) {
	if !sharesNodes(update) {
		return update, nil
	}
	// An alias cannot replace itself, so expand the value as a child.
	holder := &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{utils.CloneYAMLNode(update)}}
	if err := expandAliases(holder); err != nil {
		return nil, err
	}
	return holder.Content[0], nil
}

func sharesNodes(node *yaml.Node) bool {
	if node == nil {
		return false
	}
	if node.Kind == yaml.AliasNode || node.Anchor != "" || node.Tag == "!!merge" {
		return true
	}
	for _, child := range node.Content {
		if sharesNodes(child) {
			return true
		}
	}
	return false
}

func (e *aliasExpansion) expand(node *yaml.Node, aliased bool) error {
	shared := aliased || node.Anchor != ""
	if shared {
		switch e.state[node] {
		case aliasExpanded:
			return nil
		case aliasExpanding:
			return fmt.Errorf("%w: anchor %q contains itself", ErrInvalidAlias, node.Anchor)
		}
		if e.state == nil {
			e.state = make(map[*yaml.Node]uint8)
		}
		e.state[node] = aliasExpanding
	}

	e.nodes++
	merges := false
	for i, child := range node.Content {
		if child == nil {
			continue
		}
		if child.Kind != yaml.AliasNode {
			merges = merges || child.Tag == "!!merge"
			if err := e.expand(child, false); err != nil {
				return err
			}
			continue
		}
		if child.Alias == nil {
			return fmt.Errorf("%w: alias %q names no node", ErrInvalidAlias, child.Value)
		}
		// The named node is expanded once, in place. Every alias then takes a
		// copy of a tree that has no alias left in it.
		if err := e.expand(child.Alias, true); err != nil {
			return err
		}
		node.Content[i] = e.copyOf(child.Alias)
		if err := aliasLimits.CheckAlias(e.aliasNodes, e.nodes); err != nil {
			return fmt.Errorf("%w: %w", ErrExcessiveAliases, err)
		}
	}
	if merges && node.Kind == yaml.MappingNode {
		node.Content = utils.ResolveMergeNodes(node).Content
	}
	node.Anchor = ""

	if shared {
		e.state[node] = aliasExpanded
	}
	return nil
}

// copyOf copies an expanded tree, and counts it against the alias limit.
func (e *aliasExpansion) copyOf(node *yaml.Node) *yaml.Node {
	e.nodes++
	e.aliasNodes++
	copied := *node
	copied.Anchor = ""
	if len(node.Content) > 0 {
		copied.Content = make([]*yaml.Node, len(node.Content))
		for i, child := range node.Content {
			copied.Content[i] = e.copyOf(child)
		}
	}
	return &copied
}
