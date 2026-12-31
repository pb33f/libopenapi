// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"context"
	"iter"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low"
	"github.com/pb33f/libopenapi/datamodel/low/base"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/utils"
)

// Each document comparison shares one lazy usage map per side across its workers.
// Standalone comparisons have no document context.
type documentComparison struct {
	indexes                 *comparisonIndexes
	rules                   *BreakingRulesConfig
	document                *documentScores
	pairInOrder             bool // pair composition entries without scoring them, throughout the document
	omitUses                bool
	schemaExtensionBreaking func(*base.Schema, *base.Schema, *Change) bool
}

type comparisonIndexes struct {
	examples    *exampleDeclarations
	left, right lazyContract
	external    *externalComparison
	// share the JSON mode across workers. Pairing can suppress use records
	// locally without copying the entire options struct into each comparison.
	useDetail UseDetail
}

type lazyContract struct {
	idx      *index.SpecIndex
	original bool
	once     sync.Once
	graph    *contractIndex
	schemas  func() map[string]*base.SchemaProxy
}

// Look up declarations in the model being compared. The index can still
// contain components that failed to build and cannot report their own edits.
func componentDeclarations(doc *v3.Document) func() map[string]*base.SchemaProxy {
	if doc.Components.IsEmpty() || doc.Components.Value == nil || doc.Components.Value.Schemas.Value == nil {
		return nil
	}
	schemas := doc.Components.Value.Schemas.Value
	return sync.OnceValue(func() map[string]*base.SchemaProxy {
		byName := make(map[string]*base.SchemaProxy, schemas.Len())
		for name, schema := range schemas.FromOldest() {
			byName[name.Value] = schema.Value
		}
		return byName
	})
}

// Only bare local references can defer to the declaration. Some proxies keep
// the authored reference node, while others already point at the resolved node.
func (l *lazyContract) ownsSchema(p *base.SchemaProxy) bool {
	if l.schemas == nil || l.idx == nil || p.GetIndex() != l.idx {
		return false
	}
	ref := p.GetReferenceNode()
	if ref == nil || len(ref.Content) != 2 {
		return false
	}
	const prefix = "#/components/schemas/"
	name, ok := strings.CutPrefix(p.GetReference(), prefix)
	if !ok {
		return false
	}
	declarations := l.schemas()
	for range len(declarations) {
		target := declarations[index.DecodeJSONPointerToken(name)]
		if target == nil {
			return false
		}
		if !target.IsReference() {
			return p.GetValueNode() == ref || p.GetValueNode() == target.GetValueNode()
		}
		name, ok = strings.CutPrefix(target.GetReference(), prefix)
		if !ok || len(target.GetReferenceNode().Content) != 2 {
			return false
		}
	}
	return false
}

func (l *lazyContract) load() *contractIndex {
	l.once.Do(func() {
		l.graph = indexContract(l.idx)
		l.graph.original = l.original
	})
	return l.graph
}

func newDocumentComparison(left, right *v3.Document) documentComparison {
	return documentComparison{
		rules: GetActiveBreakingRulesConfig(),
		indexes: &comparisonIndexes{
			examples: newExampleDeclarations(left, right),
			left:     lazyContract{idx: left.Index, original: true, schemas: componentDeclarations(left)},
			right:    lazyContract{idx: right.Index, schemas: componentDeclarations(right)},
		},
	}
}

func (d documentComparison) release() {
	d.indexes.left.graph.release()
	d.indexes.right.graph.release()
}

func (d documentComparison) compareSchemas(l, r *base.SchemaProxy) *SchemaChanges {
	return schemaComparison{documentComparison: d}.compareFromStart(l, r, false)
}

type schemaDirection uint8

const (
	requestSchema schemaDirection = 1 << iota
	responseSchema
	sharedSchema = requestSchema | responseSchema
)

type schemaUsage map[*yaml.Node]schemaDirection

func (d documentComparison) exclusively(l, r *base.SchemaProxy, direction schemaDirection) bool {
	return d.indexes != nil && l != nil && r != nil &&
		d.indexes.left.load().direction(l) == direction && d.indexes.right.load().direction(r) == direction
}

// requiredAdditionRule checks a closed response's declared names once, even when many become required.
func (d documentComparison) requiredAdditionRule(l, r *base.SchemaProxy, old, next *base.Schema) func(string) bool {
	breaking := BreakingAdded(CompSchema, PropRequired)
	if !breaking || !d.exclusively(l, r, responseSchema) {
		return func(string) bool { return breaking }
	}
	if !restrictsProperties(old.AdditionalProperties.Value) && !restrictsProperties(old.UnevaluatedProperties.Value) {
		return func(string) bool { return false }
	}
	// Existing properties were already accepted by the old object. For dictionary keys,
	// compare the rest of the contract once: patterns or applicators can admit new fields.
	declared := make(map[string]bool)
	for key := range old.Properties.Value.KeysFromOldest() {
		declared[key.Value] = true
	}
	otherChanges := sync.OnceValue(func() bool {
		view := copySchemaPublicFields(old)
		view.Required = next.Required
		return view.Hash() != next.Hash()
	})
	return func(name string) bool { return !declared[name] && otherChanges() }
}

