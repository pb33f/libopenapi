// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/testify/require"
)

func TestTraceSeparatesLocalConstraintsAndPolarity(t *testing.T) {
	start, other := &yaml.Node{}, &yaml.Node{}
	v := &useVertex{}
	scratch := traceScratch{marks: make([]traceMark, 1)}
	for _, r := range []contractRoute{
		{scope: start, nested: true},
		{scope: start, nested: true, uncertain: true},
		{scope: start, nested: true, negated: true},
		{scope: other, nested: true},
		{scope: start},
	} {
		require.False(t, scratch.seen(v, start, r))
		require.True(t, scratch.seen(v, start, r))
	}
	require.Equal(t, []int{0}, scratch.touched)
	scratch.marks[0].active = true
	scratch.resetRoutes()
	require.True(t, scratch.marks[0].active)
	require.False(t, scratch.seen(v, start, contractRoute{scope: start, nested: true}))
	require.False(t, scratch.seen(v, start, contractRoute{scope: other, nested: true}))
}

func TestDirectReferencesKeepDistinctRouteMarks(t *testing.T) {
	start := &yaml.Node{}
	v := &useVertex{}
	scratch := traceScratch{marks: make([]traceMark, 1)}
	for range 2 {
		for _, r := range []contractRoute{
			{scope: start},
			{scope: start, nested: true},
			{scope: start, nested: true, mask: possibleMask},
			{scope: start, nested: true, uncertain: true},
		} {
			require.False(t, scratch.seen(v, start, r))
			require.True(t, scratch.seen(v, start, r))
		}
		require.Equal(t, []int{0}, scratch.touched)
		require.Empty(t, scratch.reached)
		for _, r := range []contractRoute{
			{scope: start, uncertain: true},
			{scope: start, overlap: 1},
			{scope: start, branch: v},
			{scope: start, mask: possibleMask},
			{scope: start, exactOne: true},
		} {
			require.False(t, scratch.seen(v, start, r))
			require.True(t, scratch.seen(v, start, r))
		}
		require.Len(t, scratch.reached, 5)
		scratch.resetRoutes()
	}
}

func TestDirectFieldsOnlyNeedOwnerGroupsWithAnInterveningGuard(t *testing.T) {
	owner := &useVertex{}
	property := useEdge{object: schemaObject, key: v3.PropertiesLabel, parent: owner}
	root := &useVertex{}
	for range 256 {
		field := &useVertex{edges: []useEdge{property}}
		root.edges = append(root.edges, useEdge{object: schemaObject, key: v3.RefLabel, parent: field})
	}
	require.Zero(t, testing.AllocsPerRun(10, func() {
		if competingFields(root, false) != nil {
			t.Fatal("direct fields cannot mask each other")
		}
	}))

	// A single guarded sibling at the end must still retain every direct proof.
	last := root.edges[len(root.edges)-1].parent
	union := &useVertex{edges: []useEdge{property}}
	last.edges[0] = useEdge{object: schemaObject, key: v3.AnyOfLabel, parent: union, guard: possibleMask}
	fields := competingFields(root, false)
	require.Len(t, fields, len(root.edges))
	require.True(t, fields[root.edges[0].parent])
	require.True(t, fields[union])
	require.Nil(t, competingFields(root, true))
	last.edges[0].key = v3.OneOfLabel
	require.Len(t, competingFields(root, true), len(root.edges))
}

func TestReferencedPropertiesRetainAllUses(t *testing.T) {
	doc := func(bound int) string {
		var b strings.Builder
		b.WriteString("openapi: 3.1.0\ninfo: {title: Inventory, version: '1'}\npaths:\n")
		for i := 0; i < 16; i++ {
			fmt.Fprintf(&b, `  /stocks/%02d:
    post:
      requestBody:
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Stock'}
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Stock'}
`, i)
		}
		fmt.Fprintf(&b, `components:
  schemas:
    Stock:
      type: object
      properties:
        count: {type: integer, maximum: %d}
        location: {$ref: '#/components/schemas/Location'}
    Location:
      type: object
      properties:
        code: {type: string, maxLength: %d}
`, bound, bound)
		return b.String()
	}
	left, right := buildUsageDocument(t, doc(10)), buildUsageDocument(t, doc(8))
	changes := CompareDocuments(left, right).GetAllChanges()
	require.Len(t, changes, 2)
	for _, ch := range changes {
		uses := ch.GetUses()
		require.Len(t, uses, 32)
		want := []string{"#/components/schemas/Stock"}
		if ch.Property == "maxLength" {
			want = append(want, "#/components/schemas/Location")
		}
		for i, u := range uses {
			require.Contains(t, u.At, fmt.Sprintf("/paths/~1stocks~1%02d/post/", i/2))
			require.Equal(t, want, u.References)
			require.Equal(t, len(u.References), cap(u.References))
			require.Equal(t, narrower, u.Effect)
			require.Equal(t, i%2 == 0, u.Breaking)
			require.Equal(t, *u.Context.OriginalLine, *u.Context.NewLine)
			if i > 0 {
				require.Greater(t, *u.Context.NewLine, *uses[i-1].Context.NewLine)
			}
		}
	}
	// Reuse the inputs and mutate the new report. Previous results must
	// still own their locations and complete reference chains.
	again := CompareDocuments(left, right).GetAllChanges()
	for _, ch := range again {
		for _, u := range ch.GetUses() {
			u.References[0] = "modified"
			*u.Context.NewLine = -1
		}
	}
	for _, ch := range changes {
		for _, u := range ch.GetUses() {
			require.Equal(t, "#/components/schemas/Stock", u.References[0])
			require.Positive(t, *u.Context.NewLine)
		}
	}
}

