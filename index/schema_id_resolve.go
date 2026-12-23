// Copyright 2022-2025 Princess Beef Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package index

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/utils"
)

// FindSchemaIdInNode looks for a $id key in a mapping node and returns its value.
// Returns empty string if not found or if the node is not a mapping.
func FindSchemaIdInNode(node *yaml.Node) string {
	if id := schemaIDValueNode(node); id != nil {
		return id.Value
	}
	return ""
}

func schemaIDValueNode(node *yaml.Node) *yaml.Node {
	if node == nil {
		return nil
	}
	if node.Kind == yaml.DocumentNode && len(node.Content) > 0 {
		node = node.Content[0]
	}
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(node.Content)-1; i += 2 {
		if node.Content[i].Value == "$id" && utils.IsNodeStringValue(node.Content[i+1]) {
			return node.Content[i+1]
		}
	}
	return nil
}

// ValidateSchemaId checks if a $id value is valid per JSON Schema 2020-12 spec.
// Per the spec, $id MUST NOT contain a fragment identifier (#).
func ValidateSchemaId(id string) error {
	if id == "" {
		return fmt.Errorf("$id cannot be empty")
	}
	if strings.Contains(id, "#") {
		return fmt.Errorf("$id must not contain fragment identifier '#': %s (use $anchor instead)", id)
	}
	return nil
}

// ResolveSchemaId resolves a potentially relative $id against a base URI.
// Returns the fully resolved absolute URI.
func ResolveSchemaId(id string, baseUri string) (string, error) {
	return resolveSchemaID(id, func() string { return baseUri })
}

// Looking up the declaring file is only necessary for a relative identifier.
func resolveSchemaID(id string, base func() string) (string, error) {
	if id == "" {
		return "", fmt.Errorf("$id cannot be empty")
	}

	parsedId, err := url.Parse(id)
	if err != nil {
		return "", fmt.Errorf("invalid $id URI: %s: %w", id, err)
	}

	// Absolute $id is used directly
	if parsedId.IsAbs() {
		return id, nil
	}

	baseUri := base()
	if baseUri == "" {
		return id, nil
	}

	resolved, err := resolveSchemaURI(baseUri, parsedId)
	if err != nil {
		return "", fmt.Errorf("invalid base URI: %s: %w", baseUri, err)
	}
	return resolved, nil
}

// ResolveRefAgainstSchemaId resolves a $ref value against the current $id scope.
// Absolute refs are returned as-is; relative refs are resolved against the nearest ancestor $id.
func ResolveRefAgainstSchemaId(ref string, scope *SchemaIdScope) (string, error) {
	if ref == "" {
		return "", fmt.Errorf("$ref cannot be empty")
	}

	parsedRef, err := url.Parse(ref)
	if err != nil {
		return "", fmt.Errorf("invalid $ref URI: %s: %w", ref, err)
	}

	if parsedRef.IsAbs() {
		return ref, nil
	}

	if scope == nil || scope.BaseUri == "" {
		return ref, nil
	}

	resolved, err := resolveSchemaURI(scope.BaseUri, parsedRef)
	if err != nil {
		return "", fmt.Errorf("invalid base URI in scope: %s: %w", scope.BaseUri, err)
	}
	return resolved, nil
}

