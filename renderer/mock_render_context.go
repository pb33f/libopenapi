// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package renderer

import (
	"fmt"
	"slices"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/pb33f/libopenapi/orderedmap"
)

const mockSchemaCacheRoleDefault = "schema"

type mockSchemaKey struct {
	node   *yaml.Node
	ref    string
	schema *base.Schema
}

type mockSchemaCacheKey struct {
	schema mockSchemaKey
	role   string
}

type mockRenderContext struct {
	renderer       *SchemaRenderer
	options        MockGenerationOptions
	active         map[mockSchemaKey]int
	completed      map[mockSchemaCacheKey]any
	enforceBudgets bool
	nodes          int
	props          int
	refs           int
	bytes          int
	err            error
}

func newMockRenderContext(renderer *SchemaRenderer) *mockRenderContext {
	if renderer == nil {
		renderer = CreateRendererUsingDefaultDictionary()
	}
	return &mockRenderContext{
		renderer:       renderer,
		options:        renderer.effectiveMockGenerationOptions(),
		active:         make(map[mockSchemaKey]int),
		completed:      make(map[mockSchemaCacheKey]any),
		enforceBudgets: true,
	}
}

// mockObject is an object in a mock value. Its names keep the order they were added in, which is the order the
// schema declares its properties, so a rendered mock reads as the schema does.
type mockObject = *orderedmap.Map[string, any]

func newMockObject() mockObject {
	return orderedmap.New[string, any]()
}

func (ctx *mockRenderContext) diveIntoSchema(schema *base.Schema, key string, structure mockObject, depth int) bool {
	if ctx == nil || ctx.err != nil {
		return false
	}
	if schema == nil {
		return false
	}
	if schema.Example != nil {
		example := orderedExampleValue(schema.Example)
		structure.Set(key, example)
		return ctx.noteValue(example)
	}
	if schema.Const != nil {
		value, ok := ctx.renderConst(schema.Const, depth, make(map[*yaml.Node]bool))
		if ok {
			structure.Set(key, value)
		}
		return ok
	}
	if semantic, err := semanticSchemaForTransformedRef(schema); err != nil {
		ctx.err = err
		return false
	} else if semantic != nil {
		return ctx.diveIntoSchema(semantic, key, structure, depth)
	}

	if !ctx.noteNode() {
		return false
	}

	schemaKey, cacheKey, hasSchemaKey, entered, ok := ctx.enterSchema(schema, key, structure)
	if !entered {
		return ok && ctx.err == nil
	}
	defer func() {
		ctx.leaveSchema(schemaKey, cacheKey, hasSchemaKey, structure.GetOrZero(key))
	}()

	if depth > ctx.options.MaxMockDepth {
		if ctx.enforceBudgets {
			ctx.err = &MockGenerationBudgetError{Budget: "depth", Limit: ctx.options.MaxMockDepth, Actual: depth}
			return false
		}
		structure.Set(key, mockDepthExceededPlaceholder)
		return ctx.noteValue(mockDepthExceededPlaceholder)
	}

	if slices.Contains(schema.Type, stringType) {
		return ctx.renderString(schema, key, structure)
	}

	if slices.Contains(schema.Type, numberType) ||
		slices.Contains(schema.Type, integerType) ||
		slices.Contains(schema.Type, bigIntType) ||
		slices.Contains(schema.Type, decimalType) {
		return ctx.renderNumber(schema, key, structure)
	}

	if slices.Contains(schema.Type, booleanType) {
		structure.Set(key, true)
		if !ctx.noteValue(true) {
			return false
		}
	}

	if ctx.isObjectSchema(schema) {
		return ctx.renderObject(schema, key, structure, depth)
	}

	if slices.Contains(schema.Type, arrayType) {
		return ctx.renderArray(schema, key, structure, depth)
	}

	return true
}

func semanticSchemaForTransformedRef(schema *base.Schema) (*base.Schema, error) {
	if schema == nil || schema.ParentProxy == nil || !schema.ParentProxy.IsTransformedRefWithSiblings() {
		return nil, nil
	}
	return schema.ParentProxy.BuildTransformedRefSemanticSchema(schema)
}

func (ctx *mockRenderContext) renderString(schema *base.Schema, key string, structure mockObject) bool {
	value := ctx.renderer.renderMockStringValue(schema, key, ctx.options.MaxGeneratedStringBytes)
	structure.Set(key, value)
	return ctx.noteValue(value)
}

