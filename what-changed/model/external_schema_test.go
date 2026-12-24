// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel"
	"github.com/pb33f/libopenapi/datamodel/low/base"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/testify/require"
)

func contractNode(t *testing.T, src string) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
	return doc.Content[0]
}

func namedContractDocument(t *testing.T, api string, files map[string]string) *v3.Document {
	t.Helper()
	return namedContractDocumentWithConfig(t, api, files, datamodel.NewDocumentConfiguration())
}

func namedContractDocumentWithConfig(t *testing.T, api string, files map[string]string, cfg *datamodel.DocumentConfiguration) *v3.Document {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		filename := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(filename), 0700))
		require.NoError(t, os.WriteFile(filename, []byte(data), 0600))
	}
	cfg.BasePath = dir
	cfg.SpecFilePath = filepath.Join(dir, "api.yaml")
	cfg.AllowFileReferences = true
	info, err := datamodel.ExtractSpecInfo([]byte(api))
	require.NoError(t, err)
	doc, err := v3.CreateDocumentFromConfig(info, cfg)
	require.NoError(t, err)
	return doc
}

func TestExternalSchemaRelativeNames(t *testing.T) {
	for _, tc := range []struct{ parent, ref, name string }{
		{"types/catalog.yaml#/Product", "#/$defs/Stock", "types/catalog.yaml#/$defs/Stock"},
		{"types/catalog.yaml", "../base/stock.yaml", "base/stock.yaml"},
		{"types/catalog.yaml#/Product", "stock.yaml#/available", "types/stock.yaml#/available"},
		{"https://shop.example/types/catalog.yaml", "../stock.yaml#/Item", "https://shop.example/stock.yaml#/Item"},
		{"types/catalog.yaml", "/stock.yaml", "/stock.yaml"},
		{"types/catalog.yaml", "https://shop.example/stock.yaml", "https://shop.example/stock.yaml"},
	} {
		require.Equal(t, tc.name, externalSchemaName(tc.parent, tc.ref))
	}
}

func TestExternalComponentReportedAtOneOwner(t *testing.T) {
	const ref = "./inventory.yaml#/components/schemas/Stock"
	for _, op := range []string{usageResponseOnly, usageShared} {
		spec := usageSpec(strings.ReplaceAll(op, "#/components/schemas/Widget", ref), "    Widget: {}")
		load := func(values string) *v3.Document {
			return namedContractDocument(t, spec, map[string]string{"inventory.yaml": usageSpec(usageResponseOnly, "    Widget: {}\n    Stock: {type: string, enum: ["+values+"]}")})
		}
		left, right := load("yes"), load("yes, backordered")
		d := newDocumentComparison(left, right)
		defer d.release()
		pending := d.compareExternalSchemas()
		require.Contains(t, pending, ref)
		require.Equal(t, 1, pending[ref].TotalBreakingChanges())
		refs := right.Index.GetAllReferenceSchemas()
		require.NotEmpty(t, refs)
		e := d.indexes.external
		require.Nil(t, e.directChanges(nil))
		if op == usageResponseOnly {
			moved := e.directChanges(refs[0].Node)
			require.NotNil(t, moved)
			require.Equal(t, ref, moved.GetAllChanges()[0].SchemaResource)
			require.NotSame(t, moved, e.directChanges(refs[0].Node))
			require.Contains(t, pending, ref)
		} else {
			require.Nil(t, e.directChanges(refs[0].Node))
			require.Len(t, pending, 1)
		}
		changes := CompareDocuments(left, right)
		require.NotNil(t, changes)
		require.Equal(t, 1, changes.TotalChanges())
		require.Equal(t, 1, changes.TotalBreakingChanges())
		require.Len(t, changes.GetAllChanges()[0].GetUses(), len(refs))
		if changes.PathsChanges != nil {
			require.Nil(t, changes.ExternalSchemaChanges)
		}
	}
}

func TestExternalNestedSchemaFragments(t *testing.T) {
	spec := usageSpec(usageShared, "    Widget: {$ref: './inventory/catalog.yaml'}")
	load := func(values string) *v3.Document {
		return namedContractDocument(t, spec, map[string]string{
			"inventory/catalog.yaml": `type: object
properties:
  stock: {$ref: '#/$defs/Stock'}
$defs:
  Stock:
    type: object
    properties:
      status: {$ref: './state.yaml'}
  Unused:
    type: object
    properties:
      note: {$ref: './note.yaml'}`,
			"inventory/state.yaml": "type: string\nenum: [" + values + "]",
			"inventory/note.yaml":  "description: " + values,
		})
	}
	a, b := load("available"), load("available, gone")
	d := newDocumentComparison(a, b)
	defer d.release()
	schemas, _ := d.indexes.left.externalSchemas()
	require.Contains(t, schemas, "inventory/catalog.yaml#/$defs/Stock")
	require.Contains(t, schemas, "inventory/state.yaml")
	require.NotContains(t, schemas, "inventory/note.yaml")
	changes := CompareDocuments(a, b)
	require.NotNil(t, changes)
	require.Equal(t, 1, changes.TotalChanges())
	change := changes.GetAllChanges()[0]
	require.Equal(t, "inventory/state.yaml", change.SchemaResource)
	require.Equal(t, 1, changes.TotalBreakingChanges())
	require.Len(t, change.GetUses(), 2)
}

