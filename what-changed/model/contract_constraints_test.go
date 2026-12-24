// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"testing"

	"github.com/pb33f/libopenapi/datamodel/low/base"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/testify/require"
)

func TestExplicitLimitRuleOnlyAppliesToConfiguredAction(t *testing.T) {
	enabled := true
	rules := &BreakingRulesConfig{Schema: &SchemaRules{Maximum: &BreakingChangeRule{Modified: &enabled}}}
	require.Same(t, &enabled, rules.explicitAction(CompSchema, PropMaximum, Modified))
	require.Nil(t, rules.explicitAction(CompSchema, PropMaximum, ObjectAdded))
	require.Nil(t, rules.explicitAction(CompSchema, "x-limit", Modified))
}

func constraintSchema(t *testing.T, definition string) *base.Schema {
	t.Helper()
	doc := buildUsageDocument(t, usageSpec(usageResponseOnly, "    Widget: {"+definition+"}"))
	s := componentDeclarations(doc)()["Widget"].Schema()
	require.NotNil(t, s)
	return s
}

func TestNewResponseFieldAgainstDictionary(t *testing.T) {
	site := useSite{useOrigin: &useOrigin{graph: &contractIndex{}, flow: "output"}}
	for _, tc := range []struct{ extra, want string }{
		{"false", wider},
		{"{type: string}", equivalent},
		{"{type: string, maxLength: 5}", unknownEffect},
		{"true, unevaluatedProperties: false", unknownEffect},
	} {
		object := "type: object, additionalProperties: " + tc.extra
		old := constraintSchema(t, object)
		next := constraintSchema(t, object+", properties: {sku: {type: string}}")
		fields := &schemaChecks{old: exactFields(old), next: exactFields(next)}
		ch := &Change{Property: v3.PropertiesLabel, ChangeType: ObjectAdded, New: "sku", NewObject: fields.next["sku"]}
		require.Equal(t, tc.want, schemaEffect(ch, old, next, fields, site, site), tc.extra)
		if tc.want == equivalent {
			// An unavailable dictionary schema cannot prove equivalence.
			old.AdditionalProperties.Value.A = new(base.SchemaProxy)
			require.Equal(t, unknownEffect, schemaEffect(ch, old, next, fields, site, site))
		}
	}
	old := constraintSchema(t, "type: object, unevaluatedProperties: false")
	next := constraintSchema(t, "type: object, additionalProperties: true, unevaluatedProperties: false")
	ch := &Change{Property: v3.AdditionalPropertiesLabel, ChangeType: PropertyAdded}
	require.Equal(t, unknownEffect, schemaEffect(ch, old, next, &schemaChecks{}, site, site))
}

func TestDialectMigrationAndNullMembership(t *testing.T) {
	legacy := constraintSchema(t, "type: string, nullable: true")
	union := constraintSchema(t, "type: [string, 'null']")
	a := useSite{useOrigin: &useOrigin{graph: &contractIndex{nullable: true}}, scope: legacy.RootNode}
	b := useSite{useOrigin: &useOrigin{graph: &contractIndex{}}, scope: union.RootNode}
	ch := &Change{Property: v3.NullableLabel, ChangeType: PropertyRemoved}
	require.Equal(t, equivalent, schemaEffect(ch, legacy, union, &schemaChecks{}, a, b))
	require.Equal(t, equivalent, schemaEffect(ch, legacy, union, &schemaChecks{}, b, b))
	// A boolean exclusive flag and a numeric exclusive limit use different units.
	left := constraintSchema(t, "minimum: 1, exclusiveMinimum: true")
	right := constraintSchema(t, "exclusiveMinimum: 1")
	ch = &Change{Property: v3.ExclusiveMinimumLabel, ChangeType: Modified, Original: "true", New: "1"}
	require.Equal(t, unknownEffect, (&schemaChecks{}).boundEffect(ch, left, right, a, b, false))

	enum := contractNode(t, "{type: [string, 'null'], enum: [one, two]}")
	b.scope = enum
	plain := contractNode(t, "{type: string}")
	require.Equal(t, equivalent, typeEffect(b, b, enum, plain))
	require.Equal(t, unknownEffect, typeEffect(b, b, plain, contractNode(t, "{type: uuid}")))
}

func TestValueExcludedBySiblingConstraints(t *testing.T) {
	for _, tc := range []struct {
		schema, value string
		excluded      bool
	}{
		{"{const: 2}", "1", true},
		{"{const: 2}", "2.0", false},
		{"false", "1", true},
		{"{$ref: './elsewhere.yaml'}", "1", false},
		{"{exclusiveMinimum: 5}", "5", true},
		{"{maximum: 5}", "5", false},
		{"{type: integer}", "1.2", true},
		{"{type: integer}", "1.0", false},
		{"{type: integer}", "true", true},
		{"{type: integer}", "[1]", true},
		{"{type: object}", "{a: 1}", false},
	} {
		s := useSite{useOrigin: &useOrigin{graph: &contractIndex{}}, scope: contractNode(t, tc.schema)}
		require.Equal(t, tc.excluded, s.excludes(enumMember{value: contractNode(t, tc.value)}), "%s with %s", tc.schema, tc.value)
	}
}

