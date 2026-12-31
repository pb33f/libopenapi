// Copyright 2023 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package renderer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi/datamodel"
	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/pb33f/libopenapi/datamodel/low"
	lowbase "github.com/pb33f/libopenapi/datamodel/low/base"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/orderedmap"
	"github.com/pb33f/testify/assert"
)

func TestRenderSchema(t *testing.T) {
	testObject := `type: [object]
properties:
  name:
    type: string
    enum: [pb33f]`

	compiled := getSchema([]byte(testObject))
	wr := createSchemaRenderer()
	schema := wr.RenderSchema(compiled)
	rendered, _ := json.Marshal(schema)
	assert.Equal(t, `{"name":"pb33f"}`, string(rendered))
}

func createSchemaRenderer() *SchemaRenderer {
	osDict := "/usr/share/dict/words"
	if _, err := os.Stat(osDict); err != nil {
		osDict = ""
	}
	if osDict != "" {
		return CreateRendererUsingDefaultDictionary()
	}

	// return empty renderer, will generate random strings
	return &SchemaRenderer{
		rand: rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

func getSchema(schema []byte) *highbase.Schema {
	var compNode yaml.Node
	e := yaml.Unmarshal(schema, &compNode)
	if e != nil {
		panic(e)
	}
	sp := new(lowbase.SchemaProxy)
	_ = sp.Build(context.Background(), nil, compNode.Content[0], nil)
	lp := low.NodeReference[*lowbase.SchemaProxy]{
		Value:     sp,
		ValueNode: compNode.Content[0],
	}
	schemaProxy := highbase.NewSchemaProxy(&lp)
	return schemaProxy.Schema()
}

func createVisitedMap() map[string]bool {
	return make(map[string]bool)
}

func TestRenderExample_StringWithExample(t *testing.T) {
	testObject := `type: string
example: dog`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.Equal(t, journeyMap["pb33f"], "dog")
}

func TestRenderExample_StringWithNoExample(t *testing.T) {
	testObject := `type: string`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.GreaterOrEqual(t, len(journeyMap["pb33f"].(string)), 3)
	assert.LessOrEqual(t, len(journeyMap["pb33f"].(string)), 10)
}

func TestRenderExample_StringWithNoExample_Format_Datetime(t *testing.T) {
	testObject := `type: string
format: date-time`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	now := time.Now()
	assert.NotNil(t, journeyMap["pb33f"])
	assert.Equal(t, journeyMap["pb33f"].(string)[:4], fmt.Sprintf("%d", now.Year()))
}

func TestRenderExample_StringWithNoExample_Pattern_Email(t *testing.T) {
	testObject := `type: string
pattern: "^[a-z]{5,10}@[a-z]{5,10}\\.(com|net|org)$"` // an email address

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])

	value := journeyMap["pb33f"].(string)
	emailRegex, _ := regexp.MatchString("^[a-z]{5,10}@[a-z]{5,10}\\.(com|net|org)$", value)

	assert.True(t, emailRegex)
}

func TestRenderExample_StringWithNoExample_Pattern_PhoneNumber(t *testing.T) {
	testObject := `type: string
pattern: "^\\([0-9]{3}\\)-[0-9]{3}-[0-9]{4}$"` // a phone number

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])

	value := journeyMap["pb33f"].(string)
	phoneRegex, _ := regexp.MatchString("^\\([0-9]{3}\\)-[0-9]{3}-[0-9]{4}$", value)
	assert.True(t, phoneRegex)
}

func TestRenderExample_StringWithNoExample_Format_Date(t *testing.T) {
	testObject := `type: string
format: date`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	now := time.Now().Format("2006-01-02")

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Equal(t, journeyMap["pb33f"].(string), now)
}

func TestRenderExample_StringWithNoExample_Format_Time(t *testing.T) {
	testObject := `type: string
format: time`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	now := time.Now().Format("15:04:05")

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Equal(t, now, journeyMap["pb33f"].(string))
}

func TestRenderExample_StringWithNoExample_Email(t *testing.T) {
	testObject := `type: string
format: email`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.True(t, strings.Contains(journeyMap["pb33f"].(string), "@"))
}

func TestRenderExample_StringWithNoExample_Hostname(t *testing.T) {
	testObject := `type: string
format: hostname`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.True(t, strings.Contains(journeyMap["pb33f"].(string), ".com"))
}

func TestRenderExample_StringWithNoExample_ivp4(t *testing.T) {
	testObject := `type: string
format: ipv4`

	compiled := getSchema([]byte(testObject))

	visited := createVisitedMap()
	journeyMap := make(map[string]any)
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	segs := strings.Split(journeyMap["pb33f"].(string), ".")
	assert.Len(t, segs, 4)
}

func TestRenderExample_StringWithNoExample_ivp6(t *testing.T) {
	testObject := `type: string
format: ipv6`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	segs := strings.Split(journeyMap["pb33f"].(string), ":")
	assert.Len(t, segs, 8)
}

func TestRenderExample_StringWithNoExample_URI(t *testing.T) {
	testObject := `type: string
format: uri`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	uri, e := url.Parse(journeyMap["pb33f"].(string))
	assert.Nil(t, e)
	assert.Equal(t, uri.Scheme, "https")
	assert.True(t, strings.Contains(uri.Host, ".com"))
}

func TestRenderExample_StringWithNoExample_UUID(t *testing.T) {
	testObject := `type: string
format: uuid`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	segs := strings.Split(journeyMap["pb33f"].(string), "-")
	assert.Len(t, segs, 5)
}

func TestRenderExample_StringWithNoExample_Byte(t *testing.T) {
	testObject := `type: string
format: byte`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.NotEmpty(t, journeyMap["pb33f"].(string))
}

func TestRenderExample_StringWithNoExample_Password(t *testing.T) {
	testObject := `type: string
format: password`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.NotEmpty(t, journeyMap["pb33f"].(string))
}

func TestRenderExample_StringWithNoExample_URIReference(t *testing.T) {
	testObject := `type: string
format: uri-reference`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	segs := strings.Split(journeyMap["pb33f"].(string), "/")
	assert.Len(t, segs, 3)
}

func TestRenderExample_StringWithNoExample_Binary(t *testing.T) {
	testObject := `type: string
format: binary`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	encoded := journeyMap["pb33f"].(string)
	decodedString, err := base64.StdEncoding.DecodeString(encoded)
	assert.NoError(t, err)
	assert.NotNil(t, journeyMap["pb33f"])
	assert.NotEmpty(t, decodedString)
}

func TestRenderExample_NumberWithExample(t *testing.T) {
	testObject := `type: number
example: 3.14`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Equal(t, 3.14, journeyMap["pb33f"])
}

func TestRenderExample_MinLength(t *testing.T) {
	testObject := `type: string
minLength: 10`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.GreaterOrEqual(t, len(journeyMap["pb33f"].(string)), 10)
}

func TestRenderExample_MaxLength(t *testing.T) {
	testObject := `type: string
maxLength: 10`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.LessOrEqual(t, len(journeyMap["pb33f"].(string)), 10)
}

func TestRenderExample_MaxLength_MinLength(t *testing.T) {
	testObject := `type: string
maxLength: 8
minLength: 3`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.LessOrEqual(t, len(journeyMap["pb33f"].(string)), 8)
	assert.GreaterOrEqual(t, len(journeyMap["pb33f"].(string)), 3)
}

func TestRenderExample_NumberNoExample_Default(t *testing.T) {
	testObject := `type: number`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Greater(t, journeyMap["pb33f"], int64(0))
	assert.Less(t, journeyMap["pb33f"], int64(100))
}