func TestNamedDocumentOwnsOnlyResolvedLocalDeclarations(t *testing.T) {
	const source = "    Widget: {$ref: '#/components/schemas/Stock'}\n    Stock: {type: string, enum: [available]}"
	a := namedContractDocument(t, usageSpec(usageShared, source), nil)
	b := namedContractDocument(t, usageSpec(usageShared, strings.Replace(source, "[available]", "[available, gone]", 1)), nil)
	changes := CompareDocuments(a, b)
	require.Equal(t, 1, changes.TotalChanges())
	require.Len(t, changes.GetAllChanges()[0].GetUses(), 2)
	d := newDocumentComparison(a, b)
	defer d.release()
	proxy := func(src string) *base.SchemaProxy {
		p := new(base.SchemaProxy)
		require.NoError(t, p.Build(context.Background(), nil, contractNode(t, src), a.Index))
		return p
	}
	first := proxy("{$ref: '#/components/schemas/Widget'}")
	local := &d.indexes.left
	require.True(t, local.ownsSchema(first))
	require.False(t, local.ownsSchema(proxy("{type: string}")))
	require.False(t, local.ownsSchema(proxy("{$ref: 'shared.yaml'}")))
	require.False(t, local.ownsSchema(proxy("{$ref: '#/components/schemas/Missing'}")))
	require.False(t, local.ownsSchema(proxy("{$ref: '#/components/schemas/Stock', maxLength: 5}")))
	for _, ref := range []string{"#/components/schemas/Widget", "shared.yaml"} {
		owner := proxy("{$ref: '" + ref + "'}")
		local.schemas = func() map[string]*base.SchemaProxy { return map[string]*base.SchemaProxy{"Widget": owner} }
		require.False(t, local.ownsSchema(first))
	}
}

func TestExternalLookupScopesAndMissingOwners(t *testing.T) {
	spec := usageSpec(usageShared, "    Widget: {$ref: './stock.yaml'}\n    Price: {$ref: './price.yaml'}")
	doc := namedContractDocument(t, spec, map[string]string{"stock.yaml": "type: string", "price.yaml": "type: number"})
	idx := doc.Index
	pairs := idx.GetMappedReferencesSequenced()
	var external []*index.ReferenceMapped
	for _, pair := range pairs {
		if strings.HasSuffix(pair.OriginalReference.RawRef, ".yaml") {
			external = append(external, pair)
		}
	}
	require.Len(t, external, 2)
	first, second := external[0], external[1]
	key := first.OriginalReference.RawRef
	target := *first.Reference
	expected := target.Index
	require.NotNil(t, expected)
	target.Index = nil
	first.Reference = &target
	var mapped externalReferences
	resolved := mapped.lookup(idx)[key]
	require.Same(t, expected, resolved.Index)
	require.Nil(t, target.Index)
	// Equal spellings with different target nodes cannot be resolved by text alone.
	second.OriginalReference = &index.Reference{RawRef: key, FullDefinition: first.OriginalReference.FullDefinition, SchemaIdBase: first.OriginalReference.SchemaIdBase}
	var ambiguous externalReferences
	require.Nil(t, ambiguous.lookup(idx)[key])
	second.Reference = nil
	var incomplete externalReferences
	require.Same(t, target.Node, incomplete.lookup(idx)[key].Node)
}

func TestExternalAliasesAndRenamedTargets(t *testing.T) {
	files := map[string]string{
		"alias.yaml": "$ref: './stock.yaml'",
		"stock.yaml": "type: string",
	}
	api := usageSpec(usageResponseOnly, "    Widget: {$ref: './alias.yaml'}")
	left := namedContractDocument(t, api, files)
	files["stock.yaml"] = "type: integer"
	right := namedContractDocument(t, api, files)
	d := newDocumentComparison(left, right)
	defer d.release()
	changes := d.compareExternalSchemas()
	require.Len(t, changes, 1)
	require.Contains(t, changes, "stock.yaml")
	require.Equal(t, "integer", usageField(changes["stock.yaml"].ExternalTarget(), "type").Value)
	require.Nil(t, (*SchemaChanges)(nil).ExternalTarget())
	require.Empty(t, d.compareExternalSchemas(), "a registered target must not be compared twice")
	edit := changes["stock.yaml"].GetAllChanges()[0]
	require.Equal(t, "type", edit.Property)
	require.Equal(t, "stock.yaml", edit.SchemaResource)
	require.True(t, strings.HasSuffix(edit.Context.DocumentLocation, "stock.yaml"))

	renamed := namedContractDocument(t, strings.Replace(api, "./alias.yaml", "./stock.yaml", 1), files)
	other := newDocumentComparison(left, renamed)
	defer other.release()
	require.Len(t, other.compareExternalSchemas(), 1)
}

func TestExternalSchemaOwnershipCollisions(t *testing.T) {
	// A mapping index can have two source spellings for the same physical document.
	api := strings.Replace(usageSpec(usageShared, "    Widget: {}"), "#/components/schemas/Widget", "./stock.yaml", 1)
	api = strings.Replace(api, "#/components/schemas/Widget", "./price.yaml", 1)
	doc := namedContractDocument(t, api, map[string]string{"stock.yaml": "type: string", "price.yaml": "type: number"})
	idx := doc.Index
	refs := idx.GetAllReferenceSchemas()
	pairs := idx.GetMappedReferencesSequenced()
	require.Len(t, refs, 2)
	require.Len(t, pairs, 2)
	owner := lazyContract{idx: idx}
	for i, key := range []string{"./stock.yaml", "stock.yaml"} {
		refs[i].Node.Content[1].Value = key
		pairs[i].OriginalReference = &index.Reference{RawRef: key}
	}
	second := pairs[1].Reference
	pairs[1].Reference = pairs[0].Reference
	schemas, _ := owner.externalSchemas()
	require.Equal(t, "./stock.yaml", schemas["stock.yaml"].name)
	// The same paths under different resource bases must not claim the same target.
	pairs[1].Reference = second
	schemas, _ = owner.externalSchemas()
	require.Contains(t, schemas, "stock.yaml")
	require.Nil(t, schemas["stock.yaml"].target)
	refs[0].Node = nil
	// A direct external file is not a component of the entry document.
	result := externalComparison{after: map[*yaml.Node]*yaml.Node{refs[1].Node: second.Node}}
	result.recordDirectComponents(&lazyContract{idx: idx}, map[string]*SchemaChanges{"stock.yaml": {}})
	require.Empty(t, result.direct)
}

