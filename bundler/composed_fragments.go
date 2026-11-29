// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package bundler

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low/base"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/orderedmap"
	"github.com/pb33f/libopenapi/utils"
)

type compositionFragment struct {
	idx        *index.SpecIndex
	node       *yaml.Node
	definition string
	bucket     string
}

// The index records each use of a YAML alias separately. A shared $ref value
// can therefore have more than one OpenAPI role.
type aliasScope struct {
	children map[string]*aliasScope
	refs     map[*yaml.Node]*index.Reference
}

func (s *aliasScope) add(ref *index.Reference) {
	for _, part := range ref.SourcePath {
		if s.children == nil {
			s.children = make(map[string]*aliasScope)
		}
		if s.children[part] == nil {
			s.children[part] = new(aliasScope)
		}
		s = s.children[part]
	}
	if s.refs == nil {
		s.refs = make(map[*yaml.Node]*index.Reference)
	}
	s.refs[ref.KeyNode] = ref
}

type fragmentVisit struct {
	node  *yaml.Node
	scope *aliasScope
}

type fragmentIndex struct {
	refs             map[*yaml.Node]*index.Reference
	aliases          *aliasScope
	visited          map[fragmentVisit]bool
	schemas, objects map[*yaml.Node]struct{}
}

// Discover dependencies from the root and from each selected external node.
// Keep discovery separate from naming so reachable collisions retain their original order.
func collectComposedReferences(c *compositionContext, rolodex *index.Rolodex, reachable map[*index.Reference]*processRef) error {
	files := make(map[*index.SpecIndex]*fragmentIndex)
	indexes := make(map[string]*index.SpecIndex)
	for _, idx := range rolodex.GetIndexes() {
		indexes[idx.GetSpecAbsolutePath()] = idx
	}
	pending := []compositionFragment{{idx: c.rootIdx, node: c.rootIdx.GetRootNode()}}
	type targetKey struct {
		idx                *index.SpecIndex
		definition, bucket string
	}
	seen := make(map[targetKey]bool)
	enqueue := func(idx *index.SpecIndex, definition, bucket string, node *yaml.Node) {
		key := targetKey{idx, definition, bucket}
		if seen[key] {
			return
		}
		seen[key] = true
		if idx == c.rootIdx {
			// Most root-local references target schemas already visited in the root.
			// Follow pointers into other locations without lifting the root node.
			if mapped := idx.GetMappedReferences()[definition]; mapped != nil && bucket == v3.SchemasLabel {
				if _, visited := files[idx].schemas[discriminatorValidationNode(mapped.Node)]; visited {
					return
				}
			}
			ref := idx.FindComponentInRoot(context.Background(), definition)
			if ref == nil {
				return
			}
			node = ref.Node
		}
		pending = append(pending, compositionFragment{idx, node, definition, bucket})
	}
	rootPath := c.rootIdx.GetSpecAbsolutePath()
	for len(pending) > 0 {
		fragment := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		idx, node := fragment.idx, discriminatorValidationNode(fragment.node)
		file := files[idx]
		if file == nil {
			file = &fragmentIndex{schemas: make(map[*yaml.Node]struct{}), objects: make(map[*yaml.Node]struct{})}
			files[idx] = file
		}
		mappings, err := file.collectMappings(fragment)
		if err != nil {
			return err
		}
		c.discriminatorMappings = append(c.discriminatorMappings, mappings...)
		for _, pr := range enqueueDiscriminatorMappingTargets(mappings, c, c.rootIdx) {
			if pr.idx != nil && pr.idx != c.rootIdx {
				indexes[pr.idx.GetSpecAbsolutePath()] = pr.idx
				enqueue(pr.idx, pr.ref.FullDefinition, v3.SchemasLabel, pr.ref.Node)
			}
		}
		if idx == c.rootIdx {
			for _, mapping := range mappings {
				if value := utils.NodeAlias(mapping.node).Value; strings.HasPrefix(value, "#/") {
					enqueue(idx, rootPath+value, v3.SchemasLabel, nil)
				}
			}
			if fragment.definition != "" {
				// The full root already supplied its ordinary indexed references.
				continue
			}
		}
		refs := file.references(idx, node, fragment.definition)
		for _, ref := range refs {
			if ref.IsExtensionRef {
				continue
			}
			if c.compositionConfig.StrictValidation && ref.HasSiblingProperties && idx.GetConfig().SpecInfo.VersionNumeric == 3.0 {
				keys := make([]string, 0, len(ref.SiblingProperties))
				for key := range ref.SiblingProperties {
					keys = append(keys, key)
				}
				return fmt.Errorf("invalid OpenAPI 3.0 specification: $ref cannot have sibling properties. Found $ref '%s' with siblings %v at line %d, column %d",
					ref.FullDefinition, keys, ref.Node.Line, ref.Node.Column)
			}
			bucket, _ := inferComponentTypeFromSourcePath(ref.SourcePath)
			path, _, _ := strings.Cut(ref.FullDefinition, "#/")
			if path == rootPath {
				reachable[ref] = nil
				enqueue(c.rootIdx, ref.FullDefinition, bucket, nil)
			} else {
				pr := resolveComposedReference(idx, ref, path, indexes)
				reachable[ref] = pr
				if pr != nil {
					enqueue(pr.idx, pr.ref.FullDefinition, bucket, pr.ref.Node)
				}
			}
		}
	}

	c.orderDiscriminatorTargets(rolodex)
	c.orderReachableReferences(reachable)
	return nil
}

