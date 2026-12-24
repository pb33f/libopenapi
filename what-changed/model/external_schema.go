// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"context"
	"maps"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low/base"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/utils"
)

type externalComparison struct {
	roots         map[schemaComparisonPair]*base.SchemaProxy
	before, after map[*yaml.Node]*yaml.Node
	paths         map[*yaml.Node]string
	direct        map[*yaml.Node]*SchemaChanges
}

type externalSchema struct {
	name   string
	target *index.Reference
}

// look up only loaded schema references. Examples, extensions and references
// to other OpenAPI objects must never be compared as schemas.
func (l *lazyContract) externalSchemas() (map[string]externalSchema, map[*yaml.Node]*yaml.Node) {
	idx := l.idx
	if idx == nil || idx.GetRolodex() == nil || len(idx.GetRolodex().GetIndexes()) == 0 {
		return nil, nil
	}
	result := make(map[string]externalSchema)
	links := make(map[*yaml.Node]*yaml.Node)
	seen := make(map[*yaml.Node]bool)
	var mapped externalReferences
	children := make(map[*index.SpecIndex]map[string][]*yaml.Node)
	var add func(*index.SpecIndex, string, *yaml.Node)
	add = func(owner *index.SpecIndex, parent string, n *yaml.Node) {
		value := utils.GetRefValueNode(n)
		if value == nil {
			return
		}
		ref := value.Value
		target := mapped.lookup(owner)[ref]
		if owner != idx && strings.HasPrefix(ref, "#/") {
			target = owner.FindComponentInRoot(context.Background(), ref)
		}
		if target == nil || target.Index == nil || target.Index == idx || target.Node == nil {
			return
		}
		links[n] = target.Node
		name := externalSchemaName(parent, ref)
		key := strings.TrimPrefix(name, "./")
		if prev, ok := result[key]; ok {
			if prev.target == nil || prev.target.Node != target.Node {
				result[key] = externalSchema{}
				return
			}
			if prev.name < name {
				return
			}
		}
		result[key] = externalSchema{name, target}
		if seen[target.Node] {
			return
		}
		seen[target.Node] = true
		child := target.Index
		if utils.GetRefValueNode(target.Node) != nil {
			add(child, name, target.Node)
			if len(target.Node.Content) == 2 {
				return
			}
		}
		if children[child] == nil {
			children[child] = schemaReferencesByFragment(child)
		}
		_, frag, _ := strings.Cut(ref, "#")
		for _, r := range children[child]["#"+frag] {
			add(child, name, r)
		}
	}
	if l.schemas != nil {
		for _, p := range l.schemas() {
			if p != nil {
				// normalized allOf proxies retain the authored reference here.
				if p.IsTransformedRefWithSiblings() {
					add(idx, "", p.TransformedRef)
				} else {
					add(idx, "", p.GetReferenceNode())
				}
			}
		}
	}
	for _, r := range idx.GetAllReferenceSchemas() {
		add(idx, "", r.Node)
	}
	return result, links
}

// index the reference locations once per file. A local definition
// affects an enclosing schema only when reached by a reference.
func schemaReferencesByFragment(idx *index.SpecIndex) map[string][]*yaml.Node {
	byFragment := make(map[string][]*yaml.Node)
	for _, r := range idx.GetAllReferenceSchemas() {
		for ptr := r.Definition; ; {
			slash := strings.LastIndexByte(ptr, '/')
			if slash < 0 {
				break
			}
			ptr = ptr[:slash]
			if strings.HasSuffix(ptr, "/$defs") || strings.HasSuffix(ptr, "/definitions") {
				break
			}
			byFragment[ptr] = append(byFragment[ptr], r.Node)
		}
	}
	return byFragment
}

// keep the logical resource relative to the entry document, independent
// of the local directory in which each revision was opened.
func externalSchemaName(parent, ref string) string {
	if parent == "" {
		return ref
	}
	if strings.HasPrefix(ref, "#") {
		base, _, _ := strings.Cut(parent, "#")
		return base + ref
	}
	if base, err := url.Parse(parent); err == nil && base.IsAbs() {
		if resolved, err := base.Parse(ref); err == nil {
			return resolved.String()
		}
	}
	if path.IsAbs(ref) || strings.Contains(ref, "://") {
		return ref
	}
	parent, _, _ = strings.Cut(parent, "#")
	name, fragment, hasFragment := strings.Cut(ref, "#")
	name = path.Join(path.Dir(parent), name)
	if hasFragment {
		name += "#" + fragment
	}
	return name
}

