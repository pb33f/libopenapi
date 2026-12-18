// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"fmt"
	"testing"

	"github.com/pb33f/testify/require"
)

func TestNestedExtensionCountsMatchReportedEdits(t *testing.T) {
	direct := NewPropertyChanges([]*Change{{Property: "description", ChangeType: Modified}})
	extensions := &ExtensionChanges{NewPropertyChanges([]*Change{
		{Property: "x-old", ChangeType: ObjectRemoved, Breaking: true},
		{Property: "x-new", ChangeType: ObjectAdded},
	})}
	type changes interface {
		GetAllChanges() []*Change
		TotalChanges() int
		TotalBreakingChanges() int
	}
	for _, subject := range []changes{
		&DocumentChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&ComponentsChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&ExampleChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&HeaderChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&LinkChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&OAuthFlowsChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&OAuthFlowChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&OperationChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&ParameterChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&PathItemChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&PathsChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&RequestBodyChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&SchemaChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&ScopesChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&SecuritySchemeChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&ServerChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&TagChanges{PropertyChanges: direct, ExtensionChanges: extensions},
		&XMLChanges{PropertyChanges: direct, ExtensionChanges: extensions},
	} {
		t.Run(fmt.Sprintf("%T", subject), func(t *testing.T) {
			rows := subject.GetAllChanges()
			require.Len(t, rows, 3)
			require.Equal(t, len(rows), subject.TotalChanges())
			require.Equal(t, 1, subject.TotalBreakingChanges())
			require.Equal(t, CountBreakingChanges(rows), subject.TotalBreakingChanges())
		})
	}
}

func TestSchemaAndTagCountNestedEdits(t *testing.T) {
	docs := &ExternalDocChanges{PropertyChanges: NewPropertyChanges(nil), ExtensionChanges: &ExtensionChanges{NewPropertyChanges([]*Change{
		{Property: "x-legacy", ChangeType: ObjectRemoved, Breaking: true},
	})}}
	schema := &SchemaChanges{
		PropertyChanges:      NewPropertyChanges(nil),
		ContentSchemaChanges: &SchemaChanges{PropertyChanges: NewPropertyChanges([]*Change{{Property: "type", ChangeType: Modified, Breaking: true}})},
		VocabularyChanges:    []*Change{{Property: "$vocabulary", ChangeType: PropertyAdded}},
		ExternalDocChanges:   docs,
	}
	rows := schema.GetAllChanges()
	require.Len(t, rows, 3)
	require.Equal(t, len(rows), schema.TotalChanges())
	require.Equal(t, 2, schema.TotalBreakingChanges())
	require.Equal(t, CountBreakingChanges(rows), schema.TotalBreakingChanges())
	tag := &TagChanges{PropertyChanges: NewPropertyChanges(nil), ExternalDocs: docs}
	require.Equal(t, 1, tag.TotalBreakingChanges())
	require.Zero(t, (*TagChanges)(nil).TotalBreakingChanges())
	require.Zero(t, (*PropertyChanges)(nil).TotalBreakingChanges())
}