// Assign names in the index's reference order, visiting each file once.
// Mapping targets already occupy their original priority in refMap.
func (c *compositionContext) orderReachableReferences(reachable map[*index.Reference]*processRef) {
	seenFiles := make(map[*index.SpecIndex]bool)
	var order func(*index.SpecIndex)
	order = func(idx *index.SpecIndex) {
		var children []*index.SpecIndex
		for _, ref := range idx.GetRawReferencesSequenced() {
			if pr := reachable[ref]; pr != nil {
				if c.refMap.GetOrZero(pr.mapKey) == nil {
					c.refMap.Set(pr.mapKey, pr)
				}
				if !seenFiles[pr.idx] {
					seenFiles[pr.idx] = true
					children = append(children, pr.idx)
				}
			}
		}
		for _, child := range children {
			order(child)
		}
	}
	seenFiles[c.rootIdx] = true
	order(c.rootIdx)
	for _, pr := range c.refMap.FromOldest() {
		if !pr.fromDiscriminator {
			break
		}
		if idx := pr.idx; idx != nil && !seenFiles[idx] {
			seenFiles[idx] = true
			order(idx)
		}
	}
}

func (f *fragmentIndex) collectMappings(fragment compositionFragment) ([]*discriminatorMappingWithContext, error) {
	var mappings []*discriminatorMappingWithContext
	visit := discriminatorVisitor(func(d *yaml.Node) error {
		if err := base.ValidateDiscriminatorMappingValueNodes(d); err != nil {
			return err
		}
		visitDiscriminatorMappingValues(d, true, func(value *yaml.Node) {
			mappings = append(mappings, &discriminatorMappingWithContext{node: value, sourceIdx: fragment.idx})
		})
		return nil
	})
	var err error
	switch fragment.bucket {
	case v3.SchemasLabel:
		err = visit.schema(fragment.node, f.schemas)
	case v3.ExamplesLabel:
		// Example values are literal payloads.
	case "":
		err = visit.root(fragment.node, f.schemas)
	default:
		err = visit.object(fragment.node, f.schemas, f.objects, nil)
	}
	return mappings, err
}

// Keep discriminator targets ahead of ordinary references and in the order their
// mappings occur in each source document, even when fragments are reached out of order.
func (c *compositionContext) orderDiscriminatorTargets(rolodex *index.Rolodex) {
	if c.refMap.Len() < 2 {
		return
	}
	selected := make(map[*index.SpecIndex]map[*yaml.Node]*processRef)
	for _, m := range c.discriminatorMappings {
		if m.target == nil {
			continue
		}
		if selected[m.sourceIdx] == nil {
			selected[m.sourceIdx] = make(map[*yaml.Node]*processRef)
		}
		selected[m.sourceIdx][m.node] = m.target
	}
	targets := orderedmap.New[string, *processRef]()
	order := func(idx *index.SpecIndex) {
		items := selected[idx]
		switch len(items) {
		case 0:
		case 1:
			for _, pr := range items {
				targets.Set(pr.mapKey, pr)
			}
		default:
			walkDiscriminatorMappingNodes(idx.GetRootNode(), func(value *yaml.Node) {
				if pr := items[value]; pr != nil {
					targets.Set(pr.mapKey, pr)
				}
			})
		}
	}
	order(c.rootIdx)
	for _, idx := range rolodex.GetIndexes() {
		order(idx)
	}
	// An alias or a mapping-only index can introduce a target outside the authored walk.
	for key, pr := range c.refMap.FromOldest() {
		targets.Set(key, pr)
	}
	c.refMap = targets
}

