// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// https://pb33f.io

package bundler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi/datamodel"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

// https://github.com/pb33f/libopenapi/issues/733
func TestBundleDocumentComposed_PreservesRootOrderOfReferencedItems(t *testing.T) {
	dir := t.TempDir()
	spec := []byte(`openapi: 3.0.3
info: {title: t, version: '1'}
paths:
  /c:
    get:
      responses:
        '200': {description: ok}
      callbacks:
        onEvent:
          '{$request.body#/c}':
            post:
              responses:
                '200': {description: ok}
          '{$request.body#/b}':
            $ref: './refs.yaml#/items/b'
          '{$request.body#/a}':
            $ref: './refs.yaml#/items/a'
  /b:
    $ref: './refs.yaml#/items/b'
  /a:
    $ref: './refs.yaml#/items/a'
  /d:
    get:
      responses:
        '200': {description: ok}
`)
	refs := []byte(`items:
  a:
    post:
      responses:
        '200': {description: ok}
  b:
    post:
      responses:
        '200': {description: ok}
`)
	specPath := filepath.Join(dir, "openapi.yaml")
	require.NoError(t, os.WriteFile(specPath, spec, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "refs.yaml"), refs, 0o600))

	doc, err := libopenapi.NewDocumentWithConfiguration(spec, &datamodel.DocumentConfiguration{
		SpecFilePath:        specPath,
		BasePath:            dir,
		AllowFileReferences: true,
	})
	require.NoError(t, err)
	model, err := doc.BuildV3Model()
	require.NoError(t, err)

	paths := model.Model.Paths
	callback := paths.PathItems.GetOrZero("/c").Get.Callbacks.GetOrZero("onEvent")

	wantPaths := []string{"/c", "/b", "/a", "/d"}
	wantExpressions := []string{"{$request.body#/c}", "{$request.body#/b}", "{$request.body#/a}"}

	renderedKeys := func(v interface{ MarshalYAML() (interface{}, error) }, inline bool) []string {
		var out interface{}
		var err error
		if inline {
			out, err = v.(interface{ MarshalYAMLInline() (interface{}, error) }).MarshalYAMLInline()
		} else {
			out, err = v.MarshalYAML()
		}
		require.NoError(t, err)
		var keys []string
		content := out.(*yaml.Node).Content
		for i := 0; i < len(content); i += 2 {
			keys = append(keys, content[i].Value)
		}
		return keys
	}

	for _, inline := range []bool{false, true} {
		assert.Equal(t, wantPaths, renderedKeys(paths, inline), "paths, inline=%t", inline)
		assert.Equal(t, wantExpressions, renderedKeys(callback, inline), "callback, inline=%t", inline)
	}

	bundled, err := BundleDocumentComposed(&model.Model, nil)
	require.NoError(t, err)

	var root yaml.Node
	require.NoError(t, yaml.Unmarshal(bundled, &root))
	var got []string
	top := root.Content[0].Content
	for i := 0; i < len(top); i += 2 {
		if top[i].Value == "paths" {
			for j := 0; j < len(top[i+1].Content); j += 2 {
				got = append(got, top[i+1].Content[j].Value)
			}
		}
	}
	assert.Equal(t, wantPaths, got)
}

func TestRenderPathMappingOrder(t *testing.T) {
	const header = "openapi: 3.0.3\ninfo: {title: t, version: '1'}\n"
	const ref = "{ $ref: '#/components/pathItems/target' }"
	const components = "\ncomponents:\n  pathItems:\n    target: {}\n"

	flowPaths := []string{"x-note: first"}
	flowKeys := []string{"x-note"}
	for i := 0; i < 16; i++ {
		path := fmt.Sprintf("/p%02d", i)
		flowPaths = append(flowPaths, path+": "+ref)
		flowKeys = append(flowKeys, path)
	}

	for _, tc := range []struct {
		name, spec            string
		want                  []string
		callback, appendItems bool
	}{
		{"flow paths", "paths: {" + strings.Join(flowPaths, ", ") + "}" + components, flowKeys, false, false},
		{"merged callback", `x-inherited: &inherited
  '{$request.body#/inherited}': {}
paths:
  /parent:
    post:
      callbacks:
        event:
          '{$request.body#/explicit}': {}
          <<: *inherited
`, []string{"{$request.body#/explicit}", "{$request.body#/inherited}", "/z", "/a"}, true, true},
		{"late path", strings.Repeat("\n", 10000) + "paths:\n  /late: " + ref + components, []string{"/late", "/z", "/a"}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := libopenapi.NewDocument([]byte(header + tc.spec))
			require.NoError(t, err)
			model, err := doc.BuildV3Model()
			require.NoError(t, err)

			paths := model.Model.Paths
			var mapping interface {
				MarshalYAML() (interface{}, error)
				MarshalYAMLInline() (interface{}, error)
			} = paths
			items := paths.PathItems
			if tc.callback {
				callback := items.GetOrZero("/parent").Post.Callbacks.GetOrZero("event")
				mapping = callback
				items = callback.Expression
			}
			if tc.appendItems {
				items.Set("/z", &v3.PathItem{})
				items.Set("/a", &v3.PathItem{})
			}

			for _, render := range []struct {
				name    string
				marshal func() (interface{}, error)
			}{{"normal", mapping.MarshalYAML}, {"inline", mapping.MarshalYAMLInline}} {
				t.Run(render.name, func(t *testing.T) {
					node, err := render.marshal()
					require.NoError(t, err)
					content := node.(*yaml.Node).Content
					var keys []string
					for i := 0; i < len(content); i += 2 {
						keys = append(keys, content[i].Value)
					}
					assert.Equal(t, tc.want, keys)
				})
			}
		})
	}
}
