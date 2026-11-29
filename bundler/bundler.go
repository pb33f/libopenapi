// Copyright 2023-2024 Princess Beef Heavy Industries, LLC / Dave Shanley
// https://pb33f.io
// SPDX-License-Identifier: MIT

package bundler

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pb33f/go-yaml"

	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi/datamodel"
	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	lowbase "github.com/pb33f/libopenapi/datamodel/low/base"
	lowv3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/orderedmap"
	"github.com/pb33f/libopenapi/utils"
)

// ErrInvalidModel is returned when the model is not usable.
var ErrInvalidModel = errors.New("invalid model")

func renderBundledModel(model *v3.Document, rootIndex *index.SpecIndex) ([]byte, error) {
	if rootIndex != nil && rootIndex.GetConfig() != nil && rootIndex.GetConfig().SpecInfo != nil {
		specInfo := rootIndex.GetConfig().SpecInfo
		if specInfo.SpecFileType == datamodel.YAMLFileType && specInfo.OriginalIndentation > 0 {
			return model.RenderWithIndention(specInfo.OriginalIndentation), nil
		}
	}
	return model.Render()
}

type discriminatorVisitor func(*yaml.Node) error

func (visit discriminatorVisitor) root(n *yaml.Node, seen map[*yaml.Node]struct{}) error {
	n = discriminatorValidationNode(n)
	if n == nil {
		return nil
	}

	switch n.Kind {
	case yaml.MappingNode:
		if !isOpenAPIDocumentRoot(n) && isDiscriminatorValidationSchemaCandidate(n) {
			return visit.schema(n, seen)
		}
		if err := visit.object(n, seen, make(map[*yaml.Node]struct{}), nil); err != nil {
			return err
		}
		if isDiscriminatorValidationSchemaCandidate(n) {
			return visit.schema(n, seen)
		}
	}
	return nil
}

func isOpenAPIDocumentRoot(n *yaml.Node) bool {
	n = discriminatorValidationNode(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return false
	}
	content := utils.ResolveMergeNodes(n).Content
	for i := 0; i < len(content); i += 2 {
		keyNode := utils.NodeAlias(content[i])
		if keyNode == nil {
			continue
		}
		if keyNode.Value == "openapi" || keyNode.Value == "swagger" {
			return true
		}
	}
	return false
}

func discriminatorValidationNode(n *yaml.Node) *yaml.Node {
	n = utils.NodeAlias(n)
	if n != nil && n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		n = utils.NodeAlias(n.Content[0])
	}
	return n
}