func (f *fragmentIndex) references(idx *index.SpecIndex, node *yaml.Node, definition string) []*index.Reference {
	raw := idx.GetRawReferencesSequenced()
	if len(raw) == 0 || node == discriminatorValidationNode(idx.GetRootNode()) {
		return raw
	}
	if f.refs == nil {
		f.refs = make(map[*yaml.Node]*index.Reference, len(raw))
		f.visited = make(map[fragmentVisit]bool)
		for _, ref := range raw {
			if _, shared := f.refs[ref.KeyNode]; shared {
				f.refs[ref.KeyNode] = nil
				if f.aliases == nil {
					f.aliases = new(aliasScope)
				}
			} else {
				f.refs[ref.KeyNode] = ref
			}
		}
		if f.aliases != nil {
			for _, ref := range raw {
				if f.refs[ref.KeyNode] == nil {
					f.aliases.add(ref)
				}
			}
		}
	}
	scope := f.aliases
	if scope != nil {
		for _, part := range fragmentSourcePath(idx.GetRootNode(), definition) {
			scope = scope.children[part]
			if scope == nil {
				break
			}
		}
	}
	var refs []*index.Reference
	var walk func(*yaml.Node, *aliasScope)
	walk = func(n *yaml.Node, scope *aliasScope) {
		n = utils.NodeAlias(n)
		if n == nil || len(n.Content) == 0 {
			return
		}
		key := fragmentVisit{n, scope}
		if f.visited[key] {
			return
		}
		f.visited[key] = true
		if n.Kind == yaml.SequenceNode {
			for _, item := range n.Content {
				walk(item, scope)
			}
			return
		}
		content := utils.ResolveMergeNodes(n).Content
		for i := 0; i+1 < len(content); i += 2 {
			name, value := content[i].Value, content[i+1]
			if name == "$ref" {
				ref := f.refs[value]
				if ref == nil && scope != nil {
					ref = scope.refs[value]
				}
				if ref != nil {
					refs = append(refs, ref)
				}
			}
			var child *aliasScope
			if scope != nil {
				child = scope.children[strings.ReplaceAll(name, "/", "~1")]
			}
			walk(value, child)
		}
	}
	walk(node, scope)
	return refs
}

// SourcePath escapes slashes and omits sequence offsets. Keep numeric mapping keys.
func fragmentSourcePath(root *yaml.Node, definition string) []string {
	_, pointer, _ := strings.Cut(definition, "#/")
	pointer, _ = url.PathUnescape(pointer)
	parts := strings.Split(pointer, "/")
	// Most selectors contain only mapping keys. They need no second tree lookup.
	numeric := false
	for i, part := range parts {
		parts[i] = strings.ReplaceAll(part, "~0", "~")
		if _, err := strconv.Atoi(part); err == nil {
			numeric = true
		}
	}
	if !numeric {
		return parts
	}
	var path []string
	node := discriminatorValidationNode(root)
	for part := range strings.SplitSeq(pointer, "/") {
		node = utils.ResolveMergeNodes(node)
		if node == nil {
			return nil
		}
		if node.Kind == yaml.SequenceNode {
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(node.Content) {
				return nil
			}
			node = node.Content[i]
			continue
		}
		key := decodeSingleSegmentPointer(part)
		path = append(path, strings.ReplaceAll(key, "/", "~1"))
		content := node.Content
		node = nil
		for i := 0; i+1 < len(content); i += 2 {
			if content[i].Value == key {
				node = content[i+1]
				break
			}
		}
	}
	return path
}

func resolveComposedReference(source *index.SpecIndex, ref *index.Reference, path string, indexes map[string]*index.SpecIndex) *processRef {
	target := source.GetMappedReferences()[ref.FullDefinition]
	if target == nil {
		target, _ = source.SearchIndexForReference(ref.FullDefinition)
	}
	owner := indexes[path]
	if owner == nil && target != nil && target.Index != nil && target.Index.GetSpecAbsolutePath() == path {
		// A discriminator mapping can load another file during discovery.
		owner = target.Index
		indexes[path] = owner
	}
	if owner == nil || target == nil {
		return nil
	}
	if !target.Circular {
		// Use the authored target in its owning index, including intermediate aliases (#397).
		if authored := owner.FindComponent(context.Background(), ref.FullDefinition); authored != nil {
			target = authored
		}
	}
	return &processRef{idx: owner, ref: target, seqRef: ref, mapKey: processRefMapKey(target, ref), name: target.Name}
}