func TestRenderExample_Number_Minimum(t *testing.T) {
	testObject := `type: number
minimum: 60`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.GreaterOrEqual(t, journeyMap["pb33f"], int64(60))
	assert.Less(t, journeyMap["pb33f"], int64(100))
}

func TestRenderExample_Number_Maximum(t *testing.T) {
	testObject := `type: number
maximum: 4`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.GreaterOrEqual(t, journeyMap["pb33f"], int64(1))
	assert.LessOrEqual(t, journeyMap["pb33f"], int64(4))
}

func TestRenderExample_NumberNoExample_Float(t *testing.T) {
	testObject := `type: number
format: float`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Greater(t, journeyMap["pb33f"], float32(0))
}

func TestRenderExample_NumberNoExample_Float64(t *testing.T) {
	testObject := `type: number
format: double`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Greater(t, journeyMap["pb33f"], float64(0))
}

func TestRenderExample_NumberNoExample_Int32(t *testing.T) {
	testObject := `type: number
format: int32`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Greater(t, journeyMap["pb33f"], 0)
}

func TestRenderExample_NumberNoExample_Int64(t *testing.T) {
	testObject := `type: number
format: int64`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Greater(t, journeyMap["pb33f"], int64(0))
}

func TestRenderExample_Boolean_WithExample(t *testing.T) {
	testObject := `type: boolean
example: true`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.True(t, journeyMap["pb33f"].(bool))
}

func TestRenderExample_Boolean_WithoutExample(t *testing.T) {
	testObject := `type: boolean`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.True(t, journeyMap["pb33f"].(bool))
}

func TestRenderExample_Array_String(t *testing.T) {
	testObject := `type: array
items:
  type: string`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Len(t, journeyMap["pb33f"], 1)
	assert.Greater(t, len(journeyMap["pb33f"].([]interface{})[0].(string)), 0)
}

func TestRenderExample_Array_Number(t *testing.T) {
	testObject := `type: array
items:
  type: number`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Len(t, journeyMap["pb33f"], 1)
	assert.Greater(t, journeyMap["pb33f"].([]interface{})[0].(int64), int64(0))
}

func TestRenderExample_Array_MinItems(t *testing.T) {
	testObject := `type: array
minItems: 3
items:
  type: string`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Len(t, journeyMap["pb33f"], 3)
}

// TODO: object array!

func TestRenderExample_Object_StringProps(t *testing.T) {
	testObject := `type: object
properties:
  fishCake:
    type: string
  fishPie:
    type: string`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Len(t, journeyMap["pb33f"], 2)
	assert.Greater(t, len(journeyMap["pb33f"].(map[string]interface{})["fishPie"].(string)), 0)
}

func TestRenderExample_Object_String_Object(t *testing.T) {
	testObject := `type: object
properties:
  fishCake:
    type: object
    properties:
      bones:
        type: string
  fishPie:
    type: object
    properties:
      cream:
        type: number
        format: double`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Len(t, journeyMap["pb33f"], 2)
	assert.Greater(t, journeyMap["pb33f"].(map[string]interface{})["fishPie"].(map[string]interface{})["cream"].(float64), float64(0))
	assert.Greater(t, len(journeyMap["pb33f"].(map[string]interface{})["fishCake"].(map[string]interface{})["bones"].(string)), 0)
}

func TestRenderExample_Object_AllOf(t *testing.T) {
	testObject := `type: object
allOf:
  - type: object
    properties:
      bones:
        type: string
  - type: object
    properties:
      cream:
        type: number
        format: double`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Len(t, journeyMap["pb33f"], 2)
	assert.Greater(t, journeyMap["pb33f"].(map[string]interface{})["cream"].(float64), float64(0))
	assert.Greater(t, len(journeyMap["pb33f"].(map[string]interface{})["bones"].(string)), 0)
}

func TestRenderExample_Object_DependentSchemas(t *testing.T) {
	testObject := `type: object
properties:
  fishCake:
    type: object
    properties:
      bones:
        type: boolean
dependentSchemas:
  fishCake:
    type: object
    properties:
      cream:
        type: number
        format: double`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Len(t, journeyMap["pb33f"], 1)
	assert.Greater(t, journeyMap["pb33f"].(map[string]interface{})["fishCake"].(map[string]interface{})["cream"].(float64), float64(0))
	assert.True(t, journeyMap["pb33f"].(map[string]interface{})["fishCake"].(map[string]interface{})["bones"].(bool))
}

func TestRenderExample_String_AllOf(t *testing.T) {
	testObject := `type: object
allOf:
  - type: string`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Greater(t, len(journeyMap["pb33f"].(string)), 0)
}

func TestRenderExample_Object_OneOf(t *testing.T) {
	testObject := `type: object
oneOf:
  - type: object
    properties:
      bones:
        type: string
  - type: object
    properties:
      cream:
        type: number
        format: double`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Len(t, journeyMap["pb33f"], 1)
	assert.Greater(t, len(journeyMap["pb33f"].(map[string]interface{})["bones"].(string)), 0)
}

func TestRenderExample_String_OneOf(t *testing.T) {
	testObject := `type: object
oneOf:
  - type: string`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Greater(t, len(journeyMap["pb33f"].(string)), 0)
}

func TestRenderExample_Object_AnyOf(t *testing.T) {
	testObject := `type: object
anyOf:
  - type: object
    properties:
      bones:
        type: string
  - type: object
    properties:
      cream:
        type: number
        format: double`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Len(t, journeyMap["pb33f"], 1)
	assert.Greater(t, len(journeyMap["pb33f"].(map[string]interface{})["bones"].(string)), 0)
}

func TestRenderExample_String_AnyOf(t *testing.T) {
	testObject := `type: object
anyOf:
  - type: string`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Greater(t, len(journeyMap["pb33f"].(string)), 0)
}

func TestRenderExample_Property_AnyOfScalar(t *testing.T) {
	testObject := `type: object
properties:
  description:
    anyOf:
      - type: string`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	root := journeyMap["pb33f"].(map[string]any)
	assert.Greater(t, len(root["description"].(string)), 0)
}

func TestRenderExample_Property_OneOfScalar(t *testing.T) {
	testObject := `type: object
properties:
  description:
    oneOf:
      - type: string`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	root := journeyMap["pb33f"].(map[string]any)
	assert.Greater(t, len(root["description"].(string)), 0)
}

func TestRenderExample_TestGiftshopProduct_UsingExamples(t *testing.T) {
	testObject := `type: [object]
properties:
  id:
    type: [string]
    maxLength: 50
    format: uuid
    example: d1404c5c-69bd-4cd2-a4cf-b47c79a30112
  shortCode:
    type: [ string ]
    maxLength: 50
    format: string
    example: "pb0001"
  name:
    type: [string]
    description: "The name of the product"
    maxLength: 50
    format: string
    example: "pb33f t-shirt"
  description:
    type: [string]
    maxLength: 500
    format: string
    example: "A t-shirt with the pb33f logo on the front"
  price:
    type: [number]
    format: float
    maxLength: 5
    example: 19.99
  category:
    type: [string]
    maxLength: 50
    format: string
    example: "shirts"
  image:
    type: [string]
    maxLength: 100
    format: string
    example: "https://pb33f.io/images/t-shirt.png"`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["id"].(string), "d1404c5c-69bd-4cd2-a4cf-b47c79a30112")
	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["shortCode"].(string), "pb0001")
	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["name"].(string), "pb33f t-shirt")
	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["description"].(string), "A t-shirt with the pb33f logo on the front")
	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["price"].(float64), 19.99)
	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["category"].(string), "shirts")
	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["image"].(string), "https://pb33f.io/images/t-shirt.png")
}

