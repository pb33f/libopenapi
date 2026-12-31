// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package renderer

import (
	"math"

	"github.com/pb33f/go-yaml"
)

const (
	// maxMockGrowth bounds a whole mock when budgets are enforced, as a multiple of MaxMockBytes. By default that is
	// 16 MB. The largest mock in the DocuSign document, which has the largest we know of, comes to 1.1 MB.
	maxMockGrowth = 16

	// maxBestEffortMockGrowth is the same for a mock with no budgets, which is never refused, only cut short. By
	// default that is 134 MB, and the largest in the DocuSign document comes to 28 MB.
	maxBestEffortMockGrowth = 128

	// mockNodeBytes is what each visit to a schema counts for, so that one that comes to nothing is not free.
	mockNodeBytes = 16

	// maxMockPatternSteps bounds the steps that every pattern in a mock takes together. Past it, a string is a word.
	maxMockPatternSteps = 1 << 20

	mockTooLargePlaceholder = "too large to continue rendering..."
)

// mockTotal adds up everything in a mock. The budgets count what is rendered, and a schema that was rendered before
// goes into the mock again as one value, however much is in it. So does an example. That way a few hundred bytes of
// nested lists, or of schemas that refer to one another, can come to more than any machine can hold.
type mockTotal struct {
	bytes    int
	limit    int
	steps    int // taken by patterns, see maxMockPatternSteps
	examples map[*yaml.Node]mockPart
}

// mockPart is a finished value, which can be in a mock any number of times, and what it adds to the total each time.
// Nothing changes a value once it is a part.
type mockPart struct {
	value any
	bytes int
}

func newMockTotal(options MockGenerationOptions, enforceBudgets bool) *mockTotal {
	budget, growth := options.MaxMockBytes, maxMockGrowth
	if !enforceBudgets {
		// a budget set lower than the default has never applied here.
		budget, growth = max(budget, DefaultMaxMockBytes), maxBestEffortMockGrowth
	}
	return &mockTotal{
		limit:    min(budget, math.MaxInt/growth) * growth,
		examples: make(map[*yaml.Node]mockPart),
	}
}

// full reports that the mock has all it can hold. Each schema that is still to come is a placeholder, and each list
// stops where it is.
func (t *mockTotal) full() bool {
	return t.bytes > t.limit
}

// example gives the value of an example, which is decoded the first time it is asked for.
func (t *mockTotal) example(node *yaml.Node, decode func(*yaml.Node) any) mockPart {
	part, found := t.examples[node]
	if !found {
		part.value = decode(node)
		part.bytes = wholeMockValueBytes(part.value)
		t.examples[node] = part
	}
	return part
}

// wholeMockValueBytes estimates the size of a value and everything inside it.
func wholeMockValueBytes(value any) int {
	bytes := estimatedMockValueBytes(value)
	switch v := value.(type) {
	case mockObject:
		for name, child := range v.FromOldest() {
			bytes += len(name) + 4 + wholeMockValueBytes(child)
		}
	case map[string]any:
		for name, child := range v {
			bytes += len(name) + 4 + wholeMockValueBytes(child)
		}
	case []any:
		for _, child := range v {
			bytes += wholeMockValueBytes(child)
		}
	}
	return bytes
}