func restrictsProperties(rule *base.SchemaDynamicValue[*base.SchemaProxy, bool]) bool {
	return rule != nil && (rule.IsA() || !rule.B)
}

// A ref use can be narrower than the target it describes. Require proof for both.
func (usage schemaUsage) direction(proxy *base.SchemaProxy) schemaDirection {
	d := usage[utils.NodeAlias(proxy.GetValueNode())]
	if d != 0 && proxy.IsReference() {
		resolved, _, err, _ := low.LocateRefEnd(proxy.GetContext(), proxy.GetReferenceNode(), proxy.GetIndex(), 0)
		target := usage[utils.NodeAlias(resolved)]
		if err != nil || target == 0 {
			return 0
		}
		return d | target
	}
	return d
}

type usageObject uint8

const (
	pathItemObject usageObject = iota
	operationObject
	callbackObject
	payloadObject // parameter, header, request body, response, media type or encoding
	schemaObject
)

type usageWalker struct {
	graph   *contractIndex
	edge    useEdge
	index   *index.SpecIndex
	visited [schemaObject + 1]schemaUsage
	// droppedVisited holds the visits made inside keywords the model drops next to a $ref, which are not the same visits
	// as the ones made elsewhere: a oneOf in them is shared.
	droppedVisited [schemaObject + 1]schemaUsage
	targets        map[string]*yaml.Node
	fallbacks      map[*index.SpecIndex]*dynamicScopes
	mapped         externalReferences
	unknown        bool
	// nullable adds null to the types of a schema. Only OpenAPI 3.0 defines it, so it is kept when the version is unknown.
	nullable bool
	// siblings applies the keywords next to $ref as well. OpenAPI 3.1 does, and the schema model only reads them that
	// way with TransformSiblingRefs, so without both only the referenced schema counts.
	siblings bool
	// dropped counts the keywords being walked that the model drops next to a $ref.
	dropped int
	// throughDropped is set once the walk reaches a schema through keywords the model drops next to a $ref, and
	// madeExclusive once it keeps the direction of the branches of a oneOf. unreadRef is set at a $ref whose value is an
	// alias, which the model does not resolve: it fails to build the operation that has one, so it is not known what else
	// it leaves out.
	throughDropped, madeExclusive, unreadRef bool
	// sharedUnions shares the branches of every oneOf, as before.
	sharedUnions bool
	// inPlaceRefs and droppedRefs hold the directions in which a schema with a $ref was walked where the model reads the
	// keywords next to it, and where it drops them. The first does not cover the second, so a schema reached both ways is
	// walked again as dropped, whichever way comes first.
	inPlaceRefs, droppedRefs map[*yaml.Node]schemaDirection
}

func walkSchemaUsage(idx *index.SpecIndex, graph *contractIndex) schemaUsage {
	if idx == nil || idx.GetRootNode() == nil || graph == nil && len(idx.GetAllSchemaIds()) != 0 {
		return nil
	}
	root := idx.GetRootNode()
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		root = root.Content[0]
	}
	version, known := idx.ResolveDocumentVersion()
	walk := func(sharedUnions bool) *usageWalker {
		w := &usageWalker{
			index:        idx,
			nullable:     !known || version < 3.1,
			siblings:     known && version >= 3.1 && idx.GetConfig() != nil && idx.GetConfig().TransformSiblingRefs,
			sharedUnions: sharedUnions,
		}
		if graph != nil && !sharedUnions {
			w.graph = graph
			w.visited = graph.visited
			w.targets = graph.local
			graph.nullable = w.nullable
		}
		if w.targets == nil {
			w.targets = make(map[string]*yaml.Node)
			for i := range w.visited {
				w.visited[i] = make(schemaUsage)
			}
		}
		for key, value := range usageFields(root) {
			w.edge = useEdge{key: key}
			switch key {
			case v3.JSONSchemaDialectLabel:
				if !knownUsageDialect(value) {
					w.unknown = true
					if graph != nil {
						graph.unsupported = true
					}
					return w
				}
			case v3.PathsLabel:
				w.openAPIEntries(value, pathItemObject, requestSchema)
			case v3.WebhooksLabel:
				w.each(value, pathItemObject, responseSchema)
			}
		}
		return w
	}
	w := walk(false)
	// The direction-only replay below cannot follow external mappings.
	// Never treat a partial replay as proof for dropped or aliased refs.
	if w.unknown || w.mapped.byIndex != nil && (w.throughDropped || w.unreadRef) {
		return nil
	}
	usage := w.usage()
	// The walk follows the keywords the model drops next to a $ref, as it did before. That did not matter while every
	// oneOf was shared. A schema reached through them must still keep the direction it had then, so when both happen the
	// document is walked again with every oneOf shared, and only what that reaches through those keywords is added.
	// Nothing tells what the model leaves out around a $ref whose value is an alias, so there all of that walk counts.
	if w.madeExclusive && (w.throughDropped || w.unreadRef) {
		// the first walk already checked reachability. Replay only changes union directions.
		shared := walk(true)
		additional := shared.droppedVisited[schemaObject]
		if w.unreadRef {
			additional = shared.usage()
		}
		for node, dir := range additional {
			usage[node] |= dir
		}
	}
	return usage
}

