// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package overlay

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/go-yaml/plugin/loaderlimits"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

const aliasOverlayHead = `overlay: 1.0.0
info:
  title: Alias overlay
  version: 1.0.0
`

// sharedContentSpec has one media type map that two operations use: /admin/a
// defines the anchor and /b is an alias to it.
const sharedContentSpec = `openapi: 3.1.0
info:
  title: Aliases
  version: 1.0.0
paths:
  /admin/a:
    get:
      responses:
        '200':
          description: ok
          content: &shared
            application/json:
              schema:
                type: string
  /b:
    get:
      responses:
        '200':
          description: ok
          content: *shared
`

// applyToYAML applies the actions and checks that the result is a document
// that parses again and has no anchor or alias left in it.
func applyToYAML(t *testing.T, spec, actions string) string {
	t.Helper()
	result, err := Apply([]byte(spec), parseOverlay(t, aliasOverlayHead+actions))
	require.NoError(t, err)

	var parsed yaml.Node
	require.NoError(t, yaml.Unmarshal(result.Bytes, &parsed), "the result must parse:\n%s", result.Bytes)
	assertPlainTree(t, &parsed)
	return string(result.Bytes)
}

func assertPlainTree(t *testing.T, node *yaml.Node) {
	t.Helper()
	assert.NotEqual(t, yaml.AliasNode, node.Kind, "alias left in the result")
	assert.Empty(t, node.Anchor, "anchor left in the result")
	assert.NotEqual(t, "!!merge", node.Tag, "merge key left in the result")
	for _, child := range node.Content {
		assertPlainTree(t, child)
	}
}

func TestApply_RemoveAnchorOwner_KeepsAliasedValue(t *testing.T) {
	out := applyToYAML(t, sharedContentSpec, `actions:
  - target: $.paths['/admin/a']
    remove: true
`)

	assert.Equal(t, `openapi: 3.1.0
info:
    title: Aliases
    version: 1.0.0
paths:
    /b:
        get:
            responses:
                '200':
                    description: ok
                    content:
                        application/json:
                            schema:
                                type: string
`, out)
}

func TestApply_RemoveAnchorOwner_KeepsEveryAliasedValue(t *testing.T) {
	spec := sharedContentSpec + `  /c:
    get:
      responses:
        '200':
          description: ok
          content: *shared
`
	out := applyToYAML(t, spec, `actions:
  - target: $.paths['/admin/a']
    remove: true
`)

	assert.NotContains(t, out, "/admin/a")
	assert.Equal(t, 2, strings.Count(out, "application/json"))
}

func TestApply_RemoveThroughAlias_LeavesAnchorOwner(t *testing.T) {
	out := applyToYAML(t, sharedContentSpec, `actions:
  - target: $.paths['/b'].get.responses['200'].content['application/json']
    remove: true
`)

	assert.Equal(t, `openapi: 3.1.0
info:
    title: Aliases
    version: 1.0.0
paths:
    /admin/a:
        get:
            responses:
                '200':
                    description: ok
                    content:
                        application/json:
                            schema:
                                type: string
    /b:
        get:
            responses:
                '200':
                    description: ok
                    content: {}
`, out)
}

func TestApply_UpdateThroughAlias_LeavesAnchorOwner(t *testing.T) {
	out := applyToYAML(t, sharedContentSpec, `actions:
  - target: $.paths['/b'].get.responses['200'].content['application/json'].schema
    update:
      format: uuid
`)

	assert.Equal(t, 1, strings.Count(out, "format: uuid"))
	assert.Less(t, strings.Index(out, "/b:"), strings.Index(out, "format: uuid"))
}

func TestApply_UpdateAnchorOwner_LeavesAliasedValue(t *testing.T) {
	out := applyToYAML(t, sharedContentSpec, `actions:
  - target: $.paths['/admin/a'].get.responses['200'].content['application/json'].schema
    update:
      format: email
`)

	assert.Equal(t, 1, strings.Count(out, "format: email"))
	assert.Greater(t, strings.Index(out, "/b:"), strings.Index(out, "format: email"))
}