func TestRenderExample_TestGiftshopProduct_UsingTopLevelExample(t *testing.T) {
	testObject := `type: [object]
properties:
  id:
    type: [string]
    maxLength: 50
    format: uuid
    example: d1404c5c-69bd-4cd2-a4cf-b47c79a30112
  shortCode:
    type: [ string ]
    maxLength: 50
    format: string
    example: "pb0001"
  name:
    type: [string]
    description: "The name of the product"
    maxLength: 50
    format: string
    example: "pb33f t-shirt"
  description:
    type: [string]
    maxLength: 500
    format: string
    example: "A t-shirt with the pb33f logo on the front"
  price:
    type: [number]
    format: float
    maxLength: 5
    example: 19.99
  category:
    type: [string]
    maxLength: 50
    format: string
    example: "shirts"
  image:
    type: [string]
    maxLength: 100
    format: string
    example: "https://pb33f.io/images/t-shirt.png"
example:
  id: not-a-uuid
  shortCode: not-a-shortcode
  name: not-a-name
  description: not-a-description
  price: not-a-price
  category: not-a-category
  image: not-an-image`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["id"].(string), "not-a-uuid")
	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["shortCode"].(string), "not-a-shortcode")
	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["name"].(string), "not-a-name")
	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["description"].(string), "not-a-description")

	// examples can completely override the schema, so this is a string now
	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["price"].(string), "not-a-price")

	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["category"].(string), "not-a-category")
	assert.Equal(t, journeyMap["pb33f"].(map[string]interface{})["image"].(string), "not-an-image")
}

func TestRenderExample_TestGiftshopProduct_UsingNoExamples(t *testing.T) {
	testObject := `type: [object]
properties:
  id:
    type: [string]
    maxLength: 50
    format: uuid
  shortCode:
    type: [ string ]
    maxLength: 50
    format: string
  name:
    type: [string]
    description: "The name of the product"
    maxLength: 50
    format: string
  description:
    type: [string]
    maxLength: 500
    format: string
  price:
    type: [number]
    format: float
    maxLength: 5
  category:
    type: [string]
    maxLength: 50
    format: string
  image:
    type: [string]
    maxLength: 100
    format: string`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	assert.NotEmpty(t, journeyMap["pb33f"].(map[string]interface{})["id"].(string))
	assert.NotEmpty(t, journeyMap["pb33f"].(map[string]interface{})["shortCode"].(string))
	assert.NotEmpty(t, journeyMap["pb33f"].(map[string]interface{})["name"].(string))
	assert.NotEmpty(t, journeyMap["pb33f"].(map[string]interface{})["description"])
	assert.NotEmpty(t, journeyMap["pb33f"].(map[string]interface{})["price"].(float32))
	assert.NotEmpty(t, journeyMap["pb33f"].(map[string]interface{})["category"].(string))
	assert.NotEmpty(t, journeyMap["pb33f"].(map[string]interface{})["image"].(string))
}

func TestRenderExample_Test_MultiPolymorphic(t *testing.T) {
	testObject := `type: [object]
properties:
  burger:
    type: [object]
    properties:
      name:
        type: string
        pattern: "^(Big|Heavy|Junior) (Grilled|Broiled|Fried) (Burger|Cheese Burger|Hotdog)$"
    allOf:
      - type: [object]
        properties:
          patty:
            type: string
            enum: [beef, pork, vegetables]
          weight:
            type: number
            format: integer
            enum: [8, 12, 16, 18]
    oneOf:
      - type: [object]
        properties:
          frozen:
            type: boolean
      - type: [object]
        properties:
          seasoned:
            type: boolean`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	burger := journeyMap["pb33f"].(map[string]interface{})["burger"].(map[string]interface{})
	assert.NotNil(t, burger)
	assert.NotEmpty(t, burger["name"].(string))
	assert.NotZero(t, burger["weight"].(int))
	assert.NotEmpty(t, burger["patty"].(string))
	assert.True(t, burger["frozen"].(bool))
}

func TestRenderExample_Test_RequiredRendered(t *testing.T) {
	testObject := `type: [object]
required:
  - drink
properties:
  burger:
    type: string
  fries:
    type: string
  drink:
    type: string`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	drink := journeyMap["pb33f"].(map[string]interface{})["drink"].(string)
	assert.NotNil(t, drink)
	assert.Nil(t, journeyMap["pb33f"].(map[string]interface{})["burger"])
	assert.Nil(t, journeyMap["pb33f"].(map[string]interface{})["fries"])
}

func TestRenderExample_Test_RequiredWithMissingProp(t *testing.T) {
	testObject := `type: [object]
required:
  - missing
  - drink
properties:
  burger:
    type: string
  drink:
    type: string`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	drink := journeyMap["pb33f"].(map[string]interface{})["drink"].(string)
	assert.NotNil(t, drink)

	_, exists := journeyMap["pb33f"].(map[string]interface{})["missing"]
	assert.True(t, exists)

	assert.Nil(t, journeyMap["pb33f"].(map[string]interface{})["burger"])
}

func TestRenderExample_Test_RequiredCheckDisabled(t *testing.T) {
	testObject := `type: [object]
required:
  - drink
  - missing
properties:
  burger:
    type: string
  fries:
    type: string
  drink:
    type: string`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DisableRequiredCheck()
	wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	drink := journeyMap["pb33f"].(map[string]interface{})["drink"].(string)
	assert.NotNil(t, drink)

	_, exists := journeyMap["pb33f"].(map[string]interface{})["missing"]
	assert.True(t, exists)

	assert.NotNil(t, journeyMap["pb33f"].(map[string]interface{})["burger"])
	assert.NotNil(t, journeyMap["pb33f"].(map[string]interface{})["fries"])
}

func TestRenderSchema_WithExample(t *testing.T) {
	testObject := `type: [object]
properties:
  name:
    type: string
    example: pb33f`

	compiled := getSchema([]byte(testObject))
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"name":"pb33f"}`, string(rendered))
}

func TestRenderSchema_WithEnum(t *testing.T) {
	testObject := `type: [object]
properties:
  name:
    type: string
    enum: [pb33f]`

	compiled := getSchema([]byte(testObject))
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"name":"pb33f"}`, string(rendered))
}

func TestRenderSchema_WithEnum_Float(t *testing.T) {
	testObject := `type: [object]
properties:
  count:
    type: number
    enum: [9934.223]`

	compiled := getSchema([]byte(testObject))
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"count":9934.223}`, string(rendered))
}

func TestRenderSchema_WithEnum_Integer(t *testing.T) {
	testObject := `type: [object]
properties:
  count:
    type: number
    enum: [9934]`

	compiled := getSchema([]byte(testObject))
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"count":9934}`, string(rendered))
}

func TestRenderSchema_Items_WithExample(t *testing.T) {
	testObject := `type: object
properties:
  args:
    type: object
    properties:
      arrParam:
        type: string
        example: test,test2
      arrParamExploded:
        type: array
        items:
          type: string
          example: "1"`

	compiled := getSchema([]byte(testObject))
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"args":{"arrParam":"test,test2","arrParamExploded":["1"]}}`, string(rendered))
}

func TestRenderSchema_Items_WithExamples(t *testing.T) {
	testObject := `type: object
