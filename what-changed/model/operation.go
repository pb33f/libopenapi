// Copyright 2022-2025 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: MIT

package model

import (
	"reflect"
	"sort"
	"strings"

	"github.com/pb33f/libopenapi/datamodel/low"
	"github.com/pb33f/libopenapi/datamodel/low/base"
	v2 "github.com/pb33f/libopenapi/datamodel/low/v2"
	v3 "github.com/pb33f/libopenapi/datamodel/low/v3"
)

// OperationChanges represent changes made between two Swagger or OpenAPI Operation objects.
type OperationChanges struct {
	*PropertyChanges
	ExternalDocChanges         *ExternalDocChanges           `json:"externalDoc,omitempty" yaml:"externalDoc,omitempty"`
	ParameterChanges           []*ParameterChanges           `json:"parameters,omitempty" yaml:"parameters,omitempty"`
	ResponsesChanges           *ResponsesChanges             `json:"responses,omitempty" yaml:"responses,omitempty"`
	SecurityRequirementChanges []*SecurityRequirementChanges `json:"securityRequirements,omitempty" yaml:"securityRequirements,omitempty"`

	// OpenAPI 3+ only changes
	RequestBodyChanges *RequestBodyChanges         `json:"requestBodies,omitempty" yaml:"requestBodies,omitempty"`
	ServerChanges      []*ServerChanges            `json:"servers,omitempty" yaml:"servers,omitempty"`
	ExtensionChanges   *ExtensionChanges           `json:"extensions,omitempty" yaml:"extensions,omitempty"`
	CallbackChanges    map[string]*CallbackChanges `json:"callbacks,omitempty" yaml:"callbacks,omitempty"`
}

// GetAllChanges returns a slice of all changes made between Operation objects
func (o *OperationChanges) GetAllChanges() []*Change {
	if o == nil {
		return nil
	}
	var changes []*Change
	changes = append(changes, o.Changes...)
	if o.ExternalDocChanges != nil {
		changes = append(changes, o.ExternalDocChanges.GetAllChanges()...)
	}
	for k := range o.ParameterChanges {
		changes = append(changes, o.ParameterChanges[k].GetAllChanges()...)
	}
	if o.ResponsesChanges != nil {
		changes = append(changes, o.ResponsesChanges.GetAllChanges()...)
	}
	for k := range o.SecurityRequirementChanges {
		changes = append(changes, o.SecurityRequirementChanges[k].GetAllChanges()...)
	}
	if o.RequestBodyChanges != nil {
		changes = append(changes, o.RequestBodyChanges.GetAllChanges()...)
	}
	for k := range o.ServerChanges {
		changes = append(changes, o.ServerChanges[k].GetAllChanges()...)
	}
	for k := range o.CallbackChanges {
		changes = append(changes, o.CallbackChanges[k].GetAllChanges()...)
	}
	if o.ExtensionChanges != nil {
		changes = append(changes, o.ExtensionChanges.GetAllChanges()...)
	}
	return changes
}

// TotalChanges returns the total number of changes made between two Swagger or OpenAPI Operation objects.
func (o *OperationChanges) TotalChanges() int {
	if o == nil {
		return 0
	}
	c := o.PropertyChanges.TotalChanges()
	if o.ExternalDocChanges != nil {
		c += o.ExternalDocChanges.TotalChanges()
	}
	for k := range o.ParameterChanges {
		c += o.ParameterChanges[k].TotalChanges()
	}
	if o.ResponsesChanges != nil {
		c += o.ResponsesChanges.TotalChanges()
	}
	for k := range o.SecurityRequirementChanges {
		c += o.SecurityRequirementChanges[k].TotalChanges()
	}
	if o.RequestBodyChanges != nil {
		c += o.RequestBodyChanges.TotalChanges()
	}
	for k := range o.ServerChanges {
		c += o.ServerChanges[k].TotalChanges()
	}
	for k := range o.CallbackChanges {
		c += o.CallbackChanges[k].TotalChanges()
	}
	if o.ExtensionChanges != nil {
		c += o.ExtensionChanges.TotalChanges()
	}
	return c
}

