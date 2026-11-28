// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package overlay

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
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
}

func TestMergeNode_UnsupportedKind(t *testing.T) {
	alias := &yaml.Node{Kind: yaml.AliasNode}
	assert.ErrorIs(t, mergeNode(alias, alias), ErrIncompatibleUpdate)
}