properties:
  args:
    type: object
    properties:
      arrParam:
        type: string
        example: test,test2
      arrParamExploded:
        type: array
        items:
          type: string
          examples:
            - 1
            - 2`

	compiled := getSchema([]byte(testObject))
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"args":{"arrParam":"test,test2","arrParamExploded":["1","2"]}}`, string(rendered))
}

// https://github.com/pb33f/wiretap/issues/93
func TestRenderSchema_NonStandard_Format(t *testing.T) {
	testObject := `type: object
properties:
  bigint:
    type: integer
    format: bigint
    example: 8821239038968084
  bigintStr:
    type: string
    format: bigint
    example: "9223372036854775808"
  decimal:
    type: number
    format: decimal
    example: 3.141592653589793
  decimalStr:
    type: string
    format: decimal
    example: "3.14159265358979344719667586"`

	compiled := getSchema([]byte(testObject))
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"bigint":8821239038968084,"bigintStr":"9223372036854775808","decimal":3.141592653589793,"decimalStr":"3.14159265358979344719667586"}`, string(rendered))
}

func TestRenderSchema_NonStandard_Format_MultiExample(t *testing.T) {
	testObject := `type: object
properties:
  bigint:
    type: integer
    format: bigint
    examples: 
      - 8821239038968084
  bigintStr:
    type: string
    format: bigint
    examples: 
      - "9223372036854775808"
  decimal:
    type: number
    format: decimal
    examples: 
      - 3.141592653589793
  decimalStr:
    type: string
    format: decimal
    examples: 
      - "3.14159265358979344719667586"`

	compiled := getSchema([]byte(testObject))
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"bigint":8821239038968084,"bigintStr":"9223372036854775808","decimal":3.141592653589793,"decimalStr":"3.14159265358979344719667586"}`, string(rendered))
}

func TestRenderSchema_NonStandard_Format_NoExamples(t *testing.T) {
	testObject := `type: object
properties:
  bigint:
    type: integer
    format: bigint
  bigintStr:
    type: string
    format: bigint
  decimal:
    type: number
    format: decimal
  decimalStr:
    type: string
    format: decimal
`

	compiled := getSchema([]byte(testObject))
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(compiled, "pb33f", schema, visited, 0)
	assert.NotEmpty(t, schema["pb33f"].(map[string]interface{})["bigint"])
	assert.NotEmpty(t, schema["pb33f"].(map[string]interface{})["bigintStr"])
	assert.NotEmpty(t, schema["pb33f"].(map[string]interface{})["decimal"])
	assert.NotEmpty(t, schema["pb33f"].(map[string]interface{})["decimalStr"])
}

func TestRenderSchema_Ref(t *testing.T) {
	yml := `
schemas:
  restaurant:
    type: object
    properties:
      address:
        type: string
        example: Baker Street
      owner:
        $ref: "#/schemas/person"
  person:
    type: object
    properties:
      name:
        type: string
        example: John Doe
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("restaurant")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"address":"Baker Street","owner":{"name":"John Doe"}}`, string(rendered))
}

func TestRenderSchema_RefWithSiblingsUsesReferencedShape(t *testing.T) {
	spec := `openapi: 3.1.0
info:
  title: Ref Siblings
  version: 1.0.0
paths: {}
components:
  schemas:
    Base:
      type: string
      example: from-base
    WithSibling:
      $ref: '#/components/schemas/Base'
      description: Local description
`

	doc, err := libopenapi.NewDocument([]byte(spec))
	assert.NoError(t, err)
	model, err := doc.BuildV3Model()
	assert.NoError(t, err)

	proxy := model.Model.Components.Schemas.GetOrZero("WithSibling")
	assert.True(t, proxy.IsReference())
	assert.Equal(t, "#/components/schemas/Base", proxy.GetReference())

	wr := createSchemaRenderer()
	rendered := wr.RenderSchema(proxy.Schema())
	assert.Equal(t, "from-base", rendered)

	structure := make(map[string]any)
	assert.True(t, wr.DiveIntoSchema(proxy.Schema(), "value", structure, createVisitedMap(), 0))
	assert.Equal(t, "from-base", structure["value"])
}

func TestRenderSchema_RefWithUnevaluatedSiblingUsesReferencedShape(t *testing.T) {
	spec := `openapi: 3.1.0
info:
  title: Ref Siblings
  version: 1.0.0
paths: {}
components:
  schemas:
    Base:
      type: object
      properties:
        name:
          type: string
          example: from-base
    Closed:
      $ref: '#/components/schemas/Base'
      unevaluatedProperties: false
    Extended:
      $ref: '#/components/schemas/Base'
      properties:
        tag:
          type: string
          example: from-sibling
      unevaluatedProperties: false
`

	doc, err := libopenapi.NewDocument([]byte(spec))
	assert.NoError(t, err)
	model, err := doc.BuildV3Model()
	assert.NoError(t, err)

	for name, want := range map[string]map[string]any{
		"Closed":   {"name": "from-base"},
		"Extended": {"name": "from-base", "tag": "from-sibling"},
	} {
		t.Run(name, func(t *testing.T) {
			proxy := model.Model.Components.Schemas.GetOrZero(name)
			wr := createSchemaRenderer()
			assert.Equal(t, want, wr.RenderSchema(proxy.Schema()))
		})
	}
}

func TestRenderSchema_TransformedRefSemanticErrors(t *testing.T) {
	schema := &highbase.Schema{ParentProxy: malformedRendererTransformedSiblingRefProxy(t)}

	ctx := newMockRenderContext(createSchemaRenderer())
	structure := make(map[string]any)
	assert.False(t, ctx.diveIntoSchema(schema, rootType, newMockObject(), 0))
	assert.Error(t, ctx.err)

	assert.False(t, createSchemaRenderer().DiveIntoSchema(schema, rootType, structure, createVisitedMap(), 0))
}

func malformedRendererTransformedSiblingRefProxy(t *testing.T) *highbase.SchemaProxy {
	t.Helper()

	var node yaml.Node
	err := yaml.Unmarshal([]byte(`$ref: '#/components/schemas/Base'
dependentRequired:
  bad: nope
`), &node)
	if err != nil {
		t.Fatal(err)
	}

	cfg := index.CreateOpenAPIIndexConfig()
	cfg.SpecInfo = &datamodel.SpecInfo{VersionNumeric: 3.1}
	cfg.TransformSiblingRefs = true
	idx := index.NewSpecIndexWithConfig(node.Content[0], cfg)

	lowProxy := new(lowbase.SchemaProxy)
	if err := lowProxy.Build(context.Background(), nil, node.Content[0], idx); err != nil {
		t.Fatal(err)
	}
	return highbase.NewSchemaProxy(&low.NodeReference[*lowbase.SchemaProxy]{
		Value:     lowProxy,
		ValueNode: node.Content[0],
	})
}

func TestRenderSchema_Ref_NoExample(t *testing.T) {
	yml := `
schemas:
  restaurant:
    type: object
    properties:
      address:
        type: string
      owner:
        $ref: "#/schemas/person"
  person:
    type: object
    properties:
      name:
        type: string
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("restaurant")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	assert.NotEmpty(t, schema["pb33f"].(map[string]interface{})["address"])
	assert.NotEmpty(t, schema["pb33f"].(map[string]interface{})["owner"])
	assert.NotEmpty(t, schema["pb33f"].(map[string]interface{})["owner"].(map[string]interface{})["name"])
}

func TestRenderSchema_Ref_CircularArray(t *testing.T) {
	yml := `
schemas:
  human:
    type: object
    properties:
      name:
        type: string
        example: John Doe
      pets:  
        type: array
        items: 
          $ref: "#/schemas/animal"
  animal:
    type: object
    properties:
      name:
        type: string
        example: Bob the cat
      offspring:
        type: array
        items:
          $ref: "#/schemas/animal"
    required:
      - name
      - offspring
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("human")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"name":"John Doe","pets":[{"name":"Bob the cat","offspring":[]}]}`, string(rendered))
}

func TestRenderSchema_Ref_AllOfCircularArray(t *testing.T) {
	yml := `
