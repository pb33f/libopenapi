// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/pb33f/go-yaml"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/utils"
)

// Provider flows and compatibility effects reported by ChangeUse.
const (
	FlowInput       = "input"
	FlowOutput      = "output"
	EffectWidened   = "widened"
	EffectNarrowed  = "narrowed"
	EffectUnchanged = "unchanged"
	EffectReplaced  = "replaced"
	EffectUnknown   = "unknown"
)

// ChangeUse describes one use of a changed constraint. At is a JSON Pointer
// in the API document. Identity replaces positional parameter indexes with
// their location and name when available. A suffix after # identifies
// a constraint or retargeted field inside the referenced schema.
// Flow is input or output from the provider's perspective.
// Effect describes the contract at this use. Constraint edits describe
// the accepted set. For named fields it describes the API guarantee.
// Adding an optional field can constrain an undocumented key even on an
// open object. Removing a response field removes a guarantee. Breaking also accounts
// for a named field or presence guarantee removed from a response when
// oneOf branches prevent that removal from widening the accepted set.
// References is the outermost-first chain of references. Treat Context
// and References as read-only. Multiple edits can share a use location.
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

// each edge is a field and optional map key or array index. Backlinks let a
// comparison materialize only the paths leading to an actual edit.
type useEdge struct {
	parent    *useVertex
	object    usageObject
	guard     unionGuard
	overlap   uint32
	key, name string
}

// incoming edges point directly at their parent. The dense id lets each
// worker track cycles without a node lookup at every step.
type useVertex struct {
	node             *yaml.Node
	edges            []useEdge
	first            [1]useEdge
	id               int
	unsafeScope      bool
	nestedResource   bool
	checksEvaluation bool
	origin           atomic.Pointer[useOrigin]
}

type contractIndex struct {
	schemaUsage
	nullable    bool
	unsupported bool
	aliases     bool
	scratchMu   sync.Mutex
	original    bool
	overlaps    []unionOverlap
	wide        []*wideUnion
	siteCache   sync.Map // property owner or scoring node -> func() []useSite
	vertices    map[*yaml.Node]*useVertex
	targets     map[*yaml.Node]*yaml.Node
	visited     [schemaObject + 1]schemaUsage
	local       map[string]*yaml.Node
	block       []useVertex
	scratch     []*traceScratch
}

// only recycle storage for small graphs. Large documents own their blocks
// until the comparison finishes, without increasing the pool's working set.
const vertexBlock = 32

var contractBuffers = sync.Pool{New: func() any {
	s := &contractIndex{
		vertices: make(map[*yaml.Node]*useVertex),
		targets:  make(map[*yaml.Node]*yaml.Node),
		local:    make(map[string]*yaml.Node),
		block:    make([]useVertex, vertexBlock),
	}
	for i := range s.visited {
		s.visited[i] = make(schemaUsage)
	}
	return s
}}

func indexContract(idx *index.SpecIndex) *contractIndex {
	g := contractBuffers.Get().(*contractIndex)
	g.schemaUsage = walkSchemaUsage(idx, g)
	return g
}

// all workers have finished. No returned change refers to the graph. Drop
// every source pointer and any unused portion of a published reference chain.
func (g *contractIndex) release() {
	if g != nil && g.reset() {
		contractBuffers.Put(g)
	}
}

func (g *contractIndex) reset() bool {
	if len(g.vertices) > vertexBlock || cap(g.overlaps) > vertexBlock {
		return false
	}
	for _, t := range g.scratch {
		if cap(t.sites) > 128 || cap(t.touched) > 128 {
			return false
		}
		clear(t.path[:cap(t.path)])
		clear(t.refs[:cap(t.refs)])
		clear(t.sites[:cap(t.sites)])
		clear(t.origins[:])
		t.used = 0
		t.chains = nil
	}
	g.schemaUsage = nil
	g.nullable, g.unsupported, g.aliases, g.original = false, false, false, false
	g.siteCache = sync.Map{}
	g.wide = nil
	clear(g.overlaps)
	g.overlaps = g.overlaps[:0]
	clear(g.block)
	clear(g.vertices)
	clear(g.targets)
	clear(g.local)
	for _, visited := range g.visited {
		clear(visited)
	}
	return true
}