func (ctx *mockRenderContext) renderNumber(schema *base.Schema, key string, structure mockObject) bool {
	value := ctx.renderer.renderMockNumberValue(schema)
	structure.Set(key, value)
	return ctx.noteValue(value)
}

// mergeComposition folds the value a composed schema rendered into the object being built. An object's
// properties are added in their own order, after those already there; a property named twice keeps its first
// place and takes the later value. Anything that is not an object is reported back as not merged.
func (ctx *mockRenderContext) mergeComposition(into mockObject, value any) (merged bool, ok bool) {
	switch object := value.(type) {
	case mockObject:
		for name, child := range object.FromOldest() {
			if !ctx.noteProperty(name) {
				return true, false
			}
			into.Set(name, child)
		}
		return true, true
	case map[string]any:
		for _, name := range sortedMockKeys(object) {
			if !ctx.noteProperty(name) {
				return true, false
			}
			into.Set(name, object[name])
		}
		return true, true
	}
	return false, true
}

func (ctx *mockRenderContext) renderObject(schema *base.Schema, key string, structure mockObject, depth int) bool {
	propertyMap := newMockObject()
	var compositionValue any
	hasCompositionValue := false

	if schema.Properties != nil {
		// Properties are rendered in the order the schema declares them, whether every property is rendered or
		// only the required ones. A required name the schema does not declare follows, in the order required
		// lists it.
		checkProps := orderedmap.New[string, *base.SchemaProxy]()
		everything := ctx.renderer.disableRequired || len(schema.Required) == 0
		for name, value := range schema.Properties.FromOldest() {
			if everything || slices.Contains(schema.Required, name) {
				checkProps.Set(name, value)
			}
		}
		for _, requiredProp := range schema.Required {
			if _, declared := checkProps.Get(requiredProp); !declared {
				checkProps.Set(requiredProp, schema.Properties.GetOrZero(requiredProp))
			}
		}

		for propName, propValue := range checkProps.FromOldest() {
			if !ctx.noteProperty(propName) {
				return false
			}
			if propValue == nil {
				propertyMap.Set(propName, newMockObject())
				continue
			}
			propertySchema := propValue.Schema()
			required := slices.Contains(schema.Required, propName)
			if propertySchema != nil {
				success := ctx.diveIntoSchema(propertySchema, propName, propertyMap, depth+1)
				if !success {
					if required {
						return false
					}
					propertyMap.Delete(propName)
					continue
				}
			} else if propValue.IsReference() {
				propertyMap.Set(propName, nil)
				if ctx.renderer.onUnresolvedRef != nil {
					ctx.renderer.onUnresolvedRef(propName, propValue, propValue.GetBuildError())
				}
			} else {
				propertyMap.Set(propName, newMockObject())
			}
		}
	}

	if schema.AllOf != nil {
		allOfMap := newMockObject()
		for _, allOfSchema := range schema.AllOf {
			allOfCompiled := allOfSchema.Schema()
			if allOfCompiled == nil {
				if ctx.renderer.onUnresolvedRef != nil {
					ctx.renderer.onUnresolvedRef(allOfType, allOfSchema, allOfSchema.GetBuildError())
				}
				continue
			}
			if !ctx.diveIntoSchema(allOfCompiled, allOfType, allOfMap, depth+1) {
				return false
			}
			if value, ok := allOfMap.Get(allOfType); ok {
				merged, within := ctx.mergeComposition(propertyMap, value)
				if !within {
					return false
				}
				if !merged {
					compositionValue = value
					hasCompositionValue = true
				}
			}
		}
	}

	if schema.DependentSchemas != nil {
		dependentSchemasMap := newMockObject()
		for k, dependentSchema := range schema.DependentSchemas.FromOldest() {
			if propertyMap.GetOrZero(k) == nil {
				continue
			}
			dependentSchemaCompiled := dependentSchema.Schema()
			if dependentSchemaCompiled == nil {
				if ctx.renderer.onUnresolvedRef != nil {
					ctx.renderer.onUnresolvedRef(k, dependentSchema, dependentSchema.GetBuildError())
				}
				continue
			}
			if !ctx.diveIntoSchema(dependentSchemaCompiled, k, dependentSchemasMap, depth+1) {
				return false
			}
			target, isObject := propertyMap.GetOrZero(k).(mockObject)
			dependent, hasObject := dependentSchemasMap.GetOrZero(k).(mockObject)
			if isObject && hasObject {
				for i, v := range dependent.FromOldest() {
					target.Set(i, v)
				}
			}
		}
	}

	oneOfSuccess := true
	for _, oneOfSchema := range schema.OneOf {
		oneOfSuccess = false
		oneOfMap := newMockObject()
		oneOfCompiled := oneOfSchema.Schema()
		if oneOfCompiled == nil {
			if ctx.renderer.onUnresolvedRef != nil {
				ctx.renderer.onUnresolvedRef(oneOfType, oneOfSchema, oneOfSchema.GetBuildError())
			}
			continue
		}
		if !ctx.diveIntoSchema(oneOfCompiled, oneOfType, oneOfMap, depth+1) {
			continue
		}
		if value, ok := oneOfMap.Get(oneOfType); ok {
			merged, within := ctx.mergeComposition(propertyMap, value)
			if !within {
				return false
			}
			if !merged {
				compositionValue = value
				hasCompositionValue = true
			}
		}
		oneOfSuccess = true
		break
	}
	if !oneOfSuccess {
		return false
	}

	anyOfSuccess := true
	for _, anyOfSchema := range schema.AnyOf {
		anyOfSuccess = false
		anyOfMap := newMockObject()
		anyOfCompiled := anyOfSchema.Schema()
		if anyOfCompiled == nil {
			if ctx.renderer.onUnresolvedRef != nil {
				ctx.renderer.onUnresolvedRef(anyOfType, anyOfSchema, anyOfSchema.GetBuildError())
			}
			continue
		}
		if !ctx.diveIntoSchema(anyOfCompiled, anyOfType, anyOfMap, depth+1) {
			continue
		}
		if value, ok := anyOfMap.Get(anyOfType); ok {
			merged, within := ctx.mergeComposition(propertyMap, value)
			if !within {
				return false
			}
			if !merged {
				compositionValue = value
				hasCompositionValue = true
			}
		}
		anyOfSuccess = true
		break
	}
	if !anyOfSuccess {
		return false
	}

	if propertyMap.Len() == 0 && hasCompositionValue {
		structure.Set(key, compositionValue)
		return ctx.noteValue(compositionValue)
	}
	structure.Set(key, propertyMap)
	return ctx.noteValue(propertyMap)
}