// TotalBreakingChanges returns the total number of breaking changes made between two Swagger
// or OpenAPI Operation objects.
func (o *OperationChanges) TotalBreakingChanges() int {
	c := o.PropertyChanges.TotalBreakingChanges()
	if o.ExternalDocChanges != nil {
		c += o.ExternalDocChanges.TotalBreakingChanges()
	}
	for k := range o.ParameterChanges {
		c += o.ParameterChanges[k].TotalBreakingChanges()
	}
	if o.ResponsesChanges != nil {
		c += o.ResponsesChanges.TotalBreakingChanges()
	}
	for k := range o.SecurityRequirementChanges {
		c += o.SecurityRequirementChanges[k].TotalBreakingChanges()
	}
	for k := range o.CallbackChanges {
		c += o.CallbackChanges[k].TotalBreakingChanges()
	}
	if o.RequestBodyChanges != nil {
		c += o.RequestBodyChanges.TotalBreakingChanges()
	}
	for k := range o.ServerChanges {
		c += o.ServerChanges[k].TotalBreakingChanges()
	}
	return c + o.ExtensionChanges.TotalBreakingChanges()
}

// check for properties shared between operations objects.
func addSharedOperationProperties(left, right low.SharedOperations, changes *[]*Change) []*PropertyCheck {
	var props []*PropertyCheck

	// tags
	if len(left.GetTags().Value) > 0 || len(right.GetTags().Value) > 0 {
		ExtractStringValueSliceChangesWithRules(left.GetTags().Value, right.GetTags().Value,
			changes, v3.TagsLabel, CompOperation, PropTags)
	}

	// summary
	addPropertyCheck(&props, left.GetSummary().ValueNode, right.GetSummary().ValueNode,
		left.GetSummary(), right.GetSummary(), changes, v3.SummaryLabel,
		BreakingModified(CompOperation, PropSummary), CompOperation, PropSummary)

	// description
	addPropertyCheck(&props, left.GetDescription().ValueNode, right.GetDescription().ValueNode,
		left.GetDescription(), right.GetDescription(), changes, v3.DescriptionLabel,
		BreakingModified(CompOperation, PropDescription), CompOperation, PropDescription)

	// deprecated
	addPropertyCheck(&props, left.GetDeprecated().ValueNode, right.GetDeprecated().ValueNode,
		left.GetDeprecated(), right.GetDeprecated(), changes, v3.DeprecatedLabel,
		BreakingModified(CompOperation, PropDeprecated), CompOperation, PropDeprecated)

	// operation id
	addPropertyCheck(&props, left.GetOperationId().ValueNode, right.GetOperationId().ValueNode,
		left.GetOperationId(), right.GetOperationId(), changes, v3.OperationIdLabel,
		BreakingModified(CompOperation, PropOperationID), CompOperation, PropOperationID)

	return props
}

// check shared objects
func (d documentComparison) compareSharedOperationObjects(l, r low.SharedOperations, changes *[]*Change, opChanges *OperationChanges) {
	// external docs
	if !l.GetExternalDocs().IsEmpty() && !r.GetExternalDocs().IsEmpty() {
		lExtDoc := l.GetExternalDocs().Value.(*base.ExternalDoc)
		rExtDoc := r.GetExternalDocs().Value.(*base.ExternalDoc)
		if !low.AreEqual(lExtDoc, rExtDoc) {
			opChanges.ExternalDocChanges = CompareExternalDocs(lExtDoc, rExtDoc)
		}
	}
	if l.GetExternalDocs().IsEmpty() && !r.GetExternalDocs().IsEmpty() {
		CreateChange(changes, PropertyAdded, v3.ExternalDocsLabel,
			nil, r.GetExternalDocs().ValueNode, BreakingAdded(CompOperation, PropExternalDocs), nil,
			r.GetExternalDocs().Value)
	}
	if !l.GetExternalDocs().IsEmpty() && r.GetExternalDocs().IsEmpty() {
		CreateChange(changes, PropertyRemoved, v3.ExternalDocsLabel,
			l.GetExternalDocs().ValueNode, nil, BreakingRemoved(CompOperation, PropExternalDocs), l.GetExternalDocs().Value,
			nil)
	}

	// responses
	if !l.GetResponses().IsEmpty() && !r.GetResponses().IsEmpty() {
		opChanges.ResponsesChanges = d.compareResponses(l.GetResponses().Value, r.GetResponses().Value)
	}
	if l.GetResponses().IsEmpty() && !r.GetResponses().IsEmpty() {
		CreateChange(changes, PropertyAdded, v3.ResponsesLabel,
			nil, r.GetResponses().ValueNode, BreakingAdded(CompOperation, PropResponses), nil,
			r.GetResponses().Value)
	}
	if !l.GetResponses().IsEmpty() && r.GetResponses().IsEmpty() {
		CreateChange(changes, PropertyRemoved, v3.ResponsesLabel,
			l.GetResponses().ValueNode, nil, BreakingRemoved(CompOperation, PropResponses), l.GetResponses().Value,
			nil)
	}
}