func (g *contractIndex) link(node *yaml.Node, edge useEdge) *useVertex {
	v := g.vertices[node]
	if v == nil {
		id := len(g.vertices)
		if id != 0 && id%vertexBlock == 0 {
			g.block = make([]useVertex, vertexBlock)
		}
		v = &g.block[id%vertexBlock]
		v.node, v.id = node, id
		v.edges = v.first[:0]
		g.vertices[node] = v
	}
	// a target may be expanded once in each direction.
	if len(v.edges) == 0 || v.edges[len(v.edges)-1] != edge {
		v.edges = append(v.edges, edge)
	}
	return v
}

// share an immutable prefix among edits at a single reference location.
type useOrigin struct {
	at, flow, identity string
	media              string
	part               useEdge
	node               *yaml.Node
	graph              *contractIndex
	position           atomic.Pointer[usePosition]
}

// copy positions so a retained report cannot pin the parser slab.
type usePosition struct {
	context                          ChangeContext
	oldLine, oldColumn, line, column int
}

// keep infrequent union conditions in one byte. These sites are retained
// for every distinct use of a shared declaration during comparison.
type unionConditions uint8

const (
	oneOfCover unionConditions = 1 << iota
	enclosingAssertion
)

type useSite struct {
	*useOrigin
	refs               []string
	scope, union       *yaml.Node
	negated, uncertain bool
	conditions         unionConditions
	mask               unionGuard
	overlap            uint32
}

// contractRoute tracks constraints that can affect the same value. A property
// or item starts a new instance, but polarity still follows every ancestor.
type contractRoute struct {
	branch                               *useVertex
	scope                                *yaml.Node
	nested, negated, uncertain, exactOne bool
	mask                                 unionGuard
	overlap                              uint32
}

func (r contractRoute) ascend(e useEdge, throughRef bool) contractRoute {
	if e.object != schemaObject {
		return r
	}
	// a nested $id changes the base of references inside it. A literal
	// property beside such a reference does not use that base.
	r.uncertain = r.uncertain || e.parent.unsafeScope ||
		e.parent.nestedResource && (throughRef || e.key == v3.RefLabel) ||
		e.parent.checksEvaluation && (r.mask != unmasked || e.guard != unmasked)
	switch e.key {
	case v3.NotLabel:
		r.negated = !r.negated
		r.nested = true
	case v3.OneOfLabel, v3.AnyOfLabel:
		if e.key == v3.OneOfLabel && (e.guard == complement || e.guard == fullyMasked) {
			r.exactOne = true
		}
		if r.mask == unmasked && (e.guard == possibleMask || r.nested && r.overlap == 0) {
			r.overlap = e.overlap
		} else if e.guard == possibleMask {
			r.overlap = 0
		}
		switch e.guard {
		case possibleMask, fullyMasked:
			r.mask = max(r.mask, e.guard)
		case complement:
			r.negated = !r.negated
		case unresolved:
			r.uncertain = true
		}
	case v3.IfLabel, v3.ContainsLabel:
		r.uncertain = true
	case v3.AllOfLabel, v3.RefLabel:
		if !r.nested && (e.key != v3.RefLabel || len(e.parent.node.Content) > 2) {
			r.scope = e.parent.node
		}
	default:
		r.nested = true
	}
	return r
}

// collect the uses once for all direct fields of a referenced object. Their
// value constraints are independent, but their outer route and location are
// identical. Inline fields retain their own pointer, so never share these.
func (g *contractIndex) sites(node *yaml.Node) []useSite {
	if g.unsupported {
		return nil
	}
	v := g.vertices[utils.NodeAlias(node)]
	if v == nil {
		return nil
	}
	if edges := v.edges; len(edges) == 1 && edges[0].object == schemaObject && edges[0].key == v3.PropertiesLabel && !v.unsafeScope {
		owner := edges[0].parent
		if cached, ok := g.siteCache.Load(owner); ok {
			return cached.(func() []useSite)()
		}
		refs := owner.edges
		if len(refs) > 0 && !slices.ContainsFunc(refs, func(e useEdge) bool { return e.key != v3.RefLabel }) {
			load, _ := g.siteCache.LoadOrStore(owner, sync.OnceValue(func() []useSite {
				return g.trace(owner, true, nil)
			}))
			return load.(func() []useSite)()
		}
	}
	return g.trace(v, false, nil)
}