func TestApply_CopyAnchorOwner(t *testing.T) {
	spec := sharedContentSpec + `  /c:
    get:
      responses: {}
`
	out := applyToYAML(t, spec, `actions:
  - target: $.paths['/c'].get.responses
    copy: $.paths['/admin/a'].get.responses
`)

	assert.Equal(t, 3, strings.Count(out, "application/json"))
}

func TestApply_MergeKey_RemoveAnchorOwner(t *testing.T) {
	spec := `openapi: 3.1.0
info:
  title: Merge keys
  version: 1.0.0
paths:
  /admin/a:
    get: &op
      summary: shared summary
      operationId: a
      responses:
        '200':
          description: ok
  /b:
    get:
      <<: *op
      operationId: b
`
	out := applyToYAML(t, spec, `actions:
  - target: $.paths['/admin/a']
    remove: true
`)

	assert.Equal(t, `openapi: 3.1.0
info:
    title: Merge keys
    version: 1.0.0
paths:
    /b:
        get:
            operationId: b
            summary: shared summary
            responses:
                '200':
                    description: ok
`, out)
}

func TestApply_MergeKey_TargetMergedProperty(t *testing.T) {
	spec := `openapi: 3.1.0
info:
  title: Merge keys
  version: 1.0.0
paths:
  /a:
    get: &op
      summary: shared summary
      responses:
        '200':
          description: ok
  /b:
    get:
      <<: *op
      operationId: b
`
	out := applyToYAML(t, spec, `actions:
  - target: $.paths['/b'].get.summary
    update: summary of b
`)

	assert.Equal(t, 1, strings.Count(out, "summary: shared summary"))
	assert.Equal(t, 1, strings.Count(out, "summary: summary of b"))
}

func TestApply_UpdateValueWithAlias(t *testing.T) {
	spec := `openapi: 3.1.0
info:
  title: Aliases
  version: 1.0.0
paths:
  /a:
    get:
      responses: {}
  /b:
    get:
      responses: {}
`
	out := applyToYAML(t, spec, `actions:
  - target: $.paths['/a'].get.responses
    update:
      '200': &ok
        description: ok
  - target: $.paths['/b'].get.responses
    update:
      '200': *ok
`)

	assert.Equal(t, 2, strings.Count(out, "description: ok"))
}

func TestApply_UpdateValueWithAlias_OverlayUnchanged(t *testing.T) {
	overlay := parseOverlay(t, aliasOverlayHead+`actions:
  - target: $.info
    update:
      contact: &who
        name: Docs
  - target: $.info
    update:
      x-owner: *who
`)
	before, err := yaml.Marshal(overlay.Actions[1].Update)
	require.NoError(t, err)

	_, err = Apply([]byte(sharedContentSpec), overlay)
	require.NoError(t, err)

	after, err := yaml.Marshal(overlay.Actions[1].Update)
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after))
}

func TestExpandAliases_Cycle(t *testing.T) {
	list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Anchor: "loop"}
	list.Content = []*yaml.Node{{Kind: yaml.AliasNode, Value: "loop", Alias: list}}
	root := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{list}}

	assert.ErrorIs(t, expandAliases(root), ErrInvalidAlias)
}

func TestExpandAliases_AliasWithoutTarget(t *testing.T) {
	root := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{
		{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{{Kind: yaml.AliasNode, Value: "gone"}}},
	}}

	assert.ErrorIs(t, expandAliases(root), ErrInvalidAlias)
}

func TestApply_ExcessiveAliases(t *testing.T) {
	// Each level holds ten aliases to the level before it: ten levels expand
	// to ten billion values.
	var spec strings.Builder
	spec.WriteString("openapi: 3.1.0\ninfo:\n  title: Aliases\n  version: 1.0.0\npaths: {}\nx-l0: &l0 [a, a, a, a, a, a, a, a, a, a]\n")
	for level := 1; level <= 9; level++ {
		aliases := strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*l%d, ", level-1), 10), ", ")
		fmt.Fprintf(&spec, "x-l%d: &l%d [%s]\n", level, level, aliases)
	}

	_, err := Apply([]byte(spec.String()), parseOverlay(t, aliasOverlayHead+`actions:
  - target: $.info
    update:
      title: Changed
`))

	assert.ErrorIs(t, err, ErrExcessiveAliases)
}