func (visit discriminatorVisitor) object(n *yaml.Node, schemaSeen, objectSeen map[*yaml.Node]struct{}, path []string) error {
	n = discriminatorValidationNode(n)
	if n == nil {
		return nil
	}
	if _, ok := objectSeen[n]; ok {
		return nil
	}
	objectSeen[n] = struct{}{}

	switch n.Kind {
	case yaml.SequenceNode:
		for _, c := range n.Content {
			if err := visit.object(c, schemaSeen, objectSeen, path); err != nil {
				return err
			}
		}
	case yaml.MappingNode:
		content := utils.ResolveMergeNodes(n).Content
		for i := 0; i < len(content); i += 2 {
			keyNode := utils.NodeAlias(content[i])
			valueNode := utils.NodeAlias(content[i+1])
			if keyNode == nil || valueNode == nil {
				continue
			}
			key := keyNode.Value
			if shouldSkipDiscriminatorValidationOpenAPIValue(key) {
				continue
			}

			switch {
			case key == lowbase.SchemaLabel:
				if err := visit.schema(valueNode, schemaSeen); err != nil {
					return err
				}
				continue
			case key == "schemas" && (len(path) == 0 || path[len(path)-1] == "components"):
				if err := visit.schemaMap(valueNode, schemaSeen); err != nil {
					return err
				}
				continue
			case key == "definitions" && len(path) == 0:
				if err := visit.schemaMap(valueNode, schemaSeen); err != nil {
					return err
				}
				continue
			}
			// The keys of these maps are user-defined names, including "schema",
			// "examples" and names starting with "x-". Visit their values directly.
			if valueNode.Kind == yaml.MappingNode && isDiscriminatorObjectMap(key, path) {
				entries := utils.ResolveMergeNodes(valueNode).Content
				for j := 1; j < len(entries); j += 2 {
					if err := visit.object(entries[j], schemaSeen, objectSeen, append(path, key, entries[j-1].Value)); err != nil {
						return err
					}
				}
				continue
			}

			if valueNode.Kind == yaml.MappingNode || valueNode.Kind == yaml.SequenceNode {
				if err := visit.object(valueNode, schemaSeen, objectSeen, append(path, key)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func isDiscriminatorObjectMap(key string, path []string) bool {
	if len(path) == 1 && path[0] == lowv3.ComponentsLabel {
		return true
	}
	switch key {
	case lowv3.ContentLabel, lowv3.HeadersLabel, lowv3.LinksLabel, lowv3.CallbacksLabel, lowv3.WebhooksLabel:
		return true
	}
	return false
}

func shouldSkipDiscriminatorValidationOpenAPIValue(key string) bool {
	return key == lowbase.ExampleLabel ||
		key == lowbase.ExamplesLabel ||
		strings.HasPrefix(key, "x-")
}

func (visit discriminatorVisitor) schema(n *yaml.Node, seen map[*yaml.Node]struct{}) error {
	n = discriminatorValidationNode(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	if _, ok := seen[n]; ok {
		return nil
	}
	seen[n] = struct{}{}

	effective := utils.ResolveMergeNodes(n)
	content := effective.Content
	for i := 0; i < len(content); i += 2 {
		keyNode := utils.NodeAlias(content[i])
		valueNode := utils.NodeAlias(content[i+1])
		if keyNode == nil || valueNode == nil {
			continue
		}
		key := keyNode.Value
		switch {
		case key == lowbase.DiscriminatorLabel:
			d := content[i+1]
			if effective != n && !slices.Contains(n.Content, content[i]) {
				// Override the inherited field on this schema before the visitor
				// rewrites it. The merge source can also be a literal example.
				d = utils.CloneYAMLNodeWithFlags(d, utils.YAMLNodeCloneStripAnchors)
				n.Content = append(n.Content, content[i], d)
			}
			if err := visit(d); err != nil {
				return err
			}
		case isDirectSchemaChildKey(key):
			if err := visit.schema(valueNode, seen); err != nil {
				return err
			}
		case isSchemaMapChildKey(key):
			if err := visit.schemaMap(valueNode, seen); err != nil {
				return err
			}
		case isSchemaArrayChildKey(key):
			if err := visit.schemaArray(valueNode, seen); err != nil {
				return err
			}
		}
	}
	return nil
}

func (visit discriminatorVisitor) schemaMap(n *yaml.Node, seen map[*yaml.Node]struct{}) error {
	n = discriminatorValidationNode(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	content := utils.ResolveMergeNodes(n).Content
	for i := 1; i < len(content); i += 2 {
		if err := visit.schema(content[i], seen); err != nil {
			return err
		}
	}
	return nil
}

func (visit discriminatorVisitor) schemaArray(n *yaml.Node, seen map[*yaml.Node]struct{}) error {
	n = discriminatorValidationNode(n)
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil
	}
	for _, c := range n.Content {
		if err := visit.schema(c, seen); err != nil {
			return err
		}
	}
	return nil
}

func isDiscriminatorValidationSchemaCandidate(n *yaml.Node) bool {
	n = discriminatorValidationNode(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return false
	}
	content := utils.ResolveMergeNodes(n).Content
	for i := 0; i < len(content); i += 2 {
		keyNode := utils.NodeAlias(content[i])
		if keyNode == nil {
			continue
		}
		switch keyNode.Value {
		case "$ref", lowbase.SchemaTypeLabel, lowbase.IdLabel, lowbase.TypeLabel,
			lowbase.DiscriminatorLabel, lowbase.PropertiesLabel,
			lowbase.PatternPropertiesLabel, lowbase.DependentSchemasLabel,
			lowbase.AdditionalPropertiesLabel, lowbase.ItemsLabel,
			lowbase.PrefixItemsLabel, lowbase.ContainsLabel, lowbase.AllOfLabel,
			lowbase.AnyOfLabel, lowbase.OneOfLabel, lowbase.NotLabel,
			lowbase.IfLabel, lowbase.ThenLabel, lowbase.ElseLabel,
			lowbase.PropertyNamesLabel, lowbase.UnevaluatedItemsLabel,
			lowbase.UnevaluatedPropertiesLabel, lowbase.ContentSchemaLabel,
			"required", "enum", "const", "$defs", "definitions":
			return true
		}
	}
	return false
}

func isDirectSchemaChildKey(key string) bool {
	switch key {
	case lowbase.SchemaLabel, lowbase.ItemsLabel, lowbase.AdditionalPropertiesLabel,
		lowbase.ContainsLabel, lowbase.NotLabel, lowbase.IfLabel, lowbase.ThenLabel,
		lowbase.ElseLabel, lowbase.PropertyNamesLabel, lowbase.UnevaluatedItemsLabel,
		lowbase.UnevaluatedPropertiesLabel, lowbase.ContentSchemaLabel:
		return true
	}
	return false
}

func isSchemaMapChildKey(key string) bool {
	switch key {
	case lowbase.PropertiesLabel, lowbase.PatternPropertiesLabel,
		lowbase.DependentSchemasLabel, "$defs", "definitions":
		return true
	}
	return false
}

func isSchemaArrayChildKey(key string) bool {
	switch key {
	case lowbase.AllOfLabel, lowbase.AnyOfLabel, lowbase.OneOfLabel, lowbase.PrefixItemsLabel:
		return true
	}
	return false
}

type invalidModelBuildError struct {
	cause error
}

func (e *invalidModelBuildError) Error() string {
	if e == nil || e.cause == nil {
		return ErrInvalidModel.Error()
	}
	return e.cause.Error()
}

func (e *invalidModelBuildError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

func (e *invalidModelBuildError) Is(target error) bool {
	return target == ErrInvalidModel
}

// buildV3ModelFromBytes is a helper that parses bytes and builds a v3 model.
// Returns the model and any build errors. The model may be non-nil even when err is non-nil
// (e.g., circular reference warnings), allowing bundling to proceed with warnings.
func buildV3ModelFromBytes(bytes []byte, configuration *datamodel.DocumentConfiguration) (*v3.Document, error) {
	doc, err := libopenapi.NewDocumentWithConfiguration(bytes, configuration)
	if err != nil {
		return nil, err
	}

	v3Doc, buildErr := doc.BuildV3Model()
	if v3Doc == nil {
		return nil, &invalidModelBuildError{cause: buildErr}
	}
	// Return both model and error - caller decides how to handle warnings/errors
	return &v3Doc.Model, buildErr
}

// BundleBytes will take a byte slice of an OpenAPI specification and return a bundled version of it.
// This is useful for when you want to take a specification with external references, and you want to bundle it
// into a single document.
//
// This function will 'resolve' all references in the specification and return a single document. The resulting
// document will be a valid OpenAPI specification, containing no references.
//
// Circular references will not be resolved and will be skipped.
func BundleBytes(bytes []byte, configuration *datamodel.DocumentConfiguration) ([]byte, error) {
	model, err := buildV3ModelFromBytes(bytes, configuration)
	if model == nil {
		return nil, err
	}

	bundledBytes, e := bundleWithConfig(model, nil, configuration)
	return bundledBytes, errors.Join(err, e)
}

// BundleBytesComposed will take a byte slice of an OpenAPI specification and return a composed bundled version of it.
// this is the same as BundleBytes, but it will compose the bundling instead of inline it.
//
// Composition lifts external targets reachable from the root into its `components` section.
// Names will be preserved where possible, conflicts will dealt with by using a delimiter and appending a number.
func BundleBytesComposed(bytes []byte, configuration *datamodel.DocumentConfiguration, compositionConfig *BundleCompositionConfig) ([]byte, error) {
	doc, err := libopenapi.NewDocumentWithConfiguration(bytes, configuration)
	if err != nil {
		return nil, err
	}

	v3Doc, err := doc.BuildV3Model()
	if err != nil {
		return nil, &invalidModelBuildError{cause: err}
	}

	bundledBytes, e := compose(&v3Doc.Model, compositionConfig)
	return bundledBytes, e
}

// BundleBytesComposedWithOrigins returns a bundled spec with origin tracking for navigation.
// This enables consumers to map bundled components back to their original file locations.
func BundleBytesComposedWithOrigins(bytes []byte, configuration *datamodel.DocumentConfiguration, compositionConfig *BundleCompositionConfig) (*BundleResult, error) {
	doc, err := libopenapi.NewDocumentWithConfiguration(bytes, configuration)
	if err != nil {
		return nil, err
	}

	v3Doc, err := doc.BuildV3Model()
	if err != nil {
		return nil, &invalidModelBuildError{cause: err}
	}

	result, e := composeWithOrigins(&v3Doc.Model, compositionConfig)
	return result, e
}

// BundleDocument will take a v3.Document and return a bundled version of it.
// This is useful for when you want to take a document that has been built
// from a specification with external references, and you want to bundle it
// into a single document.
//
// This function will 'resolve' all references in the specification and return a single document. The resulting
// document will be a valid OpenAPI specification, containing no references.
//
// Circular references will not be resolved and will be skipped.
func BundleDocument(model *v3.Document) ([]byte, error) {
	return bundleWithConfig(model, nil, nil)
}

// BundleBytesWithConfig will take a byte slice of an OpenAPI specification and return a bundled version of it,
// with additional configuration options for inline bundling behavior.
//
// Use the BundleInlineConfig to enable features like ResolveDiscriminatorExternalRefs which copies external
// schemas referenced by discriminator mappings to the root document's components section.
func BundleBytesWithConfig(bytes []byte, configuration *datamodel.DocumentConfiguration, bundleConfig *BundleInlineConfig) ([]byte, error) {
	model, err := buildV3ModelFromBytes(bytes, configuration)
	if model == nil {
		return nil, err
	}

	bundledBytes, e := bundleWithConfig(model, bundleConfig, configuration)
	return bundledBytes, errors.Join(err, e)
}

// BundleDocumentWithConfig will take a v3.Document and return a bundled version of it,
// with additional configuration options for inline bundling behavior.
//
// Use the BundleInlineConfig to enable features like ResolveDiscriminatorExternalRefs which copies external
// schemas referenced by discriminator mappings to the root document's components section.
func BundleDocumentWithConfig(model *v3.Document, bundleConfig *BundleInlineConfig) ([]byte, error) {
	return bundleWithConfig(model, bundleConfig, nil)
}

// BundleCompositionConfig is used to configure the composition of OpenAPI documents when using BundleDocumentComposed.
type BundleCompositionConfig struct {
	Delimiter        string // Delimiter is used to separate clashing names. Defaults to `__`.
	StrictValidation bool   // StrictValidation will cause bundling to fail on invalid OpenAPI specs (e.g. $ref with siblings)
}

// BundleInlineConfig provides configuration options for inline bundling.
//
// Example usage:
//
//	// Inline everything including local refs
//	inlineTrue := true
//	config := &BundleInlineConfig{
//	    InlineLocalRefs: &inlineTrue,
//	}
//	bundled, err := BundleBytesWithConfig(specBytes, docConfig, config)
type BundleInlineConfig struct {
	// ResolveDiscriminatorExternalRefs when true, copies external schemas referenced
	// by discriminator mappings to the root document's components section.
	// This ensures the bundled output is valid and self-contained when discriminators
	// in external files reference other schemas in those external files.
	// Default: false (preserves existing behavior of keeping external refs as-is)
	ResolveDiscriminatorExternalRefs bool

	// InlineLocalRefs controls whether local component references are inlined during bundling.
	// When nil, falls back to DocumentConfiguration.BundleInlineRefs.
	// - false: preserve local refs like #/components/schemas/Pet (discriminator-safe, default behavior)
	// - true: inline all refs including local component refs
	// Default: nil (uses DocumentConfiguration.BundleInlineRefs)
	InlineLocalRefs *bool
}

// BundleDocumentComposed will take a v3.Document and return a composed bundled version of it. Composed means
// that external targets reachable from the root are lifted into its `components` section.
// Names will be preserved where possible, conflicts will be appended with a number. If the type of the reference cannot
// be determined, it will be added to the `components` section as a `Schema` type, a warning will be logged.
// The document model will be mutated permanently.
//
// Circular references will not be resolved and will be skipped.
func BundleDocumentComposed(model *v3.Document, compositionConfig *BundleCompositionConfig) ([]byte, error) {
	return compose(model, compositionConfig)
}

// BundleDocumentComposedWithOrigins will take a v3.Document and return a composed bundled version of it
// along with origin tracking information. This allows consumers to map bundled components back to their
// original file locations. The document model will be mutated permanently.
//
// Circular references will not be resolved and will be skipped.
func BundleDocumentComposedWithOrigins(model *v3.Document, compositionConfig *BundleCompositionConfig) (*BundleResult, error) {
	return composeWithOrigins(model, compositionConfig)
}

func compose(model *v3.Document, compositionConfig *BundleCompositionConfig) ([]byte, error) {
	result, err := composeDocument(model, compositionConfig, nil)
	if result == nil {
		return nil, err
	}
	return result.Bytes, err
}

func composeWithOrigins(model *v3.Document, compositionConfig *BundleCompositionConfig) (*BundleResult, error) {
	return composeDocument(model, compositionConfig, make(ComponentOriginMap))
}

func composeDocument(model *v3.Document, compositionConfig *BundleCompositionConfig, origins ComponentOriginMap) (*BundleResult, error) {
	if compositionConfig == nil {
		compositionConfig = &BundleCompositionConfig{
			Delimiter: "__",
		}
	} else {
		if compositionConfig.Delimiter == "" {
			compositionConfig.Delimiter = "__"
		}
		if strings.Contains(compositionConfig.Delimiter, "#") ||
			strings.Contains(compositionConfig.Delimiter, "/") {
			return nil, errors.New("composition delimiter cannot contain '#' or '/' characters")
		}
		if strings.Contains(compositionConfig.Delimiter, " ") {
			return nil, errors.New("composition delimiter cannot contain spaces")
		}
	}

	if model == nil || model.Rolodex == nil {
		return nil, errors.New("model or rolodex is nil")
	}

	rolodex := model.Rolodex
	rootIndex := rolodex.GetRootIndex()
	cf := &compositionContext{
		rootIdx:           rootIndex,
		refMap:            orderedmap.New[string, *processRef](),
		compositionConfig: compositionConfig,
		origins:           origins,
	}
	reachable := make(map[*index.Reference]*processRef)
	if err := collectComposedReferences(cf, rolodex, reachable); err != nil {
		return nil, err
	}
	rewriteExtensionRefsForComposedBundle(rolodex)

	processedNodes := orderedmap.New[string, *processRef]()
	var errs []error
	for _, ref := range cf.refMap.FromOldest() {
		err := processReference(model, ref, cf)
		errs = append(errs, err)
		processedNodes.Set(ref.mapKey, ref)
		if ref.ref != nil && ref.mapKey != ref.ref.FullDefinition {
			processedNodes.Set(ref.ref.FullDefinition, ref)
		}
	}

	// Mapping-only targets can load more indexes during discovery.
	indexes := slices.Clone(rolodex.GetIndexes())
	slices.SortFunc(indexes, func(i, j *index.SpecIndex) int {
		if i.GetSpecAbsolutePath() < j.GetSpecAbsolutePath() {
			return 1
		}
		return 0
	})

	// Remap indexed refs.
	remapIndex(rootIndex, processedNodes, reachable)

	for _, idx := range indexes {
		remapIndex(idx, processedNodes, reachable)
	}

	// Update discriminator mapping values after component names are final.
	updateDiscriminatorMappingsComposed(cf.discriminatorMappings, processedNodes, rolodex)

	// Inline anything that could not be recomposed.
	inlinedPaths := inlineRequiredRefs(cf.inlineRequired, rolodex)

	// Rewrite any remaining unindexed refs after mapping resolution loads new indexes.
	allLoadedIndexes := rolodex.GetIndexes()
	rewriteAllRefs(rootIndex, processedNodes, rolodex)
	for _, idx := range allLoadedIndexes {
		rewriteAllRefs(idx, processedNodes, rolodex)
	}

	rewriteInlinedAbsoluteRefs(rolodex, allLoadedIndexes, inlinedPaths)

	b, err := renderBundledModel(model, rootIndex)
	errs = append(errs, err)

	result := &BundleResult{
		Bytes:   b,
		Origins: cf.origins,
	}

	return result, errors.Join(errs...)
}

// rewriteInlinedAbsoluteRefs updates absolute $ref values that were resolved by
// the inline fallback after the index's normal rewrite pass has already run.
func rewriteInlinedAbsoluteRefs(rolodex *index.Rolodex, indexes []*index.SpecIndex, inlinedPaths map[string]*yaml.Node) {
	if rolodex == nil || len(inlinedPaths) == 0 {
		return
	}

	allIndexes := append([]*index.SpecIndex{}, indexes...)
	allIndexes = append(allIndexes, rolodex.GetRootIndex())
	seen := make(map[*index.SpecIndex]struct{}, len(allIndexes))

	for _, idx := range allIndexes {
		if idx == nil {
			continue
		}
		if _, ok := seen[idx]; ok {
			continue
		}
		seen[idx] = struct{}{}

		for _, seqRef := range idx.GetRawReferencesSequenced() {
			isRef, _, refVal := utils.IsNodeRefValue(seqRef.Node)
			if !isRef || !filepath.IsAbs(refVal) {
				continue
			}
			inlinedNode := inlinedPaths[refVal]
			if inlinedNode == nil {
				continue
			}
			inlineRefNode(seqRef.Node, inlinedNode)
		}
	}
}

// inlineRequiredRefs inlines refs that cannot be represented as root components.
func inlineRequiredRefs(required []*processRef, rolodex *index.Rolodex) map[string]*yaml.Node {
	inlinedPaths := make(map[string]*yaml.Node)
	if len(required) == 0 {
		return inlinedPaths
	}

	refsByDefinition := sequencedRefsByFullDefinition(rolodex)
	for _, pr := range required {
		inlinedNode := inlineProcessRef(pr)
		if inlinedNode == nil {
			continue
		}
		if pr.ref != nil {
			inlinedPaths[pr.ref.FullDefinition] = inlinedNode
		}
		inlineMatchingRefs(pr, inlinedNode, refsByDefinition)
	}
	return inlinedPaths
}

// sequencedRefsByFullDefinition buckets refs once for inlineRequiredRefs.
func sequencedRefsByFullDefinition(rolodex *index.Rolodex) map[string][]*index.Reference {
	refsByDefinition := make(map[string][]*index.Reference)
	if rolodex == nil {
		return refsByDefinition
	}

	indexes := append([]*index.SpecIndex{}, rolodex.GetIndexes()...)
	indexes = append(indexes, rolodex.GetRootIndex())
	seen := make(map[*index.SpecIndex]struct{}, len(indexes))

	for _, idx := range indexes {
		if idx == nil {
			continue
		}
		if _, ok := seen[idx]; ok {
			continue
		}
		seen[idx] = struct{}{}

		for _, seqRef := range idx.GetRawReferencesSequenced() {
			if seqRef == nil || seqRef.IsExtensionRef || seqRef.Node == nil || seqRef.FullDefinition == "" {
				continue
			}
			refsByDefinition[seqRef.FullDefinition] = append(refsByDefinition[seqRef.FullDefinition], seqRef)
		}
	}
	return refsByDefinition
}

// inlineProcessRef replaces the source ref node with its resolved target node.
func inlineProcessRef(pr *processRef) *yaml.Node {
	if pr == nil || pr.fromDiscriminator || pr.seqRef == nil || pr.seqRef.Node == nil || pr.ref == nil {
		return nil
	}

	if pr.refPointer != "" {
		uri := strings.Split(pr.refPointer, "#/")
		if len(uri) == 2 && uri[0] != "" {
			if !filepath.IsAbs(uri[0]) && !strings.HasPrefix(uri[0], "http") {
				uri[0] = utils.CheckPathOverlap(filepath.Dir(pr.idx.GetSpecAbsolutePath()), uri[0], string(os.PathSeparator))
			}
			pointerRef := pr.idx.FindComponent(context.Background(), strings.Join(uri, "#/"))
			if pointerRef == nil || pointerRef.Node == nil {
				return nil
			}
			inlineRefNode(pr.seqRef.Node, pointerRef.Node)
			return pointerRef.Node
		}
	}

	if pr.ref.Node == nil {
		return nil
	}
	inlineRefNode(pr.seqRef.Node, pr.ref.Node)
	return pr.ref.Node
}

// inlineMatchingRefs applies the same inline replacement to repeated matching refs.
func inlineMatchingRefs(pr *processRef, inlinedNode *yaml.Node, refsByDefinition map[string][]*index.Reference) {
	if pr == nil || pr.ref == nil || inlinedNode == nil || refsByDefinition == nil {
		return
	}
	key := pr.mapKey
	if key == "" {
		key = processRefMapKey(pr.ref, pr.seqRef)
	}

	for _, seqRef := range refsByDefinition[pr.ref.FullDefinition] {
		if contextualProcessRefKey(pr.ref.FullDefinition, seqRef) != key {
			continue
		}
		inlineRefNode(seqRef.Node, inlinedNode)
	}
}

// inlineRefNode replaces a $ref mapping node with its resolved target. A mapping target only
// swaps content, so the ref node keeps its own style and comments. Any other target also hands
// over its kind, tag, style and value, so a $ref to a sequence or scalar does not leave behind
// a mapping node holding sequence items.
func inlineRefNode(refNode, target *yaml.Node) {
	refNode.Content = target.Content
	if target.Kind == yaml.MappingNode {
		return
	}
	refNode.Kind = target.Kind
	refNode.Tag = target.Tag
	refNode.Style = target.Style
	refNode.Value = target.Value
	refNode.Alias = target.Alias
}

// resolveBundleInlineConfig resolves the inlineLocalRefs setting from the fallback chain:
// 1. BundleInlineConfig.InlineLocalRefs (explicit per-call)
// 2. DocumentConfiguration.BundleInlineRefs (document-wide default)
// 3. false (system default - preserve local refs)
func resolveBundleInlineConfig(bundleConfig *BundleInlineConfig, docConfig *datamodel.DocumentConfiguration) bool {
	if bundleConfig != nil && bundleConfig.InlineLocalRefs != nil {
		return *bundleConfig.InlineLocalRefs
	}
	if docConfig != nil {
		return docConfig.BundleInlineRefs
	}
	return false // system default
}

func bundleWithConfig(model *v3.Document, config *BundleInlineConfig, docConfig *datamodel.DocumentConfiguration) ([]byte, error) {
	if model == nil {
		return nil, errors.New("model cannot be nil")
	}

	inlineLocalRefs := resolveBundleInlineConfig(config, docConfig)
	renderCtx := highbase.NewInlineRenderContext()
	renderCtx.PreserveLocalComponentRefs = !inlineLocalRefs
	renderCtx.StrictCircularReferenceIdentity = true
	if model.Rolodex != nil {
		renderCtx.RootIndex = model.Rolodex.GetRootIndex()
	}

	if model.Rolodex != nil {
		resolveDiscriminatorTargets := config != nil && config.ResolveDiscriminatorExternalRefs
		if err := prepareInlineReferences(model, renderCtx, resolveDiscriminatorTargets); err != nil {
			return nil, err
		}

		// resolve extension refs before rendering (mutates model's extension nodes in-place)
		// extensions are raw yaml nodes that bypass MarshalYAMLInline()
		resolveExtensionRefs(model.Rolodex)
	}

	// render inline - discriminator mappings and circular refs are preserved via SchemaProxy.MarshalYAMLInline()
	return model.RenderInlineWithContext(renderCtx)
}

// externalSchemaRef represents an external schema that needs to be copied to the root document's components.
type externalSchemaRef struct {
	idx         *index.SpecIndex // Source index where the schema is defined
	ref         *index.Reference // The reference object
	schemaName  string           // The target name in components
	fullDef     string           // The full definition path (e.g., "/path/to/file.yaml#/components/schemas/Cat")
	originalRef string           // The original reference string (e.g., "#/components/schemas/Cat")
}

// collectExternalDiscriminatorSchemas identifies external schemas referenced by discriminators
// that need to be copied to the root document's components section.
func collectExternalDiscriminatorSchemas(rolodex *index.Rolodex, rootIdx *index.SpecIndex) []*externalSchemaRef {
	var result []*externalSchemaRef

	// Use existing infrastructure to collect pinned refs
	pinned := make(map[string]struct{})

	// Collect from all indexes (root and external)
	collectDiscriminatorMappingValues(rootIdx, rootIdx.GetRootNode(), pinned)
	for _, idx := range rolodex.GetIndexes() {
		collectDiscriminatorMappingValues(idx, idx.GetRootNode(), pinned)
	}

	// Pre-build index lookup map for O(1) lookups instead of O(N) per ref
	indexByPath := make(map[string]*index.SpecIndex)
	for _, idx := range rolodex.GetIndexes() {
		indexByPath[idx.GetSpecAbsolutePath()] = idx
	}

	rootPath := rootIdx.GetSpecAbsolutePath()

	// Convert pinned refs to externalSchemaRef structs
	for fullDef := range pinned {
		// Parse the full definition to get the original ref
		// Format: "/absolute/path/to/file.yaml#/components/schemas/SchemaName"
		parts := strings.Split(fullDef, "#")
		filePath := parts[0]
		jsonPointer := "#" + parts[1]

		// Skip if this is from the root document (not external)
		if filePath == rootPath {
			continue
		}

		// find the index for this file using pre-built map (O(1) lookup)
		sourceIdx, ok := indexByPath[filePath]
		if !ok {
			// defensive: skip if index not found (shouldn't happen with valid specs)
			continue
		}

		// find the actual reference - this was already found when pinning
		ref, _ := sourceIdx.SearchIndexForReference(jsonPointer)

		// Extract schema name from the JSON pointer
		// e.g., "#/components/schemas/Cat" -> "Cat"
		pointerParts := strings.Split(strings.TrimPrefix(parts[1], "/"), "/")
		schemaName := pointerParts[len(pointerParts)-1]

		result = append(result, &externalSchemaRef{
			idx:         sourceIdx,
			ref:         ref,
			schemaName:  schemaName,
			fullDef:     fullDef,
			originalRef: jsonPointer,
		})
	}

	return result
}

// calculateCollisionNameInline generates a unique name for a schema to avoid collisions.
// It first tries appending the source filename, then falls back to numeric suffixes.
func calculateCollisionNameInline(name, fullDef, delimiter string, existingNames map[string]bool) string {
	// Extract filename from the full definition path
	parts := strings.Split(fullDef, "#")
	filePath := parts[0]
	baseName := filepath.Base(filePath)
	// Remove extension
	baseName = strings.TrimSuffix(baseName, filepath.Ext(baseName))

	// Try filename-based name first
	candidate := fmt.Sprintf("%s%s%s", name, delimiter, baseName)
	if !existingNames[candidate] {
		return candidate
	}

	// If filename-based collision exists, try numeric suffixes
	for i := 1; ; i++ {
		candidate = fmt.Sprintf("%s%s%s%s%d", name, delimiter, baseName, delimiter, i)
		if !existingNames[candidate] {
			return candidate
		}
	}
}

func collectDiscriminatorMappingValues(idx *index.SpecIndex, n *yaml.Node, pinned map[string]struct{}) {
	if n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		n = n.Content[0]
	}

	switch n.Kind {
	case yaml.SequenceNode:
		for _, c := range n.Content {
			collectDiscriminatorMappingValues(idx, c, pinned)
		}
		return
	case yaml.MappingNode:
	default:
		return
	}

	var discriminator, oneOf, anyOf *yaml.Node

	for i := 0; i < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		switch k.Value {
		case "discriminator":
			discriminator = v
		case "oneOf":
			oneOf = v
		case "anyOf":
			anyOf = v
		}
		collectDiscriminatorMappingValues(idx, v, pinned)
	}

	if discriminator != nil {
		walkDiscriminatorMapping(idx, discriminator, pinned)
		walkUnionRefs(idx, oneOf, pinned)
		walkUnionRefs(idx, anyOf, pinned)
	}
}

func walkDiscriminatorMapping(idx *index.SpecIndex, discriminatorNode *yaml.Node, pinned map[string]struct{}) {
	if discriminatorNode.Kind != yaml.MappingNode {
		return
	}

	for i := 0; i < len(discriminatorNode.Content); i += 2 {
		if discriminatorNode.Content[i].Value == "mapping" {
			mappingNode := discriminatorNode.Content[i+1]
			if mappingNode.Kind != yaml.MappingNode {
				continue
			}

			for j := 0; j < len(mappingNode.Content); j += 2 {
				refValue := mappingNode.Content[j+1].Value

				if ref, refIdx := idx.SearchIndexForReference(refValue); ref != nil {
					fullDef := fmt.Sprintf("%s%s", refIdx.GetSpecAbsolutePath(), ref.Definition)
					pinned[fullDef] = struct{}{}
				}
			}
		}
	}
}

func walkUnionRefs(idx *index.SpecIndex, seq *yaml.Node, pinned map[string]struct{}) {
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return
	}
	for _, item := range seq.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		for i := 0; i < len(item.Content); i += 2 {
			k, v := item.Content[i], item.Content[i+1]
			if k.Value != "$ref" || v.Kind != yaml.ScalarNode {
				continue
			}
			if ref, refIdx := idx.SearchIndexForReference(v.Value); ref != nil {
				full := fmt.Sprintf("%s%s", refIdx.GetSpecAbsolutePath(), ref.Definition)
				pinned[full] = struct{}{}
			}
		}
	}
}

// collectDiscriminatorMappingNodesWithContext gathers all discriminator mapping value nodes
// along with their source index context for proper relative path resolution.
func collectDiscriminatorMappingNodesWithContext(rolodex *index.Rolodex) []*discriminatorMappingWithContext {
	var mappings []*discriminatorMappingWithContext

	collectDiscriminatorMappingNodesFromIndexWithContext(rolodex.GetRootIndex(), rolodex.GetRootIndex().GetRootNode(), &mappings)
	for _, idx := range rolodex.GetIndexes() {
		collectDiscriminatorMappingNodesFromIndexWithContext(idx, idx.GetRootNode(), &mappings)
	}

	return mappings
}

// collectDiscriminatorMappingNodesFromIndexWithContext recursively walks a YAML node tree
// to find discriminator mapping nodes, preserving the source index context.
func collectDiscriminatorMappingNodesFromIndexWithContext(idx *index.SpecIndex, n *yaml.Node, mappings *[]*discriminatorMappingWithContext) {
	walkDiscriminatorMappingNodes(n, func(value *yaml.Node) {
		*mappings = append(*mappings, &discriminatorMappingWithContext{node: value, sourceIdx: idx})
	})
}

func walkDiscriminatorMappingNodes(n *yaml.Node, yield func(*yaml.Node)) {
	if n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		n = n.Content[0]
	}

	switch n.Kind {
	case yaml.SequenceNode:
		for _, c := range n.Content {
			walkDiscriminatorMappingNodes(c, yield)
		}
		return
	case yaml.MappingNode:
	default:
		return
	}

	var discriminator *yaml.Node

	for i := 0; i < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		switch k.Value {
		case "discriminator":
			discriminator = v
		}
		walkDiscriminatorMappingNodes(v, yield)
	}

	visitDiscriminatorMappingValues(discriminator, false, yield)
}

func visitDiscriminatorMappingValues(discriminator *yaml.Node, resolveAliases bool, yield func(*yaml.Node)) {
	if resolveAliases {
		discriminator = ownDiscriminatorMappingNode(discriminator)
	}
	if discriminator == nil || discriminator.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(discriminator.Content); i += 2 {
		if discriminator.Content[i].Value != "mapping" {
			continue
		}
		mapping := discriminator.Content[i+1]
		if resolveAliases {
			mapping = ownDiscriminatorMappingNode(mapping)
		}
		if mapping == nil || mapping.Kind != yaml.MappingNode {
			continue
		}
		for j := 1; j < len(mapping.Content); j += 2 {
			yield(mapping.Content[j])
		}
	}
}

// Materialize an aliased or merged object at this use before rewriting its
// mapping values. Other uses of the same anchor keep their authored values.
func ownDiscriminatorMappingNode(n *yaml.Node) *yaml.Node {
	resolved := utils.ResolveMergeNodes(n)
	if resolved != nil && resolved != n {
		*n = *utils.CloneYAMLNodeWithFlags(resolved, utils.YAMLNodeCloneStripAnchors)
	}
	return n
}

// updateDiscriminatorMappingsComposed updates discriminator mapping references to point to composed component locations.
func updateDiscriminatorMappingsComposed(mappings []*discriminatorMappingWithContext, processedNodes *orderedmap.Map[string, *processRef], rolodex *index.Rolodex) {
	for _, mapping := range mappings {
		originalValue := utils.NodeAlias(mapping.node).Value
		if originalValue == "" {
			continue
		}

		// Skip external URLs and URNs - they should never be rewritten
		if strings.HasPrefix(originalValue, "http://") ||
			strings.HasPrefix(originalValue, "https://") ||
			strings.HasPrefix(originalValue, "urn:") {
			continue
		}

		// Use the canonicalKey and targetIdx captured before bundling mutates refs.
		// Calling SearchIndexForReference again here could return a mutated
		// ref.FullDefinition that won't match processedNodes keys.
		canonicalKey := mapping.canonicalKey
		targetIdx := mapping.targetIdx

		// If canonicalKey is empty, the mapping wasn't resolved during enqueue.
		// Try to resolve it now as a fallback.
		if canonicalKey == "" {
			ref, refIdx := mapping.sourceIdx.SearchIndexForReference(originalValue)
			if ref == nil {
				ref, refIdx = rolodex.GetRootIndex().SearchIndexForReference(originalValue)
			}
			if ref == nil || refIdx == nil {
				continue
			}
			canonicalKey = ref.FullDefinition
			targetIdx = refIdx // Use the resolved index, not mapping.sourceIdx.
		}

		// Gate rewrites on processedNodes presence.
		// Only rewrite if the target was actually composed into the bundled output.
		// This prevents dangling refs when SearchIndexForReference resolves something
		// that never made it into processedNodes (e.g., unprocessed transitive refs).
		if processedNodes.GetOrZero(canonicalKey) == nil {
			continue
		}

		// Use targetIdx (where the ref actually lives), NOT sourceIdx
		newRef := renameRef(targetIdx, canonicalKey, processedNodes)
		if newRef != originalValue {
			// Replace this use of an alias. Other uses retain the anchored string.
			if mapping.node.Kind == yaml.AliasNode {
				mapping.node.Kind = yaml.ScalarNode
				mapping.node.Tag = "!!str"
				mapping.node.Alias = nil
			}
			mapping.node.Value = newRef
		}
	}
}
