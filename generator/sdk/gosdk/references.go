// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package gosdk

import (
	"fmt"
	"strings"

	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/pb33f/libopenapi/generator/sdk"
)

// resolveModelTypes rewrites each model type in view to the Go type that the
// rendered models use to refer to it, such as NameUnion for a union or the
// referenced type for a schema that only wraps a reference. It then writes the
// method comments, which name those types.
func (e *emitter) resolveModelTypes(view *clientView, references map[string]string) {
	renamed := make(map[string]string)
	for key, name := range e.typeNames {
		if reference, ok := references[key]; ok && reference != name {
			renamed[name] = reference
		}
	}
	resolve := func(expression string) string {
		base := strings.TrimLeft(expression, "*[]")
		if reference, ok := renamed[base]; ok {
			return expression[:len(expression)-len(base)] + reference
		}
		return expression
	}
	for resourceIndex := range view.Resources {
		for operationIndex := range view.Resources[resourceIndex].Operations {
			operation := &view.Resources[resourceIndex].Operations[operationIndex]
			for index := range operation.Parameters {
				operation.Parameters[index].Type = resolve(operation.Parameters[index].Type)
			}
			for index := range operation.Fields {
				operation.Fields[index].Type = resolve(operation.Fields[index].Type)
			}
			if operation.Body != nil {
				operation.Body.Type = resolve(operation.Body.Type)
				operation.Body.FieldType = resolve(operation.Body.FieldType)
				for index := range operation.Body.Fields {
					operation.Body.Fields[index].Type = resolve(operation.Body.Fields[index].Type)
				}
			}
			operation.ResponseType = resolve(operation.ResponseType)
			for index := range operation.SuccessCases {
				operation.SuccessCases[index].Type = resolve(operation.SuccessCases[index].Type)
			}
			for index := range operation.ErrorCases {
				operation.ErrorCases[index].Type = resolve(operation.ErrorCases[index].Type)
			}
			operation.Comment = methodComment(*operation)
		}
	}
	for index := range view.Workflows {
		workflow := &view.Workflows[index]
		workflow.ResponseType = resolve(workflow.ResponseType)
		workflow.BodyType = resolve(workflow.BodyType)
		for assignment := range workflow.ParameterFields {
			workflow.ParameterFields[assignment].ExpectedType = resolve(workflow.ParameterFields[assignment].ExpectedType)
		}
		for assignment := range workflow.BodyFields {
			workflow.BodyFields[assignment].ExpectedModel = resolve(workflow.BodyFields[assignment].ExpectedModel)
		}
	}
}

// errorDoc lists the typed values a declared error response can carry, as
// "*Type (statuses)".
func errorDoc(cases []errorResponseView) []string {
	var doc []string
	for _, errorCase := range cases {
		if errorCase.Type == "" {
			continue
		}
		statuses := strings.Join(errorCase.Statuses, ", ")
		if errorCase.Default {
			statuses = "default"
		}
		doc = append(doc, "*"+errorCase.Type+" ("+statuses+")")
	}
	return doc
}

// pointerReferenceSupported reports whether the SDK can generate a schema
// reference that does not name a component: a local JSON Pointer into a
// component schema, such as #/components/schemas/Pet/properties/name. The
// SDK builds such a schema at its point of use.
func pointerReferenceSupported(ref string) error {
	switch {
	case !strings.HasPrefix(ref, "#/"):
		return fmt.Errorf("external schema reference %q is not supported by SDK generation", ref)
	case !pointerReference(ref):
		return fmt.Errorf("schema reference %q is not a components/schemas reference", ref)
	}
	return nil
}

// pointerReference reports whether a reference that names no component points
// into a component schema.
func pointerReference(ref string) bool {
	return strings.HasPrefix(ref, componentSchemaPrefix)
}

// followPointer reports whether a schema walk follows proxy. A walk follows
// each local pointer reference once, because a pointer can lead back to
// itself through a new proxy each time it is built.
func followPointer(seen map[string]struct{}, proxy *highbase.SchemaProxy) bool {
	if !proxy.IsReference() {
		return true
	}
	ref := proxy.GetReference()
	if _, followed := seen[ref]; followed {
		return false
	}
	seen[ref] = struct{}{}
	return true
}

// usesEventStream reports whether any operation can return a
// text/event-stream success response, so the SDK declares Event and
// EventStream.
func usesEventStream(contract *sdk.Contract) bool {
	for _, operation := range contract.Operations {
		if operation == nil {
			continue
		}
		for _, response := range operation.Responses {
			if response == nil || response.Content == nil || !statusIsSuccess(normalizeStatus(response.Status)) {
				continue
			}
			if _, stream := response.Content.Get(eventStreamMedia); stream {
				return true
			}
		}
	}
	return false
}
