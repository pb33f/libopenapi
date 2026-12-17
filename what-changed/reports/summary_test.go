// Copyright 2022 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package reports

import (
	"os"
	"strings"
	"testing"

	"github.com/pb33f/libopenapi"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/what-changed/model"
	"github.com/pb33f/testify/assert"
)

func createDiff() *model.DocumentChanges {
	burgerShopOriginal, _ := os.ReadFile("../../test_specs/burgershop.openapi.yaml")
	burgerShopUpdated, _ := os.ReadFile("../../test_specs/burgershop.openapi-modified.yaml")
	originalDoc, _ := libopenapi.NewDocument(burgerShopOriginal)
	updatedDoc, _ := libopenapi.NewDocument(burgerShopUpdated)
	documentChanges, _ := libopenapi.CompareDocuments(originalDoc, updatedDoc)
	return documentChanges
}

func TestCreateSummary_OverallReport(t *testing.T) {
	changes := createDiff()
	report := CreateOverallReport(changes)
	assert.Equal(t, 1, report.ChangeReport[v3.InfoLabel].Total)
	// The two QuarterPounder references share one example declaration.
	assert.Equal(t, 43, report.ChangeReport[v3.PathsLabel].Total)
	// Include removals on the path item, operation, schema, responses and media type.
	assert.Equal(t, 15, report.ChangeReport[v3.PathsLabel].Breaking)
	assert.Equal(t, model.CountBreakingChanges(changes.PathsChanges.GetAllChanges()), report.ChangeReport[v3.PathsLabel].Breaking)
	assert.Equal(t, 3, report.ChangeReport[v3.TagsLabel].Total)
	assert.Equal(t, 1, report.ChangeReport[v3.ExternalDocsLabel].Total)
	assert.Equal(t, 2, report.ChangeReport[v3.WebhooksLabel].Total)
	assert.Equal(t, 2, report.ChangeReport[v3.ServersLabel].Total)
	assert.Equal(t, 1, report.ChangeReport[v3.ServersLabel].Breaking)
	assert.Equal(t, 1, report.ChangeReport[v3.SecurityLabel].Total)
	assert.Equal(t, 21, report.ChangeReport[v3.ComponentsLabel].Total)
	assert.Equal(t, 7, report.ChangeReport[v3.ComponentsLabel].Breaking)
	assert.Len(t, changes.ComponentsChanges.ExampleChanges, 1)
	assert.Contains(t, changes.ComponentsChanges.ExampleChanges, "QuarterPounder")
	var total, breaking int
	for _, section := range report.ChangeReport {
		total += section.Total
		breaking += section.Breaking
	}
	assert.Equal(t, len(changes.GetAllChanges()), total)
	assert.Equal(t, model.CountBreakingChanges(changes.GetAllChanges()), breaking)
}

func TestCreateSummary_OverallReport_IncludesDocumentPropertyChanges(t *testing.T) {
	left := []byte("openapi: 3.0.0\ninfo:\n  title: test\n  version: 1.0.0\npaths: {}\n")
	right := []byte("openapi: 3.1.0\ninfo:\n  title: test\n  version: 2.0.0\npaths: {}\n")

	originalDoc, originalErr := libopenapi.NewDocument(left)
	assert.NoError(t, originalErr)
	updatedDoc, updatedErr := libopenapi.NewDocument(right)
	assert.NoError(t, updatedErr)

	documentChanges, compareErrs := libopenapi.CompareDocuments(originalDoc, updatedDoc)
	assert.Empty(t, compareErrs)

	report := CreateOverallReport(documentChanges)
	assert.Equal(t, 1, report.ChangeReport[v3.OpenAPILabel].Total)
	assert.Equal(t, 1, report.ChangeReport[v3.OpenAPILabel].Breaking)
	assert.Equal(t, 1, report.ChangeReport[v3.InfoLabel].Total)
	assert.Equal(t, 0, report.ChangeReport[v3.InfoLabel].Breaking)
}