// A native drive path is opaque to net/url. Resolve its path as a hierarchy,
// then restore the native separators without changing the query or fragment.
func resolveSchemaURI(base string, relative *url.URL) (string, error) {
	drive := ""
	if len(base) >= 3 && base[1] == ':' && base[2] == '\\' {
		drive, base = base[:2], base[2:]
	}
	windows := drive != "" || strings.HasPrefix(base, `\\`)
	if windows {
		base = strings.ReplaceAll(base, `\`, "/")
	}
	// The local base is already a file name. Protect literal percent signs
	// so a second resolution cannot turn an encoded slash into a directory.
	local := windows || (strings.HasPrefix(base, "/") && !strings.HasPrefix(base, "//") && relative.Host == "")
	if local {
		if strings.Contains(base, "%") {
			end := strings.IndexAny(base, "?#")
			if end < 0 {
				end = len(base)
			}
			base = strings.ReplaceAll(base[:end], "%", "%25") + base[end:]
		}
		if relative.RawPath != "" || strings.ContainsAny(relative.Path, "#?%") {
			path := relative.RawPath
			if path == "" {
				path = relative.EscapedPath()
			}
			relative.Path = localSchemaPath(path, relative.Path)
			relative.RawPath = ""
		}
	}
	parsed, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	resolved := parsed.ResolveReference(relative)
	if !local {
		return resolved.String(), nil
	}
	// Local indexes use native Unicode and spaces in their keys.
	path := resolved.Path
	if windows {
		if resolved.Host != "" {
			drive = `\\` + resolved.Host
		}
		path = drive + strings.ReplaceAll(path, "/", `\`)
	}
	resolved.Host, resolved.Path, resolved.RawPath = "", "", ""
	return path + resolved.String(), nil
}

// Local registry keys use native spaces and UTF-8, even alongside escaped
// delimiters. net/url has already validated each escape and decoded its byte.
func localSchemaPath(raw, decoded string) string {
	var path strings.Builder
	start := 0
	for i, j := 0, 0; i < len(raw); j++ {
		if raw[i] != '%' {
			i++
			continue
		}
		if c := decoded[j]; c == ' ' || c >= utf8.RuneSelf {
			if start == 0 {
				path.Grow(len(raw))
			}
			path.WriteString(raw[start:i])
			path.WriteByte(c)
			start = i + 3
		}
		i += 3
	}
	if start == 0 {
		return raw
	}
	path.WriteString(raw[start:])
	return path.String()
}

// resolveRefWithSchemaBase resolves a ref against a base URI if provided.
// Returns the original ref if no base is provided or resolution fails.
func resolveRefWithSchemaBase(ref string, base string) string {
	if ref == "" || base == "" {
		return ref
	}
	resolved, err := ResolveRefAgainstSchemaId(ref, &SchemaIdScope{BaseUri: base})
	if err != nil || resolved == "" {
		return ref
	}
	return resolved
}

// SplitRefFragment splits a reference into base URI and fragment components.
// Example: "https://example.com/schema.json#/definitions/Pet" ->
// baseUri="https://example.com/schema.json", fragment="#/definitions/Pet"
func SplitRefFragment(ref string) (baseUri string, fragment string) {
	idx := strings.Index(ref, "#")
	if idx == -1 {
		return ref, ""
	}
	return ref[:idx], ref[idx:]
}

func joinSchemaIdDefinitionPath(definitionPath, fragment string) string {
	if definitionPath == "" {
		return ""
	}
	normalizedFragment := strings.TrimPrefix(fragment, "#")
	if normalizedFragment == "" || normalizedFragment == "/" {
		return definitionPath
	}
	if definitionPath == "#" {
		return "#" + normalizedFragment
	}
	return strings.TrimRight(definitionPath, "/") + normalizedFragment
}

func buildSchemaIdResolvedReference(index *SpecIndex, entry *SchemaIdEntry, originalRef, baseUri, fragment string) *Reference {
	if entry == nil {
		return nil
	}

	node := entry.SchemaNode
	if fragment != "" && entry.SchemaNode != nil {
		decodedFragment, err := url.PathUnescape(fragment)
		if err != nil {
			return nil
		}
		node = navigateToFragment(entry.SchemaNode, decodedFragment)
		if node == nil {
			return nil
		}
	}

	definition := originalRef
	fullDefinition := originalRef
	if entry.DefinitionPath != "" {
		definition = joinSchemaIdDefinitionPath(entry.DefinitionPath, fragment)
		fullDefinition = definition
		if entry.Index != nil {
			if specPath := entry.Index.GetSpecAbsolutePath(); specPath != "" {
				fullDefinition = specPath + definition
			}
		}
	}

	remoteLocation := ""
	if entry.Index != nil {
		remoteLocation = entry.Index.GetSpecAbsolutePath()
	}

	return &Reference{
		FullDefinition: fullDefinition,
		Definition:     definition,
		Name:           baseUri,
		RawRef:         originalRef,
		SchemaIdBase:   baseUri,
		Node:           node,
		IsRemote:       entry.Index != index,
		RemoteLocation: remoteLocation,
		Index:          entry.Index,
	}
}

// ResolveRefViaSchemaId attempts to resolve a $ref via the $id registry.
// Implements JSON Schema 2020-12 $id-based resolution:
// 1. Split ref into base URI and fragment
// 2. Look up base URI in $id registry
// 3. Navigate to fragment within found schema if present
// Returns nil if the ref cannot be resolved via $id.
func (index *SpecIndex) ResolveRefViaSchemaId(ref string) *Reference {
	if ref == "" {
		return nil
	}

	baseUri, fragment := SplitRefFragment(ref)

	// Local fragment refs are not $id-based
	if baseUri == "" {
		return nil
	}

	// Check local index first, then rolodex global registry
	entry := index.GetSchemaById(baseUri)
	if entry == nil && index.rolodex != nil {
		entry = index.rolodex.LookupSchemaById(baseUri)
	}

	if entry == nil {
		return nil
	}

	return buildSchemaIdResolvedReference(index, entry, ref, baseUri, fragment)
}

func (index *SpecIndex) resolveRefViaSchemaIdPath(path string) *Reference {
	if path == "" || !strings.HasPrefix(path, "/") {
		return nil
	}

	originalRef := path
	path, fragment := SplitRefFragment(path)
	entries := index.GetAllSchemaIds()
	if index.rolodex != nil {
		global := index.rolodex.GetAllGlobalSchemaIds()
		if len(global) > 0 {
			entries = global
		}
	}

	var match *SchemaIdEntry
	for _, entry := range entries {
		if entry == nil {
			continue
		}
		u, err := url.Parse(entry.GetKey())
		if err != nil || !u.IsAbs() || u.Path == "" {
			continue
		}
		if u.Path == path {
			if match != nil {
				return nil
			}
			match = entry
		}
	}
	if match == nil {
		return nil
	}

	baseUri := match.GetKey()
	return buildSchemaIdResolvedReference(index, match, originalRef, baseUri, fragment)
}

// navigateToFragment navigates to a JSON pointer fragment within a YAML node.
// Fragment format: "#/path/to/node" or "/path/to/node"
func navigateToFragment(root *yaml.Node, fragment string) *yaml.Node {
	if root == nil || fragment == "" {
		return nil
	}

	path := strings.TrimPrefix(fragment, "#")
	if path == "" {
		return root
	}

	segments := strings.Split(strings.TrimPrefix(path, "/"), "/")

	current := root
	if current.Kind == yaml.DocumentNode && len(current.Content) > 0 {
		current = current.Content[0]
	}

	for _, segment := range segments {
		// Decode JSON pointer escapes (~1 = /, ~0 = ~)
		segment = strings.ReplaceAll(segment, "~1", "/")
		segment = strings.ReplaceAll(segment, "~0", "~")

		current = utils.ResolveMergeNodes(current)
		if current == nil {
			return nil
		}
		found := false
		if current.Kind == yaml.MappingNode {
			for i := 0; i < len(current.Content)-1; i += 2 {
				if current.Content[i].Value == segment {
					current = current.Content[i+1]
					found = true
					break
				}
			}
		} else if current.Kind == yaml.SequenceNode {
			if len(segment) > 1 && segment[0] == '0' {
				return nil
			}
			idx, err := strconv.ParseUint(segment, 10, 64)
			if err != nil || idx >= uint64(len(current.Content)) {
				return nil
			}
			current = current.Content[idx]
			found = true
		}

		if !found {
			return nil
		}
	}

	return utils.ResolveMergeNodes(current)
}
