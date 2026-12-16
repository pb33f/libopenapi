// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"slices"
	"strings"

	"github.com/pb33f/go-yaml"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/utils"
)

// ChangeUse describes one use of a changed constraint. At is a JSON Pointer
// in the API document. Flow is input or output from the provider's perspective.
// Effect describes the accepted set at this use before policy overrides.
type ChangeUse struct {
	At         string         `json:"at" yaml:"at"`
	Flow       string         `json:"flow" yaml:"flow"`
	Effect     string         `json:"effect" yaml:"effect"`
	Breaking   bool           `json:"breaking" yaml:"breaking"`
	Context    *ChangeContext `json:"context,omitempty" yaml:"context,omitempty"`
	References []string       `json:"references,omitempty" yaml:"references,omitempty"`
}

// Each edge is a field and optional map key or array index. Backlinks let a
// comparison materialize only the paths leading to an actual edit.
type useEdge struct {
	parent    *yaml.Node
	object    usageObject
	key, name string
}

type contractIndex struct {
	schemaUsage
	parents  map[*yaml.Node][]useEdge
	targets  map[string]*yaml.Node
	nullable bool
}

func indexContract(idx *index.SpecIndex) *contractIndex {
	g := &contractIndex{parents: make(map[*yaml.Node][]useEdge)}
	g.schemaUsage = walkSchemaUsage(idx, g)
	return g
}

func (g *contractIndex) link(node *yaml.Node, edge useEdge) {
	parents := g.parents[node]
	// A target may be expanded once in each direction.
	if len(parents) == 0 || parents[len(parents)-1] != edge {
		g.parents[node] = append(parents, edge)
	}
}

type useSite struct {
	at, flow           string
	media              string
	part               useEdge
	refs               []string
	node, scope        *yaml.Node
	negated, uncertain bool
	graph              *contractIndex
}

// Walk back to each operation, cutting recursive references at the first
// repeated node. Bound path expansion on multiply connected graphs.
func (g *contractIndex) sites(node *yaml.Node) []useSite {
	if g.schemaUsage == nil {
		return nil
	}
	node = utils.NodeAlias(node)
	var path []useEdge
	var sites []useSite
	active := make(map[*yaml.Node]bool)
	remaining := 100000
	var visit func(*yaml.Node)
	visit = func(n *yaml.Node) {
		if active[n] {
			return
		}
		active[n] = true
		for _, e := range g.parents[n] {
			remaining--
			if remaining < 0 {
				break
			}
			path = append(path, e)
			if e.parent == nil {
				sites = append(sites, g.site(node, path))
			} else {
				visit(e.parent)
			}
			path = path[:len(path)-1]
		}
		delete(active, n)
	}
	visit(node)
	if remaining < 0 {
		return nil
	}
	slices.SortFunc(sites, func(a, b useSite) int { return strings.Compare(a.at, b.at) })
	return slices.CompactFunc(sites, func(a, b useSite) bool { return a.at == b.at && a.flow == b.flow && a.scope == b.scope })
}

func (g *contractIndex) site(node *yaml.Node, path []useEdge) useSite {
	site := useSite{node: node, scope: node, graph: g, flow: "input"}
	// Only applicators on the same instance can mask an enum member.
scope:
	for _, e := range path {
		if e.object != schemaObject {
			break
		}
		switch e.key {
		case v3.NotLabel:
			site.negated = !site.negated
		case v3.AllOfLabel, v3.RefLabel:
		case v3.OneOfLabel:
			if g.schemaUsage[node] == sharedSchema {
				site.uncertain = true
			}
		case v3.IfLabel, v3.ContainsLabel, v3.AnyOfLabel:
			site.uncertain = true
		default:
			break scope
		}
		site.scope = e.parent
	}
	var b strings.Builder
	for i := len(path) - 1; i >= 0; i-- {
		e := path[i]
		switch e.key {
		case v3.WebhooksLabel, v3.CallbacksLabel, v3.ResponsesLabel:
			if e.object == operationObject || e.parent == nil {
				if site.flow == "input" {
					site.flow = "output"
				} else {
					site.flow = "input"
				}
			}
		case v3.ContentLabel:
			if e.object == payloadObject {
				site.media = e.name
			}
		case v3.EncodingLabel, v3.ItemEncodingLabel, v3.PrefixEncodingLabel:
			if e.object == payloadObject {
				site.part = e
			}
		case v3.RefLabel:
			site.refs = append(site.refs, usageField(e.parent, v3.RefLabel).Value)
			if len(site.refs) == 1 && site.node == node {
				site.node = e.parent
			}
			continue
		}
		if e.parent == site.scope && e.object == schemaObject && len(site.refs) == 0 && e.key == v3.AllOfLabel {
			site.node = site.scope
		}
		if len(site.refs) > 0 || site.node != node {
			continue
		}
		writePointer(&b, e.key)
		if e.name != "" {
			writePointer(&b, e.name)
		}
	}
	site.at = b.String()
	return site
}

func writePointer(b *strings.Builder, part string) {
	b.WriteByte('/')
	b.WriteString(strings.ReplaceAll(strings.ReplaceAll(part, "~", "~0"), "/", "~1"))
}