// each concurrent traversal owns its scratch space. The index and its
// buffers live only for the duration of a single document comparison.
type traceScratch struct {
	marks   []traceMark
	touched []int
	reached map[visitKey]bool
	path    []useEdge
	refs    []string
	chains  []string
	sites   []useSite
	origins [8]useOrigin
	used    int
}

// buffers contain pointers into the document. Keep them on the index so
// the garbage collector can release both immediately after comparison.
func (g *contractIndex) takeScratch() *traceScratch {
	g.scratchMu.Lock()
	defer g.scratchMu.Unlock()
	if n := len(g.scratch); n != 0 {
		t := g.scratch[n-1]
		g.scratch = g.scratch[:n-1]
		// the previous document may have had fewer vertices.
		if len(t.marks) < len(g.vertices) {
			t.marks = make([]traceMark, len(g.vertices))
		}
		return t
	}
	return &traceScratch{marks: make([]traceMark, max(vertexBlock, len(g.vertices)))}
}

// give each reference chain a disjoint, capacity-limited slice. On large
// walks, back many short chains with one allocation. Published slots are
// never overwritten, including when the worker starts another traversal.
func (t *traceScratch) chain(refs []string, count int) []string {
	n := len(refs)
	if len(t.chains) < n {
		if count < 8 {
			t.chains = make([]string, n)
		} else {
			t.chains = make([]string, max(256, n))
		}
	}
	dst := t.chains[:n:n]
	t.chains = t.chains[n:]
	for i, ref := range refs {
		dst[n-1-i] = ref
	}
	return dst
}

type traceMark struct {
	active bool
	routes uint8
}

// keep direct references separate from routes below a property. These
// common cases only need a bit per vertex. Use full keys for other routes.
func (t *traceScratch) seen(parent *useVertex, start *yaml.Node, r contractRoute) bool {
	const directRoute uint8 = 1 << (deferredGuard + 1)
	var bit uint8
	if r.branch == nil && !r.exactOne && !r.negated && r.scope == start {
		if r.nested {
			bit = 1 << r.mask
			if r.uncertain {
				bit = 1 << unresolved
			}
		} else if !r.uncertain && r.mask == unmasked && r.overlap == 0 {
			bit = directRoute
		}
	}
	if bit != 0 {
		m := &t.marks[parent.id]
		if m.routes&bit != 0 {
			return true
		}
		if m.routes == 0 {
			t.touched = append(t.touched, parent.id)
		}
		m.routes |= bit
		return false
	}
	k := visitKey{parent, r}
	if t.reached[k] {
		return true
	}
	if t.reached == nil {
		t.reached = make(map[visitKey]bool)
	}
	t.reached[k] = true
	return false
}

type visitKey struct {
	ref *useVertex
	contractRoute
}

func (t *traceScratch) resetRoutes() {
	for _, id := range t.touched {
		t.marks[id].routes = 0
	}
	t.touched = t.touched[:0]
	clear(t.reached)
}

// a target may have many references that did not change. Test the
// field in its nearest named owner before expanding all of its uses.
type retargetMatch struct {
	other  *contractIndex
	target *yaml.Node
}

func (m *retargetMatch) unrelated(owner string, path []useEdge) bool {
	n := m.other.local[owner]
	if n == nil || len(path) < 2 || path[0].key != v3.RefLabel {
		return false
	}
	for j := len(path) - 1; j > 0; j-- {
		field := path[j]
		n = usageField(n, field.key)
		if n == nil {
			return false
		}
		if field.name == "" {
			continue
		}
		if n.Kind == yaml.SequenceNode {
			i, err := strconv.Atoi(field.name)
			if err != nil || i < 0 || i >= len(n.Content) {
				return false
			}
			n = n.Content[i]
		} else {
			n = usageField(n, field.name)
		}
	}
	ref := usageField(n, v3.RefLabel)
	to := m.other.targets[ref]
	return to != nil && to != m.target
}