schemas:
  human:
    type: object
    properties:
      name:
        type: string
        example: John Doe
      pets:  
        type: array
        items: 
          allOf:
            - $ref: "#/schemas/animal"
  animal:
    type: object
    properties:
      name:
        type: string
        example: Bob the cat
      offspring:
        type: array
        items:
          $ref: "#/schemas/animal"
    required:
      - name
      - offspring
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("human")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"name":"John Doe","pets":[{"name":"Bob the cat","offspring":[]}]}`, string(rendered))
}

func TestRenderSchema_Ref_AllOfCircularArray2(t *testing.T) {
	yml := `
schemas:
  human:
    type: object
    properties:
      name:
        type: string
        example: John Doe
      friends:  
        type: array
        items: 
          allOf:
            - $ref: "#/schemas/human"
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("human")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"friends":[{"friends":[],"name":"John Doe"}],"name":"John Doe"}`, string(rendered))
}

func TestRenderSchema_Ref_AnyOfCircularArray(t *testing.T) {
	yml := `
schemas:
  human:
    type: object
    properties:
      name:
        type: string
        example: John Doe
      pets:  
        type: array
        items: 
          anyOf:
            - $ref: "#/schemas/animal"
  animal:
    type: object
    properties:
      name:
        type: string
        example: Bob the cat
      offspring:
        type: array
        items:
          $ref: "#/schemas/animal"
    required:
      - name
      - offspring
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("human")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"name":"John Doe","pets":[{"name":"Bob the cat","offspring":[]}]}`, string(rendered))
}

func TestRenderSchema_Ref_AnyOfCircularArray2(t *testing.T) {
	yml := `
schemas:
  human:
    type: object
    properties:
      name:
        type: string
        example: John Doe
      friends:  
        type: array
        items: 
          anyOf:
            - $ref: "#/schemas/human"
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("human")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"friends":[{"friends":[],"name":"John Doe"}],"name":"John Doe"}`, string(rendered))
}

func TestRenderSchema_Ref_AnyOfCircularArraySkip(t *testing.T) {
	yml := `
schemas:
  country:
    type: object
    properties:
      president:
        $ref: "#/schemas/human"
  human:
    type: object
    properties:
      name:
        type: string
        example: John Doe
      pet:
        $ref: "#/schemas/pet"
  pet:
    type: object
    properties:
      name:
        type: string
        example: Hilbert the fish
      bestFriend:
        anyOf:
          - $ref: "#/schemas/pet"
          - $ref: "#/schemas/toy"
  toy:
    type: object
    properties:
      model:
        type: string
        example: ball
      age: 
        type: number
        example: 1
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("human")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"name":"John Doe","pet":{"bestFriend":{"age":1,"model":"ball"},"name":"Hilbert the fish"}}`, string(rendered))
}

func TestRenderSchema_Ref_OneOfCircularArray(t *testing.T) {
	yml := `
schemas:
  human:
    type: object
    properties:
      name:
        type: string
        example: John Doe
      pets:  
        type: array
        items: 
          oneOf:
            - $ref: "#/schemas/animal"
  animal:
    type: object
    properties:
      name:
        type: string
        example: Bob the cat
      offspring:
        type: array
        items:
          $ref: "#/schemas/animal"
    required:
      - name
      - offspring
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("human")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"name":"John Doe","pets":[{"name":"Bob the cat","offspring":[]}]}`, string(rendered))
}

func TestRenderSchema_Ref_OneOfCircularArraySkip(t *testing.T) {
	yml := `
schemas:
  human:
    type: object
    properties:
      name:
        type: string
        example: John Doe
      friend:
        oneOf:
          - $ref: "#/schemas/human"
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("human")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"friend":{"name":"John Doe"},"name":"John Doe"}`, string(rendered))
}

func TestRenderSchema_Ref_OneOfCircularArraySkip2(t *testing.T) {
	yml := `
schemas:
  pet:
    type: object
    properties:
      name:
        type: string
        example: Cathy the cat
      friend:
        oneOf:
          - $ref: "#/schemas/human"
  human:
    type: object
    properties:
      name:
        type: string
        example: Maria
      enemy:
        oneOf:
          - $ref: "#/schemas/human"
          - $ref: "#/schemas/alien"
  alien:
    type: object
    properties:
      name: 
        type: string
        example: Alf
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("pet")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"friend":{"enemy":{"name":"Alf"},"name":"Maria"},"name":"Cathy the cat"}`, string(rendered))
}

func TestRenderSchema_Ref_OneOfCircularArrayFail(t *testing.T) {
	yml := `
schemas:
  human:
    type: object
    properties:
      name:
        type: string
        example: John Doe
      friend:
        oneOf:
          - $ref: "#/schemas/human"
    required:
      - name
      - friend
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("human")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	success := wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	assert.False(t, success)
}

func TestRenderSchema_Ref_SkipOptional(t *testing.T) {
	yml := `
schemas:
  pet:
    type: object
    properties:
      name:
        type: string
        example: Maria the frog
      color:
        type: string
        example: green
      bestFriend:
        $ref: "#/schemas/pet"
    required:
      - name
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("pet")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"name":"Maria the frog"}`, string(rendered))
}

func TestRenderSchema_Ref_SkipCircularProp(t *testing.T) {
	yml := `
schemas:
  pet:
    type: object
    properties:
      name:
        type: string
        example: Maria the frog
      color:
        type: string
        example: green
      bestFriend:
        $ref: "#/schemas/pet"
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("pet")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"bestFriend":{"color":"green","name":"Maria the frog"},"color":"green","name":"Maria the frog"}`, string(rendered))
}

func TestRenderSchema_Ref_FailRenderOfCircularRef(t *testing.T) {
	yml := `
schemas:
  pet:
    type: object
    properties:
      name:
        type: string
        example: Maria the frog
      color:
        type: string
        example: green
      bestFriend:
        $ref: "#/schemas/pet"
    required:
      - name
      - bestFriend
`

	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("pet")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	success := wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	assert.False(t, success)
}

func TestRenderExample_Ref_DependentSchemasCircularSkip(t *testing.T) {
	yml := `
schemas:
  human:
    type: object
    properties:
      name:
        type: string
        example: "Lena"
      pet:
        type: object
        properties: 
          name:
            type: string
            example: Luis the kangaroo
    dependentSchemas:
      pet:
        properties:
          friend:
            $ref: "#/schemas/toy"
        required:
          - friend
  toy:
    type: object
    properties:
      name:
        type: string
        example: Teddy bear
      enemy:
        $ref: "#/schemas/toy"
`
	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("human")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	rendered, _ := json.Marshal(schema["pb33f"])
	assert.Equal(t, `{"name":"Lena","pet":{"friend":{"name":"Teddy bear"},"name":"Luis the kangaroo"}}`, string(rendered))
}

