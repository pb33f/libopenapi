// Copyright 2022 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package reports

import (
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
	"github.com/pb33f/libopenapi/what-changed/model"
)

// Changed provides a simple wrapper for changed counts
type Changed struct {
	Total    int `json:"totalChanges"`
	Breaking int `json:"breakingChanges"`
}

// OverallReport provides a Document level overview of all changes to an OpenAPI doc.
type OverallReport struct {
	ChangeReport map[string]*Changed `json:"overallSummaryReport"`
}

// CreateOverallReport counts edits in each nonempty top-level section.
// A retained external schema is listed under its resource reference,
// including the fragment, as it is on the individual edits.
func CreateOverallReport(changes *model.DocumentChanges) *OverallReport {
	changedReport := make(map[string]*Changed)
	if changes == nil {
		return &OverallReport{
			ChangeReport: changedReport,
		}
	}

	mergeRootPropertyChanges(changedReport, changes.PropertyChanges)
	if changes.ExtensionChanges != nil {
		mergeRootPropertyChanges(changedReport, changes.ExtensionChanges.PropertyChanges)
	}
	for resource, schema := range changes.ExternalSchemaChanges {
		mergeChangedModel(changedReport, resource, createChangedModel(schema))
	}
	if changes.InfoChanges != nil {
		mergeChangedModel(changedReport, v3.InfoLabel, createChangedModel(changes.InfoChanges))
	}
	if changes.PathsChanges != nil {
		mergeChangedModel(changedReport, v3.PathsLabel, createChangedModel(changes.PathsChanges))
	}
	if changes.TagChanges != nil {
		j := make([]HasChanges, len(changes.TagChanges))
		for k := range changes.TagChanges {
			j[k] = HasChanges(changes.TagChanges[k])
		}
		mergeChangedModel(changedReport, v3.TagsLabel, createChangedModelFromSlice(j))
	}
	if changes.ExternalDocChanges != nil {
		mergeChangedModel(changedReport, v3.ExternalDocsLabel, createChangedModel(changes.ExternalDocChanges))
	}
	if changes.WebhookChanges != nil {
		j := make([]HasChanges, len(changes.WebhookChanges))
		z := 0
		for k := range changes.WebhookChanges {
			j[z] = HasChanges(changes.WebhookChanges[k])
			z++
		}
		mergeChangedModel(changedReport, v3.WebhooksLabel, createChangedModelFromSlice(j))
	}
	if changes.ServerChanges != nil {
		j := make([]HasChanges, len(changes.ServerChanges))
		for k := range changes.ServerChanges {
			j[k] = HasChanges(changes.ServerChanges[k])
		}
		mergeChangedModel(changedReport, v3.ServersLabel, createChangedModelFromSlice(j))
	}
	if changes.SecurityRequirementChanges != nil {
		j := make([]HasChanges, len(changes.SecurityRequirementChanges))
		for k := range changes.SecurityRequirementChanges {
			j[k] = HasChanges(changes.SecurityRequirementChanges[k])
		}
		mergeChangedModel(changedReport, v3.SecurityLabel, createChangedModelFromSlice(j))
	}
	if changes.ComponentsChanges != nil {
		mergeChangedModel(changedReport, v3.ComponentsLabel, createChangedModel(changes.ComponentsChanges))
	}
	return &OverallReport{
		ChangeReport: changedReport,
	}
}

func mergeRootPropertyChanges(changedReport map[string]*Changed, propertyChanges *model.PropertyChanges) {
	if propertyChanges == nil {
		return
	}
	for _, change := range propertyChanges.GetPropertyChanges() {
		if change == nil || change.Property == "" {
			continue
		}
		changed := getOrCreateChanged(changedReport, change.Property)
		changed.Total++
		if change.Breaking {
			changed.Breaking++
		}
	}
}

func mergeChangedModel(changedReport map[string]*Changed, label string, next *Changed) {
	// Quick hashing may visit paths whose only edit belongs to a shared schema.
	if next == nil || next.Total == 0 {
		return
	}
	changed := getOrCreateChanged(changedReport, label)
	changed.Total += next.Total
	changed.Breaking += next.Breaking
}

func getOrCreateChanged(changedReport map[string]*Changed, label string) *Changed {
	if changed, ok := changedReport[label]; ok {
		return changed
	}
	changed := &Changed{}
	changedReport[label] = changed
	return changed
}

func createChangedModel(ch HasChanges) *Changed {
	return &Changed{ch.TotalChanges(), ch.TotalBreakingChanges()}
}

func createChangedModelFromSlice(ch []HasChanges) *Changed {
	t := 0
	b := 0
	for n := range ch {
		t += ch[n].TotalChanges()
		b += ch[n].TotalBreakingChanges()
	}
	return &Changed{t, b}
}