// usage returns the direction of each schema that was walked.
func (w *usageWalker) usage() schemaUsage {
	usage := w.visited[schemaObject]
	for node, dir := range w.droppedVisited[schemaObject] {
		usage[node] |= dir
	}
	return usage
}

func usageFields(node *yaml.Node) iter.Seq2[string, *yaml.Node] {
	return mappingFields(node, true)
}

// keywordFields yields the keywords of a schema the way the schema model finds them, by the text of the key. An alias
// used as a key is not the keyword it points to, unlike for usageFields.
func keywordFields(node *yaml.Node) iter.Seq2[string, *yaml.Node] {
	return mappingFields(node, false)
}

func mappingFields(node *yaml.Node, resolveKeys bool) iter.Seq2[string, *yaml.Node] {
	return func(yield func(string, *yaml.Node) bool) {
		node = utils.ResolveMergeNodes(node)
		if node == nil || node.Kind != yaml.MappingNode {
			return
		}
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			if resolveKeys {
				key = utils.NodeAlias(key)
			}
			if !yield(key.Value, node.Content[i+1]) {
				return
			}
		}
	}
}

// Paths and Responses allow extension fields alongside their entries.
func (w *usageWalker) openAPIEntries(node *yaml.Node, object usageObject, dir schemaDirection) {
	for key, value := range usageFields(node) {
		if !strings.HasPrefix(key, "x-") {
			w.edge.name = key
			w.walk(value, object, dir)
		}
	}
}

// each visits the members of an OpenAPI map or array without interpreting their names as keywords.
func (w *usageWalker) each(node *yaml.Node, object usageObject, dir schemaDirection) {
	node = utils.NodeAlias(node)
	if node.Kind == yaml.SequenceNode {
		for i, item := range node.Content {
			if w.graph != nil {
				w.edge.name = strconv.Itoa(i)
			}
			w.walk(item, object, dir)
		}
		return
	}
	for name, value := range usageFields(node) {
		w.edge.name = name
		w.walk(value, object, dir)
	}
}

func (w *usageWalker) walk(node *yaml.Node, object usageObject, dir schemaDirection) {
	w.walkReached(node, object, dir, false)
}