func TestRenderExample_Ref_DependentSchemasFail(t *testing.T) {
	yml := `
schemas:
  human:
    type: object
    properties:
      name:
        type: string
        example: "Lena"
      pet:
        type: object
        properties: 
          name:
            type: string
            example: Luis the kangaroo
    dependentSchemas:
      pet:
        properties:
          friend:
            $ref: "#/schemas/toy"
        required:
          - friend
  toy:
    type: object
    properties:
      enemy:
        $ref: "#/schemas/toy"
    required:
      - enemy
`
	var idxNode yaml.Node
	mErr := yaml.Unmarshal([]byte(yml), &idxNode)
	assert.NoError(t, mErr)
	idx := index.NewSpecIndex(&idxNode)

	var components v3.Components
	err := low.BuildModel(idxNode.Content[0], &components)
	assert.NoError(t, err)

	err = components.Build(context.Background(), idxNode.Content[0], idx)
	assert.NoError(t, err)

	lowRestaurant := components.FindSchema("human")
	lowNode := low.NodeReference[*lowbase.SchemaProxy]{
		ValueNode: lowRestaurant.ValueNode,
		Reference: lowRestaurant.Reference,
		Value:     lowRestaurant.Value,
	}
	schemaProxy := highbase.NewSchemaProxy(&lowNode)
	schema := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	success := wr.DiveIntoSchema(schemaProxy.Schema(), "pb33f", schema, visited, 0)
	assert.False(t, success)
}

func TestCreateRendererUsingDefaultDictionary(t *testing.T) {
	assert.NotNil(t, CreateRendererUsingDefaultDictionary())
}

func TestReadDictionary(t *testing.T) {
	if _, err := os.Stat("/usr/share/dict/wddords"); !os.IsNotExist(err) {
		words := ReadDictionary("/usr/share/dict/words")
		assert.Greater(t, len(words), 500)
	}
}

func TestCreateFakeDictionary(t *testing.T) {
	// create a temp file and create a simple temp dictionary
	tmpFile, err := os.CreateTemp("", "pb33f")
	if err != nil {
		t.Fatal(err)
	}
	tmpFile.Write([]byte("one\nfive\nthree"))
	defer tmpFile.Close()
	words := ReadDictionary(tmpFile.Name())
	renderer := CreateRendererUsingDictionary(tmpFile.Name())
	assert.Len(t, words, 3)
	assert.Equal(t, "five", renderer.RandomWord(4, 4, 0))
	assert.Equal(t, "one", renderer.RandomWord(2, 3, 0))
	assert.Equal(t, "three", renderer.RandomWord(5, 5, 0))
	assert.NotEmpty(t, "three", renderer.RandomWord(0, 0, 0))
}

func TestReadDictionary_BadReadFile(t *testing.T) {
	words := ReadDictionary("/do/not/exist")
	assert.LessOrEqual(t, len(words), 0)
}

type errReader int

func (errReader) Read(p []byte) (n int, err error) {
	return 0, errors.New("pb33f error")
}

func TestReadDictionary_BadReader(t *testing.T) {
	words := readFile(io.NopCloser(errReader(0)))
	assert.LessOrEqual(t, len(words), 0)
}

func TestWordRenderer_RandomWord_TooBig(t *testing.T) {
	wr := CreateRendererUsingDefaultDictionary()
	word := wr.RandomWord(int64(1000), int64(1001), 0)
	if _, err := os.Stat("/usr/share/dict/words"); !os.IsNotExist(err) {
		assert.Equal(t, "no-word-found-1000-1001", word)
	} else {
		word = wr.RandomWord(int64(1000), int64(1001), 101)
		assert.Equal(t, "no-word-found-1000-1001", word)
	}
}

func TestWordRenderer_RandomFloat64(t *testing.T) {
	wr := CreateRendererUsingDefaultDictionary()
	word := wr.RandomFloat64()
	assert.GreaterOrEqual(t, word, float64(0))
	assert.LessOrEqual(t, word, float64(100))
}

func TestWordRenderer_RandomWordMinMaxZero(t *testing.T) {
	wr := CreateRendererUsingDefaultDictionary()
	word := wr.RandomWord(int64(0), int64(0), 0)
	assert.NotEmpty(t, word)
}

func TestRenderSchema_NestedDeep(t *testing.T) {
	deepNest := createNestedStructure()
	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()
	wr.DiveIntoSchema(deepNest.Schema(), "pb33f", journeyMap, visited, 0)

	assert.NotNil(t, journeyMap["pb33f"])
	journeyLevel := 0
	var dive func(mapNode map[string]any, level int)
	// count the levels to validate the recursion hard limit.
	dive = func(mapNode map[string]any, level int) {
		child := mapNode["child"]
		if level >= 100 {
			assert.Equal(t, mockDepthExceededPlaceholder, child)
			journeyLevel = level
			return
		}
		if child != nil {
			dive(child.(map[string]any), level+1)
		}
	}
	dive(journeyMap["pb33f"].(map[string]any), journeyLevel)
	assert.Equal(t, 100, journeyLevel)
}

func TestCreateRendererUsingDictionary(t *testing.T) {
	assert.NotEmpty(t, CreateRendererUsingDictionary("nowhere").RandomWord(0, 0, 0))
	assert.NotEmpty(t, CreateRendererUsingDictionary("/usr/share/dict/words").RandomWord(0, 0, 0))
}

func createNestedStructure() *highbase.SchemaProxy {
	schema := `type: [object]
properties:
  name:
    type: string
    example: pb33f`

	var compNode yaml.Node
	e := yaml.Unmarshal([]byte(schema), &compNode)
	if e != nil {
		panic(e)
	}

	buildSchema := func() *highbase.SchemaProxy {
		sp := new(lowbase.SchemaProxy)
		_ = sp.Build(context.Background(), nil, compNode.Content[0], nil)
		lp := low.NodeReference[*lowbase.SchemaProxy]{
			Value:     sp,
			ValueNode: compNode.Content[0],
		}
		return highbase.NewSchemaProxy(&lp)
	}

	var loopMe func(parent *highbase.SchemaProxy, level int)

	loopMe = func(parent *highbase.SchemaProxy, level int) {
		schemaProxy := buildSchema()
		if parent != nil {
			parent.Schema().Properties.Set("child", schemaProxy)
		}
		if level < 110 {
			loopMe(schemaProxy, level+1)
		}
	}
	root := buildSchema()
	loopMe(root, 0)
	return root
}

func TestSchemaRenderer_SetSeed_Deterministic(t *testing.T) {
	testObject := `type: object
properties:
  name:
    type: string
    minLength: 5
    maxLength: 10
  age:
    type: integer
    minimum: 18
    maximum: 99`

	compiled := getSchema([]byte(testObject))

	// Generate two schemas with the same seed
	wr1 := CreateRendererUsingDefaultDictionary()
	wr1.SetSeed(42)
	schema1 := wr1.RenderSchema(compiled)
	rendered1, _ := json.Marshal(schema1)

	wr2 := CreateRendererUsingDefaultDictionary()
	wr2.SetSeed(42)
	schema2 := wr2.RenderSchema(compiled)
	rendered2, _ := json.Marshal(schema2)

	// They should be identical
	assert.Equal(t, string(rendered1), string(rendered2))

	// Generate a third schema with a different seed
	wr3 := CreateRendererUsingDefaultDictionary()
	wr3.SetSeed(123)
	schema3 := wr3.RenderSchema(compiled)
	rendered3, _ := json.Marshal(schema3)

	// It should be different from the first two
	assert.NotEqual(t, string(rendered1), string(rendered3))
}