func TestTraceReusedStorageGrowsWithDocument(t *testing.T) {
	// A pooled small graph can be followed by a document that spans
	// multiple vertex blocks. Simulate reuse without relying on GC timing.
	g := indexContract(nil)
	g.scratch = append(g.scratch, g.takeScratch())
	var target *yaml.Node
	for i := 0; i < vertexBlock+2; i++ {
		target = &yaml.Node{Kind: yaml.MappingNode, Line: i + 1}
		g.link(target, useEdge{key: "paths", name: fmt.Sprintf("/item%d", i)})
	}
	sites := g.sites(target)
	require.Len(t, sites, 1)
	require.Same(t, target, sites[0].node)
}

func TestSmallComparisonReleasesSourcesOnly(t *testing.T) {
	doc := func(name string, limit int) *v3.Document {
		return buildUsageDocument(t, strings.Replace(usageSpec(usageShared,
			fmt.Sprintf("    Widget: {type: string, maxLength: %d}", limit)), "/widgets", name, 1))
	}
	a, b := doc("/a~b/c", 10), doc("/a~b/c", 5)
	previous := CompareDocuments(a, b).GetAllChanges()[0].GetUses()
	require.Len(t, previous, 2)
	for i := 0; i < 3; i++ {
		next := CompareDocuments(doc("/next", 3), doc("/next", 4)).GetAllChanges()[0].GetUses()
		require.Len(t, next, 2)
		require.True(t, next[1].Breaking)
		next[0].References[0] = "changed"
		*next[0].Context.NewLine = 0
	}
	require.Equal(t, "/paths/~1a~0b~1c/post/requestBody/content/application~1json/schema", previous[0].At)
	require.Equal(t, []string{"#/components/schemas/Widget"}, previous[0].References)
	require.Positive(t, *previous[0].Context.NewLine)
	require.True(t, previous[0].Breaking)
	require.False(t, previous[1].Breaking)
}

func TestContractIndexForNextComparison(t *testing.T) {
	g := indexContract(nil)
	field, sibling := &yaml.Node{}, &yaml.Node{}
	g.nullable, g.unsupported, g.aliases, g.original = true, true, true, true
	g.schemaUsage = g.visited[schemaObject]
	g.schemaUsage[field] = requestSchema
	g.siteCache.Store(field, func() []useSite { return []useSite{{scope: field}} })
	g.overlaps = append(g.overlaps, unionOverlap{field, sibling})
	previous := g.overlaps
	require.True(t, g.reset())
	require.Empty(t, g.overlaps)
	require.Zero(t, previous[0])
	require.Nil(t, g.schemaUsage)
	require.Empty(t, g.visited[schemaObject])
	_, cached := g.siteCache.Load(field)
	require.False(t, cached)
	require.False(t, g.nullable || g.unsupported || g.aliases || g.original)

	g.overlaps = make([]unionOverlap, vertexBlock+1)
	require.False(t, g.reset())
	g.overlaps = nil
	g.scratch = append(g.scratch, &traceScratch{sites: make([]useSite, 129)})
	require.False(t, g.reset())
}