func (ctx *mockRenderContext) renderArray(schema *base.Schema, key string, structure mockObject, depth int) bool {
	itemsSchema := schema.Items
	if itemsSchema == nil || !itemsSchema.IsA() {
		return true
	}

	var minItems int64 = 1
	if schema.MinItems != nil {
		minItems = *schema.MinItems
	}

	renderedItems := []any{}
	for i := int64(0); i < minItems; i++ {
		itemMap := newMockObject()
		itemsSchemaCompiled := itemsSchema.A.Schema()
		if itemsSchemaCompiled == nil {
			if ctx.renderer.onUnresolvedRef != nil {
				ctx.renderer.onUnresolvedRef(itemsType, itemsSchema.A, itemsSchema.A.GetBuildError())
			}
			renderedItems = append(renderedItems, nil)
			break
		}
		if !ctx.diveIntoSchema(itemsSchemaCompiled, itemsType, itemMap, depth+1) {
			renderedItems = []any{}
			break
		}
		if multipleItems, ok := itemMap.GetOrZero(itemsType).([]any); ok {
			renderedItems = multipleItems
		} else {
			renderedItems = append(renderedItems, itemMap.GetOrZero(itemsType))
		}
	}
	structure.Set(key, renderedItems)
	return ctx.noteValue(renderedItems)
}

func (ctx *mockRenderContext) isObjectSchema(schema *base.Schema) bool {
	return slices.Contains(schema.Type, objectType) ||
		(schema.Properties != nil && schema.Properties.Len() > 0) ||
		schema.AllOf != nil ||
		(schema.DependentSchemas != nil && schema.DependentSchemas.Len() > 0) ||
		schema.OneOf != nil ||
		schema.AnyOf != nil
}

