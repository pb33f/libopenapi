// Copyright 2023 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package renderer

import (
	"errors"
	"fmt"
	"github.com/pb33f/go-yaml"
	"io"
	"math/rand"
	"os"
	"regexp/syntax"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/lucasjones/reggen"
	"github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/pb33f/libopenapi/orderedmap"
)

const (
	rootType         = "rootType"
	stringType       = "string"
	numberType       = "number"
	integerType      = "integer"
	bigIntType       = "bigint"
	decimalType      = "decimal"
	booleanType      = "boolean"
	objectType       = "object"
	arrayType        = "array"
	int32Type        = "int32"
	floatType        = "float"
	doubleType       = "double"
	byteType         = "byte"
	binaryType       = "binary"
	passwordType     = "password"
	dateType         = "date"
	dateTimeType     = "date-time"
	timeType         = "time"
	emailType        = "email"
	hostnameType     = "hostname"
	ipv4Type         = "ipv4"
	ipv6Type         = "ipv6"
	uriType          = "uri"
	uriReferenceType = "uri-reference"
	uuidType         = "uuid"
	allOfType        = "allOf"
	anyOfType        = "anyOf"
	oneOfType        = "oneOf"
	itemsType        = "items"

	mockDepthExceededPlaceholder = "too deep to continue rendering..."

	// DefaultMaxPatternRepeatBudget is the default regex repeat budget used when generating string mocks from patterns.
	DefaultMaxPatternRepeatBudget = 32

	// DefaultMaxGeneratedStringBytes is the default byte ceiling for each generated string mock value.
	DefaultMaxGeneratedStringBytes = 4096

	// DefaultMaxMockDepth is the default maximum recursive schema depth for generated mocks.
	DefaultMaxMockDepth = 100

	// DefaultMaxMockNodes is the default maximum number of schema nodes visited for a generated mock.
	DefaultMaxMockNodes = 10000

	// DefaultMaxMockProperties is the default maximum number of object properties rendered for a generated mock.
	DefaultMaxMockProperties = 5000

	// DefaultMaxMockRefExpansions is the default maximum number of reference expansions for a generated mock.
	DefaultMaxMockRefExpansions = 2000

	// DefaultMaxMockBytes is the default approximate generated mock byte budget before serialization.
	DefaultMaxMockBytes = 1024 * 1024

	// letterBytes is used to generate random words when no dictionary is configured.
	letterBytes = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
)

// ErrMockGenerationBudgetExceeded is wrapped by errors caused by configured mock generation budgets.
var ErrMockGenerationBudgetExceeded = errors.New("mock generation budget exceeded")

// UnresolvedRefHandler is called when a $ref property cannot be resolved during rendering.
type UnresolvedRefHandler func(propertyName string, proxy *base.SchemaProxy, err error)

// SchemaRenderer generates mock values from schemas, examples and schema constraints.
//
// When a dictionary is configured, it is used as the source for generated words.
type SchemaRenderer struct {
	words           []string
	disableRequired bool
	rand            *rand.Rand
	seeded          bool
	onUnresolvedRef UnresolvedRefHandler
	mockOptions     MockGenerationOptions
}

// seededTime is the instant a seeded renderer renders date and time formats from, so they
// stay the same between runs. It is in UTC so the output does not depend on the host's zone.
var seededTime = time.Date(2025, time.January, 1, 12, 0, 0, 0, time.UTC)

// MockGenerationBudgetError describes which mock generation budget was exceeded.
type MockGenerationBudgetError struct {
	// Budget is the name of the budget that was exceeded.
	Budget string
	// Limit is the configured budget value.
	Limit int
	// Actual is the observed value that exceeded the limit.
	Actual int
}

func (e *MockGenerationBudgetError) Error() string {
	if e == nil {
		return ErrMockGenerationBudgetExceeded.Error()
	}
	return fmt.Sprintf("%s: %s budget exceeded: %d > %d",
		ErrMockGenerationBudgetExceeded, e.Budget, e.Actual, e.Limit)
}

