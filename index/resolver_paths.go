// Copyright 2022-2026 Dave Shanley / Quobix
// SPDX-License-Identifier: MIT

package index

import (
	"net/url"
	"path/filepath"
	"strings"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/utils"
)

func (resolver *Resolver) buildDefPath(ref *Reference, l string) string {
	def := ""
	exp := strings.Split(l, "#/")
	if len(exp) == 2 {
		// Reference contains a fragment (e.g. "file.yaml#/components/schemas/Foo" or "#/definitions/Bar").
		if exp[0] != "" {
			// Has a file/URL portion before the fragment.
			if !strings.HasPrefix(exp[0], "http") {
				if !filepath.IsAbs(exp[0]) || strings.HasPrefix(ref.FullDefinition, "http") {
					// Relative file path — resolve against the parent ref's location.
					if strings.HasPrefix(ref.FullDefinition, "http") {
						// Parent is a remote URL: resolve relative path against the URL's directory.
						def = l
						if len(exp[1]) > 0 {
							def = resolveRefWithSchemaBase(l, ref.FullDefinition)
						}
					} else {
						// Parent is a local file path: resolve relative to the parent's directory.
						z := strings.Split(ref.FullDefinition, "#/")
						if len(z) == 2 {
							if len(z[0]) > 0 {
								abs := resolver.resolveLocalRefPath(z[0], filepath.Dir(z[0]), exp[0])
								def = abs + "#/" + exp[1]
							} else {
								abs, _ := filepath.Abs(exp[0])
								def = abs + "#/" + exp[1]
							}
						} else {
							abs := resolver.resolveLocalRefPath(ref.FullDefinition, filepath.Dir(ref.FullDefinition), exp[0])
							def = abs + "#/" + exp[1]
						}
					}
				}
			} else {
				// Preserve the complete pointer: a trailing slash selects an empty-name member.
				def = l
			}
		} else if strings.HasPrefix(ref.FullDefinition, "http") {
			// Fragment-only ref (e.g. "#/components/schemas/Foo") with a remote parent.
			u, _ := url.Parse(ref.FullDefinition)
			u.Fragment = ""
			def = u.String() + "#/" + exp[1]
		} else if strings.HasPrefix(ref.FullDefinition, "#/") {
			// Fragment-only ref with a fragment-only parent — keep as local fragment.
			def = "#/" + exp[1]
		} else {
			// Fragment-only ref with a local file parent — prepend the file portion.
			fdexp := strings.Split(ref.FullDefinition, "#/")
			def = fdexp[0] + "#/" + exp[1]
		}
	} else if strings.HasPrefix(l, "http") {
		// No fragment, absolute HTTP URL — use as-is.
		def = l
	} else if strings.HasPrefix(ref.FullDefinition, "http") {
		// No fragment, relative path with a remote parent — resolve against the URL.
		def = resolveRefWithSchemaBase(l, ref.FullDefinition)
	} else {
		// No fragment, local relative path — resolve against the parent's directory.
		lookupRef := strings.Split(ref.FullDefinition, "#/")
		def = resolver.resolveLocalRefPath(lookupRef[0], filepath.Dir(lookupRef[0]), l)
	}

	return def
}

// baseReferenceForNode returns the reference that a relative $ref read from valueNode resolves against. In-place
// resolution copies a resolved target's content into the referring node, so a walk of one file can reach a $ref that
// another file wrote. That $ref is relative to the file that wrote it. When another index holds valueNode, its file is
// the base, whether it is a local path or a URL; otherwise ref is unchanged.
func (resolver *Resolver) baseReferenceForNode(ref *Reference, valueNode *yaml.Node) *Reference {
	if ref == nil || valueNode == nil || resolver.specIndex == nil {
		return ref
	}
	file, _, _ := strings.Cut(ref.FullDefinition, "#/")
	if file == "" {
		return ref
	}
	base := resolver.nodeBaseFile(valueNode, file)
	if base == file {
		return ref
	}
	return &Reference{FullDefinition: base}
}

// Copied content retains the scalar nodes from the file that declared the $ref or $id.
func (resolver *Resolver) nodeBaseFile(value *yaml.Node, fallback string) string {
	if rolodex := resolver.specIndex.GetRolodex(); rolodex != nil {
		if owner := rolodex.indexHoldingNode(value, fallback); owner != nil && owner.specAbsolutePath != "" {
			return owner.specAbsolutePath
		}
	}
	return fallback
}

func (resolver *Resolver) resolveLocalRefPath(sourceFile, base, ref string) string {
	if resolver != nil && resolver.specIndex != nil {
		if strings.HasPrefix(sourceFile, "http") {
			sourceFile = ""
		}
		return resolver.specIndex.resolveRelativeFrom(sourceFile, base, ref)
	}
	abs, _ := filepath.Abs(utils.CheckPathOverlap(base, ref, string(filepath.Separator)))
	return abs
}

func (resolver *Resolver) buildDefPathWithSchemaBase(ref *Reference, l string, schemaIDBase string) string {
	if schemaIDBase != "" {
		normalized := resolveRefWithSchemaBase(l, schemaIDBase)
		if normalized != l {
			return normalized
		}
	}
	return resolver.buildDefPath(ref, l)
}

func (resolver *Resolver) resolveSchemaIdBase(parentBase string, node *yaml.Node, ref *Reference) string {
	if node == nil || node.Kind != yaml.MappingNode {
		return parentBase
	}
	id := schemaIDValueNode(node)
	if id == nil || id.Value == "" {
		return parentBase
	}
	resolved, err := resolveSchemaID(id.Value, func() string {
		if parentBase != "" || resolver.specIndex == nil {
			return parentBase
		}
		// Most walks already have the declaring index. Copied content can
		// belong to another file, so verify the pointer before using it.
		if ref != nil && ref.Index != nil && ref.Index.specAbsolutePath != "" && ref.Index.holdsNode(id) {
			return ref.Index.specAbsolutePath
		}
		return resolver.nodeBaseFile(id, resolver.specIndex.specAbsolutePath)
	})
	if err != nil || resolved == "" {
		return id.Value
	}
	return resolved
}

// ResolvePendingNodes applies deferred node content replacements that were collected during resolution.
func (resolver *Resolver) ResolvePendingNodes() {
	for _, r := range resolver.specIndex.pendingResolve {
		r.ref.Node.Content = r.nodes
	}
}