func TestSchemaOwnerFollowsResolvedNodesOnly(t *testing.T) {
	build := func(value string) (*v3.Document, *base.SchemaProxy, *base.SchemaProxy) {
		doc := namedContractDocument(t, usageSpec(usageResponseOnly, "    Widget: {type: "+value+"}"), nil)
		target := componentDeclarations(doc)()["Widget"]
		ref := new(base.SchemaProxy)
		require.NoError(t, ref.Build(context.Background(), nil, contractNode(t, "{$ref: '#/components/schemas/Widget'}"), doc.Index))
		return doc, target, ref
	}
	a, old, l := build("string")
	b, next, r := build("number")
	d := newDocumentComparison(a, b)
	defer d.release()
	require.Nil(t, d.compareSchemas(l, r))
	other := new(base.SchemaProxy)
	require.NoError(t, other.Build(context.Background(), nil, old.GetValueNode(), a.Index))
	d.indexes.external = &externalComparison{roots: map[schemaComparisonPair]*base.SchemaProxy{{old.GetValueNode(), next.GetValueNode()}: old}}
	require.False(t, d.indexes.ownsExternal(old, next))
	require.Nil(t, d.compareSchemas(other, next))
	require.Equal(t, 1, d.compareSchemas(old, next).TotalChanges())
}

func TestExternalReferenceMissingTarget(t *testing.T) {
	doc := namedContractDocument(t, usageSpec(usageShared, "    Widget: {type: string}"), nil)
	w := usageWalker{index: doc.Index, graph: &contractIndex{}}
	w.walkMapped(contractNode(t, "./missing.yaml"), "./missing.yaml", schemaObject, responseSchema)
	require.Empty(t, w.graph.targets)
	require.True(t, w.unknown)
	require.Same(t, doc.Index, w.index)
	local := lazyContract{idx: doc.Index}
	require.False(t, local.ownsSchema(componentDeclarations(doc)()["Widget"]))
}

func TestExternalExtensionInheritsSchemaLocation(t *testing.T) {
	const ref = "./inventory.yaml#/components/schemas/Stock"
	spec := usageSpec(strings.ReplaceAll(usageShared, "#/components/schemas/Widget", ref), "    Widget: {}")
	load := func(label string) *v3.Document {
		return namedContractDocument(t, spec, map[string]string{
			"inventory.yaml": usageSpec(usageResponseOnly, "    Widget: {}\n    Stock: {type: string, x-stock-label: "+label+"}"),
		})
	}
	d := newDocumentComparison(load("warehouse"), load("retail"))
	defer d.release()
	changes := d.compareExternalSchemas()
	require.Contains(t, changes, ref)
	edits := changes[ref].GetAllChanges()
	require.Len(t, edits, 1)
	require.Equal(t, ref, edits[0].SchemaResource)
	require.Contains(t, edits[0].Path, "Stock")
	require.NotNil(t, edits[0].Context)
	require.Equal(t, "inventory.yaml", filepath.Base(edits[0].Context.DocumentLocation))
}

func TestExternalAliasesPreserveEachUse(t *testing.T) {
	for _, responseFirst := range []bool{false, true} {
		const local = "'#/components/schemas/Widget'"
		request, _, _ := strings.Cut(usageShared, "      responses:")
		request = strings.Replace(request, local, "'./stock.yaml#/components/schemas/Quantity'", 1)
		response := strings.Replace(usageResponseOnly, local, "'stock.yaml#/components/schemas/Quantity'", 1)
		operation := request + response
		if responseFirst {
			operation = response + "\n" + strings.TrimSuffix(request, "\n")
		}
		load := func(limit string) *v3.Document {
			return namedContractDocument(t, usageSpec(operation, "    Unused: {type: string}"), map[string]string{"stock.yaml": usageSpec(usageResponseOnly, "    Widget: {}\n    Quantity: {type: integer, maximum: "+limit+"}")})
		}
		for _, narrow := range []bool{false, true} {
			a, b := load("10"), load("9")
			if !narrow {
				a, b = b, a
			}
			changes := CompareDocuments(a, b)
			require.NotNil(t, changes)
			require.Equal(t, 1, changes.TotalBreakingChanges())
			require.Equal(t, 1, changes.TotalChanges())
			require.Contains(t, changes.GetAllChanges()[0].SchemaResource, "stock.yaml#/components/schemas/Quantity")
			require.Contains(t, changes.GetAllChanges()[0].Path, "Quantity")
			uses := changes.GetAllChanges()[0].GetUses()
			require.Len(t, uses, 2)
			require.Equal(t, "input", uses[0].Flow)
			require.Equal(t, "output", uses[1].Flow)
			require.Equal(t, narrow, uses[0].Breaking)
			require.Equal(t, !narrow, uses[1].Breaking)
			require.NotEqual(t, uses[0].At, uses[1].At)
			require.NotEqual(t, uses[0].Context.NewLine, uses[1].Context.NewLine)
		}
	}
}

