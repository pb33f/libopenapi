// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package renderer

import (
	"encoding/base64"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/pb33f/libopenapi/datamodel/high/base"
)

func (wr *SchemaRenderer) renderMockStringValue(schema *base.Schema, key string, maxGeneratedStringBytes int) any {
	if schema == nil {
		return nil
	}
	if schema.Enum != nil && len(schema.Enum) > 0 {
		enum := schema.Enum[wr.rand.Int()%len(schema.Enum)]
		var example any
		_ = enum.Decode(&example)
		return example
	}

	var minLength int64 = 3
	var maxLength int64 = 10
	if schema.MinLength != nil {
		minLength = *schema.MinLength
	}
	hasSchemaMaxLength := schema.MaxLength != nil
	schemaMaxLength := maxLength
	if schema.MaxLength != nil {
		maxLength = *schema.MaxLength
		schemaMaxLength = *schema.MaxLength
	}
	minLength, maxLength = boundedGeneratedStringRange(minLength, maxLength, maxGeneratedStringBytes)
	limitGeneratedString := func(value string) string {
		return truncateStringBytes(value, maxGeneratedStringBytes)
	}
	randomWord := func() string {
		return limitGeneratedString(wr.RandomWord(minLength, maxLength, 0))
	}

	// Formats build on several words, so the limits apply to a word only where it is the whole value.
	wholeWord := func() string {
		if hasSchemaMaxLength && schemaMaxLength == 0 {
			return ""
		}
		if schema.MinLength == nil && schemaMaxLength > 0 && schemaMaxLength < minLength {
			// Only the default minimum is above the maximum.
			return limitGeneratedString(wr.randomWordWithin(schemaMaxLength, schemaMaxLength))
		}
		return limitGeneratedString(wr.randomWordWithin(minLength, maxLength))
	}

	if schema.Examples != nil && len(schema.Examples) > 0 {
		if len(schema.Examples) > 1 && key == itemsType {
			renderedExamples := make([]any, len(schema.Examples))
			for i, exmp := range schema.Examples {
				if exmp != nil {
					var ex any
					_ = exmp.Decode(&ex)
					if ex != nil {
						renderedExamples[i] = fmt.Sprint(ex)
					}
				}
			}
			return renderedExamples
		}
		var renderedExample any
		if exmp := schema.Examples[0]; exmp != nil {
			var ex any
			_ = exmp.Decode(&ex)
			if ex != nil {
				renderedExample = fmt.Sprint(ex)
			}
		}
		return renderedExample
	}

	switch schema.Format {
	case dateTimeType:
		return limitGeneratedString(wr.now().Format(time.RFC3339))
	case dateType:
		return limitGeneratedString(wr.now().Format("2006-01-02"))
	case timeType:
		return limitGeneratedString(wr.now().Format("15:04:05"))
	case emailType:
		return limitGeneratedString(fmt.Sprintf("%s@%s.com", randomWord(), randomWord()))
	case hostnameType:
		return limitGeneratedString(fmt.Sprintf("%s.com", randomWord()))
	case ipv4Type:
		return limitGeneratedString(fmt.Sprintf("%d.%d.%d.%d",
			wr.rand.Int()%255, wr.rand.Int()%255, wr.rand.Int()%255, wr.rand.Int()%255))
	case ipv6Type:
		return limitGeneratedString(fmt.Sprintf("%04x:%04x:%04x:%04x:%04x:%04x:%04x:%04x",
			wr.rand.Intn(65535), wr.rand.Intn(65535), wr.rand.Intn(65535), wr.rand.Intn(65535),
			wr.rand.Intn(65535), wr.rand.Intn(65535), wr.rand.Intn(65535), wr.rand.Intn(65535),
		))
	case uriType:
		return limitGeneratedString(fmt.Sprintf("https://%s-%s-%s.com/%s",
			randomWord(), randomWord(), randomWord(), randomWord()))
	case uriReferenceType:
		return limitGeneratedString(fmt.Sprintf("/%s/%s", randomWord(), randomWord()))
	case uuidType:
		return limitGeneratedString(wr.PseudoUUID())
	case byteType, passwordType:
		return wholeWord()
	case binaryType:
		return limitGeneratedString(base64.StdEncoding.EncodeToString([]byte(randomWord())))
	case bigIntType:
		return limitGeneratedString(fmt.Sprint(wr.RandomInt(minLength, maxLength)))
	case decimalType:
		return limitGeneratedString(fmt.Sprint(wr.RandomFloat64()))
	default:
		if schema.Pattern != "" {
			str, err := wr.generatePatternString(schema.Pattern, schemaMaxLength, hasSchemaMaxLength)
			if err == nil {
				return str
			}
		}
		return wholeWord()
	}
}