// CompareOperations compares a left and right Swagger or OpenAPI Operation object. If changes are found, returns
// a pointer to an OperationChanges instance, or nil if nothing is found.
func CompareOperations(l, r any) *OperationChanges {
	return documentComparison{}.compareOperations(l, r)
}

func (d documentComparison) compareOperations(l, r any) *OperationChanges {
	var changes []*Change
	var props []*PropertyCheck

	oc := new(OperationChanges)

	// Swagger
	if reflect.TypeOf(&v2.Operation{}) == reflect.TypeOf(l) &&
		reflect.TypeOf(&v2.Operation{}) == reflect.TypeOf(r) {

		lOperation := l.(*v2.Operation)
		rOperation := r.(*v2.Operation)

		// perform hash check to avoid further processing
		if low.AreEqual(lOperation, rOperation) {
			return nil
		}

		props = append(props, addSharedOperationProperties(lOperation, rOperation, &changes)...)

		d.compareSharedOperationObjects(lOperation, rOperation, &changes, oc)

		// parameters
		lParamsUntyped := lOperation.GetParameters()
		rParamsUntyped := rOperation.GetParameters()
		if !lParamsUntyped.IsEmpty() && !rParamsUntyped.IsEmpty() {
			lParams := lParamsUntyped.Value.([]low.ValueReference[*v2.Parameter])
			rParams := rParamsUntyped.Value.([]low.ValueReference[*v2.Parameter])

			lRefs, rRefs := parameterIndexes(lParams, rParams)
			var paramChanges []*ParameterChanges
			for n := range lRefs {
				if _, ok := rRefs[n]; ok {
					if !low.AreEqual(lRefs[n].Value, rRefs[n].Value) {
						ch := d.compareParameters(lRefs[n].Value, rRefs[n].Value)
						if ch != nil {
							// Preserve reference information if this parameter is a $ref
							PreserveParameterReference(lRefs, rRefs, n, ch)
							paramChanges = append(paramChanges, ch)
						}
					}
					continue
				}
				CreateChange(&changes, ObjectRemoved, v3.ParametersLabel,
					lRefs[n].Value.Name.ValueNode, nil, BreakingRemoved(CompOperation, PropParameters), lRefs[n].Value,
					nil)

			}
			for n := range rRefs {
				if _, ok := lRefs[n]; !ok {
					CreateChange(&changes, ObjectAdded, v3.ParametersLabel,
						nil, rRefs[n].Value.Name.ValueNode, rRefs[n].Value.Required.Value, nil,
						rRefs[n].Value)
				}
			}
			oc.ParameterChanges = paramChanges
		}
		if !lParamsUntyped.IsEmpty() && rParamsUntyped.IsEmpty() {
			CreateChange(&changes, PropertyRemoved, v3.ParametersLabel,
				lParamsUntyped.ValueNode, nil, true, lParamsUntyped.Value,
				nil)
		}
		if lParamsUntyped.IsEmpty() && !rParamsUntyped.IsEmpty() {
			rParams := rParamsUntyped.Value.([]low.ValueReference[*v2.Parameter])
			breaking := false
			for i := range rParams {
				if rParams[i].Value.Required.Value {
					breaking = true
				}
			}
			CreateChange(&changes, PropertyAdded, v3.ParametersLabel,
				nil, rParamsUntyped.ValueNode, breaking, nil,
				rParamsUntyped.Value)
		}

		// security
		if !lOperation.Security.IsEmpty() || !rOperation.Security.IsEmpty() {
			checkSecurity(lOperation.Security, rOperation.Security, &changes, oc)
		}

		// produces
		if len(lOperation.Produces.Value) > 0 || len(rOperation.Produces.Value) > 0 {
			ExtractStringValueSliceChanges(lOperation.Produces.Value, rOperation.Produces.Value,
				&changes, v3.ProducesLabel, true)
		}

		// consumes
		if len(lOperation.Consumes.Value) > 0 || len(rOperation.Consumes.Value) > 0 {
			ExtractStringValueSliceChanges(lOperation.Consumes.Value, rOperation.Consumes.Value,
				&changes, v3.ConsumesLabel, true)
		}

		// schemes
		if len(lOperation.Schemes.Value) > 0 || len(rOperation.Schemes.Value) > 0 {
			ExtractStringValueSliceChanges(lOperation.Schemes.Value, rOperation.Schemes.Value,
				&changes, v3.SchemesLabel, true)
		}

		oc.ExtensionChanges = CompareExtensions(lOperation.Extensions, rOperation.Extensions)
	}

	// OpenAPI
	if reflect.TypeOf(&v3.Operation{}) == reflect.TypeOf(l) &&
		reflect.TypeOf(&v3.Operation{}) == reflect.TypeOf(r) {

		lOperation := l.(*v3.Operation)
		rOperation := r.(*v3.Operation)

		// perform hash check to avoid further processing
		if low.AreEqual(lOperation, rOperation) {
			return nil
		}

		props = append(props, addSharedOperationProperties(lOperation, rOperation, &changes)...)
		d.compareSharedOperationObjects(lOperation, rOperation, &changes, oc)

		// parameters
		lParamsUntyped := lOperation.GetParameters()
		rParamsUntyped := rOperation.GetParameters()
		if !lParamsUntyped.IsEmpty() && !rParamsUntyped.IsEmpty() {
			lParams := lParamsUntyped.Value.([]low.ValueReference[*v3.Parameter])
			rParams := rParamsUntyped.Value.([]low.ValueReference[*v3.Parameter])

			lRefs, rRefs := parameterIndexes(lParams, rParams)
			var paramChanges []*ParameterChanges
			for n := range lRefs {
				if _, ok := rRefs[n]; ok {
					if !low.AreEqual(lRefs[n].Value, rRefs[n].Value) {
						ch := d.compareParameters(lRefs[n].Value, rRefs[n].Value)
						if ch != nil {
							// Preserve reference information if this parameter is a $ref
							PreserveParameterReference(lRefs, rRefs, n, ch)
							paramChanges = append(paramChanges, ch)
						}
					}
					continue
				}
				CreateChange(&changes, ObjectRemoved, v3.ParametersLabel,
					lRefs[n].Value.Name.ValueNode, nil, BreakingRemoved(CompOperation, PropParameters), lRefs[n].Value,
					nil)

			}
			for n := range rRefs {
				if _, ok := lRefs[n]; !ok {
					// Check configurable breaking rules first
					breaking := BreakingAdded(CompOperation, PropParameters)
					// If config doesn't say breaking, fall back to semantic check (required parameter)
					if !breaking {
						breaking = rRefs[n].Value.Required.Value
					}
					CreateChange(&changes, ObjectAdded, v3.ParametersLabel,
						nil, rRefs[n].Value.Name.ValueNode, breaking, nil,
						rRefs[n].Value)
				}
			}
			oc.ParameterChanges = paramChanges
		}
		if !lParamsUntyped.IsEmpty() && rParamsUntyped.IsEmpty() {
			CreateChange(&changes, PropertyRemoved, v3.ParametersLabel,
				lParamsUntyped.ValueNode, nil, BreakingRemoved(CompOperation, PropParameters), lParamsUntyped.Value,
				nil)
		}
		if lParamsUntyped.IsEmpty() && !rParamsUntyped.IsEmpty() {
			rParams := rParamsUntyped.Value.([]low.ValueReference[*v3.Parameter])
			// Check configurable breaking rules first
			breaking := BreakingAdded(CompOperation, PropParameters)
			// If config doesn't say breaking, fall back to semantic check (required parameter)
			if !breaking {
				for i := range rParams {
					if rParams[i].Value.Required.Value {
						breaking = true
						break
					}
				}
			}
			CreateChange(&changes, PropertyAdded, v3.ParametersLabel,
				nil, rParamsUntyped.ValueNode, breaking, nil,
				rParamsUntyped.Value)
		}

		// security
		if !lOperation.Security.IsEmpty() || !rOperation.Security.IsEmpty() {
			checkSecurity(lOperation.Security, rOperation.Security, &changes, oc)
		}

		// request body
		if !lOperation.RequestBody.IsEmpty() && !rOperation.RequestBody.IsEmpty() {
			if !low.AreEqual(lOperation.RequestBody.Value, rOperation.RequestBody.Value) {
				oc.RequestBodyChanges = d.compareRequestBodies(lOperation.RequestBody.Value, rOperation.RequestBody.Value)
			}
		}
		if !lOperation.RequestBody.IsEmpty() && rOperation.RequestBody.IsEmpty() {
			CreateChange(&changes, PropertyRemoved, v3.RequestBodyLabel,
				lOperation.RequestBody.ValueNode, nil, BreakingRemoved(CompOperation, PropRequestBody), lOperation.RequestBody.Value,
				nil)
		}
		if lOperation.RequestBody.IsEmpty() && !rOperation.RequestBody.IsEmpty() {
			CreateChange(&changes, PropertyAdded, v3.RequestBodyLabel,
				nil, rOperation.RequestBody.ValueNode, BreakingAdded(CompOperation, PropRequestBody), nil,
				rOperation.RequestBody.Value)
		}

		// callbacks - use CheckMapForChangesWithNilSupport to properly populate CallbackChanges
		// for added/removed callbacks, enabling proper tree hierarchy rendering
		oc.CallbackChanges = CheckMapForChangesWithNilSupport(lOperation.Callbacks.Value, rOperation.Callbacks.Value,
			&changes, v3.CallbacksLabel, d.compareCallback)

		// servers
		oc.ServerChanges = checkServers(lOperation.Servers, rOperation.Servers, CompOperation, PropServers)
		oc.ExtensionChanges = CompareExtensions(lOperation.Extensions, rOperation.Extensions)

	}
	CheckProperties(props)
	oc.PropertyChanges = NewPropertyChanges(changes)
	if d.emptyDelegated(oc) {
		return nil
	}
	return oc
}