func TestExternalSchemaWithSibling(t *testing.T) {
	const local = "{$ref: '#/components/schemas/Widget'}"
	for _, tc := range []struct {
		name, ref string
		component bool
	}{
		{"inline", "{$ref: stock.yaml, description: Stock}", false},
		{"component", "{description: Stock, $ref: stock.yaml}", true},
		{"constrained", "{maximum: 8, $ref: stock.yaml}", false},
	} {
		for _, quick := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/quick=%t", tc.name, quick), func(t *testing.T) {
				op, widget := usageRequestOnly, "{type: string}"
				if tc.component {
					widget = tc.ref
				} else {
					op = strings.Replace(op, local, tc.ref, 1)
				}
				load := func(max string) *v3.Document {
					cfg := datamodel.NewDocumentConfiguration()
					cfg.UseSchemaQuickHash = quick
					return namedContractDocumentWithConfig(t, usageSpec(op, "    Widget: "+widget), map[string]string{"stock.yaml": "type: integer\nmaximum: " + max + "\n"}, cfg)
				}
				c := CompareDocuments(load("10"), load("9"))
				require.NotNil(t, c)
				require.Equal(t, 1, c.TotalChanges())
				edit := c.GetAllChanges()[0]
				require.Equal(t, "stock.yaml", edit.SchemaResource)
				require.NotEmpty(t, edit.Path)
				require.Equal(t, "maximum", edit.Property)
				require.Equal(t, 2, *edit.Context.NewLine)
				require.Equal(t, "stock.yaml", filepath.Base(edit.Context.DocumentLocation))
				require.Len(t, edit.GetUses(), 1)
				use := edit.GetUses()[0]
				require.Equal(t, "input", use.Flow)
				require.Equal(t, tc.name != "constrained", edit.Breaking)
				require.Equal(t, edit.Breaking, use.Breaking)
			})
		}
	}
}

func TestExternalSchemaAndSiblingBothChange(t *testing.T) {
	for _, quick := range []bool{false, true} {
		load := func(max, description string) *v3.Document {
			cfg := datamodel.NewDocumentConfiguration()
			cfg.UseSchemaQuickHash = quick
			api := usageSpec(usageShared, "    Widget: {$ref: stock.yaml, description: "+description+"}")
			return namedContractDocumentWithConfig(t, api, map[string]string{"stock.yaml": "type: integer\nmaximum: " + max + "\n"}, cfg)
		}
		c := CompareDocuments(load("10", "previous"), load("9", "revised"))
		require.NotNil(t, c)
		require.Equal(t, 2, c.TotalChanges())
		require.Equal(t, 1, c.TotalBreakingChanges())
		for _, ch := range c.GetAllChanges() {
			if ch.Property == "maximum" {
				require.Len(t, ch.GetUses(), 2)
				require.Equal(t, "stock.yaml", ch.SchemaResource)
			} else {
				require.Equal(t, "description", ch.Property)
				require.Equal(t, "revised", ch.New)
				require.Empty(t, ch.SchemaResource)
			}
		}
	}
}

func TestExternalSchemaAndLocalLimit(t *testing.T) {
	for _, place := range []string{"inline", "component", "union"} {
		for _, quick := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/quick=%t", place, quick), func(t *testing.T) {
				load := func(max, local string) *v3.Document {
					ref := "{$ref: stock.yaml, maximum: " + local + "}"
					op, widget := usageRequestOnly, "{type: string}"
					if place == "component" {
						widget = ref
					} else {
						if place == "union" {
							ref = "{oneOf: [" + ref + ", {type: string}]}"
						}
						op = strings.Replace(op, "{$ref: '#/components/schemas/Widget'}", ref, 1)
					}
					cfg := datamodel.NewDocumentConfiguration()
					cfg.UseSchemaQuickHash = quick
					return namedContractDocumentWithConfig(t, usageSpec(op, "    Widget: "+widget), map[string]string{"stock.yaml": "type: integer\nmaximum: " + max + "\n"}, cfg)
				}
				for _, tc := range []struct{ old, next, local string }{
					{"8", "8", ""}, {"8", "9", wider}, {"9", "8", narrower},
				} {
					c := CompareDocuments(load("10", tc.old), load("9", tc.next))
					require.NotNil(t, c)
					expected := 1
					if tc.local != "" {
						expected++
					}
					require.Equal(t, expected, c.TotalChanges())
					for _, ch := range c.GetAllChanges() {
						want := tc.local
						if ch.SchemaResource != "" {
							want = equivalent
						}
						require.Len(t, ch.GetUses(), 1, ch.Property)
						u := ch.GetUses()[0]
						require.Equal(t, want, u.Effect, ch.SchemaResource)
						require.Equal(t, want == narrower, ch.Breaking)
						require.Equal(t, ch.Breaking, u.Breaking)
						require.NotContains(t, u.At, "allOf")
					}
				}
			})
		}
	}
}

func TestExternalTypeProofRequiresALoadedTarget(t *testing.T) {
	doc := namedContractDocument(t, usageSpec(usageRequestOnly, "    Widget: {type: integer}"), nil)
	w := usageWalker{index: doc.Index}
	_, ok := w.instanceTypes(contractNode(t, "{$ref: missing.yaml}"))
	require.False(t, ok)
	// A pointer inside the other file must not bind to this document's
	// integer declaration merely because its name is the same.
	w.mapped.lookup(doc.Index)["alias.yaml"] = &index.Reference{Node: contractNode(t, "{$ref: '#/components/schemas/Widget'}")}
	_, ok = w.instanceTypes(contractNode(t, "{$ref: alias.yaml}"))
	require.False(t, ok)
}

func TestNestedSiblingConstraintKeepsAuthoredUse(t *testing.T) {
	for _, tc := range []struct{ body, suffix string }{
		{"properties: {balance: {maximum: 8}}", "/properties/balance"},
		{"properties: {balance: {$ref: '#/components/schemas/Widget', maximum: 8}}", "/properties/balance"},
		// allOf constrains the same input value at the parent use.
		{"allOf: [{maximum: 8}]", ""},
		{"items: {maximum: 8}", "/items"},
	} {
		for _, external := range []bool{false, true} {
			ref := "'#/components/schemas/Widget'"
			if external {
				ref = "stock.yaml"
			}
			op := strings.Replace(usageRequestOnly, "{$ref: '#/components/schemas/Widget'}", "{$ref: "+ref+", "+tc.body+"}", 1)
			load := func(op string) *v3.Document {
				return namedContractDocument(t, usageSpec(op, "    Widget: {}"), map[string]string{"stock.yaml": "{}\n"})
			}
			c := CompareDocuments(load(op), load(strings.Replace(op, "maximum: 8", "maximum: 9", 1)))
			require.NotNil(t, c, tc.body)
			require.Equal(t, 1, c.TotalChanges(), tc.body)
			uses := c.GetAllChanges()[0].GetUses()
			require.Len(t, uses, 1, tc.body)
			require.True(t, strings.HasSuffix(uses[0].At, "/schema"+tc.suffix), uses[0].At)
			require.Equal(t, wider, uses[0].Effect)
			require.False(t, uses[0].Breaking)
		}
	}
}