// keep sibling fields distinct when a union can mask or invert one
// route. A direct or disjoint sibling still needs its own proof.
func competingFields(root *useVertex, nested bool) map[*useVertex]bool {
	// direct sibling references have no intervening union.
	if !slices.ContainsFunc(root.edges, func(e useEdge) bool {
		if e.key != v3.RefLabel || e.object != schemaObject {
			return false
		}
		for _, parent := range e.parent.edges {
			if parent.object == schemaObject && parent.key != v3.PropertiesLabel {
				return true
			}
		}
		return false
	}) {
		return nil
	}
	// distinguish an overlap from a oneOf that can invert a witness.
	type guard uint8
	const (
		direct guard = iota
		overlap
		mayInvert
	)
	var owners map[*useVertex][]*useVertex
	type fieldGuard struct {
		kind   guard
		source *useVertex
	}
	var visited map[*useVertex]fieldGuard
	var competing map[*useVertex]bool
	var follow func(*useVertex, fieldGuard, bool)
	follow = func(v *useVertex, proof fieldGuard, crossedField bool) {
		prev, seen := visited[v]
		if seen && prev.kind >= proof.kind {
			return
		}
		if visited == nil {
			visited = make(map[*useVertex]fieldGuard)
		}
		visited[v] = proof
		for _, e := range v.edges {
			if e.object != schemaObject {
				continue
			}
			switch e.key {
			case v3.RefLabel:
				// a guarded item can belong to a separately referenced array.
				if !crossedField || proof.kind != direct {
					follow(e.parent, proof, crossedField)
				}
			case v3.AllOfLabel:
				follow(e.parent, proof, crossedField)
			case v3.OneOfLabel, v3.AnyOfLabel:
				// memberUnion stops at a second union around an enclosing
				// instance. The inner witness cannot qualify its branches.
				if crossedField {
					continue
				}
				next := proof
				if e.guard != unmasked {
					next.source = e.parent
					next.kind = max(next.kind, overlap)
					if e.key == v3.OneOfLabel && e.guard != complement {
						next.kind = mayInvert
					}
				}
				follow(e.parent, next, crossedField)
			case v3.PropertiesLabel, v3.PatternPropertiesLabel, v3.PrefixItemsLabel,
				v3.ItemsLabel, v3.AdditionalPropertiesLabel:
				if !seen {
					if owners == nil {
						owners = make(map[*useVertex][]*useVertex)
					}
					owners[e.parent] = append(owners[e.parent], v)
				}
				// the siblings can meet several containers above the union.
				follow(e.parent, proof, true)
			}
		}
	}
	for _, e := range root.edges {
		if e.key == v3.RefLabel && e.object == schemaObject && len(e.parent.edges) > 0 && e.parent.edges[0].object == schemaObject {
			follow(e.parent, fieldGuard{}, false)
		}
	}
	for _, group := range owners {
		if len(group) < 2 {
			continue
		}
		// at an enclosing object a direct field proves a stronger result
		// than one possibly masked anyOf. A proven complement has a
		// separate polarity already. Unresolved oneOf proofs must survive.
		guarded := 0
		mayReverse, distinct := false, false
		for _, v := range group {
			if visited[v].kind != direct {
				guarded++
			}
			distinct = distinct || visited[v].source != visited[group[0]].source
			mayReverse = mayReverse || visited[v].kind == mayInvert
		}
		if !distinct || nested && guarded == 1 && !mayReverse {
			continue
		}
		if competing == nil {
			competing = make(map[*useVertex]bool)
		}
		for _, v := range group {
			competing[v] = true
		}
	}
	return competing
}