// walkReached walks node, which referenced tells is reached through a reference rather than written in place.
func (w *usageWalker) walkReached(node *yaml.Node, object usageObject, dir schemaDirection, referenced bool) {
	aliased := node != nil && node.Kind == yaml.AliasNode
	node = utils.NodeAlias(node)
	if (w.unknown && w.graph == nil) || node == nil || node.Kind != yaml.MappingNode {
		return
	}
	var vertex *useVertex
	if w.graph != nil {
		// Record the incoming edge even on a cache hit. Descendants of a shared
		// declaration need only one expansion for all the paths that reach it.
		w.graph.aliases = w.graph.aliases || aliased
		vertex = w.graph.link(node, w.edge)
		prior := w.edge
		defer func() { w.edge = prior }()
	}
	if object == schemaObject && w.dropped > 0 {
		w.throughDropped = true
	}
	// The schema model drops the keywords next to a $ref without TransformSiblingRefs, when it reaches the schema through
	// a $ref, and for an alias in a list. Next to the $ref of anything other than a schema, such as a response or a path
	// item, it always drops them. The walk still follows them, as before, and records that it did. In OpenAPI 3.0 the
	// model still reads them where the schema is written, so treating them as dropped there only shares more unions.
	droppedContext := object != schemaObject || !w.siblings || referenced || aliased
	visited := w.visited[object]
	if w.dropped > 0 {
		if w.droppedVisited[object] == nil {
			w.droppedVisited[object] = make(schemaUsage)
		}
		visited = w.droppedVisited[object]
	}
	if prior, seen := visited[node]; seen && prior&dir == dir {
		// A walk that read the keywords next to a $ref does not cover one that drops them.
		if !droppedContext || w.inPlaceRefs[node]&dir != dir || w.droppedRefs[node]&dir == dir {
			return
		}
	}
	visited[node] |= dir
	sameInstance := dir
	hasRef := false
	if object == schemaObject {
		if merged := utils.ResolveMergeNodes(node); merged != node {
			// keep the authored location while inspecting inherited assertions
			// in both walks. The index may expand the same mapping separately.
			visited[node] = sharedSchema
			node = merged
		}
		for key, value := range usageFields(node) {
			switch key {
			// A field declared by a subschema can bypass its parent's unevaluatedProperties rule.
			case v3.UnevaluatedPropertiesLabel:
				if !(utils.IsNodeBoolValue(value) && utils.NodeAlias(value).Value == "true") {
					sameInstance = sharedSchema
					// A branch can be required for its annotations even when
					// another branch accepts the same object.
					if vertex != nil {
						vertex.checksEvaluation = true
						vertex.unsafeScope = vertex.unsafeScope || node != vertex.node
					}
				}
			case v3.DiscriminatorLabel, v3.DynamicRefLabel, "$recursiveRef", "$id":
				// resource and dispatch rules affect this subtree only.
				dir, sameInstance = sharedSchema, sharedSchema
				if vertex != nil {
					visited[vertex.node] |= sharedSchema
				}
			case v3.RefLabel:
				hasRef = true
			}
		}
	} else {
		hasRef = usageField(node, v3.RefLabel) != nil
	}
	// A $ref without other keywords has nothing to drop.
	hasRef = hasRef && len(node.Content) > 2
	dropped := droppedContext && hasRef
	if hasRef {
		refs := &w.inPlaceRefs
		if dropped {
			refs = &w.droppedRefs
		}
		if *refs == nil {
			*refs = make(map[*yaml.Node]schemaDirection)
		}
		(*refs)[node] |= dir
	}
	for key, value := range usageFields(node) {
		if w.graph != nil {
			w.edge = useEdge{parent: vertex, key: key, object: object}
			if object == schemaObject {
				switch key {
				case "$id":
					if !isSchemaRoot(w.index, node) {
						vertex.nestedResource = true
						if !simpleShape(node, "$id", "$defs", v3.SchemaDialectLabel, v3.TypeLabel, v3.RequiredLabel, v3.PropertiesLabel) {
							vertex.unsafeScope = true
						}
					}
				case v3.DynamicRefLabel, "$recursiveRef", v3.DiscriminatorLabel:
					vertex.unsafeScope = true
				case v3.SchemaDialectLabel:
					vertex.unsafeScope = vertex.unsafeScope || !knownUsageDialect(value)
				}
			}
		}
		if vertex != nil && object == schemaObject && (key == v3.DynamicRefLabel || key == "$recursiveRef") {
			// a dynamic lookup can still select its static fallback. Keep
			// every reachable use conservative, including nested fields.
			ref := utils.NodeAlias(value).Value
			w.edge.name, w.edge.key = ref, v3.RefLabel
			if target, owner := w.fallbackTarget(value, ref); target != nil {
				if owner == w.index {
					w.walkReached(target, schemaObject, sharedSchema, true)
				} else {
					w.walkExternalTarget(value, target, owner, schemaObject, sharedSchema)
				}
			}
			continue
		}
		if key == v3.RefLabel {
			ref := utils.NodeAlias(value).Value
			w.edge.name = ref
			// The model does not resolve a $ref whose value is an alias, so the walk reaches what the model does not.
			if value.Kind == yaml.AliasNode {
				w.unreadRef = true
			}
			if target := w.localTarget(ref); target != nil {
				if w.graph != nil {
					w.graph.targets[value] = target
				}
				w.walkReached(target, object, sameInstance, true)
				continue
			}
			if w.graph != nil && utils.IsExternalRef(ref) {
				// Only a bare schema reference transfers the full direction
				// proof across documents. Keep walking siblings for placement.
				w.unknown = w.unknown || object != schemaObject || hasRef
				w.walkMapped(value, ref, object, sameInstance)
				if object == schemaObject && w.siblings {
					continue
				}
			} else {
				w.unknown = true
			}
			return
		}
		if dropped {
			w.dropped++
		}
		switch object {
		case pathItemObject, operationObject:
			w.operationField(key, value, dir)
		case callbackObject:
			if !strings.HasPrefix(key, "x-") {
				w.walk(value, pathItemObject, dir)
			}
		case payloadObject:
			switch key {
			case v3.SchemaLabel, v3.ItemSchemaLabel:
				w.walk(value, schemaObject, dir)
			case v3.ContentLabel, v3.HeadersLabel, v3.EncodingLabel, v3.PrefixEncodingLabel:
				w.each(value, payloadObject, dir)
			case v3.ItemEncodingLabel:
				w.walk(value, payloadObject, dir)
			}
		case schemaObject:
			w.schemaField(key, value, dir, sameInstance)
		}
		if dropped {
			w.dropped--
		}
	}
}