func (ctx *mockRenderContext) enterSchema(schema *base.Schema, key string, structure mockObject) (mockSchemaKey, mockSchemaCacheKey, bool, bool, bool) {
	schemaKey, ok := ctx.schemaKey(schema)
	if !ok {
		return mockSchemaKey{}, mockSchemaCacheKey{}, false, true, true
	}
	cacheKey := mockSchemaCacheKey{schema: schemaKey, role: mockCacheRole(key)}
	if cached, found := ctx.completed[cacheKey]; found {
		copied := copyMockValue(cached)
		structure.Set(key, copied)
		_ = ctx.noteValue(copied)
		return schemaKey, cacheKey, true, false, true
	}
	if ctx.active[schemaKey] > 0 {
		return schemaKey, cacheKey, true, false, false
	}
	if schema.ParentProxy != nil && schema.ParentProxy.IsReference() && !ctx.noteRefExpansion() {
		return schemaKey, cacheKey, true, false, false
	}
	ctx.active[schemaKey]++
	return schemaKey, cacheKey, true, true, true
}

func (ctx *mockRenderContext) leaveSchema(schemaKey mockSchemaKey, cacheKey mockSchemaCacheKey, hasSchemaKey bool, value any) {
	if !hasSchemaKey {
		return
	}
	if count := ctx.active[schemaKey]; count <= 1 {
		delete(ctx.active, schemaKey)
	} else {
		ctx.active[schemaKey] = count - 1
	}
	if ctx.err == nil && value != nil {
		ctx.completed[cacheKey] = copyMockValue(value)
	}
}

func mockCacheRole(key string) string {
	switch key {
	case itemsType, allOfType, oneOfType, anyOfType:
		return key
	default:
		return mockSchemaCacheRoleDefault
	}
}

func (ctx *mockRenderContext) schemaKey(schema *base.Schema) (mockSchemaKey, bool) {
	if schema == nil {
		return mockSchemaKey{}, false
	}
	if low := schema.GoLow(); low != nil && low.RootNode != nil {
		return mockSchemaKey{node: low.RootNode}, true
	}
	if schema.ParentProxy != nil && schema.ParentProxy.IsReference() {
		if ref := schema.ParentProxy.GetReference(); ref != "" {
			return mockSchemaKey{ref: ref}, true
		}
	}
	return mockSchemaKey{schema: schema}, true
}

func (ctx *mockRenderContext) noteNode() bool {
	ctx.nodes++
	return ctx.checkBudget("nodes", ctx.options.MaxMockNodes, ctx.nodes)
}

func (ctx *mockRenderContext) noteProperty(name string) bool {
	ctx.props++
	ctx.bytes += len(name) + 4
	return ctx.checkBudget("properties", ctx.options.MaxMockProperties, ctx.props) &&
		ctx.checkBudget("bytes", ctx.options.MaxMockBytes, ctx.bytes)
}

func (ctx *mockRenderContext) noteRefExpansion() bool {
	ctx.refs++
	return ctx.checkBudget("ref expansions", ctx.options.MaxMockRefExpansions, ctx.refs)
}

func (ctx *mockRenderContext) noteValue(value any) bool {
	ctx.bytes += estimatedMockValueBytes(value)
	return ctx.checkBudget("bytes", ctx.options.MaxMockBytes, ctx.bytes)
}

func (ctx *mockRenderContext) checkBudget(name string, limit int, actual int) bool {
	if ctx.err != nil {
		return false
	}
	if !ctx.enforceBudgets {
		return true
	}
	if limit <= 0 || actual <= limit {
		return true
	}
	ctx.err = &MockGenerationBudgetError{Budget: name, Limit: limit, Actual: actual}
	return false
}

func copyMockValue(value any) any {
	switch v := value.(type) {
	case mockObject:
		if v == nil {
			return v
		}
		copied := newMockObject()
		for key, child := range v.FromOldest() {
			copied.Set(key, copyMockValue(child))
		}
		return copied
	case map[string]any:
		copied := make(map[string]any, len(v))
		for key, child := range v {
			copied[key] = copyMockValue(child)
		}
		return copied
	case []any:
		copied := make([]any, len(v))
		for i, child := range v {
			copied[i] = copyMockValue(child)
		}
		return copied
	default:
		return value
	}
}

func estimatedMockValueBytes(value any) int {
	switch v := value.(type) {
	case nil:
		return 4
	case string:
		return len(v) + 2
	case mockConstString:
		return len(v) + 2
	case []any:
		return 2 + len(v)*2
	case map[string]any:
		return 2 + len(v)*4
	case mockObject:
		return 2 + orderedmap.Len(v)*4
	case bool:
		return 5
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return 20
	case float32, float64:
		return 24
	default:
		return len(fmt.Sprint(v))
	}
}