// https://github.com/pb33f/libopenapi/issues/747
func TestSiblingAddedBesideRefKeepsAuthoredUse(t *testing.T) {
	for _, ref := range []string{"'#/components/schemas/Widget'", "stock.yaml"} {
		load := func(sibling string) *v3.Document {
			op := strings.Replace(usageRequestOnly, "{$ref: '#/components/schemas/Widget'}", "{$ref: "+ref+sibling+"}", 1)
			widget := "{type: object, properties: {name: {type: string}}}"
			return namedContractDocument(t, usageSpec(op, "    Widget: "+widget), map[string]string{"stock.yaml": widget + "\n"})
		}
		// the nested reference is read from the copied siblings of the outer one.
		nested := ", properties: {child: {$ref: '#/components/schemas/Widget'"
		for _, tc := range []struct{ old, next, property, effect, suffix string }{
			{"", ", required: [name]", v3.RequiredLabel, narrower, "/schema"},
			{"", ", maxProperties: 3", v3.MaxPropertiesLabel, narrower, "/schema"},
			{", maxProperties: 3", "", v3.MaxPropertiesLabel, wider, "/schema"},
			{nested + "}}", nested + ", maxProperties: 3}}", v3.MaxPropertiesLabel, narrower, "/schema/properties/child"},
		} {
			c := CompareDocuments(load(tc.old), load(tc.next))
			require.NotNil(t, c, ref)
			require.Equal(t, 1, c.TotalChanges(), ref)
			change := c.GetAllChanges()[0]
			require.Equal(t, tc.property, change.Property)
			require.Equal(t, tc.effect == narrower, change.Breaking)
			require.Len(t, change.GetUses(), 1, ref)
			use := change.GetUses()[0]
			require.True(t, strings.HasSuffix(use.At, tc.suffix), use.At)
			require.Equal(t, tc.effect, use.Effect)
			require.Equal(t, change.Breaking, use.Breaking)
		}
	}
}

func TestSiblingBindingRejectsIncompatibleTrees(t *testing.T) {
	sources := make(map[*yaml.Node]*yaml.Node)
	copied := contractNode(t, "{price: {maximum: 9}}")
	bindSiblingTree(sources, copied, contractNode(t, "{price: {maximum: 8}, stock: {type: integer}}"))
	require.Empty(t, sources)
}

func TestExternalEditsSurviveScoringAndReplay(t *testing.T) {
	const stock = "{$ref: './inventory.yaml#/components/schemas/Stock'}"
	const root = `openapi: 3.1.0
info: {title: Store, version: '1'}
paths:
  /stock:
    get:
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema: BODY
components:
  schemas:
    A: {type: string, maxLength: 10}
    B: {type: string, maxLength: 9}`
	for _, body := range []string{
		"{oneOf: [{type: object, properties: {stock: " + stock + "}}, {type: string}]}",
		"{anyOf: [{type: object, properties: {stock: " + stock + "}}, {type: string}]}",
		"{type: object, properties: {one: {$ref: '#/components/schemas/TARGET'}, two: {type: object, properties: {key: {$ref: '#/components/schemas/TARGET'}, stock: " + stock + "}}}}",
	} {
		for _, quick := range []bool{true, false} {
			for _, workers := range []int{1, 4} {
				t.Run(fmt.Sprintf("quick=%t/workers=%d", quick, workers), func(t *testing.T) {
					prev := runtime.GOMAXPROCS(workers)
					defer runtime.GOMAXPROCS(prev)
					load := func(target, values string) *v3.Document {
						cfg := datamodel.NewDocumentConfiguration()
						cfg.UseSchemaQuickHash = quick
						doc := strings.ReplaceAll(strings.Replace(root, "BODY", body, 1), "TARGET", target)
						return namedContractDocumentWithConfig(t, doc, map[string]string{"inventory.yaml": "components: {schemas: {Stock: {type: string, enum: [" + values + "]}}}"}, cfg)
					}
					result := CompareDocuments(load("A", "available"), load("B", "available,backordered"))
					require.NotNil(t, result)
					require.Equal(t, 1, result.TotalBreakingChanges())
					seen := 0
					for _, change := range result.GetAllChanges() {
						if change.Property == "enum" {
							seen++
							require.True(t, change.Breaking)
							require.Equal(t, "backordered", change.New)
							require.Len(t, change.GetUses(), 1)
							require.Contains(t, change.Context.DocumentLocation, "inventory.yaml")
						}
					}
					require.Equal(t, 1, seen)
				})
			}
		}
	}
}

func TestExternalUnderSharedOperationIsOwnedOnce(t *testing.T) {
	const api = `openapi: 3.1.0
info: {title: Ledger, version: '1'}
paths:
  /ledger:
    get:
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema: {$ref: './inventory.yaml#/components/schemas/Stock'}
  /other: %s
`
	for _, alias := range []string{"{$ref: '#/paths/~1ledger'}", "{get: {responses: {'200': {$ref: '#/paths/~1ledger/get/responses/200'}}}}"} {
		for _, quick := range []bool{false, true} {
			build := func(values string) *v3.Document {
				cfg := datamodel.NewDocumentConfiguration()
				cfg.UseSchemaQuickHash = quick
				return namedContractDocumentWithConfig(t, fmt.Sprintf(api, alias), map[string]string{"inventory.yaml": "components: {schemas: {Stock: {type: string, enum: [" + values + "]}}}"}, cfg)
			}
			change := CompareDocuments(build("a"), build("a,b"))
			require.Equal(t, 1, change.TotalChanges())
			require.Equal(t, 1, change.TotalBreakingChanges())
			require.Len(t, change.GetAllChanges()[0].GetUses(), 2)
			require.NotEmpty(t, change.GetAllChanges()[0].SchemaResource)
		}
	}
}