// walk back to each operation. Once paths meet at a shared reference with
// identical constraints, its ancestors need to be expanded only once.
func (g *contractIndex) trace(root *useVertex, nested bool, match *retargetMatch) []useSite {
	node := root.node
	competing := competingFields(root, nested)
	t := g.takeScratch()
	path, refs, sites := t.path[:0], t.refs[:0], t.sites[:0]
	var visit func(*useVertex, contractRoute)
	visit = func(n *useVertex, r contractRoute) {
		if t.marks[n.id].active {
			return
		}
		t.marks[n.id].active = true
		for _, e := range n.edges {
			if e.guard == deferredGuard {
				g.wide[e.overlap].resolve(g, &e)
			}
			next := r.ascend(e, len(refs) != 0)
			if competing != nil && next.branch == nil && competing[e.parent] {
				next.branch = e.parent
			}
			if e.object == pathItemObject && e.key == v3.ParametersLabel && g.fullyOverridden(e.parent.node, n.node) {
				// retain the path declaration and its location. No operation
				// uses its constraints in this revision.
				next.mask, next.uncertain = fullyMasked, false
			}
			if e.key == v3.RefLabel {
				if match != nil && len(refs) == 1 && g.local[e.name] == n.node && match.unrelated(e.name, path) {
					continue
				}
				if t.seen(e.parent, node, next) {
					continue
				}
				refs = append(refs, e.name)
			}
			path = append(path, e)
			if e.parent == nil {
				site := g.site(t, node, path, len(refs) > 0, next, match != nil)
				// only the new reference chain is part of a retained use.
				if !g.original && len(refs) > 0 {
					site.refs = t.chain(refs, len(sites))
				}
				sites = append(sites, site)
			} else {
				visit(e.parent, next)
			}
			path = path[:len(path)-1]
			if e.key == v3.RefLabel {
				refs = refs[:len(refs)-1]
				if match != nil && n == root && len(root.edges) > 1 {
					// each incoming reference can be a different field that
					// switched targets. Merge equivalent routes only within it.
					t.resetRoutes()
				}
			}
		}
		t.marks[n.id].active = false
	}
	visit(root, contractRoute{scope: node, nested: nested, uncertain: root.unsafeScope})
	if nested {
		// bind the actual property node when the edit is evaluated.
		for i := range sites {
			sites[i].scope = nil
		}
	}
	// a direct route remains effective even if a second path to the
	// same value goes through a union. Preserve unsafe scopes and
	// prefer the strongest positive proof independent of field order.
	slices.SortFunc(sites, func(a, b useSite) int {
		if n := strings.Compare(a.identity, b.identity); n != 0 {
			return n
		}
		if a.negated != b.negated {
			if a.negated {
				return 1
			}
			return -1
		}
		if a.uncertain != b.uncertain {
			if a.uncertain {
				return -1
			}
			return 1
		}
		return int(a.mask) - int(b.mask)
	})
	sites = slices.CompactFunc(sites, func(a, b useSite) bool {
		return a.identity == b.identity && a.scope == b.scope && a.negated == b.negated
	})
	result := slices.Clone(sites)
	t.resetRoutes()
	t.path, t.refs, t.sites = path, refs, sites
	g.scratchMu.Lock()
	g.scratch = append(g.scratch, t)
	g.scratchMu.Unlock()
	return result
}

// use only references resolved by the walk. A cycle or missing target
// cannot prove that an operation overrides the path parameter.
func (g *contractIndex) parameterIdentity(node *yaml.Node) (string, string) {
	for remaining := len(g.targets); node != nil; remaining-- {
		ref := usageField(node, v3.RefLabel)
		if ref == nil {
			in, name := utils.NodeAlias(usageField(node, "in")), utils.NodeAlias(usageField(node, "name"))
			if in != nil && name != nil {
				return in.Value, name.Value
			}
			break
		}
		if remaining == 0 {
			break
		}
		node = g.targets[ref]
	}
	return "", ""
}

// check only changed path parameters. One inheriting operation is enough
// to make the path-level constraint effective.
func (g *contractIndex) fullyOverridden(item, parameter *yaml.Node) bool {
	in, name := g.parameterIdentity(parameter)
	if in == "" || name == "" {
		return false
	}
	overrides := func(op *yaml.Node) bool {
		params := utils.NodeAlias(usageField(op, v3.ParametersLabel))
		if params == nil || params.Kind != yaml.SequenceNode {
			return false
		}
		for _, p := range params.Content {
			if loc, key := g.parameterIdentity(p); loc == in && key == name {
				return true
			}
		}
		return false
	}
	found := false
	for key, value := range usageFields(item) {
		switch {
		case utils.IsHttpVerb(key) || key == v3.QueryLabel:
			if !overrides(value) {
				return false
			}
			found = true
		case key == v3.AdditionalOperationsLabel:
			for _, op := range usageFields(value) {
				if !overrides(op) {
					return false
				}
				found = true
			}
		}
	}
	return found
}