// Unwrap returns ErrMockGenerationBudgetExceeded for errors.Is checks.
func (e *MockGenerationBudgetError) Unwrap() error {
	return ErrMockGenerationBudgetExceeded
}

// MockGenerationOptions controls how much work the renderer may spend generating mock values.
//
// Zero or negative values use the package defaults. OpenAPI schema constraints such as maxLength are still used as
// validity hints, but they are not treated as permission to perform unbounded generation work.
type MockGenerationOptions struct {
	// MaxPatternRepeatBudget limits the repeat budget passed to regex-based string generation.
	MaxPatternRepeatBudget int
	// MaxGeneratedStringBytes limits the final size of generated string values.
	MaxGeneratedStringBytes int
	// MaxMockDepth limits recursive schema depth while building mock structures.
	MaxMockDepth int
	// MaxMockNodes limits the number of schema nodes visited while building a mock.
	MaxMockNodes int
	// MaxMockProperties limits the number of object properties rendered while building a mock.
	MaxMockProperties int
	// MaxMockRefExpansions limits the number of $ref schema expansions while building a mock.
	MaxMockRefExpansions int
	// MaxMockBytes limits approximate mock structure size before serialization. What is inside an example, or a
	// schema that was rendered earlier in the mock, does not count towards it, but a mock with all of that counted
	// is limited to 16 times as much.
	MaxMockBytes int
}

// SetUnresolvedRefHandler sets a callback that is invoked when a $ref cannot be resolved during rendering.
func (wr *SchemaRenderer) SetUnresolvedRefHandler(handler UnresolvedRefHandler) {
	wr.onUnresolvedRef = handler
}

// SetMockGenerationOptions sets work and output budgets for generated mock values.
//
// Zero or negative option values are replaced with the package defaults.
func (wr *SchemaRenderer) SetMockGenerationOptions(options MockGenerationOptions) {
	wr.mockOptions = normalizeMockGenerationOptions(options)
}

// CreateRendererUsingDictionary creates a SchemaRenderer using a custom dictionary file.
//
// The location of a text file with one word per line is expected.
func CreateRendererUsingDictionary(dictionaryLocation string) *SchemaRenderer {
	words := ReadDictionary(dictionaryLocation)
	return &SchemaRenderer{
		words:       words,
		rand:        rand.New(rand.NewSource(time.Now().UnixNano())),
		mockOptions: normalizeMockGenerationOptions(MockGenerationOptions{}),
	}
}

// CreateRendererUsingDefaultDictionary creates a SchemaRenderer using the default dictionary file.
//
// The default dictionary is located at /usr/share/dict/words on most systems.
// Windows users need to use CreateRendererUsingDictionary to specify a custom dictionary.
func CreateRendererUsingDefaultDictionary() *SchemaRenderer {
	wr := new(SchemaRenderer)
	wr.words = defaultDictionary.load()
	wr.rand = rand.New(rand.NewSource(time.Now().UnixNano()))
	wr.mockOptions = normalizeMockGenerationOptions(MockGenerationOptions{})
	return wr
}

// RenderSchema renders a schema into a value that can be serialized as JSON or YAML.
//
// RenderSchema preserves its historical best-effort behavior. Use RenderSchemaWithError to enforce and inspect mock
// generation work budget failures. A schema that comes to more than a hundred megabytes is cut short: lists stop
// growing, and "too large to continue rendering..." takes the place of each schema that is left.
func (wr *SchemaRenderer) RenderSchema(schema *base.Schema) any {
	return wr.renderSchemaBestEffort(schema)
}

// RenderSchemaWithError renders a schema into a value that can be serialized as JSON or YAML.
//
// If mock generation exceeds a configured work budget, the returned error wraps ErrMockGenerationBudgetExceeded.
func (wr *SchemaRenderer) RenderSchemaWithError(schema *base.Schema) (any, error) {
	return wr.renderSchema(schema)
}

func (wr *SchemaRenderer) renderSchema(schema *base.Schema) (any, error) {
	return wr.renderSchemaWithBudgets(schema, true)
}