// check servers property
// component and property are used for breaking rules lookup (e.g., CompOperation/PropServers or CompServers/"")
func checkServers(lServers, rServers low.NodeReference[[]low.ValueReference[*v3.Server]], component, property string) []*ServerChanges {
	var serverChanges []*ServerChanges

	if !lServers.IsEmpty() && !rServers.IsEmpty() {

		lv := make(map[string]low.ValueReference[*v3.Server], len(lServers.Value))
		rv := make(map[string]low.ValueReference[*v3.Server], len(rServers.Value))

		for i := range lServers.Value {
			var s string
			if !lServers.Value[i].Value.URL.IsEmpty() {
				s = lServers.Value[i].Value.URL.Value
			} else {
				s = low.GenerateHashString(lServers.Value[i].Value)
			}
			lv[s] = lServers.Value[i]
		}
		for i := range rServers.Value {
			var s string
			if !rServers.Value[i].Value.URL.IsEmpty() {
				s = rServers.Value[i].Value.URL.Value
			} else {
				s = low.GenerateHashString(rServers.Value[i].Value)
			}
			rv[s] = rServers.Value[i]
		}

		for k := range lv {

			var changes []*Change

			if _, ok := rv[k]; ok {
				if !low.AreEqual(lv[k].Value, rv[k].Value) {
					serverChanges = append(serverChanges, CompareServers(lv[k].Value, rv[k].Value))
				}
				continue
			}
			CreateChange(&changes, ObjectRemoved, v3.ServersLabel,
				keyedValueNode(lv[k].ValueNode, lv[k].Value.URL.Value), nil, BreakingRemoved(component, property), lv[k].Value,
				nil)
			sc := new(ServerChanges)
			sc.PropertyChanges = NewPropertyChanges(changes)
			serverChanges = append(serverChanges, sc)

		}

		for k := range rv {
			if _, ok := lv[k]; !ok {

				var changes []*Change
				CreateChange(&changes, ObjectAdded, v3.ServersLabel,
					nil, keyedValueNode(rv[k].ValueNode, rv[k].Value.URL.Value), BreakingAdded(component, property), nil,
					rv[k].Value)

				sc := new(ServerChanges)
				sc.PropertyChanges = NewPropertyChanges(changes)
				serverChanges = append(serverChanges, sc)
			}
		}
	}
	var changes []*Change
	sc := new(ServerChanges)
	if !lServers.IsEmpty() && rServers.IsEmpty() {
		CreateChange(&changes, PropertyRemoved, v3.ServersLabel,
			lServers.ValueNode, nil, BreakingRemoved(component, property), lServers.Value,
			nil)
	}
	if lServers.IsEmpty() && !rServers.IsEmpty() {
		CreateChange(&changes, PropertyAdded, v3.ServersLabel,
			nil, rServers.ValueNode, BreakingAdded(component, property), nil,
			rServers.Value)
	}
	sc.PropertyChanges = NewPropertyChanges(changes)
	if len(changes) > 0 {
		serverChanges = append(serverChanges, sc)
	}
	if len(serverChanges) <= 0 {
		return nil
	}
	return serverChanges
}