func (g *contractIndex) site(t *traceScratch, node *yaml.Node, path []useEdge, referenced bool, r contractRoute, qualify bool) useSite {
	site := useSite{scope: r.scope, negated: r.negated, uncertain: r.uncertain, mask: r.mask, overlap: r.overlap}
	if r.exactOne {
		site.conditions |= oneOfCover
	}
	// a type edit can make overlapping alternatives disjoint. Retain the
	// same-instance union on both sides so a witness can test that change.
	if !r.negated && r.mask != fullyMasked {
		scope, enclosing := g.memberUnion(path)
		site.union = scope
		if enclosing {
			site.conditions |= enclosingAssertion
		}
	}
	// find the property containing a union even across reference aliases
	// because branch indexes can change when a union is reordered.
	branch, owner := -1, -1
	if r.branch != nil && r.nested && referenced {
		for i, e := range path {
			if e.parent == r.branch {
				branch = i
			}
			if branch >= 0 && i > branch && e.key == v3.RefLabel {
				if i > branch+1 {
					owner = i
				}
				break
			}
		}
	}
	var outer *useVertex
	if referenced && owner < 0 && !qualify && !g.aliases && r.scope == node {
		for i := len(path) - 1; i >= 0; i-- {
			// a YAML merge can share a reference or its ancestors across
			// operations without an alias at the reference itself.
			if v := path[i].parent; v != nil && len(v.edges) > 1 {
				break
			}
			if path[i].key == v3.RefLabel {
				if path[i].object == schemaObject {
					outer = path[i].parent
				}
				break
			}
		}
		if outer != nil {
			if cached := outer.origin.Load(); cached != nil {
				site.useOrigin = cached
				return site
			}
		}
	}
	if t.used < len(t.origins) {
		site.useOrigin = &t.origins[t.used]
		t.used++
	} else {
		site.useOrigin = new(useOrigin)
	}
	site.node, site.graph, site.flow = node, g, FlowInput
	var paramStart, paramEnd int
	var paramName string
	var b, nested strings.Builder
	size := 0
	for i := len(path) - 1; i >= 0 && path[i].key != v3.RefLabel; i-- {
		size += 1 + len(path[i].key)
		if path[i].name != "" {
			size += 1 + len(path[i].name) + strings.Count(path[i].name, "/") + strings.Count(path[i].name, "~")
		}
	}
	b.Grow(size)
	withinRef := site.scope != node
	seenRef := false
	for i := len(path) - 1; i >= 0; i-- {
		e := path[i]
		if withinRef && seenRef {
			if e.parent.node == site.scope {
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
				if site.flow == FlowInput {
					site.flow = FlowOutput
				} else {
					site.flow = FlowInput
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
			if !seenRef && site.node == node {
				site.node = e.parent.node
			}
			seenRef = true
			continue
		}
		if e.object == schemaObject && e.parent.node == site.scope && !seenRef && e.key == v3.AllOfLabel {
			site.node = site.scope
		}
		if seenRef || site.node != node {
			continue
		}
		writePointer(&b, e.key)
		if e.name != "" {
			start := b.Len()
			writePointer(&b, e.name)
			if e.key == v3.ParametersLabel && i > 0 {
				if in, name := g.parameterIdentity(path[i-1].parent.node); in != "" && name != "" {
					paramStart, paramEnd, paramName = start, b.Len(), in+"="+name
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
	// an outer reference can lead to different constraints on two
	// properties. Keep the real source pointer and qualify the identity.
	if owner >= 0 && nested.Len() == 0 && !qualify {
		nested.WriteString(path[owner].name)
		for j := owner - 1; j > branch; j-- {
			e := path[j]
			if isOrderInsensitiveSchemaCompositionLabel(e.key) {
				continue
			}
			writePointer(&nested, e.key)
			if e.name != "" {
				writePointer(&nested, e.name)
			}
		}
		site.identity += nested.String()
	} else if nested.Len() > 0 {
		site.identity += "#" + nested.String()
	} else if qualify {
		// one operation can reach the same declaration through many
		// reference chains. Qualify only the field in its nearest owner.
		for i := 1; i < len(path); i++ {
			if path[i].key != v3.RefLabel {
				continue
			}
			nested.WriteString(path[i].name)
			for j := i - 1; j > 0; j-- {
				writePointer(&nested, path[j].key)
				if path[j].name != "" {
					writePointer(&nested, path[j].name)
				}
			}
			site.identity += nested.String()
			break
		}
	}
	if outer != nil {
		outer.origin.Store(site.useOrigin)
	}
	return site
}

func writePointer(b *strings.Builder, part string) {
	b.WriteByte('/')
	for {
		i := strings.IndexAny(part, "~/")
		if i < 0 {
			b.WriteString(part)
			return
		}
		b.WriteString(part[:i])
		if part[i] == '~' {
			b.WriteString("~0")
		} else {
			b.WriteString("~1")
		}
		part = part[i+1:]
	}
}
