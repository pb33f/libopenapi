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
// in the API document. Identity replaces positional parameter indexes with
// their location and name when available. Flow is input or output from the provider's perspective.
// Effect describes the accepted set at this use before policy overrides.
type ChangeUse struct {
	Identity   string         `json:"identity,omitempty" yaml:"identity,omitempty"`
	OriginalAt string         `json:"originalAt,omitempty" yaml:"originalAt,omitempty"`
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
	ambiguous bool
	key, name string
}

type contractIndex struct {
	schemaUsage
	parents     map[*yaml.Node][]useEdge
	targets     map[string]*yaml.Node
	nullable    bool
	unsupported bool
	unsafeScope map[*yaml.Node]bool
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
	at, flow, identity string
	media              string
	part               useEdge
	refs               []string
	node, scope        *yaml.Node
	negated, uncertain bool
	graph              *contractIndex
	masks              enumMasks
}

// contractRoute tracks constraints that can affect the same value. A property
// or item starts a new instance, but polarity still follows every ancestor.
type contractRoute struct {
	scope                      *yaml.Node
	nested, negated, uncertain bool
}

func (r contractRoute) ascend(g *contractIndex, e useEdge) contractRoute {
	if e.object != schemaObject {
		return r
	}
	r.uncertain = r.uncertain || g.unsafeScope[e.parent]
	switch e.key {
	case v3.NotLabel:
		r.negated = !r.negated
		r.nested = true
	case v3.OneOfLabel, v3.AnyOfLabel:
		r.uncertain = r.uncertain || e.ambiguous
	case v3.IfLabel, v3.ContainsLabel:
		r.uncertain = true
	case v3.AllOfLabel, v3.RefLabel:
		if !r.nested && (e.key != v3.RefLabel || len(e.parent.Content) > 2) {
			r.scope = e.parent
		}
	default:
		r.nested = true
	}
	return r
}

// Walk back to each operation. Once paths meet at a shared reference with
// identical constraints, its ancestors need to be expanded only once.
func (g *contractIndex) sites(node *yaml.Node) []useSite {
	if g.unsupported {
		return nil
	}
	node = utils.NodeAlias(node)
	var path []useEdge
	var sites []useSite
	active := make(map[*yaml.Node]bool)
	type visitKey struct {
		ref *yaml.Node
		contractRoute
	}
	reached := make(map[visitKey]bool)
	var visit func(*yaml.Node, contractRoute)
	visit = func(n *yaml.Node, r contractRoute) {
		if active[n] {
			return
		}
		active[n] = true
		for _, e := range g.parents[n] {
			next := r.ascend(g, e)
			if e.key == v3.RefLabel {
				key := visitKey{e.parent, next}
				if reached[key] {
					continue
				}
				reached[key] = true
			}
			path = append(path, e)
			if e.parent == nil {
				sites = append(sites, g.site(node, path, next))
			} else {
				visit(e.parent, next)
			}
			path = path[:len(path)-1]
		}
		delete(active, n)
	}
	visit(node, contractRoute{scope: node, uncertain: g.unsafeScope[node]})
	slices.SortFunc(sites, func(a, b useSite) int { return strings.Compare(a.identity, b.identity) })
	return slices.CompactFunc(sites, func(a, b useSite) bool {
		return a.identity == b.identity && a.scope == b.scope && a.negated == b.negated
	})
}

func (g *contractIndex) site(node *yaml.Node, path []useEdge, r contractRoute) useSite {
	site := useSite{node: node, scope: r.scope, negated: r.negated, uncertain: r.uncertain, graph: g, flow: "input"}
	var paramStart, paramEnd int
	var paramName string
	var b, nested strings.Builder
	withinRef := site.scope != node
	for i := len(path) - 1; i >= 0; i-- {
		e := path[i]
		if withinRef && len(site.refs) > 0 {
			if e.parent == site.scope {
				withinRef = false
			} else if e.key != v3.RefLabel {
				writePointer(&nested, e.key)
				if e.name != "" {
					writePointer(&nested, e.name)
				}
			}
		}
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
			start := b.Len()
			writePointer(&b, e.name)
			if e.key == v3.ParametersLabel && i > 0 {
				parameter := path[i-1].parent
				if ref := usageField(parameter, v3.RefLabel); ref != nil {
					parameter = g.targets[ref.Value]
				}
				name, in := usageField(parameter, "name"), usageField(parameter, "in")
				if name != nil && in != nil {
					paramStart, paramEnd, paramName = start, b.Len(), in.Value+"="+name.Value
				}
			}
		}
	}
	site.at = b.String()
	site.identity = site.at
	if paramName != "" {
		var key strings.Builder
		key.WriteString(site.at[:paramStart])
		writePointer(&key, paramName)
		key.WriteString(site.at[paramEnd:])
		site.identity = key.String()
	}
	// An outer reference can lead to different constraints on two
	// properties. Keep the real source pointer and qualify the identity.
	if nested.Len() > 0 {
		site.identity += "#" + nested.String()
	}
	return site
}

func writePointer(b *strings.Builder, part string) {
	b.WriteByte('/')
	b.WriteString(strings.ReplaceAll(strings.ReplaceAll(part, "~", "~0"), "/", "~1"))
}