func TestCreateSummary_OverallReport_CountsBreakingResponseExtensions(t *testing.T) {
	left := []byte(`openapi: 3.1.0
info:
  title: test
  version: 1.0.0
paths:
  /burgers:
    get:
      responses:
        "500":
          description: no burgers
          x-summary: legacy summary
`)
	right := []byte(`openapi: 3.1.0
info:
  title: test
  version: 1.0.0
paths:
  /burgers:
    get:
      responses:
        "500":
          description: no burgers
`)

	originalDoc, originalErr := libopenapi.NewDocument(left)
	assert.NoError(t, originalErr)
	updatedDoc, updatedErr := libopenapi.NewDocument(right)
	assert.NoError(t, updatedErr)

	documentChanges, compareErrs := libopenapi.CompareDocuments(originalDoc, updatedDoc)
	assert.Empty(t, compareErrs)

	report := CreateOverallReport(documentChanges)
	assert.Equal(t, 1, report.ChangeReport[v3.PathsLabel].Total)
	assert.Equal(t, 1, report.ChangeReport[v3.PathsLabel].Breaking)
}

func TestCreateSummary_OverallReport_NilChanges(t *testing.T) {
	report := CreateOverallReport(nil)
	assert.NotNil(t, report)
	assert.Empty(t, report.ChangeReport)
}

func TestMergeRootPropertyChangesAndHelpers(t *testing.T) {
	changedReport := make(map[string]*Changed)

	mergeRootPropertyChanges(changedReport, nil)
	assert.Empty(t, changedReport)

	propertyChanges := model.NewPropertyChanges([]*model.Change{
		nil,
		{Property: "", Breaking: true},
		{Property: v3.OpenAPILabel, Breaking: true},
		{Property: v3.OpenAPILabel, Breaking: false},
	})
	mergeRootPropertyChanges(changedReport, propertyChanges)
	assert.Equal(t, 2, changedReport[v3.OpenAPILabel].Total)
	assert.Equal(t, 1, changedReport[v3.OpenAPILabel].Breaking)

	mergeChangedModel(changedReport, v3.OpenAPILabel, &Changed{Total: 3, Breaking: 2})
	assert.Equal(t, 5, changedReport[v3.OpenAPILabel].Total)
	assert.Equal(t, 3, changedReport[v3.OpenAPILabel].Breaking)

	mergeChangedModel(changedReport, v3.InfoLabel, nil)
	assert.Nil(t, changedReport[v3.InfoLabel])

	assert.Equal(t, changedReport[v3.OpenAPILabel], getOrCreateChanged(changedReport, v3.OpenAPILabel))
}

func TestCreateChangedModelHelpers(t *testing.T) {
	changed := createChangedModel(&model.PropertyChanges{
		Changes: []*model.Change{
			{Breaking: true},
			{Breaking: false},
		},
	})
	assert.Equal(t, 2, changed.Total)
	assert.Equal(t, 1, changed.Breaking)

	fromSlice := createChangedModelFromSlice([]HasChanges{
		&model.PropertyChanges{Changes: []*model.Change{{Breaking: true}}},
		&model.PropertyChanges{Changes: []*model.Change{{Breaking: false}, {Breaking: false}}},
	})
	assert.Equal(t, 3, fromSlice.Total)
	assert.Equal(t, 1, fromSlice.Breaking)
}

func TestOverallReportNestedAndRootExtensionCounts(t *testing.T) {
	const source = `openapi: 3.1.0
info: {title: Counts, version: '1'}
x-root: old
paths:
  /accounts:
    get:
      x-doc: old
      responses:
        '200': {description: ok}
components:
  schemas:
    Account:
      type: object
      x-resource: old
`
	before, err := libopenapi.NewDocument([]byte(source))
	assert.NoError(t, err)
	after, err := libopenapi.NewDocument([]byte(strings.NewReplacer("x-root: old", "x-new: new", "x-doc: old", "", "x-resource: old", "").Replace(source)))
	assert.NoError(t, err)
	doc, errs := libopenapi.CompareDocuments(before, after)
	assert.Empty(t, errs)
	assert.Equal(t, 4, doc.TotalChanges())
	assert.Equal(t, 3, doc.TotalBreakingChanges())
	assert.Equal(t, model.CountBreakingChanges(doc.GetAllChanges()), doc.TotalBreakingChanges())
	assert.Equal(t, map[string]*Changed{
		"x-root": {Total: 1, Breaking: 1}, "x-new": {Total: 1},
		"paths": {Total: 1, Breaking: 1}, "components": {Total: 1, Breaking: 1},
	}, CreateOverallReport(doc).ChangeReport)
}