func (w *usageWalker) operationField(key string, value *yaml.Node, inherited schemaDirection) {
	switch {
	case utils.IsHttpVerb(key) || key == v3.QueryLabel:
		w.walk(value, operationObject, inherited)
	case key == v3.AdditionalOperationsLabel:
		w.each(value, operationObject, inherited)
	case key == v3.ParametersLabel:
		w.each(value, payloadObject, inherited)
	case key == v3.RequestBodyLabel:
		w.walk(value, payloadObject, inherited)
	case key == v3.ResponsesLabel:
		w.openAPIEntries(value, payloadObject, inherited^sharedSchema)
	case key == v3.CallbacksLabel:
		// The recipient initiates the callback, reversing the request and response roles.
		w.each(value, callbackObject, inherited^sharedSchema)
	}
}

func (w *usageWalker) schemaField(key string, value *yaml.Node, dir, sameInstance schemaDirection) {
	switch key {
	case v3.AnyOfLabel:
		w.walkUnion(value, sameInstance, w.graph != nil && w.exclusiveBranches(value))
	case v3.AllOfLabel, v3.DependentSchemasLabel:
		if key == v3.AllOfLabel && sameInstance != sharedSchema {
			// a dynamic conjunct can constrain fields declared by its peers.
			for _, branch := range utils.NodeAlias(value).Content {
				if usageField(branch, v3.DynamicRefLabel) != nil || usageField(branch, "$recursiveRef") != nil {
					sameInstance = sharedSchema
					break
				}
			}
		}
		w.each(value, schemaObject, sameInstance)
	case v3.ThenLabel, v3.ElseLabel:
		w.walk(value, schemaObject, sameInstance)
	case v3.PropertiesLabel, v3.PatternPropertiesLabel, v3.PrefixItemsLabel:
		w.each(value, schemaObject, dir)
	case v3.ItemsLabel, v3.AdditionalPropertiesLabel, v3.UnevaluatedPropertiesLabel,
		v3.UnevaluatedItemsLabel, v3.PropertyNamesLabel, base.ContentSchemaLabel:
		w.walk(value, schemaObject, dir)
	// Narrowing a predicate can widen the enclosing schema (or change which branch matches).
	case v3.NotLabel, v3.IfLabel, v3.ContainsLabel:
		w.walk(value, schemaObject, sharedSchema)
	case v3.OneOfLabel:
		// A oneOf rejects an instance that matches more than one branch, so changing one branch can change what the
		// union accepts in the opposite direction: widening a branch can make an instance match a second one, and
		// narrowing it can leave an instance that matched two branches with only one. Branches that no instance can
		// match at the same time cannot interfere with each other, so they keep the direction, as with anyOf.
		// An input and an output can share a union whose branches are disjoint.
		exclusive := !w.sharedUnions && (sameInstance != sharedSchema || w.graph != nil) && w.exclusiveBranches(value)

		if exclusive && sameInstance != sharedSchema {
			w.madeExclusive = true
			w.each(value, schemaObject, sameInstance)
		} else {
			w.walkUnion(value, sharedSchema, exclusive)
		}
	case v3.SchemaDialectLabel:
		if !knownUsageDialect(value) {
			w.unknown = true
		}
	case v3.DiscriminatorLabel, v3.DynamicRefLabel, "$recursiveRef", "$id":
		if w.graph == nil && !w.sharedUnions {
			w.unknown = true
		}
	}
}

// exclusiveBranches reports whether no instance can match two of the branches, so that exclusivity does not depend
// on what a branch contains. That holds for a single branch and for branches that accept different types.
func (w *usageWalker) exclusiveBranches(branches *yaml.Node) bool {
	branches = utils.NodeAlias(branches)
	if branches.Kind != yaml.SequenceNode {
		return false
	}
	if len(branches.Content) == 1 {
		return true
	}
	var seen typeSet
	for _, branch := range branches.Content {
		types, ok := w.instanceTypes(branch)
		if !ok || seen&types != 0 {
			return false
		}
		seen |= types
	}
	return true
}

// typeSet is a set of the instance types of JSON Schema, one bit for each.
type typeSet uint8

const (
	nullType typeSet = 1 << iota
	booleanType
	objectType
	arrayType
	stringType
	integerType
	// numberType includes integerType: every integer is a number, so the two overlap.
	numberType = 1<<iota | integerType
)

