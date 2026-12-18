// Copyright 2023-2024 Princess Beef Heavy Industries, LLC / Dave Shanley
// https://pb33f.io

package model

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/pb33f/testify/assert"
)

func TestChange_MarshalJSON(t *testing.T) {
	rinseAndRepeat := func(ch *Change) map[string]any {
		b, err := ch.MarshalJSON()
		assert.NoError(t, err)

		var rebuilt map[string]any
		err = json.Unmarshal(b, &rebuilt)
		assert.NoError(t, err)
		return rebuilt
	}

	change := Change{
		ChangeType: Modified,
	}
	rebuilt := rinseAndRepeat(&change)
	assert.Equal(t, "modified", rebuilt["changeText"])
	assert.Equal(t, float64(1), rebuilt["change"])
	assert.NotContains(t, rebuilt, "schemaResource")
	assert.NotContains(t, rebuilt, "occurrences")
	change.Occurrences = 1
	assert.NotContains(t, rinseAndRepeat(&change), "occurrences")
	change.Occurrences = 3
	assert.Equal(t, float64(3), rinseAndRepeat(&change)["occurrences"])

	change = Change{
		ChangeType: ObjectAdded,
	}
	rebuilt = rinseAndRepeat(&change)
	assert.Equal(t, "object_added", rebuilt["changeText"])
	assert.Equal(t, float64(3), rebuilt["change"])

	change = Change{
		ChangeType: ObjectRemoved,
	}
	rebuilt = rinseAndRepeat(&change)
	assert.Equal(t, "object_removed", rebuilt["changeText"])
	assert.Equal(t, float64(4), rebuilt["change"])

	change = Change{
		ChangeType: PropertyAdded,
	}
	rebuilt = rinseAndRepeat(&change)
	assert.Equal(t, "property_added", rebuilt["changeText"])
	assert.Equal(t, float64(2), rebuilt["change"])

	change = Change{
		ChangeType: PropertyRemoved,
	}
	rebuilt = rinseAndRepeat(&change)
	assert.Equal(t, "property_removed", rebuilt["changeText"])
	assert.Equal(t, float64(5), rebuilt["change"])

	change = Change{
		Original: "gangster",
	}
	rebuilt = rinseAndRepeat(&change)
	assert.Equal(t, "gangster", rebuilt["original"])

	change = Change{
		New: "shoes",
	}
	rebuilt = rinseAndRepeat(&change)
	assert.Equal(t, "shoes", rebuilt["new"])

	one := 1
	change = Change{
		Context: &ChangeContext{
			OriginalLine: &one,
		},
	}
	rebuilt = rinseAndRepeat(&change)
	assert.NotNil(t, rebuilt["context"])

	change = Change{
		Type: "burger",
	}
	rebuilt = rinseAndRepeat(&change)
	assert.Equal(t, "burger", rebuilt["type"])

	change = Change{
		Path: "difficult",
	}
	rebuilt = rinseAndRepeat(&change)
	assert.Equal(t, "difficult", rebuilt["path"])

	change = Change{
		SchemaResource: "urn:example:money",
		Path:           "$.properties.currency.minLength",
		Context: &ChangeContext{
			OriginalDocument: "money.json",
			ModifiedDocument: "shared/money.json",
		},
	}
	rebuilt = rinseAndRepeat(&change)
	assert.Equal(t, "urn:example:money", rebuilt["schemaResource"])
	assert.Equal(t, "$.properties.currency.minLength", rebuilt["path"])
	assert.Equal(t, map[string]any{
		"originalDocument": "money.json",
		"modifiedDocument": "shared/money.json",
	}, rebuilt["context"])

	// Test OriginalEncoded field
	change = Change{
		OriginalEncoded: "key: value\n",
	}
	rebuilt = rinseAndRepeat(&change)
	assert.Equal(t, "key: value\n", rebuilt["originalEncoded"])

	// Test NewEncoded field
	change = Change{
		NewEncoded: "items:\n  - one\n  - two\n",
	}
	rebuilt = rinseAndRepeat(&change)
	assert.Equal(t, "items:\n  - one\n  - two\n", rebuilt["newEncoded"])

	// Test both encoded fields together
	change = Change{
		OriginalEncoded: "old: data",
		NewEncoded:      "new: data",
	}
	rebuilt = rinseAndRepeat(&change)
	assert.Equal(t, "old: data", rebuilt["originalEncoded"])
	assert.Equal(t, "new: data", rebuilt["newEncoded"])

	prop := &PropertyChanges{Changes: []*Change{&change}}
	assert.Len(t, prop.GetPropertyChanges(), 1)
}

func TestUseDetailPreservesEvidence(t *testing.T) {
	uses := []ChangeUse{{Flow: FlowInput, Effect: EffectNarrowed, Breaking: true}, {Flow: FlowInput, Effect: EffectUnchanged}, {Flow: FlowOutput, Effect: EffectNarrowed}}
	ch := Change{Uses: &uses, Breaking: true}
	for _, mode := range []UseDetail{"", UsesAll, UsesNone, UsesSummary} {
		ch.UseDetail = mode
		data, err := json.Marshal(&ch)
		assert.NoError(t, err)
		var fields map[string]json.RawMessage
		assert.NoError(t, json.Unmarshal(data, &fields))
		assert.Equal(t, mode == "" || mode == UsesAll, fields["uses"] != nil)
		assert.Equal(t, mode == UsesSummary, fields["useSummary"] != nil)
		if mode == UsesSummary {
			assert.JSONEq(t, `{"input":{"total":2,"breaking":1,"effects":{"narrowed":1,"unchanged":1}},"output":{"total":1,"breaking":0,"effects":{"narrowed":1}}}`, string(fields["useSummary"]))
		}
		assert.Equal(t, uses, ch.GetUses())
		assert.True(t, ch.Breaking)
	}
}

func TestComparisonUseDetailOnlyChangesJSON(t *testing.T) {
	doc := func(limit string) string {
		return usageSpec(usageShared, "    Widget: {type: string, maxLength: "+limit+"}")
	}
	left, right := buildUsageDocument(t, doc("8")), buildUsageDocument(t, doc("4"))
	for _, mode := range []UseDetail{UsesNone, UsesSummary, UsesAll, ""} {
		report := CompareDocumentsWithOptions(left, right, ComparisonOptions{UseDetail: mode})
		edit := report.GetAllChanges()[0]
		assert.True(t, edit.Breaking)
		assert.Len(t, edit.GetUses(), 2)
		data, err := json.Marshal(report)
		assert.NoError(t, err)
		assert.Equal(t, mode == "" || mode == UsesAll, bytes.Contains(data, []byte(`"uses":`)))
		assert.Equal(t, mode == UsesSummary, bytes.Contains(data, []byte(`"useSummary":`)))
	}
}