func TestSchemaRenderer_RandomWord_RecursiveCall(t *testing.T) {
	// Test that triggers the recursive call at line 544 when the selected word
	// doesn't match the min/max bounds.

	// Create a renderer with a controlled word list where words have varying lengths
	// Words: "a" (1), "bb" (2), "ccc" (3), "dddddddd" (8), "eeeeeeeee" (9)
	wr := &SchemaRenderer{
		words: []string{"a", "bb", "ccc", "dddddddd", "eeeeeeeee"},
		rand:  rand.New(rand.NewSource(42)), // deterministic seed
	}

	// Set min=7, max=10 - only "dddddddd" (8) and "eeeeeeeee" (9) qualify
	// The random selection will initially pick words that don't match,
	// triggering the recursive call until a matching word is found
	result := wr.RandomWord(7, 10, 0)

	// The result should be one of the qualifying words
	assert.True(t, len(result) >= 7 && len(result) <= 10,
		"Expected word length between 7 and 10, got %d for word '%s'", len(result), result)
	assert.True(t, result == "dddddddd" || result == "eeeeeeeee",
		"Expected 'dddddddd' or 'eeeeeeeee', got '%s'", result)
}

func TestSchemaRenderer_RandomInt_DegenerateBounds(t *testing.T) {
	wr := &SchemaRenderer{
		rand: rand.New(rand.NewSource(42)),
	}

	assert.Equal(t, int64(7), wr.RandomInt(7, 7))
	assert.Equal(t, int64(9), wr.RandomInt(9, 3))
}

// The limits of an int64 are a common minimum and maximum, and there are more numbers between them than fit in one.
func TestSchemaRenderer_RandomInt_FullRange(t *testing.T) {
	wr := &SchemaRenderer{
		rand: rand.New(rand.NewSource(42)),
	}

	below, above := false, false
	for range 100 {
		n := wr.RandomInt(math.MinInt64, math.MaxInt64)
		below, above = below || n < 0, above || n > 0

		n = wr.RandomInt(-10, math.MaxInt64)
		assert.GreaterOrEqual(t, n, int64(-10))
	}
	assert.True(t, below && above)

	schema := getSchema([]byte("type: integer\nformat: int64\nminimum: -9000000000000000000\nmaximum: 9000000000000000000"))
	assert.IsType(t, int64(0), wr.RenderSchema(schema))
}

// With no dictionary a word is as long as its minimum, which a document can put below zero.
func TestSchemaRenderer_RandomWord_NegativeMinimum(t *testing.T) {
	wr := &SchemaRenderer{
		rand: rand.New(rand.NewSource(42)),
	}
	assert.Len(t, wr.RenderSchema(getSchema([]byte("type: string\nminLength: -5"))), 7)
}

// dependentSchemas is mostly used beside a property that is not an object.
func TestSchemaRenderer_DiveIntoSchema_DependentSchemaOfScalar(t *testing.T) {
	for name, dependent := range map[string]string{
		"property is a string":            "{type: object, properties: {address: {type: string, enum: [home]}}}",
		"property and schema are strings": "{type: string}",
	} {
		schema := getSchema([]byte("type: object\nproperties: {card: {type: string, enum: [visa]}}\ndependentSchemas: {card: " + dependent + "}"))
		structure := make(map[string]any)
		assert.True(t, createSchemaRenderer().DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0), name)
		assert.Equal(t, map[string]any{"card": "visa"}, structure["root"], name)
	}
}

func TestRenderExample_IntegerWithEqualBounds(t *testing.T) {
	testObject := `type: integer
minimum: 5
maximum: 5`

	compiled := getSchema([]byte(testObject))

	journeyMap := make(map[string]any)
	visited := createVisitedMap()
	wr := createSchemaRenderer()

	assert.NotPanics(t, func() {
		wr.DiveIntoSchema(compiled, "pb33f", journeyMap, visited, 0)
	})

	assert.Equal(t, int64(5), journeyMap["pb33f"])
}

func TestDiveIntoSchema_NilSchema(t *testing.T) {
	wr := createSchemaRenderer()
	structure := make(map[string]any)
	visited := createVisitedMap()
	result := wr.DiveIntoSchema(nil, "test", structure, visited, 0)
	assert.False(t, result)
	assert.Nil(t, structure["test"])
}

func TestSetUnresolvedRefHandler(t *testing.T) {
	wr := createSchemaRenderer()
	called := false
	wr.SetUnresolvedRefHandler(func(name string, proxy *highbase.SchemaProxy, err error) {
		called = true
	})
	assert.NotNil(t, wr.onUnresolvedRef)
	// Trigger via a schema with an unresolved $ref property
	props := orderedmap.New[string, *highbase.SchemaProxy]()
	props.Set("broken", highbase.CreateSchemaProxyRef("#/missing"))
	schema := &highbase.Schema{
		Type:        []string{objectType},
		Properties:  props,
		ParentProxy: highbase.CreateSchemaProxy(&highbase.Schema{}),
	}
	structure := make(map[string]any)
	wr.DiveIntoSchema(schema, "test", structure, createVisitedMap(), 0)
	assert.True(t, called)
}

func TestRenderSchema_PropertyNonRefNilSchema(t *testing.T) {
	// A non-reference SchemaProxy that returns nil from Schema().
	// CreateSchemaProxyRef sets refStr so IsReference() == true; we need a proxy
	// with no refStr and Schema() == nil. A bare SchemaProxy with no rendered
	// schema and no low-level backing achieves this.
	nilSchemaProxy := highbase.NewSchemaProxy(nil)

	props := orderedmap.New[string, *highbase.SchemaProxy]()
	props.Set("empty", nilSchemaProxy)
	schema := &highbase.Schema{
		Type:        []string{objectType},
		Properties:  props,
		ParentProxy: highbase.CreateSchemaProxy(&highbase.Schema{}),
	}

	wr := createSchemaRenderer()
	wr.DisableRequiredCheck()
	structure := make(map[string]any)
	wr.DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0)

	m := structure["root"].(map[string]any)
	// Should be an empty map {} (existing behavior for non-ref nil schema)
	assert.IsType(t, map[string]any{}, m["empty"])
	assert.Empty(t, m["empty"])
}

func TestRenderSchema_PropertyUnresolvedRef(t *testing.T) {
	props := orderedmap.New[string, *highbase.SchemaProxy]()
	props.Set("good", highbase.CreateSchemaProxy(&highbase.Schema{Type: []string{stringType}}))
	props.Set("broken", highbase.CreateSchemaProxyRef("#/components/schemas/Missing"))
	schema := &highbase.Schema{
		Type:        []string{objectType},
		Properties:  props,
		ParentProxy: highbase.CreateSchemaProxy(&highbase.Schema{}),
	}

	wr := createSchemaRenderer()
	structure := make(map[string]any)
	wr.DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0)

	m := structure["root"].(map[string]any)
	// "good" should be a rendered string
	assert.IsType(t, "", m["good"])
	// "broken" should be nil (null placeholder)
	val, exists := m["broken"]
	assert.True(t, exists)
	assert.Nil(t, val)
}

func TestRenderSchema_PropertyUnresolvedRef_WithCallback(t *testing.T) {
	props := orderedmap.New[string, *highbase.SchemaProxy]()
	ref := highbase.CreateSchemaProxyRef("#/components/schemas/Missing")
	props.Set("broken", ref)
	schema := &highbase.Schema{
		Type:        []string{objectType},
		Properties:  props,
		ParentProxy: highbase.CreateSchemaProxy(&highbase.Schema{}),
	}

	wr := createSchemaRenderer()
	var callbackName string
	var callbackProxy *highbase.SchemaProxy
	wr.SetUnresolvedRefHandler(func(name string, proxy *highbase.SchemaProxy, err error) {
		callbackName = name
		callbackProxy = proxy
	})
	structure := make(map[string]any)
	wr.DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0)

	assert.Equal(t, "broken", callbackName)
	assert.Same(t, ref, callbackProxy)
}