// typeBit returns the set of a type name. A type name outside the types of JSON Schema cannot be compared with another one.
func typeBit(name string) (typeSet, bool) {
	switch name {
	case "null":
		return nullType, true
	case "boolean":
		return booleanType, true
	case "object":
		return objectType, true
	case "array":
		return arrayType, true
	case "string":
		return stringType, true
	case "integer":
		return integerType, true
	case "number":
		return numberType, true
	}
	return 0, false
}

// instanceTypes returns an upper bound of the JSON types a schema accepts. OpenAPI 3.0 ignores the siblings of $ref, so
// only the referenced schema counts there. In 3.1 they apply as well, so a type next to a reference narrows the bound.
// That only holds for the schema itself, written in place: the schema model reads a schema it reaches through a $ref
// as the target of its own $ref, without the type next to it, and does the same with an alias in a list.
// It reports false when it cannot tell: no type along the references, a type that cannot be read, a reference that
// cannot be resolved, a cycle of references, or types along the references that have nothing in common, which is more
// likely a mistake than a schema that accepts nothing. The same goes for the boolean schema false.
func (w *usageWalker) instanceTypes(node *yaml.Node) (typeSet, bool) {
	var bound typeSet
	bounded := false
	followed := make([]*yaml.Node, 0, 8)
	aliased := node != nil && node.Kind == yaml.AliasNode
	for {
		node = utils.NodeAlias(node)
		// The boolean schema true accepts every instance, like {}, so it narrows nothing.
		if utils.IsNodeBoolValue(node) {
			if accepts, _ := strconv.ParseBool(node.Value); accepts {
				return bound, bounded && bound != 0
			}
		}
		if node.Kind != yaml.MappingNode || slices.Contains(followed, node) {
			return 0, false
		}
		followed = append(followed, node)
		var declared *yaml.Node
		ref := ""
		nullable := false
		for key, value := range keywordFields(node) {
			switch key {
			case v3.TypeLabel:
				declared = utils.NodeAlias(value)
			case v3.RefLabel:
				// The model does not resolve a $ref whose value is an alias.
				if value.Kind == yaml.AliasNode {
					return 0, false
				}
				ref = utils.NodeAlias(value).Value
			case v3.NullableLabel:
				// Read it as the schema model does: a YAML boolean, in any spelling that YAML accepts.
				if utils.IsNodeBoolValue(value) {
					nullable, _ = strconv.ParseBool(utils.NodeAlias(value).Value)
				}
			}
		}
		if declared != nil && (ref == "" || (w.siblings && len(followed) == 1 && !aliased)) {
			types, ok := w.declaredTypes(declared, nullable)
			if !ok {
				return 0, false
			}
			// Nothing restricts the types before the first declaration.
			if bounded {
				bound &= types
			} else {
				bound, bounded = types, true
			}
		}
		if ref == "" {
			return bound, bounded && bound != 0
		}
		if node = w.localTarget(ref); node == nil {
			// A loaded external declaration can prove two branch types
			// disjoint. Never resolve a further pointer in the wrong file.
			if w.index == nil || !utils.IsExternalRef(ref) {
				return 0, false
			}
			target := w.mapped.lookup(w.index)[ref]
			if target == nil || target.Node == nil || usageField(target.Node, v3.RefLabel) != nil {
				return 0, false
			}
			node = target.Node
		}
	}
}

// declaredTypes returns the JSON types of a type declaration, or false when it cannot be read.
func (w *usageWalker) declaredTypes(declared *yaml.Node, nullable bool) (typeSet, bool) {
	var types typeSet
	switch {
	// The schema model only reads a single type from a YAML string, so `type: null` declares no type at all.
	case utils.IsNodeStringValue(declared):
		bit, ok := typeBit(declared.Value)
		if !ok {
			return 0, false
		}
		types = bit
	case declared.Kind == yaml.SequenceNode && len(declared.Content) > 0:
		for _, item := range declared.Content {
			bit, ok := typeBit(utils.NodeAlias(item).Value)
			if !ok {
				return 0, false
			}
			types |= bit
		}
	default:
		return 0, false
	}
	// OpenAPI 3.0 adds null with nullable. In 3.1 nullable means nothing.
	if nullable && w.nullable {
		types |= nullType
	}
	return types, true
}

// usageField returns the value of one field of a mapping, or nil when the mapping does not have it.
func usageField(node *yaml.Node, name string) *yaml.Node {
	for key, value := range usageFields(node) {
		if key == name {
			return value
		}
	}
	return nil
}