func TestExpandAliases_NoAliases_KeepsNodes(t *testing.T) {
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("a:\n  b: [1, 2]\n"), &root))
	before := root.Content[0].Content[1]

	require.NoError(t, expandAliases(&root))

	assert.Same(t, before, root.Content[0].Content[1])
}

func TestPlainUpdate_NilChild(t *testing.T) {
	// A tree built in code can hold a nil child. It is left as it is.
	update := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{
		nil,
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "a", Anchor: "named"},
	}}

	plain, err := plainUpdate(update)
	require.NoError(t, err)

	require.Len(t, plain.Content, 2)
	assert.Nil(t, plain.Content[0])
	assert.Empty(t, plain.Content[1].Anchor)
	assert.Equal(t, "named", update.Content[1].Anchor, "the overlay's own value must not change")

	// An alias cannot copy a node that holds a nil child at any depth.
	named := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Anchor: "list", Content: []*yaml.Node{
		{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{nil}},
	}}
	_, err = plainUpdate(&yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{
		named,
		{Kind: yaml.AliasNode, Value: "list", Alias: named},
	}})
	assert.ErrorIs(t, err, ErrInvalidAlias)
}

func TestExpandAliases_LimitCheckedBeforeCopy(t *testing.T) {
	saved := aliasLimits
	aliasLimits = *loaderlimits.New(loaderlimits.AliasValue(100))
	t.Cleanup(func() { aliasLimits = saved })

	named := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Anchor: "big"}
	for range 10_000 {
		named.Content = append(named.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "a"})
	}
	root := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{
		named,
		{Kind: yaml.AliasNode, Value: "big", Alias: named},
	}}

	var err error
	allocs := testing.AllocsPerRun(5, func() { err = expandAliases(root) })

	assert.ErrorIs(t, err, ErrExcessiveAliases)
	assert.Less(t, allocs, 100.0, "the copy must not be made when it is over the limit")
}

func TestApply_ExcessiveAliasText(t *testing.T) {
	// 65 aliases are in the alias count limit, but their copies add 65 MiB of text.
	var spec strings.Builder
	fmt.Fprintf(&spec, "openapi: 3.1.0\ninfo:\n  title: Aliases\n  version: 1.0.0\npaths: {}\nx-text: &text %s\nx-copies:\n",
		strings.Repeat("a", 1<<20))
	for range 65 {
		spec.WriteString("  - *text\n")
	}

	_, err := Apply([]byte(spec.String()), parseOverlay(t, aliasOverlayHead+`actions:
  - target: $.info
    update:
      title: Changed
`))

	assert.ErrorIs(t, err, ErrExcessiveAliases)
}