func TestResolvedExternalRequiredDirection(t *testing.T) {
	const field = "{type: object, properties: {c: {$ref: './stock.yaml#/components/schemas/Stock'}}}"
	for _, tc := range []struct {
		name, operation string
		added, removed  bool
	}{
		{"response", usageResponseOnly, false, true},
		{"request", usageRequestOnly, true, false},
		{"shared", usageShared, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := usageSpec(strings.ReplaceAll(tc.operation, "{$ref: '#/components/schemas/Widget'}", field), "    Widget: {}")
			load := func(required string) *v3.Document {
				source := usageSpec(usageResponseOnly, "    Widget: {}\n    Stock: {type: object, properties: {id: {type: string}, unit: {type: string}}, required: ["+required+"]}")
				return namedContractDocument(t, spec, map[string]string{"stock.yaml": source})
			}
			left, right := load("id"), load("id, unit")
			for _, expected := range []bool{tc.added, tc.removed} {
				changes := CompareDocuments(left, right).GetAllChanges()
				require.Len(t, changes, 1)
				require.Equal(t, "required", changes[0].Property)
				require.Equal(t, expected, changes[0].Breaking)
				require.NotEmpty(t, changes[0].GetUses())
				for _, u := range changes[0].GetUses() {
					require.NotEqual(t, unknownEffect, u.Effect)
				}
				left, right = right, left
			}
		})
	}
}

func TestExternalRequiredWithoutCompatibleDialectStaysConservative(t *testing.T) {
	spec := usageSpec(strings.ReplaceAll(usageResponseOnly, "#/components/schemas/Widget", "./stock.yaml#/components/schemas/Stock"), "    Widget: {}")
	load := func(header, required string) *v3.Document {
		source := header + "components:\n  schemas:\n    Stock: {type: object, required: [" + required + "]}"
		return namedContractDocument(t, spec, map[string]string{"stock.yaml": source})
	}
	for _, header := range []string{"", "openapi: 3.0.3\n", "openapi: 3.1.0\njsonSchemaDialect: https://example.com/custom\n"} {
		changes := CompareDocuments(load(header, "id"), load(header, "id, unit")).GetAllChanges()
		require.Len(t, changes, 1)
		require.True(t, changes[0].Breaking)
		require.Equal(t, unknownEffect, changes[0].GetUses()[0].Effect)
	}
}

func TestNamedComponentPointerKeepsOneEdit(t *testing.T) {
	for _, tc := range []struct{ token, name string }{
		{"User~1Admin", "User/Admin"}, {"User~0Admin", "User~Admin"}, {"User%20Admin", "User Admin"},
		{"User~01Admin", "User~1Admin"},
	} {
		t.Run(tc.token, func(t *testing.T) {
			for _, alias := range []bool{false, true} {
				build := func(limit string) *v3.Document {
					op := strings.ReplaceAll(usageShared, "Widget", tc.token)
					schemas := "    '" + tc.name + "': {type: string, minLength: " + limit + "}"
					if alias {
						op = usageShared
						schemas += "\n    Widget: {$ref: '#/components/schemas/" + tc.token + "'}"
					}
					cfg := datamodel.NewDocumentConfiguration()
					cfg.UseSchemaQuickHash = true
					return namedContractDocumentWithConfig(t, usageSpec(op, schemas), nil, cfg)
				}
				doc := CompareDocuments(build("1"), build("5"))
				require.Equal(t, 1, doc.TotalChanges(), "alias %t", alias)
				require.Nil(t, doc.PathsChanges)
				ch := doc.ComponentsChanges.SchemaChanges[tc.name].GetAllChanges()[0]
				require.Len(t, ch.GetUses(), 2)
				require.True(t, ch.Breaking)
			}
		})
	}
}

func TestExternalComponentSharedAcrossFilesKeepsResource(t *testing.T) {
	const stock = "./inventory.yaml#/components/schemas/Stock"
	const order = "./orders.yaml#/components/schemas/Order"
	op := strings.Replace(usageResponseOnly, "#/components/schemas/Widget", stock, 1) +
		"\n  /orders:\n    post:\n" + strings.Replace(usageRequestOnly, "#/components/schemas/Widget", order, 1)
	for _, quick := range []bool{false, true} {
		load := func(values string) *v3.Document {
			cfg := datamodel.NewDocumentConfiguration()
			cfg.UseSchemaQuickHash = quick
			return namedContractDocumentWithConfig(t, usageSpec(op, "    Widget: {}"), map[string]string{
				"inventory.yaml": usageSpec(usageUnused, "    Stock: {type: string, enum: ["+values+"]}"),
				"orders.yaml":    usageSpec(usageUnused, "    Order: {type: object, properties: {stock: {$ref: '"+stock+"'}}}"),
			}, cfg)
		}
		doc := CompareDocuments(load("ready"), load("ready, late"))
		require.Equal(t, 1, doc.TotalChanges())
		require.Nil(t, doc.PathsChanges)
		require.Len(t, doc.ExternalSchemaChanges, 1)
		ch := doc.GetAllChanges()[0]
		require.Equal(t, stock, ch.SchemaResource)
		require.Contains(t, ch.Path, "Stock")
		uses := ch.GetUses()
		require.Len(t, uses, 2)
		require.Equal(t, []string{order, stock}, uses[0].References)
		require.Equal(t, []string{stock}, uses[1].References)
	}
}