// Other dialects may introduce applicators that the OpenAPI schema walk cannot follow.
func knownUsageDialect(value *yaml.Node) bool {
	switch strings.TrimSuffix(utils.NodeAlias(value).Value, "#") {
	case utils.SchemaSource, "https://spec.openapis.org/oas/3.1/dialect/base", "https://spec.openapis.org/oas/3.2/dialect/base":
		return true
	}
	return false
}

func (w *usageWalker) localTarget(ref string) *yaml.Node {
	if node := w.targets[ref]; node != nil {
		return node
	}
	if strings.HasPrefix(ref, "#/") {
		if target := w.index.FindComponentInRoot(context.Background(), ref); target != nil {
			w.targets[ref] = target.Node
			return target.Node
		}
	}
	return nil
}

// dynamic lookups may only follow a static fallback in an already loaded
// resource. Resolve the URI before choosing a file, even for identical text.
func (w *usageWalker) fallbackTarget(value *yaml.Node, ref string) (*yaml.Node, *index.SpecIndex) {
	base := w.dynamicScopes(w.index).bases[value]
	if base == "" {
		base = w.index.GetSpecAbsolutePath()
	}
	// fragment-only references keep the registered resource name. Parsing
	// a relative $id as a retrieval URL would add a leading slash.
	resolved := base + ref
	if !strings.HasPrefix(ref, "#") {
		// in-memory documents can register a relative $id verbatim. Only
		// use the retrieval base when the document has no such resource.
		resource, _ := index.SplitRefFragment(ref)
		if cfg := w.index.GetConfig(); base == "" && cfg != nil && w.index.GetSchemaById(resource) == nil {
			if cfg.BaseURL != nil {
				base = strings.TrimSuffix(cfg.BaseURL.String(), "/") + "/"
			} else if cfg.AllowFileLookup {
				dir, _ := filepath.Abs(cfg.BasePath)
				base = dir + string(filepath.Separator)
			}
		}
		var err error
		resolved, err = index.ResolveRefAgainstSchemaId(ref, &index.SchemaIdScope{BaseUri: base})
		if err != nil {
			return nil, nil
		}
	}
	location, fragment := index.SplitRefFragment(resolved)
	owner := w.index
	if location != owner.GetSpecAbsolutePath() && owner.GetSchemaById(location) == nil {
		owner = w.mapped.owner(owner, location)
		if owner == nil {
			return nil, nil
		}
	}
	name, err := url.PathUnescape(fragment)
	if err != nil {
		return nil, nil
	}
	if len(name) > 1 && !strings.HasPrefix(name, "#/") {
		return w.dynamicScopes(owner).anchors[location+name], owner
	}
	// a pointer inside a resource is relative to that resource's root.
	// never retry an unresolved pointer against the enclosing document.
	var target *index.Reference
	if location != owner.GetSpecAbsolutePath() {
		target = owner.ResolveRefViaSchemaId(resolved)
	} else if owner != w.index || strings.HasPrefix(name, "#/") {
		target = owner.FindComponentInRoot(context.Background(), fragment)
	}
	if target != nil {
		return target.Node, owner
	}
	return nil, nil
}

type dynamicScopes struct {
	bases   map[*yaml.Node]string
	anchors map[string]*yaml.Node
}

// anchor names and relative references share the nearest enclosing $id.
// index these scopes lazily, once per document with a dynamic lookup.
func (w *usageWalker) dynamicScopes(idx *index.SpecIndex) *dynamicScopes {
	if cached := w.fallbacks[idx]; cached != nil {
		return cached
	}
	if w.fallbacks == nil {
		w.fallbacks = make(map[*index.SpecIndex]*dynamicScopes)
	}
	resources := make(map[string]string)
	for _, entry := range idx.GetAllSchemaIds() {
		resources[entry.DefinitionPath] = entry.GetKey()
	}
	scopes := &dynamicScopes{bases: make(map[*yaml.Node]string), anchors: make(map[string]*yaml.Node)}
	for _, schema := range idx.GetAllSchemas() {
		for key, value := range keywordFields(schema.Node) {
			switch key {
			case v3.AnchorLabel, v3.DynamicAnchorLabel, v3.DynamicRefLabel, "$recursiveRef":
				base := idx.GetSpecAbsolutePath()
				for path := schema.Definition; path != ""; {
					if uri := resources[path]; uri != "" {
						base = uri
						break
					}
					i := strings.LastIndexByte(path, '/')
					if i < 0 {
						break
					}
					path = path[:i]
				}
				if key == v3.AnchorLabel || key == v3.DynamicAnchorLabel {
					scopes.anchors[base+"#"+utils.NodeAlias(value).Value] = schema.Node
				} else {
					scopes.bases[value] = base
				}
			}
		}
	}
	w.fallbacks[idx] = scopes
	return scopes
}