func TestApply_FlatAliasList(t *testing.T) {
	spec := "openapi: 3.1.0\ninfo:\n  title: Aliases\n  version: 1.0.0\npaths: {}\nx-name: &n v\nx-list: [" +
		strings.TrimSuffix(strings.Repeat("*n, ", 2048), ", ") + "]\n"
	var decoded any
	require.NoError(t, yaml.Unmarshal([]byte(spec), &decoded), "go-yaml accepts the list")

	out := applyToYAML(t, spec, `actions:
  - target: $.info
    update:
      title: Changed
`)

	var result struct {
		List []string `yaml:"x-list"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(out), &result))
	assert.Len(t, result.List, 2048)
}

func TestApply_AliasKeyIsLiteralMergeText(t *testing.T) {
	// The alias key names a plain "<<" value. go-yaml reads an alias key as a
	// literal key, not as a merge key.
	spec := `openapi: 3.1.0
info:
  title: Keys
  version: 1.0.0
paths: {}
x-key: &key <<
x-map:
  *key : literal
  <<: {merged: true}
`
	var want map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(spec), &want))
	require.Equal(t, map[string]any{"<<": "literal", "merged": true}, want["x-map"])

	result, err := Apply([]byte(spec), parseOverlay(t, aliasOverlayHead+`actions:
  - target: $.info
    update:
      title: Changed
`))
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, yaml.Unmarshal(result.Bytes, &got), "the result must parse:\n%s", result.Bytes)
	assert.Equal(t, want["x-map"], got["x-map"])
}

func TestApply_EmptyMerge_HasNoProperties(t *testing.T) {
	spec := "openapi: 3.1.0\ninfo:\n  title: Merge keys\n  version: 1.0.0\npaths: {}\nx-empty:\n  <<: {}\n"

	// {<<: {}} is the empty mapping, so the wildcard matches no property.
	out := applyToYAML(t, spec, `actions:
  - target: $['x-empty'].*
    update:
      a: b
`)

	assert.Contains(t, out, "x-empty: {}\n")
	assert.NotContains(t, out, "a: b")
}

func TestApply_MergeValueNotMapping(t *testing.T) {
	values := map[string]string{
		"scalar":             "name",
		"null":               "~",
		"list with a scalar": "[{a: b}, name]",
		"alias to a scalar":  "*name",
	}
	for name, value := range values {
		t.Run(name, func(t *testing.T) {
			spec := "openapi: 3.1.0\ninfo:\n  title: Merge keys\n  version: 1.0.0\npaths: {}\nx-name: &name name\n" +
				"x-map: {<<: " + value + ", enabled: true}\n"
			var decoded any
			require.Error(t, yaml.Unmarshal([]byte(spec), &decoded), "go-yaml rejects the merge value")

			_, err := Apply([]byte(spec), parseOverlay(t, aliasOverlayHead+`actions:
  - target: $.info
    update:
      title: Changed
`))

			assert.ErrorIs(t, err, ErrInvalidMergeKey)
		})
	}
}

func TestApply_MergeKeyList(t *testing.T) {
	// The earlier merge source wins, and the mapping's own keys win over both.
	spec := `openapi: 3.1.0
info:
  title: Merge keys
  version: 1.0.0
paths: {}
x-a: &a {name: a, kind: first}
x-b: &b {name: b, extra: true, own: no}
x-map:
  <<: [*a, *b]
  own: yes
`
	var want map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(spec), &want))

	out := applyToYAML(t, spec, `actions:
  - target: $.info
    update:
      title: Changed
`)

	var got map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(out), &got))
	assert.Equal(t, want["x-map"], got["x-map"])
	assert.Equal(t, map[string]any{"name": "a", "kind": "first", "extra": true, "own": "yes"}, got["x-map"])
}

func TestPlainUpdate_MergeKeyWithoutValue(t *testing.T) {
	// A tree built in code can hold a merge key with a nil value.
	update := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!merge", Value: "<<"},
		nil,
	}}

	_, err := plainUpdate(update)

	assert.ErrorIs(t, err, ErrInvalidMergeKey)
}

func TestApply_AliasKeepsItsComments(t *testing.T) {
	// go-yaml keeps the comments at the start of a block mapping or sequence
	// on its first entry, and the comments of a flow mapping or a scalar on
	// the node itself.
	spec := `openapi: 3.1.0
info:
  title: Comments
  version: 1.0.0
paths: {}
servers:
  # production deployment
  - &prod
    url: https://example.com
  # staging deployment
  - *prod
x-block: &block # block anchor
  name: a
x-block-copy: *block # block alias
x-list: &list # list anchor
  - a
x-list-copy: *list # list alias
x-flow: &flow {name: b} # flow anchor
x-flow-copy: *flow # flow alias
x-scalar: &scalar c # scalar anchor
x-scalar-copy: *scalar # scalar alias
`
	out := applyToYAML(t, spec, `actions:
  - target: $.info
    update:
      title: Changed
`)

	assert.Equal(t, `openapi: 3.1.0
info:
    title: Changed
    version: 1.0.0
paths: {}
servers:
    - # production deployment
      url: https://example.com
    # staging deployment
    - url: https://example.com
x-block:
    name: a # block anchor
x-block-copy:
    name: a # block alias
x-list:
    - a # list anchor
x-list-copy:
    - a # list alias
x-flow: {name: b} # flow anchor
x-flow-copy: {name: b} # flow alias
x-scalar: c # scalar anchor
x-scalar-copy: c # scalar alias
`, out)
}

func TestMergeNode_UnsupportedKind(t *testing.T) {
	alias := &yaml.Node{Kind: yaml.AliasNode}
	assert.ErrorIs(t, mergeNode(alias, alias), ErrIncompatibleUpdate)
}