func TestSwitchToExternalReferenceKeepsEntryLocation(t *testing.T) {
	const ref = "{$ref: './ext.yaml#/components/schemas/Remote'}"
	load := func(schema string) *v3.Document {
		cfg := datamodel.NewDocumentConfiguration()
		cfg.UseSchemaQuickHash = true
		op := strings.Replace(usageRequestOnly, "{$ref: '#/components/schemas/Widget'}", schema, 1)
		return namedContractDocumentWithConfig(t, usageSpec(op, "    Widget: {type: integer}\n    Other: "+ref),
			map[string]string{"ext.yaml": usageSpec(usageUnused, "    Remote: {type: string}")}, cfg)
	}
	for _, before := range []string{"{type: integer}", "{$ref: '#/components/schemas/Widget'}"} {
		doc := CompareDocuments(load(before), load(ref))
		require.NotEmpty(t, doc.GetAllChanges())
		for _, ch := range doc.GetAllChanges() {
			require.Empty(t, ch.SchemaResource)
			require.NotContains(t, ch.Path, "Remote", ch.Property)
		}
	}
}

func TestQuickHashPrunesDelegatedLocalPaths(t *testing.T) {
	load := func(description string) *v3.Document {
		cfg := datamodel.NewDocumentConfiguration()
		cfg.UseSchemaQuickHash = true
		return namedContractDocumentWithConfig(t, usageSpec(usageResponseOnly, "    Widget: {type: string, description: "+description+"}"), nil, cfg)
	}
	doc := CompareDocuments(load("old"), load("new"))
	require.Equal(t, 1, doc.TotalChanges())
	require.Nil(t, doc.PathsChanges)
}

func TestMergedExternalMediaKeepsOneOwner(t *testing.T) {
	const ref = "./shared.yaml#/components/schemas/Widget"
	const paths = `      requestBody:
        <<: &media
          content: {application/json: {schema: {$ref: './shared.yaml#/components/schemas/Widget'}}}
      responses:
        '200':
          <<: *media
          description: OK`
	load := func(values string) *v3.Document {
		cfg := datamodel.NewDocumentConfiguration()
		cfg.UseSchemaQuickHash = true
		return namedContractDocumentWithConfig(t, usageSpec(paths, "    Local: {}"), map[string]string{
			"shared.yaml": usageSpec(usageUnused, "    Widget: {type: string, enum: ["+values+"]}"),
		}, cfg)
	}
	for _, omit := range []bool{true, false} {
		report := CompareDocumentsWithOptions(load("one"), load("one,two"), ComparisonOptions{OmitUses: omit})
		require.Equal(t, 1, report.TotalChanges())
		require.Contains(t, report.ExternalSchemaChanges, ref)
		require.Nil(t, report.PathsChanges)
		ch := report.GetAllChanges()[0]
		require.True(t, ch.Breaking)
		require.Equal(t, ref, ch.SchemaResource)
		if !omit {
			require.Len(t, ch.GetUses(), 2)
		}
	}
}

func TestDynamicInputSharesLoadedExternalOutput(t *testing.T) {
	const name = "types.yaml#/components/schemas/Widget"
	for _, pair := range [][2]string{{name, name}, {"./" + name, name}, {name, "./" + name}} {
		ref, dynamic := pair[0], pair[1]
		for _, quick := range []bool{true, false} {
			op := strings.ReplaceAll(usageShared, "#/components/schemas/Widget", ref)
			op = strings.Replace(op, "$ref: '"+ref+"'", "$dynamicRef: '"+dynamic+"'", 1)
			doc := func(fields string) *v3.Document {
				cfg := datamodel.NewDocumentConfiguration()
				cfg.UseSchemaQuickHash = quick
				external := usageSpec(usageResponseOnly, usageWidget(fields))
				return namedContractDocumentWithConfig(t, usageSpec(op, "    Local: {}"), map[string]string{"types.yaml": external}, cfg)
			}
			before, after := doc("name"), doc("name, id")
			for _, omit := range []bool{false, true} {
				report := CompareDocumentsWithOptions(before, after, ComparisonOptions{OmitUses: omit})
				require.Equal(t, 1, report.TotalChanges())
				require.Equal(t, 1, report.TotalBreakingChanges(), dynamic)
				require.Contains(t, report.ExternalSchemaChanges, ref)
				require.Nil(t, report.PathsChanges)
				if !omit {
					uses := report.GetAllChanges()[0].GetUses()
					require.Len(t, uses, 2)
					require.Equal(t, FlowInput, uses[0].Flow)
					require.Equal(t, unknownEffect, uses[0].Effect)
					require.Equal(t, []string{dynamic}, uses[0].References)
					require.Equal(t, FlowOutput, uses[1].Flow)
				}
			}
		}
	}
}