// a stable reference can conceal an edit even when both entry documents
// hash identically. Register every retained target before comparing any of
// them. An enclosing object can also contain a separately reached fragment.
func (d documentComparison) compareExternalSchemas() map[string]*SchemaChanges {
	left, before := d.indexes.left.externalSchemas()
	if len(left) == 0 {
		return nil
	}
	right, after := d.indexes.right.externalSchemas()
	type comparison struct {
		source        externalSchema
		before, after *base.SchemaProxy
	}
	var pending []comparison
	for _, key := range slices.Sorted(maps.Keys(left)) {
		a, b := left[key].target, right[key].target
		if a == nil || b == nil {
			continue
		}
		pair := schemaComparisonPair{a.Node, b.Node}
		if d.indexes.external != nil && d.indexes.external.roots[pair] != nil {
			continue
		}
		l, r := new(base.SchemaProxy), new(base.SchemaProxy)
		if l.Build(context.Background(), nil, a.Node, a.Index) != nil ||
			r.Build(context.Background(), nil, b.Node, b.Index) != nil ||
			l.IsReference() || r.IsReference() || l.Schema() == nil || r.Schema() == nil {
			continue
		}
		if d.indexes.external == nil {
			d.indexes.external = &externalComparison{roots: make(map[schemaComparisonPair]*base.SchemaProxy), before: before, after: after, paths: make(map[*yaml.Node]string)}
		}
		d.indexes.external.roots[pair] = l
		pending = append(pending, comparison{right[key], l, r})
	}
	var changes map[string]*SchemaChanges
	for _, cmp := range pending {
		name, b := cmp.source.name, cmp.source.target
		paths := d.indexes.external.paths
		if _, ok := paths[b.Node]; !ok {
			paths[b.Node] = b.Path
			for _, item := range b.Index.GetAllSchemas() {
				paths[item.Node] = item.Path
			}
		}
		if ch := d.compareSchemas(cmp.before, cmp.after); ch != nil {
			if changes == nil {
				changes = make(map[string]*SchemaChanges)
			}
			ch.externalTarget = b.Node
			changes[name] = ch
			for _, edit := range ch.GetAllChanges() {
				edit.SchemaResource = name
				edit.Type = "schema"
				if edit.Path == "" {
					edit.Path = paths[b.Node]
				}
				if edit.Context != nil && edit.Context.DocumentLocation == "" {
					edit.Context.DocumentLocation = b.Index.GetSpecAbsolutePath()
				}
			}
		}
	}
	// entry edits belong to their authored locations, even when the new
	// proxy resolves to a node in a file we just compared.
	if d.indexes.external != nil {
		d.indexes.external.paths = nil
	}
	if len(changes) != 0 {
		d.indexes.external.recordDirectComponents(&d.indexes.right, changes)
	}
	return changes
}

// an OpenAPI component referenced directly by one operation traditionally
// appears in that operation's change tree. Keep the external result as a
// fallback when the entry document's hashes skip the operation entirely.
func (e *externalComparison) recordDirectComponents(owner *lazyContract, changes map[string]*SchemaChanges) {
	idx := owner.idx
	// the same YAML node can occur at several entry paths.
	unique := make(map[*yaml.Node]*index.Reference)
	for _, ref := range idx.GetAllReferenceSchemas() {
		target := e.after[ref.Node]
		if target == nil {
			continue
		}
		if _, seen := unique[target]; seen {
			unique[target] = nil
		} else {
			unique[target] = ref
		}
	}
	// a second owner in another loaded file also makes a target shared.
	for node, target := range e.after {
		if ref := unique[target]; ref != nil && ref.Node != node {
			delete(unique, target)
		}
	}
	// a single authored schema reference can be visited more than once
	// through a reference to its path, operation or response.
	var shared map[string]bool
	for _, ref := range idx.GetRawReferencesSequenced() {
		if ref != nil && strings.HasPrefix(ref.Definition, "#/paths/") {
			if shared == nil {
				shared = make(map[string]bool)
			}
			shared[ref.Definition] = true
		}
	}
nextRef:
	for target, ref := range unique {
		if ref != nil && len(ref.Node.Content) == 2 && strings.HasPrefix(ref.Definition, "#/paths/") {
			// dynamic fallbacks can share the target without another static reference.
			if owner.graph != nil {
				if vertex := owner.graph.vertices[target]; vertex != nil && len(vertex.edges) > 1 {
					continue
				}
			}
			for parent := ref.Definition; shared != nil && len(parent) > len("#/paths"); {
				if shared[parent] {
					continue nextRef
				}
				parent = parent[:strings.LastIndexByte(parent, '/')]
			}
			name := ref.Node.Content[1].Value
			if changes[name] == nil || !strings.Contains(name, "#/components/schemas/") {
				continue
			}
			if e.direct == nil {
				e.direct = make(map[*yaml.Node]*SchemaChanges)
			}
			e.direct[ref.Node] = changes[name]
		}
	}
}

// scoring and speculative workers can visit the same reference. Give each
// its own composition slot. The edits stay with the resource until the
// selected path tree is complete.
func (e *externalComparison) directChanges(ref *yaml.Node) *SchemaChanges {
	if ch := e.direct[ref]; ch != nil {
		local := *ch
		return &local
	}
	return nil
}

func (e *externalComparison) placeDirect(dc *DocumentChanges) {
	if e == nil || len(e.direct) == 0 || dc.PathsChanges == nil {
		return
	}
	for _, edit := range dc.PathsChanges.GetAllChanges() {
		if name := edit.SchemaResource; name != "" {
			delete(dc.ExternalSchemaChanges, name)
			edit.SchemaResource = ""
		}
	}
	if len(dc.ExternalSchemaChanges) == 0 {
		dc.ExternalSchemaChanges = nil
	}
}

// ownsExternal reports whether both proxies belong to a compared external target.
func (i *comparisonIndexes) ownsExternal(l, r *base.SchemaProxy) bool {
	if i.external == nil {
		return false
	}
	for _, p := range []*base.SchemaProxy{l, r} {
		if ref := p.GetReferenceNode(); ref == nil {
			return false
		}
	}
	pair := schemaComparisonPair{externalTarget(l, i.external.before), externalTarget(r, i.external.after)}
	return i.external.roots[pair] != nil
}

func externalTarget(p *base.SchemaProxy, links map[*yaml.Node]*yaml.Node) *yaml.Node {
	n := p.GetValueNode()
	if links[p.GetReferenceNode()] != nil {
		n = p.GetReferenceNode()
	}
	for range len(links) {
		next := links[n]
		if next == nil {
			break
		}
		n = next
	}
	return n
}