// Follow only references already resolved by the owning index. An authored
// pointer in an external file is relative to that file, never to the API root.
// Missing and ambiguous targets cannot establish an exclusive direction.
func (w *usageWalker) walkMapped(value *yaml.Node, ref string, object usageObject, dir schemaDirection) {
	target := w.mapped.lookup(w.index)[ref]
	if target == nil || target.Index == nil || target.Node == nil || target.Index.GetRootNode() == nil {
		w.unknown = true
		return
	}
	if w.mapped.checked != target.Index {
		// ResolveDocumentVersion may inherit the entry document's version.
		// Require the external document itself to declare compatible semantics.
		w.mapped.checked = target.Index
		root := target.Index.GetRootNode()
		if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
			root = root.Content[0]
		}
		version := usageField(root, v3.OpenAPILabel)
		dialect := usageField(root, v3.JSONSchemaDialectLabel)
		compatible := version != nil && (w.nullable && strings.HasPrefix(version.Value, "3.0.") ||
			!w.nullable && (strings.HasPrefix(version.Value, "3.1.") || strings.HasPrefix(version.Value, "3.2.")))
		w.mapped.uncertain = !compatible || dialect != nil && !knownUsageDialect(dialect)
	}
	if w.mapped.uncertain {
		dir = sharedSchema
	}
	w.walkExternalTarget(value, target.Node, target.Index, object, dir)
}

func (w *usageWalker) walkExternalTarget(value, node *yaml.Node, owner *index.SpecIndex, object usageObject, dir schemaDirection) {
	w.graph.targets[value] = node
	previous, local := w.index, w.targets
	w.index, w.targets = owner, make(map[string]*yaml.Node)
	w.walkReached(node, object, dir, true)
	w.index, w.targets = previous, local
}

type externalReferences struct {
	checked   *index.SpecIndex
	uncertain bool
	byIndex   map[*index.SpecIndex]map[string]*index.Reference
	owners    map[string]*index.SpecIndex
}

func (m *externalReferences) owner(idx *index.SpecIndex, location string) *index.SpecIndex {
	if m.owners == nil && idx.GetRolodex() != nil {
		m.owners = make(map[string]*index.SpecIndex)
		for _, owner := range idx.GetRolodex().GetIndexes() {
			m.owners[owner.GetSpecAbsolutePath()] = owner
		}
	}
	return m.owners[location]
}

func (m *externalReferences) lookup(idx *index.SpecIndex) map[string]*index.Reference {
	if refs := m.byIndex[idx]; refs != nil {
		return refs
	}
	if m.byIndex == nil {
		m.byIndex = make(map[*index.SpecIndex]map[string]*index.Reference)
	}
	refs := make(map[string]*index.Reference)
	m.byIndex[idx] = refs
	// The index maps a resolved address once, even if several different
	// relative references reached it. Bind those spellings only within
	// the same document, schema resource and fragment.
	type address struct{ base, full string }
	resolved := make(map[address]*index.Reference)
	bind := func(raw string, target *index.Reference) {
		if prev, ok := refs[raw]; ok && (prev == nil || prev.Node != target.Node) {
			refs[raw] = nil
			return
		}
		refs[raw] = target
	}
	for _, pair := range idx.GetMappedReferencesSequenced() {
		if pair == nil || pair.OriginalReference == nil || pair.Reference == nil {
			continue
		}
		key := pair.OriginalReference.RawRef
		if !utils.IsExternalRef(key) {
			continue
		}
		target := pair.Reference
		// A previously loaded file can supply the target node without its
		// index. Recover the owner from the same rolodex without reopening
		// the file or mutating the shared reference.
		if target.Index == nil && idx.GetRolodex() != nil {
			location, _, _ := strings.Cut(target.FullDefinition, "#")
			if owner := m.owner(idx, location); owner != nil {
				target = &index.Reference{Node: target.Node, Index: owner, Path: target.Path}
			}
		}
		bind(key, target)
		src := pair.OriginalReference
		if src.FullDefinition != "" {
			addr := address{src.SchemaIdBase, src.FullDefinition}
			if prior, ok := resolved[addr]; ok && (prior == nil || prior.Node != target.Node) {
				resolved[addr] = nil
			} else {
				resolved[addr] = target
			}
		}
	}
	for _, src := range idx.GetRawReferencesSequenced() {
		if src != nil && utils.IsExternalRef(src.RawRef) {
			if target := resolved[address{src.SchemaIdBase, src.FullDefinition}]; target != nil {
				bind(src.RawRef, target)
			}
		}
	}
	return refs
}

func isSchemaRoot(idx *index.SpecIndex, node *yaml.Node) bool {
	root := idx.GetRootNode()
	return root == node || root != nil && root.Kind == yaml.DocumentNode && len(root.Content) == 1 && root.Content[0] == node
}