func TestDynamicReferenceUsesEnclosingResource(t *testing.T) {
	const ref = "./types.yaml#/components/schemas/Widget"
	for _, tc := range []struct {
		base, dynamic string
		shared        bool
	}{
		{"root.json", ref, true},
		{"alt/root.json", ref, false},
		{"alt/root.json", "../types.yaml#/components/schemas/Widget", true},
		{"root.json", "alt/../types.yaml#/components/schemas/Widget", true},
		{"root.json", "././types.yaml#/components/schemas/Widget", true},
		{"root.json", "./types.yaml#/components/schemas/%57idget", true},
		{"root.json", "./types.yaml#%2Fcomponents%2Fschemas%2FWidget", true},
		{"root.json", "./types.yaml#Widget", true},
		{"alt/root.json", "./types.yaml#Widget", false},
		{"alt/base/root.json", ref, false},
	} {
		op := strings.ReplaceAll(usageShared, "#/components/schemas/Widget", ref)
		op = strings.Replace(op, "$ref: '"+ref+"'", "$id: '"+tc.base+"', $dynamicRef: '"+tc.dynamic+"'", 1)
		doc := func(fields string) *v3.Document {
			resource := func(req string) string {
				return usageSpec(usageResponseOnly, usageWidget(req)+"\n      $anchor: Widget")
			}
			return namedContractDocument(t, usageSpec(op, "    Other: {$ref: './alt/types.yaml#/components/schemas/Widget'}"), map[string]string{
				"types.yaml": resource(fields), "alt/types.yaml": resource("name"),
			})
		}
		edits := CompareDocuments(doc("name"), doc("name, id")).GetAllChanges()
		require.Len(t, edits, 1)
		require.Equal(t, tc.shared, edits[0].Breaking, tc)
		uses := edits[0].GetUses()
		if tc.shared {
			require.Len(t, uses, 2, tc)
			require.Equal(t, FlowInput, uses[0].Flow)
			require.Equal(t, []string{tc.dynamic}, uses[0].References)
		} else {
			require.Len(t, uses, 1, tc)
			require.Equal(t, FlowOutput, uses[0].Flow)
		}
	}
}

func TestDynamicReferenceToExternalSchemaRoot(t *testing.T) {
	op := strings.ReplaceAll(usageShared, "#/components/schemas/Widget", "./types.yaml")
	op = strings.Replace(op, "$ref:", "$dynamicRef:", 1)
	doc := func(fields string) *v3.Document {
		spec := "type: object\nproperties: {name: {type: string}, id: {type: integer}}\nrequired: [" + fields + "]\n"
		return namedContractDocument(t, usageSpec(op, "    Local: {}"), map[string]string{"types.yaml": spec})
	}
	changes := CompareDocuments(doc("name"), doc("name, id")).GetAllChanges()
	require.Len(t, changes, 1)
	require.True(t, changes[0].Breaking)
	require.Len(t, changes[0].GetUses(), 2)
}

func inMemoryUsageDocument(t *testing.T, remote bool, body, types string) *v3.Document {
	t.Helper()
	info, err := datamodel.ExtractSpecInfo([]byte(body))
	require.NoError(t, err)
	cfg := datamodel.NewDocumentConfiguration()
	if remote {
		cfg.BaseURL = &url.URL{Scheme: "https", Host: "example.test", Path: "/schemas/"}
		cfg.AllowRemoteReferences = true
		cfg.RemoteURLHandler = func(location string) (*http.Response, error) {
			if types == "" || location != "https://example.test/schemas/types.yaml" {
				return nil, fmt.Errorf("unexpected URL %s", location)
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(types))}, nil
		}
	} else {
		cfg.AllowFileReferences = true
		cfg.LocalFS = fstest.MapFS{"types.yaml": &fstest.MapFile{Data: []byte(types)}}
	}
	result, err := v3.CreateDocumentFromConfig(info, cfg)
	require.NoError(t, err)
	return result
}

func TestDynamicFallbackWithoutEntryFile(t *testing.T) {
	const ref = "./types.yaml#/components/schemas/Widget"
	for _, remote := range []bool{true, false} {
		for _, dynamic := range []string{ref, "types.yaml#/components/schemas/Widget"} {
			doc := func(fields string) *v3.Document {
				op := strings.ReplaceAll(usageShared, "#/components/schemas/Widget", ref)
				op = strings.Replace(op, "$ref: '"+ref+"'", "$dynamicRef: '"+dynamic+"'", 1)
				return inMemoryUsageDocument(t, remote, usageSpec(op, "    Local: {}"), usageSpec(usageResponseOnly, usageWidget(fields)))
			}
			edits := CompareDocuments(doc("name"), doc("name, id")).GetAllChanges()
			require.Len(t, edits, 1)
			require.True(t, edits[0].Breaking, "remote %t, %s", remote, dynamic)
			require.Len(t, edits[0].GetUses(), 2)
		}
	}
}

func TestDynamicAnchorInMemoryResource(t *testing.T) {
	for _, id := range []string{"root.json", "https://example.test/root.json"} {
		op := strings.Replace(usageShared, "Widget", "Group/properties/fallback", 1)
		op = strings.Replace(op, "Widget", "Group/properties/widget", 1)
		before := usageSpec(op, `    Group:
      $id: '`+id+`'
      properties:
        fallback: {$dynamicRef: '#Widget'}
        widget: {type: object, $anchor: Widget, properties: {name: {type: string}, id: {type: string}}, required: [name]}`)
		edits := compareUsageDocuments(t, before, strings.Replace(before, "[name]", "[name,id]", 1)).GetAllChanges()
		require.Len(t, edits, 1)
		require.True(t, edits[0].Breaking, id)
		require.Len(t, edits[0].GetUses(), 2)
	}
}

func TestRegisteredRelativeResourcePrecedesRetrievalBase(t *testing.T) {
	for _, remote := range []bool{false, true} {
		for _, target := range []string{"root.json#Widget", "root.json#/properties/widget"} {
			operation := strings.Replace(usageShared, "$ref: '#/components/schemas/Widget'", "$dynamicRef: '"+target+"'", 1)
			operation = strings.Replace(operation, "#/components/schemas/Widget", "#/components/schemas/Group/properties/widget", 1)
			before := usageSpec(operation, `    Group:
      $id: root.json
      properties:
        widget: {type: object, $anchor: Widget, properties: {name: {type: string}, id: {type: string}}, required: [name]}`)
			doc := func(body string) *v3.Document {
				return inMemoryUsageDocument(t, remote, body, "")
			}
			edits := CompareDocuments(doc(before), doc(strings.Replace(before, "[name]", "[name,id]", 1))).GetAllChanges()
			require.Len(t, edits, 1)
			require.True(t, edits[0].Breaking, "remote %t, %s", remote, target)
			require.Len(t, edits[0].GetUses(), 2)
		}
	}
}