// check security property.
func checkSecurity(lSecurity, rSecurity low.NodeReference[[]low.ValueReference[*base.SecurityRequirement]],
	changes *[]*Change, oc any,
) {
	// alternatives are ORed. Keep the first authored index of each distinct
	// alternative, including those with the same schemes but different scopes.
	key := func(r *base.SecurityRequirement) string {
		names := r.GetKeys()
		sort.Strings(names)
		return strings.Join(names, "|")
	}
	type alternative struct {
		schemes string
		hash    uint64
	}
	exact := make(map[alternative]int, len(rSecurity.Value))
	matched := make([]bool, len(rSecurity.Value))
	for i, entry := range rSecurity.Value {
		id := alternative{key(entry.Value), entry.Value.Hash()}
		if _, duplicate := exact[id]; duplicate {
			matched[i] = true
			continue
		}
		exact[id] = i
	}
	var unmatched []int
	for i, entry := range lSecurity.Value {
		id := alternative{key(entry.Value), entry.Value.Hash()}
		if j, seen := exact[id]; seen {
			if j >= 0 {
				matched[j] = true
			}
			continue
		}
		exact[id] = -1 // only on the left
		unmatched = append(unmatched, i)
	}
	// pair edited alternatives in source order after reserving exact matches.
	indices := make(map[string][]int)
	if len(unmatched) > 0 {
		for i, entry := range rSecurity.Value {
			if !matched[i] {
				name := key(entry.Value)
				indices[name] = append(indices[name], i)
			}
		}
	}

	// Determine breaking rules based on type (zero allocations using type switch)
	var addedBreaking, removedBreaking bool
	switch oc.(type) {
	case *DocumentChanges:
		addedBreaking = BreakingAdded(CompSecurity, "")
		removedBreaking = BreakingRemoved(CompSecurity, "")
	case *OperationChanges:
		addedBreaking = BreakingAdded(CompOperation, PropSecurity)
		removedBreaking = BreakingRemoved(CompOperation, PropSecurity)
	}

	var secChanges []*SecurityRequirementChanges
	for _, i := range unmatched {
		entry := lSecurity.Value[i]
		name := key(entry.Value)
		if candidates := indices[name]; len(candidates) > 0 {
			j := candidates[0]
			indices[name] = candidates[1:]
			matched[j] = true
			if ch := CompareSecurityRequirement(entry.Value, rSecurity.Value[j].Value); ch != nil {
				for _, change := range ch.GetAllChanges() {
					change.SecurityRequirementIndex = &j
				}
				secChanges = append(secChanges, ch)
			}
			continue
		}
		var edits []*Change
		CreateChange(&edits, ObjectRemoved, strings.Join(entry.Value.GetKeys(), ", "), entry.ValueNode, nil, removedBreaking, entry.Value, nil)
		edits[0].SecurityRequirementIndex = &i
		secChanges = append(secChanges, &SecurityRequirementChanges{PropertyChanges: NewPropertyChanges(edits)})
	}
	for j, entry := range rSecurity.Value {
		if matched[j] {
			continue
		}
		var edits []*Change
		CreateChange(&edits, ObjectAdded, strings.Join(entry.Value.GetKeys(), ", "), nil, entry.ValueNode, addedBreaking, nil, entry.Value)
		for _, change := range edits {
			change.SecurityRequirementIndex = &j
		}
		secChanges = append(secChanges, &SecurityRequirementChanges{PropertyChanges: NewPropertyChanges(edits)})
	}

	// Assign to correct type using type switch (zero allocations)
	switch v := oc.(type) {
	case *OperationChanges:
		v.SecurityRequirementChanges = secChanges
	case *DocumentChanges:
		v.SecurityRequirementChanges = secChanges
	}
}