func (wr *SchemaRenderer) renderSchemaBestEffort(schema *base.Schema) any {
	rendered, _ := wr.renderSchemaWithBudgets(schema, false)
	return rendered
}

func (wr *SchemaRenderer) renderSchemaWithBudgets(schema *base.Schema, enforceBudgets bool) (any, error) {
	value, _, err := wr.renderSchemaWithPresence(schema, enforceBudgets)
	return plainMockValue(value), err
}

// renderSchemaWithPresence distinguishes an explicit null from a schema that produced no value. An object in the
// value it returns is an ordered map, its names in the order the schema declares them; RenderSchema gives the same
// value as plain Go maps.
func (wr *SchemaRenderer) renderSchemaWithPresence(schema *base.Schema, enforceBudgets bool) (any, bool, error) {
	structure := newMockObject()
	ctx := newMockRenderContextWithBudgets(wr, enforceBudgets)
	if !ctx.diveIntoSchema(schema, rootType, structure, 0) {
		return nil, false, ctx.err
	}
	value, present := structure.Get(rootType)
	return value, present, nil
}

// DisableRequiredCheck disables required-property filtering when rendering a schema.
//
// When disabled, all properties are rendered, not just required properties.
// https://github.com/pb33f/libopenapi/issues/200
func (wr *SchemaRenderer) DisableRequiredCheck() {
	wr.disableRequired = true
}

// SetSeed sets a specific seed for the random number generator used by this renderer.
// This is useful for generating deterministic mocks for testing purposes.
//
// Once a seed is set, date and time formats render from a fixed instant instead of the clock.
func (wr *SchemaRenderer) SetSeed(seed int64) {
	wr.rand = rand.New(rand.NewSource(seed))
	wr.seeded = true
}

func (wr *SchemaRenderer) now() time.Time {
	if wr.seeded {
		return seededTime
	}
	return time.Now()
}

// DiveIntoSchema renders a schema into structure at key.
//
// Examples are preferred. If no examples are available, the renderer generates a value from the schema type, format
// and pattern. A schema that is too large is cut short as it is by RenderSchema.
func (wr *SchemaRenderer) DiveIntoSchema(schema *base.Schema, key string, structure map[string]any, visited map[string]bool, depth int) bool {
	return wr.diveIntoSchema(schema, key, structure, visited, depth, newMockTotal(wr.effectiveMockGenerationOptions(), false))
}

