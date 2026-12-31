// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package renderer

import (
	"bytes"
	"encoding/json"
	"sort"

	"github.com/pb33f/go-yaml"
)

// maxOrderedExampleDepth bounds how deep an example is read. Anything deeper is decoded by yaml, as before.
const maxOrderedExampleDepth = 512

// orderedExampleValue decodes an example the way yaml does, except that an object keeps its names in the order
// the example writes them. A node that cannot be read that way (an alias, a merge key, a name that is not a
// scalar, a name given twice) is decoded whole by yaml, exactly as it was before ordering existed.
func orderedExampleValue(node *yaml.Node) any {
	if value, ok := orderedNodeValue(node, 0); ok {
		return value
	}
	var decoded any
	if node != nil {
		_ = node.Decode(&decoded)
	}
	return decoded
}

func orderedNodeValue(node *yaml.Node, depth int) (any, bool) {
	if node == nil || depth > maxOrderedExampleDepth {
		return nil, false
	}
	switch node.Kind {
	case yaml.DocumentNode:
		if len(node.Content) != 1 {
			return nil, false
		}
		return orderedNodeValue(node.Content[0], depth+1)
	case yaml.MappingNode:
		if len(node.Content)%2 != 0 {
			return nil, false
		}
		object := newMockObject()
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			if key == nil || key.Kind != yaml.ScalarNode || key.ShortTag() == "!!merge" {
				return nil, false
			}
			if _, exists := object.Get(key.Value); exists {
				return nil, false
			}
			value, ok := orderedNodeValue(node.Content[i+1], depth+1)
			if !ok {
				return nil, false
			}
			object.Set(key.Value, value)
		}
		return object, true
	case yaml.SequenceNode:
		list := make([]any, len(node.Content))
		for i, child := range node.Content {
			value, ok := orderedNodeValue(child, depth+1)
			if !ok {
				return nil, false
			}
			list[i] = value
		}
		return list, true
	case yaml.ScalarNode:
		var value any
		if err := node.Decode(&value); err != nil {
			return nil, false
		}
		return value, true
	}
	return nil, false
}

// plainMockValue gives a mock value as plain Go maps and slices, which is what RenderSchema has always returned.
// The order of an object's names is lost: a Go map has none.
func plainMockValue(value any) any {
	switch v := value.(type) {
	case mockObject:
		if v == nil {
			return nil
		}
		plain := make(map[string]any, v.Len())
		for name, child := range v.FromOldest() {
			plain[name] = plainMockValue(child)
		}
		return plain
	case map[string]any:
		plain := make(map[string]any, len(v))
		for name, child := range v {
			plain[name] = plainMockValue(child)
		}
		return plain
	case []any:
		plain := make([]any, len(v))
		for i, child := range v {
			plain[i] = plainMockValue(child)
		}
		return plain
	}
	return value
}

// asMockObject gives an object in a mock value as an ordered one. A plain map, which is what yaml decodes an
// example it alone can read into, is given as a new ordered object with its names sorted. Anything else is not
// an object.
func asMockObject(value any) (mockObject, bool) {
	switch object := value.(type) {
	case mockObject:
		return object, object != nil
	case map[string]any:
		ordered := newMockObject()
		for _, name := range sortedMockKeys(object) {
			ordered.Set(name, object[name])
		}
		return ordered, true
	}
	return nil, false
}

// mockYAMLNode gives a mock value that holds ordered objects as a yaml node, each object's names in their order.
//
// yaml has no ordered map of its own, and the ordered map encodes every name and value separately, to text and
// back, again at every depth. Here the objects and lists are built as nodes directly, and all that they hold is
// encoded by yaml once, together, so the text is the same and the work is done one time.
//
// A value with no ordered object in it, or one yaml cannot encode, is left for yaml to write as it always has.
func mockYAMLNode(value any) (*yaml.Node, bool) {
	var builder mockYAMLBuilder
	node := builder.node(value)
	if !builder.ordered {
		return nil, false
	}
	var encoded yaml.Node
	if err := encoded.Encode(builder.values); err != nil || len(encoded.Content) != len(builder.holes) {
		return nil, false
	}
	for i, hole := range builder.holes {
		*hole = *encoded.Content[i]
	}
	return node, true
}

// mockYAMLBuilder builds the nodes of objects and lists, and leaves a hole for each value yaml is to encode.
type mockYAMLBuilder struct {
	values  []any
	holes   []*yaml.Node
	ordered bool
}

func (b *mockYAMLBuilder) node(value any) *yaml.Node {
	switch v := value.(type) {
	case mockObject:
		if v != nil {
			b.ordered = true
			node := &yaml.Node{Kind: yaml.MappingNode}
			for name, child := range v.FromOldest() {
				node.Content = append(node.Content, b.hole(name), b.node(child))
			}
			return node
		}
	case []any:
		// an empty list is left to yaml, which writes it as [].
		if len(v) > 0 {
			node := &yaml.Node{Kind: yaml.SequenceNode}
			for _, child := range v {
				node.Content = append(node.Content, b.node(child))
			}
			return node
		}
	}
	return b.hole(value)
}

func (b *mockYAMLBuilder) hole(value any) *yaml.Node {
	hole := &yaml.Node{}
	b.values = append(b.values, value)
	b.holes = append(b.holes, hole)
	return hole
}

// mockJSON gives a mock value as compact JSON, or nothing when it holds a value JSON cannot. The ordered map
// encodes what is inside it to text again at every depth. Here everything is written once.
func mockJSON(value any) []byte {
	var out bytes.Buffer
	if writeMockJSON(&out, value) != nil {
		return nil
	}
	return out.Bytes()
}

func writeMockJSON(out *bytes.Buffer, value any) error {
	switch v := value.(type) {
	case mockObject:
		if v == nil {
			break
		}
		separator := byte('{')
		for name, child := range v.FromOldest() {
			out.WriteByte(separator)
			separator = ','
			if err := writeMockJSON(out, name); err != nil {
				return err
			}
			out.WriteByte(':')
			if err := writeMockJSON(out, child); err != nil {
				return err
			}
		}
		if separator == '{' {
			out.WriteByte('{')
		}
		out.WriteByte('}')
		return nil
	case []any:
		if v == nil {
			break
		}
		out.WriteByte('[')
		for i, child := range v {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := writeMockJSON(out, child); err != nil {
				return err
			}
		}
		out.WriteByte(']')
		return nil
	}
	encoded, err := json.Marshal(value)
	out.Write(encoded)
	return err
}

func sortedMockKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