func TestInlineResourceProperty(t *testing.T) {
	const booking = `    Widget:
      $id: 'https://rail.example.org/booking'
      $schema: 'https://json-schema.org/draft/2020-12/schema'
      type: object
      required: [seat]
      properties:
        seat: {type: string}
        station: {$ref: '#/$defs/Station'}
      $defs:
        Station: {type: object, properties: {name: {type: string}}}`
	before := usageSpec(usageShared, booking)
	after := strings.Replace(before, "seat: {type: string}", "seat: {type: integer}", 1)
	changes := compareUsageDocuments(t, before, after)
	require.Equal(t, 1, changes.TotalChanges())
	uses := changes.GetAllChanges()[0].GetUses()
	require.Len(t, uses, 2)
	for _, use := range uses {
		require.Equal(t, replaced, use.Effect)
		require.True(t, use.Breaking)
		require.Equal(t, []string{"#/components/schemas/Widget"}, use.References)
	}
}

func TestReferenceUnderNestedResourceStaysConservative(t *testing.T) {
	parent := &useVertex{nestedResource: true, node: &yaml.Node{Kind: yaml.MappingNode}}
	property := useEdge{key: v3.PropertiesLabel, object: schemaObject, parent: parent}
	ref := useEdge{key: v3.RefLabel, object: schemaObject, parent: parent}
	require.False(t, contractRoute{}.ascend(property, false).uncertain)
	require.True(t, contractRoute{}.ascend(property, true).uncertain)
	require.True(t, contractRoute{}.ascend(ref, false).uncertain)
	parent.unsafeScope = true
	require.True(t, contractRoute{}.ascend(property, false).uncertain)
}

func TestRetargetSkipsOnlyProvenUnrelatedReferences(t *testing.T) {
	var owner yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("properties: {value: {items: {anyOf: [{$ref: '#/components/schemas/A'}]}}}"), &owner))
	n := owner.Content[0]
	value := usageField(usageField(n, "properties"), "value")
	ref := usageField(usageField(usageField(value, "items"), "anyOf").Content[0], "$ref")
	target := &yaml.Node{}
	other := &contractIndex{local: map[string]*yaml.Node{"owner": n}, targets: map[*yaml.Node]*yaml.Node{ref: target}}
	m := retargetMatch{other: other, target: &yaml.Node{}}
	edges := []useEdge{{key: "$ref"}, {key: "anyOf", name: "0"}, {key: "items"}, {key: "properties", name: "value"}}
	require.True(t, m.unrelated("owner", edges))
	require.False(t, m.unrelated("owner", edges[:1]))
	require.False(t, m.unrelated("external", edges))
	m.target = target
	require.False(t, m.unrelated("owner", edges))
	m.target = &yaml.Node{}
	for _, idx := range []string{"bad", "-1", "1"} {
		edges[1].name = idx
		require.False(t, m.unrelated("owner", edges))
	}
	edges[1].name = "0"
	edges[3].name = "missing"
	require.False(t, m.unrelated("owner", edges))
}

func TestReferenceParameterUseInJSON(t *testing.T) {
	const param = `      parameters:
        - {$ref: '#/components/parameters/Limit'}
      responses:
        '204': {description: OK}`
	before := usageSpec(param, `    Widget: {type: integer, maximum: 20}
  parameters:
    Limit:
      name: max
      in: query
      schema: {$ref: '#/components/schemas/Widget'}`)
	result := compareUsageDocuments(t, before, strings.Replace(before, "maximum: 20", "maximum: 15", 1))
	require.Equal(t, 1, result.TotalBreakingChanges())
	ch := result.GetAllChanges()[0]
	require.Len(t, ch.GetUses(), 1)
	require.Contains(t, ch.GetUses()[0].Identity, "query=max")
	raw, err := json.Marshal(ch)
	require.NoError(t, err)
	var decoded struct{ Uses []ChangeUse }
	require.NoError(t, json.Unmarshal(raw, &decoded))
	require.Equal(t, ch.GetUses(), decoded.Uses)
	require.Nil(t, (*Change)(nil).GetUses())
	require.Nil(t, (&Change{}).GetUses())
}

func TestClassificationRetainsDefaultForUnmatchedUses(t *testing.T) {
	input := useSite{useOrigin: &useOrigin{identity: "/schema", flow: "input"}}
	output := useSite{useOrigin: &useOrigin{identity: "/schema", flow: "output"}}
	d := documentComparison{}
	ch := &Change{Breaking: true}
	for _, sites := range [][]useSite{nil, {output}} {
		d.classify(ch, CompSchema, []useSite{input}, sites, nil, nil)
		require.Nil(t, ch.GetUses())
		require.True(t, ch.Breaking)
	}
}

func TestNestedAmbiguityDiscardsSingleBranchProof(t *testing.T) {
	route := contractRoute{}
	for _, i := range []uint32{1, 2} {
		route = route.ascend(useEdge{object: schemaObject, parent: &useVertex{}, key: v3.AnyOfLabel, guard: possibleMask, overlap: i}, false)
	}
	require.Equal(t, possibleMask, route.mask)
	require.Zero(t, route.overlap)
}