func (wr *SchemaRenderer) diveIntoSchema(schema *base.Schema, key string, structure map[string]any, visited map[string]bool, depth int, total *mockTotal) bool {
	if schema == nil {
		return false
	}
	if total.full() {
		structure[key] = mockTooLargePlaceholder
		return true
	}
	total.bytes += mockNodeBytes
	if schema.Example != nil {
		example := total.example(schema.Example, func(node *yaml.Node) (value any) {
			_ = node.Decode(&value)
			return value
		})
		total.bytes += example.bytes
		structure[key] = plainMockValue(example.value)
		return true
	}
	if schema.Const != nil {
		ctx := newMockRenderContext(wr)
		value, ok := ctx.renderConst(schema.Const, depth, make(map[*yaml.Node]bool))
		total.bytes += ctx.total.bytes
		if ok {
			structure[key] = plainMockValue(value)
		}
		return ok
	}
	if semantic, err := semanticSchemaForTransformedRef(schema); err != nil {
		return false
	} else if semantic != nil {
		return wr.diveIntoSchema(semantic, key, structure, visited, depth, total)
	}

	// Prevent unbounded recursion on deeply nested schemas.
	if depth > 100 {
		structure[key] = mockDepthExceededPlaceholder
		return true
	}

	// render out a string.
	if slices.Contains(schema.Type, stringType) {
		options := wr.effectiveMockGenerationOptions()
		value := wr.renderMockStringValue(schema, key, options.MaxGeneratedStringBytes, total)
		total.bytes += wholeMockValueBytes(value)
		structure[key] = value
		return true
	}

	// handle numbers
	if slices.Contains(schema.Type, numberType) ||
		slices.Contains(schema.Type, integerType) ||
		slices.Contains(schema.Type, bigIntType) ||
		slices.Contains(schema.Type, decimalType) {

		value := wr.renderMockNumberValue(schema)
		total.bytes += wholeMockValueBytes(value)
		structure[key] = value
		return true
	}

	// handle booleans
	if slices.Contains(schema.Type, booleanType) {
		structure[key] = true
	}

	// handle objects
	if slices.Contains(schema.Type, objectType) || (schema.Properties != nil && schema.Properties.Len() > 0) ||
		schema.AllOf != nil || (schema.DependentSchemas != nil && schema.DependentSchemas.Len() > 0) || schema.OneOf != nil || schema.AnyOf != nil {

		if schema.ParentProxy.IsReference() {
			if visited[schema.ParentProxy.GetReference()] {
				return false
			}
			visited[schema.ParentProxy.GetReference()] = true
		}

		properties := schema.Properties
		propertyMap := make(map[string]any)
		var compositionValue any
		hasCompositionValue := false

		if properties != nil {
			// check if this schema has required properties, if so, then only render required props, if not
			// render everything in the schema.
			checkProps := orderedmap.New[string, *base.SchemaProxy]()
			if wr.disableRequired || len(schema.Required) == 0 {
				for name, value := range properties.FromOldest() {
					checkProps.Set(name, value)
				}
			}

			for _, requiredProp := range schema.Required {
				checkProps.Set(requiredProp, properties.GetOrZero(requiredProp))
			}

			for propName, propValue := range checkProps.FromOldest() {
				total.bytes += len(propName) + 4
				// propValue is nil when a required property is listed but absent from the
				// properties map. Emit {} to preserve existing behavior.
				if propValue == nil {
					propertyMap[propName] = make(map[string]any)
					continue
				}
				propertySchema := propValue.Schema()
				required := slices.Contains(schema.Required, propName)
				if propertySchema != nil {
					success := wr.diveIntoSchema(propertySchema, propName, propertyMap, copyMap(visited), depth+1, total)
					if !success {
						if required {
							return false
						}
						delete(propertyMap, propName)
						continue
					}
				} else if propValue.IsReference() {
					// Emit null for unresolved $ref properties and notify the callback.
					propertyMap[propName] = nil
					if wr.onUnresolvedRef != nil {
						wr.onUnresolvedRef(propName, propValue, propValue.GetBuildError())
					}
				} else {
					// Emit {} for non-reference properties with no schema to preserve existing behavior.
					propertyMap[propName] = make(map[string]any)
				}
			}
		}

		// handle allOf
		allOf := schema.AllOf
		if allOf != nil {
			allOfMap := make(map[string]any)
			for _, allOfSchema := range allOf {
				allOfCompiled := allOfSchema.Schema()
				if allOfCompiled == nil {
					if wr.onUnresolvedRef != nil {
						wr.onUnresolvedRef(allOfType, allOfSchema, allOfSchema.GetBuildError())
					}
					continue
				}
				success := wr.diveIntoSchema(allOfCompiled, allOfType, allOfMap, copyMap(visited), depth+1, total)
				if !success {
					return false
				}

				if value, ok := allOfMap[allOfType]; ok {
					if m, ok := value.(map[string]any); ok {
						for k, v := range m {
							propertyMap[k] = v
						}
					} else {
						compositionValue = value
						hasCompositionValue = true
					}
				}
			}
		}

		// handle dependentSchemas
		dependentSchemas := schema.DependentSchemas
		if dependentSchemas != nil {
			dependentSchemasMap := make(map[string]any)
			for k, dependentSchema := range dependentSchemas.FromOldest() {
				// only map if the property exists
				if propertyMap[k] != nil {
					dependentSchemaCompiled := dependentSchema.Schema()
					if dependentSchemaCompiled == nil {
						if wr.onUnresolvedRef != nil {
							wr.onUnresolvedRef(k, dependentSchema, dependentSchema.GetBuildError())
						}
						continue
					}
					success := wr.diveIntoSchema(dependentSchemaCompiled, k, dependentSchemasMap, copyMap(visited), depth+1, total)
					if !success {
						return false
					}
					// only an object can take properties, and only an object has any to give.
					target, isObject := propertyMap[k].(map[string]any)
					dependent, hasObject := dependentSchemasMap[k].(map[string]any)
					if isObject && hasObject {
						for i, v := range dependent {
							target[i] = v
						}
					}
				}
			}
		}

		// handle oneOf
		oneOf := schema.OneOf
		oneOfSuccess := true
		for _, oneOfSchema := range oneOf {
			oneOfSuccess = false
			oneOfMap := make(map[string]any)
			oneOfCompiled := oneOfSchema.Schema()
			if oneOfCompiled == nil {
				if wr.onUnresolvedRef != nil {
					wr.onUnresolvedRef(oneOfType, oneOfSchema, oneOfSchema.GetBuildError())
				}
				continue
			}
			success := wr.diveIntoSchema(oneOfCompiled, oneOfType, oneOfMap, copyMap(visited), depth+1, total)
			if !success {
				continue
			}
			if value, ok := oneOfMap[oneOfType]; ok {
				if m, ok := value.(map[string]any); ok {
					for k, v := range m {
						propertyMap[k] = v
					}
				} else {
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

		// handle anyOf
		anyOfSuccess := true
		anyOf := schema.AnyOf
		for _, anyOfSchema := range anyOf {
			anyOfSuccess = false
			anyOfMap := make(map[string]any)
			anyOfCompiled := anyOfSchema.Schema()
			if anyOfCompiled == nil {
				if wr.onUnresolvedRef != nil {
					wr.onUnresolvedRef(anyOfType, anyOfSchema, anyOfSchema.GetBuildError())
				}
				continue
			}
			success := wr.diveIntoSchema(anyOfCompiled, anyOfType, anyOfMap, copyMap(visited), depth+1, total)
			if !success {
				continue
			}
			if value, ok := anyOfMap[anyOfType]; ok {
				if m, ok := value.(map[string]any); ok {
					for k, v := range m {
						propertyMap[k] = v
					}
				} else {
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

		if len(propertyMap) == 0 && hasCompositionValue {
			structure[key] = compositionValue
			return true
		}

		structure[key] = propertyMap
		return true
	}

	if slices.Contains(schema.Type, arrayType) {

		// an array needs an items schema
		itemsSchema := schema.Items
		if itemsSchema != nil {
			// otherwise the items value is a schema, so we need to dive into it
			if itemsSchema.IsA() {

				// check if the schema contains a minItems value and render up to that number.
				var minItems int64 = 1
				if schema.MinItems != nil {
					minItems = *schema.MinItems
				}

				renderedItems := []any{}
				// build up the array
				for i := int64(0); i < minItems && !total.full(); i++ {
					itemMap := make(map[string]any)
					itemsSchemaCompiled := itemsSchema.A.Schema()

					if itemsSchemaCompiled == nil {
						if wr.onUnresolvedRef != nil {
							wr.onUnresolvedRef(itemsType, itemsSchema.A, itemsSchema.A.GetBuildError())
						}
						renderedItems = append(renderedItems, nil)
						break
					}

					success := wr.diveIntoSchema(itemsSchemaCompiled, itemsType, itemMap, copyMap(visited), depth+1, total)
					if !success {
						// to do handle minItems correctly
						renderedItems = []any{}
						break
					}

					if multipleItems, ok := itemMap[itemsType].([]any); ok {
						renderedItems = multipleItems
					} else {
						renderedItems = append(renderedItems, itemMap[itemsType])
					}
				}
				structure[key] = renderedItems
				return true
			}
		}
	}

	return true
}

func normalizeMockGenerationOptions(options MockGenerationOptions) MockGenerationOptions {
	if options.MaxPatternRepeatBudget <= 0 {
		options.MaxPatternRepeatBudget = DefaultMaxPatternRepeatBudget
	}
	if options.MaxGeneratedStringBytes <= 0 {
		options.MaxGeneratedStringBytes = DefaultMaxGeneratedStringBytes
	}
	if options.MaxMockDepth <= 0 {
		options.MaxMockDepth = DefaultMaxMockDepth
	}
	if options.MaxMockNodes <= 0 {
		options.MaxMockNodes = DefaultMaxMockNodes
	}
	if options.MaxMockProperties <= 0 {
		options.MaxMockProperties = DefaultMaxMockProperties
	}
	if options.MaxMockRefExpansions <= 0 {
		options.MaxMockRefExpansions = DefaultMaxMockRefExpansions
	}
	if options.MaxMockBytes <= 0 {
		options.MaxMockBytes = DefaultMaxMockBytes
	}
	return options
}

func (wr *SchemaRenderer) effectiveMockGenerationOptions() MockGenerationOptions {
	if wr == nil {
		return normalizeMockGenerationOptions(MockGenerationOptions{})
	}
	return normalizeMockGenerationOptions(wr.mockOptions)
}

func (wr *SchemaRenderer) generatePatternString(pattern string, schemaMaxLength int64, hasSchemaMaxLength bool, total *mockTotal) (generated string, err error) {
	if total.steps > maxMockPatternSteps {
		return "", fmt.Errorf("the patterns take more than %d steps to generate", maxMockPatternSteps)
	}
	// reggen panics when a pattern allows no character that it would print, such as any but ASCII.
	defer func() {
		if failed := recover(); failed != nil {
			err = fmt.Errorf("no string can be generated: %v", failed)
		}
	}()
	options := wr.effectiveMockGenerationOptions()
	repeatBudget := options.MaxPatternRepeatBudget
	if hasSchemaMaxLength && schemaMaxLength > 0 && schemaMaxLength < int64(repeatBudget) {
		repeatBudget = int(schemaMaxLength)
	}
	// reggen.Generate seeds a new generator from the clock on every call, which
	// would make pattern-derived strings random even after SetSeed. Drawing the
	// seed from wr.rand keeps them part of the renderer's own stream.
	generator, err := reggen.NewGenerator(pattern)
	if err != nil {
		return "", err
	}
	repeatBudget, steps, err := patternRepeatBudget(pattern, repeatBudget)
	if err != nil {
		return "", err
	}
	total.steps += steps
	generator.SetSeed(wr.rand.Int63())

	return truncateStringBytes(generator.Generate(repeatBudget), options.MaxGeneratedStringBytes), nil
}

// maxPatternSteps bounds the characters and repeats that generating a string from a pattern can take. Repeats inside
// one another multiply: with 32 of each, nine deep, a pattern of 40 characters asks for 35 trillion. Three deep and
// ordinary is within the bound, and is generated as it always was. The generator adds one character at a time to
// what it has, so the time grows with the square of the steps, and what it makes is cut to MaxGeneratedStringBytes.
const maxPatternSteps = 1 << 16

// patternRepeatBudget lowers a repeat budget as far as a pattern needs. A string made with fewer repeats matches the
// pattern just as well. A pattern that is too much without any repeats of its own choosing is an error, as is one that
// cannot be read. It reports the steps as well.
func patternRepeatBudget(pattern string, repeatBudget int) (int, int, error) {
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return 0, 0, err
	}
	repeatBudget = min(repeatBudget, maxPatternSteps)
	for {
		steps := patternSteps(parsed, repeatBudget)
		if steps <= maxPatternSteps {
			return repeatBudget, steps, nil
		}
		if repeatBudget == 1 {
			return 0, 0, fmt.Errorf("pattern takes more than %d steps to generate", maxPatternSteps)
		}
		repeatBudget /= 2
	}
}

// patternSteps is the most steps a pattern can take, or one more than maxPatternSteps when it is over that.
func patternSteps(pattern *syntax.Regexp, repeatBudget int) int {
	steps := 0
	for _, sub := range pattern.Sub {
		if pattern.Op == syntax.OpAlternate {
			steps = max(steps, patternSteps(sub, repeatBudget))
		} else {
			steps = min(steps+patternSteps(sub, repeatBudget), maxPatternSteps+1)
		}
	}
	switch pattern.Op {
	case syntax.OpLiteral:
		steps = len(pattern.Rune)
	case syntax.OpStar, syntax.OpPlus:
		steps *= repeatBudget
	case syntax.OpRepeat:
		steps *= max(pattern.Min, min(pattern.Max, repeatBudget))
	}
	return min(max(steps, 1), maxPatternSteps+1)
}

func boundedGeneratedStringRange(minLength, maxLength int64, maxBytes int) (int64, int64) {
	if maxBytes <= 0 {
		return minLength, maxLength
	}
	capLength := int64(maxBytes)
	if minLength > capLength {
		minLength = capLength
	}
	if maxLength <= 0 || maxLength > capLength {
		maxLength = capLength
	}
	if maxLength < minLength {
		maxLength = minLength
	}
	return minLength, maxLength
}

func truncateStringBytes(value string, maxBytes int) string {
	if maxBytes <= 0 || len(value) <= maxBytes {
		return value
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut]
}

func readFile(file io.ReadCloser) []string {
	defer file.Close()

	bytes, err := io.ReadAll(file)
	if err != nil {
		return []string{}
	}
	return strings.Split(string(bytes), "\n")
}

func copyMap(m map[string]bool) map[string]bool {
	res := make(map[string]bool)
	for key, value := range m {
		res[key] = value
	}
	return res
}

// ReadDictionary reads a dictionary file and returns one entry per line.
func ReadDictionary(dictionaryLocation string) []string {
	file, err := os.Open(dictionaryLocation)
	if err != nil {
		return []string{}
	}
	return readFile(file)
}

// dictionary keeps its words after the first read that finds any. A process that can open no files later on still has
// them, and generators share one copy.
type dictionary struct {
	location string
	mu       sync.Mutex
	words    []string
}

var defaultDictionary = dictionary{location: "/usr/share/dict/words"}

func (d *dictionary) load() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.words) == 0 {
		d.words = ReadDictionary(d.location)
	}
	return d.words
}

// RandomWord returns a random word between the min and max lengths.
//
// If no dictionary is configured, RandomWord returns a generated alphabetic string. Set min and max to 0 to return the
// selected dictionary word without length filtering. The depth parameter prevents unbounded retries.
func (wr *SchemaRenderer) RandomWord(min, max int64, depth int) string {
	if depth > 100 {
		return fmt.Sprintf("no-word-found-%d-%d", min, max)
	}

	if len(wr.words) == 0 {
		if min <= 0 {
			min = 7
		}
		b := make([]byte, min)
		for i := range b {
			b[i] = letterBytes[wr.rand.Intn(len(letterBytes))]
		}
		return string(b)
	}

	word := wr.words[wr.rand.Int()%len(wr.words)]
	if min == 0 && max == 0 {
		return word
	}
	if len(word) < int(min) || len(word) > int(max) {
		return wr.RandomWord(min, max, depth+1)
	}
	return word
}

// RandomInt returns a random integer between min and max.
func (wr *SchemaRenderer) RandomInt(min, max int64) int64 {
	if max <= min {
		return min
	}
	if max-min < 0 {
		// the range is wider than an int64, so at least half of all int64s are in it.
		for {
			if n := int64(wr.rand.Uint64()); n >= min && n < max {
				return n
			}
		}
	}
	return wr.rand.Int63n(max-min) + min
}

// RandomFloat64 returns a random float64 between 0 and 1.
func (wr *SchemaRenderer) RandomFloat64() float64 {
	return wr.rand.Float64()
}

// PseudoUUID returns a UUID-shaped random value for mock data.
func (wr *SchemaRenderer) PseudoUUID() string {
	b := make([]byte, 16)
	_, _ = wr.rand.Read(b)
	return strings.ToLower(fmt.Sprintf("%X-%X-%X-%X-%X", b[0:4], b[4:6], b[6:8], b[8:10], b[10:]))
}