func TestEquivalentBoundSpellingsAndMissingTypes(t *testing.T) {
	var defaults *BreakingRulesConfig
	require.Nil(t, defaults.explicitAction(CompSchema, PropMinimum, Modified))
	a := useSite{useOrigin: &useOrigin{graph: &contractIndex{nullable: true}}}
	old := constraintSchema(t, "minimum: 1")
	next := constraintSchema(t, "minimum: 1, exclusiveMinimum: false")
	require.Equal(t, equivalent, (&schemaChecks{}).boundEffect(&Change{Property: v3.ExclusiveMinimumLabel, ChangeType: PropertyAdded, New: "false"}, old, next, a, a, true))
	require.Equal(t, equivalent, (&schemaChecks{}).boundEffect(&Change{Property: v3.MinimumLabel, ChangeType: Modified, Original: "1", New: "1.00"}, old, next, a, a, false))
	types, ok := a.graph.types(old.RootNode)
	require.True(t, ok)
	require.Equal(t, numberType|objectType|stringType|arrayType|nullType|booleanType, types)
	// An out-of-range sibling cannot prove that an authored edit is redundant.
	limit := useBound{keyword: v3.MinimumLabel, token: "2", domain: numberType}
	require.False(t, limit.impliedBy(old.RootNode, v3.MinimumLabel, contractNode(t, "1e-999"), false))
}

func TestMergedRulesKeepActionProvenanceAcrossResets(t *testing.T) {
	ResetDefaultBreakingRules()
	t.Cleanup(ResetDefaultBreakingRules)
	t.Cleanup(ResetActiveBreakingRulesConfig)
	cfg := &BreakingRulesConfig{}
	cfg.Merge(GenerateDefaultBreakingRules())
	SetActiveBreakingRulesConfig(cfg)
	a := usageSpec(usageResponseOnly, "    Widget: {type: string, enum: [a,b]}")
	b := usageSpec(usageResponseOnly, "    Widget: {type: string, enum: [a,b,c]}")
	for range 2 {
		ch := compareUsageDocuments(t, a, b).GetAllChanges()[0]
		require.True(t, ch.Breaking)
		require.True(t, ch.GetUses()[0].Breaking)
		ResetDefaultBreakingRules()
	}
	cfg.Merge(&BreakingRulesConfig{Schema: &SchemaRules{Enum: &BreakingChangeRule{Added: boolPtr(false)}}})
	second := &BreakingRulesConfig{}
	second.Merge(cfg)
	ResetDefaultBreakingRules()
	require.Same(t, cfg.Schema.Enum.Added, second.explicitAction(CompSchema, PropEnum, PropertyAdded))
	require.Nil(t, second.explicitAction(CompSchema, PropEnum, PropertyRemoved))
	SetActiveBreakingRulesConfig(second)
	change := compareUsageDocuments(t, a, b).GetAllChanges()[0]
	require.False(t, change.Breaking)
	require.True(t, change.GetUses()[0].Breaking)
}

func TestComparisonOptionsPreserveGateAndOverrideExtension(t *testing.T) {
	a := usageSpec(usageShared, "    Widget: {type: object, x-kubernetes-list-type: atomic, properties: {name: {type: string, maxLength: 8}}}")
	b := usageSpec(usageShared, "    Widget: {type: object, properties: {name: {type: string, maxLength: 3}}}")
	l, r := buildUsageDocument(t, a), buildUsageDocument(t, b)
	full := CompareDocuments(l, r)
	require.Equal(t, 2, full.TotalChanges())
	require.Equal(t, 1, full.TotalBreakingChanges())
	var count int
	for _, ch := range full.GetAllChanges() {
		count += len(ch.GetUses())
	}
	require.Equal(t, 2, count)
	opts := ComparisonOptions{OmitUses: true}
	short := CompareDocumentsWithOptions(l, r, opts)
	require.Equal(t, full.TotalBreakingChanges(), short.TotalBreakingChanges())
	require.Equal(t, full.TotalChanges(), short.TotalChanges())
	for _, ch := range short.GetAllChanges() {
		require.Nil(t, ch.Uses)
	}
	opts.SchemaExtensionBreaking = func(_, _ *base.Schema, ch *Change) bool { return ch.ChangeType == ObjectRemoved }
	require.Equal(t, 2, CompareDocumentsWithOptions(l, r, opts).TotalBreakingChanges())
}

func TestReplacingRuleAfterMergeBeforeFirstLookup(t *testing.T) {
	cfg := new(BreakingRulesConfig)
	cfg.Merge(GenerateDefaultBreakingRules())
	cfg.Schema.Enum = &BreakingChangeRule{Removed: boolPtr(false)}
	require.Same(t, cfg.Schema.Enum, cfg.GetRule(CompSchema, PropEnum))
	require.Same(t, cfg.Schema.Enum.Removed, cfg.explicitAction(CompSchema, PropEnum, PropertyRemoved))
}

func TestSchemaExtensionRulesAndPerCallPrecedence(t *testing.T) {
	defer ResetActiveBreakingRulesConfig()
	rules := GenerateDefaultBreakingRules()
	defer ResetDefaultBreakingRules()
	rules.Merge(&BreakingRulesConfig{Schema: &SchemaRules{Extensions: rule(true, true, true)}})
	SetActiveBreakingRulesConfig(rules)
	left := buildUsageDocument(t, usageSpec(usageShared, "    Widget: {type: object, x-kubernetes-list-type: atomic, x-modified: old}"))
	right := buildUsageDocument(t, usageSpec(usageShared, "    Widget: {type: object, x-modified: new, x-extra: yes}"))
	report := CompareDocuments(left, right)
	require.Equal(t, 3, report.TotalBreakingChanges())
	opts := ComparisonOptions{SchemaExtensionBreaking: func(_, _ *base.Schema, edit *Change) bool { return !edit.Breaking }}
	require.Zero(t, CompareDocumentsWithOptions(left, right, opts).TotalBreakingChanges())
	require.Equal(t, 3, CompareDocuments(left, right).TotalBreakingChanges())
}
