// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low/base"
	"github.com/pb33f/libopenapi/utils"
)

// list topology applies only to arrays. Preserve the authored removal even
// if both schemas rule arrays out. Other annotations keep their own rules.
func (d documentComparison) classifySchemaExtensions(before, after *base.Schema, changes *ExtensionChanges) {
	for _, edit := range changes.GetAllChanges() {
		rules := d.rules
		if rules == nil {
			rules = GetActiveBreakingRulesConfig()
		}
		if action := rules.explicitAction(CompSchema, PropExtensions, edit.ChangeType); action != nil {
			edit.Breaking = *action
		} else if edit.ChangeType == ObjectRemoved && edit.Property == "x-kubernetes-list-type" &&
			usageField(before.RootNode, edit.Property) != nil &&
			excludesArrays(before, make(map[*yaml.Node]bool)) && excludesArrays(after, make(map[*yaml.Node]bool)) {
			edit.Breaking = false
		}
		if override := d.schemaExtensionBreaking; override != nil {
			edit.Breaking = override(before, after, edit)
		}
	}
}

// A single conjunct can rule arrays out. An untyped schema, an unresolved
// reference or a cycle alone cannot establish this.
func excludesArrays(schema *base.Schema, seen map[*yaml.Node]bool) bool {
	if schema == nil || schema.RootNode == nil || seen[schema.RootNode] {
		return false
	}
	seen[schema.RootNode] = true
	if declared := schema.Type.ValueNode; declared != nil {
		var walker usageWalker
		if types, ok := walker.declaredTypes(utils.NodeAlias(declared), false); ok && types&arrayType == 0 {
			return true
		}
	}
	for _, branch := range schema.AllOf.Value {
		if branch.Value != nil && excludesArrays(branch.Value.Schema(), seen) {
			return true
		}
	}
	return false
}