func (wr *SchemaRenderer) renderMockNumberValue(schema *base.Schema) any {
	if schema == nil {
		return nil
	}
	if schema.Enum != nil && len(schema.Enum) > 0 {
		enum := schema.Enum[wr.rand.Int()%len(schema.Enum)]
		var example any
		_ = enum.Decode(&example)
		return example
	}

	minVal, maxVal, hasBounds := mockNumberBounds(schema)

	if schema.Examples != nil && len(schema.Examples) > 0 {
		var renderedExample any
		if exmp := schema.Examples[0]; exmp != nil {
			var ex any
			_ = exmp.Decode(&ex)
			renderedExample = ex
		}
		return renderedExample
	}

	minInt := int64(math.Ceil(minVal))
	maxInt := int64(math.Floor(maxVal))

	switch schema.Format {
	case floatType:
		if !hasBounds {
			return wr.rand.Float32()
		}
		return wr.randomFloat32InRange(minVal, maxVal)
	case doubleType:
		if !hasBounds {
			return wr.rand.Float64()
		}
		return wr.randomFloatInRange(minVal, maxVal)
	case int32Type:
		return int(wr.RandomInt(minInt, maxInt))
	case bigIntType:
		return wr.RandomInt(minInt, maxInt)
	case decimalType:
		if !hasBounds {
			return wr.RandomFloat64()
		}
		return wr.randomFloatInRange(minVal, maxVal)
	default:
		if allowsFractionalNumber(schema) && hasFractionalNumberBounds(schema) {
			return wr.randomFloatInRange(minVal, maxVal)
		}
		return wr.RandomInt(minInt, maxInt)
	}
}

func allowsFractionalNumber(schema *base.Schema) bool {
	return slices.Contains(schema.Type, numberType) || slices.Contains(schema.Type, decimalType)
}

func mockNumberBounds(schema *base.Schema) (float64, float64, bool) {
	hasMin := schema.Minimum != nil
	hasMax := schema.Maximum != nil
	if !hasMin && !hasMax {
		return 1, 100, false
	}
	minVal := 1.0
	maxVal := 100.0
	if hasMin {
		minVal = *schema.Minimum
	}
	if hasMax {
		maxVal = *schema.Maximum
	}
	if hasMin && !hasMax && minVal >= maxVal {
		maxVal = minVal + 100
	}
	if hasMax && !hasMin && maxVal <= minVal {
		minVal = maxVal - 100
	}
	return minVal, maxVal, true
}

func hasFractionalNumberBounds(schema *base.Schema) bool {
	if schema.Minimum != nil && math.Trunc(*schema.Minimum) != *schema.Minimum {
		return true
	}
	if schema.Maximum != nil && math.Trunc(*schema.Maximum) != *schema.Maximum {
		return true
	}
	return false
}

func (wr *SchemaRenderer) randomFloatInRange(minVal, maxVal float64) float64 {
	if maxVal <= minVal {
		return minVal
	}
	t := wr.rand.Float64()
	if minVal < 0 && maxVal > 0 {
		return (1-t)*minVal + t*maxVal
	}
	return minVal + t*(maxVal-minVal)
}

func (wr *SchemaRenderer) randomFloat32InRange(minVal, maxVal float64) float32 {
	if minFloat, maxFloat, ok := float32BoundsInRange(minVal, maxVal); ok {
		return float32(wr.randomFloatInRange(float64(minFloat), float64(maxFloat)))
	}
	return clampFloat32(wr.randomFloatInRange(minVal, maxVal))
}

func float32BoundsInRange(minVal, maxVal float64) (float32, float32, bool) {
	if maxVal < minVal || minVal > math.MaxFloat32 || maxVal < -math.MaxFloat32 {
		return 0, 0, false
	}
	minFloat := ceilFloat32(minVal)
	maxFloat := floorFloat32(maxVal)
	if minFloat > maxFloat {
		return 0, 0, false
	}
	return minFloat, maxFloat, true
}

func ceilFloat32(v float64) float32 {
	if v <= -math.MaxFloat32 {
		return -math.MaxFloat32
	}
	f := float32(v)
	if float64(f) < v {
		f = math.Nextafter32(f, float32(math.Inf(1)))
	}
	return f
}

func floorFloat32(v float64) float32 {
	if v >= math.MaxFloat32 {
		return math.MaxFloat32
	}
	f := float32(v)
	if float64(f) > v {
		f = math.Nextafter32(f, float32(math.Inf(-1)))
	}
	return f
}

func clampFloat32(v float64) float32 {
	if v > math.MaxFloat32 {
		return math.MaxFloat32
	}
	if v < -math.MaxFloat32 {
		return -math.MaxFloat32
	}
	return float32(v)
}
