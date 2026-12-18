// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"mime"
	"strconv"
	"strings"

	"github.com/pb33f/go-yaml"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
)

// encodingEffect compares the types accepted on the part, keeping changes to
// inactive fields in the report. Presence matters even for an explicit false.
func encodingEffect(a, b useSite, old, next *v3.Encoding) string {
	media, _, err := mime.ParseMediaType(a.media)
	if err != nil || a.media != b.media || !strings.HasPrefix(media, "multipart/") || a.graph.nullable || b.graph.nullable {
		return ""
	}
	if media == "multipart/form-data" {
		explicit := func(e *v3.Encoding) bool {
			return !e.Style.IsEmpty() || !e.Explode.IsEmpty() || !e.AllowReserved.IsEmpty()
		}
		if explicit(old) && explicit(next) {
			return equivalent
		}
		if explicit(old) != explicit(next) {
			return unknownEffect
		}
	}
	before, after := a.partTypes(old), b.partTypes(next)
	if len(before) == 0 || len(after) == 0 {
		return unknownEffect
	}
	lost, gained := !after.covers(before), !before.covers(after)
	switch {
	case lost && gained:
		return replaced
	case lost:
		return narrower
	case gained:
		return wider
	default:
		return equivalent
	}
}

type mediaRange struct {
	major, minor string
	parameters   map[string]string
}

type mediaRanges []mediaRange

func (set mediaRanges) covers(other mediaRanges) bool {
	for _, item := range other {
		covered := false
		for _, r := range set {
			if r.contains(item) {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

func (r mediaRange) contains(item mediaRange) bool {
	if r.major != "*" && r.major != item.major || r.minor != "*" && r.minor != item.minor {
		return false
	}
	for k, v := range r.parameters {
		actual, ok := item.parameters[k]
		if !ok || v != actual && !(k == "charset" && strings.EqualFold(v, actual)) {
			return false
		}
	}
	return true
}

// split only unquoted commas. Let mime handle quoted parameters and escapes.
func parseMediaRanges(value string) mediaRanges {
	var out mediaRanges
	start := 0
	quoted, escape := false, false
	for i := 0; i <= len(value); i++ {
		if i == len(value) || value[i] == ',' && !quoted {
			mt, params, err := mime.ParseMediaType(value[start:i])
			major, minor, ok := strings.Cut(mt, "/")
			if err != nil || !ok || major == "*" && minor != "*" {
				return nil
			}
			out = append(out, mediaRange{major, minor, params})
			start = i + 1
			continue
		}
		if escape {
			escape = false
			continue
		}
		switch value[i] {
		case '"':
			quoted = !quoted
		case '\\':
			escape = quoted
		}
	}
	return out
}

// resolve pure local references. Each hop must consume a distinct target,
// so the number of indexed targets also bounds cyclic inputs.
func (s useSite) partSchema(n *yaml.Node) *yaml.Node {
	for i := 0; i <= len(s.graph.targets); i++ {
		ref := usageField(n, v3.RefLabel)
		if ref == nil {
			return n
		}
		if len(n.Content) != 2 {
			return nil
		}
		n = s.graph.targets[ref]
	}
	return nil
}

func (s useSite) partTypes(e *v3.Encoding) mediaRanges {
	if !e.ContentType.IsEmpty() {
		return parseMediaRanges(e.ContentType.Value)
	}
	if s.part.parent == nil {
		return nil
	}
	schema := s.partSchema(usageField(s.part.parent.node, v3.SchemaLabel))
	switch s.part.key {
	case v3.EncodingLabel:
		schema = s.partSchema(usageField(usageField(schema, v3.PropertiesLabel), s.part.name))
		if t := usageField(schema, v3.TypeLabel); t != nil && t.Value == "array" {
			schema = usageField(schema, v3.ItemsLabel)
		}
	case v3.ItemEncodingLabel:
		if item := usageField(s.part.parent.node, v3.ItemSchemaLabel); item != nil {
			schema = item
		} else {
			schema = usageField(schema, v3.ItemsLabel)
		}
	case v3.PrefixEncodingLabel:
		parts := usageField(schema, v3.PrefixItemsLabel)
		i, err := strconv.Atoi(s.part.name)
		if parts == nil || err != nil || i < 0 || i >= len(parts.Content) {
			return nil
		}
		schema = parts.Content[i]
	}
	schema = s.partSchema(schema)
	if schema == nil || schema.Kind != yaml.MappingNode {
		return nil
	}
	t := usageField(schema, v3.TypeLabel)
	if t == nil {
		return nil
	}
	switch t.Value {
	case "string":
		if usageField(schema, v3.ContentEncodingLabel) != nil {
			return parseMediaRanges("application/octet-stream")
		}
		fallthrough
	case "integer", "number", "boolean":
		return parseMediaRanges("text/plain")
	case "object", "array":
		return parseMediaRanges("application/json")
	}
	return nil
}