func TestRenderSchema_AllOfNilSchema(t *testing.T) {
	schema := &highbase.Schema{
		Type:        []string{objectType},
		AllOf:       []*highbase.SchemaProxy{highbase.CreateSchemaProxyRef("#/missing")},
		ParentProxy: highbase.CreateSchemaProxy(&highbase.Schema{}),
	}

	wr := createSchemaRenderer()
	var callbackName string
	wr.SetUnresolvedRefHandler(func(name string, proxy *highbase.SchemaProxy, err error) {
		callbackName = name
	})
	structure := make(map[string]any)
	result := wr.DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0)
	assert.True(t, result)
	assert.Equal(t, allOfType, callbackName)
}

func TestRenderSchema_AllOfNilSchema_NoCallback(t *testing.T) {
	schema := &highbase.Schema{
		Type:        []string{objectType},
		AllOf:       []*highbase.SchemaProxy{highbase.CreateSchemaProxyRef("#/missing")},
		ParentProxy: highbase.CreateSchemaProxy(&highbase.Schema{}),
	}

	wr := createSchemaRenderer()
	structure := make(map[string]any)
	result := wr.DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0)
	assert.True(t, result)
	// Should not panic
}

func TestRenderSchema_OneOfNilSchema(t *testing.T) {
	schema := &highbase.Schema{
		Type:        []string{objectType},
		OneOf:       []*highbase.SchemaProxy{highbase.CreateSchemaProxyRef("#/missing")},
		ParentProxy: highbase.CreateSchemaProxy(&highbase.Schema{}),
	}

	wr := createSchemaRenderer()
	var callbackName string
	wr.SetUnresolvedRefHandler(func(name string, proxy *highbase.SchemaProxy, err error) {
		callbackName = name
	})
	structure := make(map[string]any)
	result := wr.DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0)
	// oneOf with all nil schemas => oneOfSuccess stays false => returns false
	assert.False(t, result)
	assert.Equal(t, oneOfType, callbackName)
}

func TestRenderSchema_OneOfNilSchema_NoCallback(t *testing.T) {
	schema := &highbase.Schema{
		Type:        []string{objectType},
		OneOf:       []*highbase.SchemaProxy{highbase.CreateSchemaProxyRef("#/missing")},
		ParentProxy: highbase.CreateSchemaProxy(&highbase.Schema{}),
	}

	wr := createSchemaRenderer()
	structure := make(map[string]any)
	result := wr.DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0)
	assert.False(t, result)
	// Should not panic
}

func TestRenderSchema_AnyOfNilSchema(t *testing.T) {
	schema := &highbase.Schema{
		Type:        []string{objectType},
		AnyOf:       []*highbase.SchemaProxy{highbase.CreateSchemaProxyRef("#/missing")},
		ParentProxy: highbase.CreateSchemaProxy(&highbase.Schema{}),
	}

	wr := createSchemaRenderer()
	var callbackName string
	wr.SetUnresolvedRefHandler(func(name string, proxy *highbase.SchemaProxy, err error) {
		callbackName = name
	})
	structure := make(map[string]any)
	result := wr.DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0)
	// anyOf with all nil schemas => anyOfSuccess stays false => returns false
	assert.False(t, result)
	assert.Equal(t, anyOfType, callbackName)
}

func TestRenderSchema_AnyOfNilSchema_NoCallback(t *testing.T) {
	schema := &highbase.Schema{
		Type:        []string{objectType},
		AnyOf:       []*highbase.SchemaProxy{highbase.CreateSchemaProxyRef("#/missing")},
		ParentProxy: highbase.CreateSchemaProxy(&highbase.Schema{}),
	}

	wr := createSchemaRenderer()
	structure := make(map[string]any)
	result := wr.DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0)
	assert.False(t, result)
	// Should not panic
}

func TestRenderSchema_DependentSchemasNilSchema(t *testing.T) {
	props := orderedmap.New[string, *highbase.SchemaProxy]()
	props.Set("foo", highbase.CreateSchemaProxy(&highbase.Schema{Type: []string{objectType}}))

	depSchemas := orderedmap.New[string, *highbase.SchemaProxy]()
	depSchemas.Set("foo", highbase.CreateSchemaProxyRef("#/missing"))

	schema := &highbase.Schema{
		Type:             []string{objectType},
		Properties:       props,
		DependentSchemas: depSchemas,
		ParentProxy:      highbase.CreateSchemaProxy(&highbase.Schema{}),
	}

	wr := createSchemaRenderer()
	wr.DisableRequiredCheck()
	var callbackName string
	wr.SetUnresolvedRefHandler(func(name string, proxy *highbase.SchemaProxy, err error) {
		callbackName = name
	})
	structure := make(map[string]any)
	result := wr.DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0)
	assert.True(t, result)
	assert.Equal(t, "foo", callbackName)
}

func TestRenderSchema_DependentSchemasNilSchema_NoCallback(t *testing.T) {
	props := orderedmap.New[string, *highbase.SchemaProxy]()
	props.Set("foo", highbase.CreateSchemaProxy(&highbase.Schema{Type: []string{objectType}}))

	depSchemas := orderedmap.New[string, *highbase.SchemaProxy]()
	depSchemas.Set("foo", highbase.CreateSchemaProxyRef("#/missing"))

	schema := &highbase.Schema{
		Type:             []string{objectType},
		Properties:       props,
		DependentSchemas: depSchemas,
		ParentProxy:      highbase.CreateSchemaProxy(&highbase.Schema{}),
	}

	wr := createSchemaRenderer()
	wr.DisableRequiredCheck()
	structure := make(map[string]any)
	result := wr.DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0)
	assert.True(t, result)
	// Should not panic
}

func TestRenderSchema_ItemsNilSchema(t *testing.T) {
	ref := highbase.CreateSchemaProxyRef("#/missing")
	schema := &highbase.Schema{
		Type: []string{arrayType},
		Items: &highbase.DynamicValue[*highbase.SchemaProxy, bool]{
			N: 0,
			A: ref,
		},
		ParentProxy: highbase.CreateSchemaProxy(&highbase.Schema{}),
	}

	wr := createSchemaRenderer()
	var callbackName string
	var callbackProxy *highbase.SchemaProxy
	wr.SetUnresolvedRefHandler(func(name string, proxy *highbase.SchemaProxy, err error) {
		callbackName = name
		callbackProxy = proxy
	})
	structure := make(map[string]any)
	result := wr.DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0)
	assert.True(t, result)
	assert.Equal(t, itemsType, callbackName)
	assert.Same(t, ref, callbackProxy)
	// Should produce [null]
	items := structure["root"].([]any)
	assert.Len(t, items, 1)
	assert.Nil(t, items[0])
}

func TestRenderSchema_ItemsNilSchema_NoCallback(t *testing.T) {
	schema := &highbase.Schema{
		Type: []string{arrayType},
		Items: &highbase.DynamicValue[*highbase.SchemaProxy, bool]{
			N: 0,
			A: highbase.CreateSchemaProxyRef("#/missing"),
		},
		ParentProxy: highbase.CreateSchemaProxy(&highbase.Schema{}),
	}

	wr := createSchemaRenderer()
	structure := make(map[string]any)
	result := wr.DiveIntoSchema(schema, "root", structure, createVisitedMap(), 0)
	assert.True(t, result)
	// Should produce [null], no panic
	items := structure["root"].([]any)
	assert.Len(t, items, 1)
	assert.Nil(t, items[0])
}