func TestNestedRoutesRetainUncertaintyInEitherOrder(t *testing.T) {
	for _, unsafeFirst := range []bool{true, false} {
		// Both paths describe the same use. One passes through a scope
		// that prevents a safe conclusion about the nested property.
		leaf := &useVertex{node: contractNode(t, "{type: string}")}
		for i, unsafe := range []bool{unsafeFirst, !unsafeFirst} {
			parent := &useVertex{id: i + 1, node: contractNode(t, "{type: object}"),
				unsafeScope: unsafe, edges: []useEdge{{key: v3.SchemaLabel}}}
			leaf.edges = append(leaf.edges, useEdge{object: schemaObject, parent: parent, key: v3.AllOfLabel})
		}
		sites := new(contractIndex).trace(leaf, true, nil)
		require.Len(t, sites, 1)
		require.True(t, sites[0].uncertain)
	}
}

func TestPathParameterWithoutResolvedIdentity(t *testing.T) {
	item := contractNode(t, "{post: {parameters: [{in: query, name: account}]}}")
	cycle := contractNode(t, "{$ref: '#/components/parameters/Loop'}")
	g := contractIndex{targets: map[*yaml.Node]*yaml.Node{cycle.Content[1]: cycle}}
	for _, p := range []*yaml.Node{cycle, contractNode(t, "{$ref: '#/components/parameters/Missing'}"), contractNode(t, "{name: account}")} {
		require.False(t, g.fullyOverridden(item, p))
	}
}

func TestSharedUseLocationFollowsOriginalPosition(t *testing.T) {
	d := documentComparison{}
	newSite := useSite{useOrigin: &useOrigin{node: &yaml.Node{Line: 5, Column: 2}, flow: FlowInput}}
	observe := func(line int) *ChangeContext {
		old := useSite{useOrigin: &useOrigin{node: &yaml.Node{Line: line, Column: 1}, flow: FlowInput}}
		change := new(Change)
		d.classify(change, CompSchema, []useSite{old}, []useSite{newSite}, nil, func(a, b useSite) string { return narrower })
		return change.GetUses()[0].Context
	}
	first := observe(3)
	require.Same(t, first, observe(3))
	other := observe(4)
	require.NotSame(t, first, other)
	require.Equal(t, 3, *first.OriginalLine)
	require.Equal(t, 4, *other.OriginalLine)
	require.Equal(t, 5, *other.NewLine)
}

func TestChangeJSONPreservesDistinctAddressFields(t *testing.T) {
	zero := 0
	for _, tc := range []struct {
		change   Change
		expected string
	}{
		{Change{Property: "prefixItems", TupleIndex: &zero}, `{"property":"prefixItems","tupleIndex":0}`},
		{Change{Property: "parameters", ParameterIn: "header"}, `{"property":"parameters","parameterIn":"header"}`},
		{Change{Property: "properties"}, `{"property":"properties"}`},
	} {
		data, err := json.Marshal(&tc.change)
		require.NoError(t, err)
		var row map[string]any
		require.NoError(t, json.Unmarshal(data, &row))
		for _, key := range []string{"change", "changeText", "breaking"} {
			delete(row, key)
		}
		identity, err := json.Marshal(row)
		require.NoError(t, err)
		require.JSONEq(t, tc.expected, string(identity))
	}
}

func TestLiteralTypePreservesOverflowAndCustomTags(t *testing.T) {
	require.Equal(t, integerType, literalType(contractNode(t, "1e400")))
	require.Equal(t, stringType, literalType(contractNode(t, `"1e400"`)))
	require.Equal(t, stringType, literalType(contractNode(t, "!status ready")))
}

func TestNestedUnionIdentityIgnoresReorderedCompositions(t *testing.T) {
	branch := &useVertex{node: contractNode(t, "{anyOf: [{type: integer}, {type: string}]}")}
	owner := &useVertex{node: contractNode(t, "{type: object}")}
	route := contractRoute{scope: branch.node, branch: branch, nested: true}
	site := func(index, field string) string {
		path := []useEdge{
			{parent: branch, key: "anyOf", name: "0"},
			{parent: owner, key: "properties", name: field},
			{parent: owner, key: "allOf", name: index},
			{parent: owner, key: "$ref", name: "#/components/schemas/Order"},
			{parent: owner, key: "schema"},
		}
		return new(contractIndex).site(new(traceScratch), branch.node, path, true, route, false).identity
	}
	require.Equal(t, site("0", "cost"), site("1", "cost"))
	require.NotEqual(t, site("0", "cost"), site("1", "total"))
}
