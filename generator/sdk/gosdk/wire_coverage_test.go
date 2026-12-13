// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package gosdk

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pb33f/libopenapi"
	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	highv3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	modelgen "github.com/pb33f/libopenapi/generator/golang"
	"github.com/pb33f/libopenapi/generator/sdk"
	"github.com/pb33f/libopenapi/orderedmap"
)

// generateSpec generates an SDK for every operation in an OpenAPI document.
func generateSpec(t *testing.T, spec string) *sdk.Result {
	t.Helper()
	result, err := generateSpecResult(t, spec, sdk.PrepareOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func generateSpecResult(t *testing.T, spec string, prepare sdk.PrepareOptions) (*sdk.Result, error) {
	t.Helper()
	document, err := libopenapi.NewDocument([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	model, err := document.BuildV3Model()
	if err != nil {
		t.Fatal(err)
	}
	contract, err := sdk.Prepare(&model.Model, prepare)
	if err != nil {
		t.Fatal(err)
	}
	return GenerateContract(contract, Options{PackageName: "wire"})
}

// containsCode reports whether source contains expected, ignoring the width of
// the spaces and tabs that gofmt uses to align columns.
func containsCode(source, expected string) bool {
	return strings.Contains(horizontalSpace.ReplaceAllString(source, " "), horizontalSpace.ReplaceAllString(expected, " "))
}

var horizontalSpace = regexp.MustCompile(`[ \t]+`)

func requireNoDiagnostics(t *testing.T, result *sdk.Result, allowed ...string) {
	t.Helper()
	for _, diagnostic := range result.Diagnostics {
		if !slices.Contains(allowed, diagnostic.Code) {
			t.Errorf("unexpected diagnostic %s at %s: %s", diagnostic.Code, diagnostic.Path, diagnostic.Message)
		}
	}
}

const unionReferenceSpec = `openapi: 3.1.0
info: {title: unions, version: 1.0.0}
paths:
  /tasks:
    post:
      operationId: createTask
      requestBody:
        required: true
        content:
          application/json:
            schema: {$ref: '#/components/schemas/TaskCreate'}
      responses:
        '201':
          description: created
          content:
            application/json:
              schema:
                anyOf:
                  - $ref: '#/components/schemas/Task'
                  - type: 'null'
  /tasks/{id}:
    put:
      operationId: replaceTask
      parameters:
        - {name: id, in: path, required: true, schema: {type: string}}
      requestBody:
        required: true
        content:
          application/json:
            schema:
              oneOf:
                - $ref: '#/components/schemas/ManualTask'
                - $ref: '#/components/schemas/ScheduledTask'
      responses:
        '200':
          description: replaced
          content:
            application/json:
              schema:
                oneOf:
                  - {type: string, const: queued}
                  - {type: string, const: running}
components:
  schemas:
    TaskCreate:
      oneOf:
        - $ref: '#/components/schemas/ManualTask'
        - $ref: '#/components/schemas/ScheduledTask'
    ManualTask:
      type: object
      required: [title]
      properties: {title: {type: string}}
    ScheduledTask:
      type: object
      required: [at]
      properties: {at: {type: string}}
    Task:
      type: object
      properties:
        spec: {$ref: '#/components/schemas/TaskCreate'}
`

// TestUnionReferencesUseTheModelDeclaration covers SDK types that refer to a
// oneOf/anyOf schema. The model generator declares a union as NameUnion,
// folds a const-only union into an enum, and collapses a nullable reference to
// the referenced type, so the SDK takes each type name from the rendered model.
func TestUnionReferencesUseTheModelDeclaration(t *testing.T) {
	result := generateSpec(t, unionReferenceSpec)
	resources := generatedFile(t, result.Files, "resources.gen.go")
	for _, expected := range []string{
		"Body TaskCreateUnion",
		"Body ReplaceTaskRequestUnion",
		"(*Response[*Task], error)",
		"(*Response[ReplaceTaskResponse], error)",
	} {
		if !strings.Contains(resources, expected) {
			t.Errorf("resources.gen.go does not contain %q:\n%s", expected, resources)
		}
	}
	compileGeneratedFiles(t, result.Files)
}

// TestGeneratedWorkflowAssignsAliasedRequestFields covers a request body
// component that only wraps another component. The model is an alias, so the
// workflow finds the payload field on the aliased type.
func TestGeneratedWorkflowAssignsAliasedRequestFields(t *testing.T) {
	components := orderedmap.New[string, *highbase.SchemaProxy]()
	components.Set("BaseRequest", highbase.CreateSchemaProxy(&highbase.Schema{
		Type: []string{"object"}, Required: []string{"name"}, Properties: schemaMap("name", schema("string", "")),
	}))
	components.Set("AliasRequest", highbase.CreateSchemaProxy(&highbase.Schema{
		Description: "The base request under another name.",
		AllOf:       []*highbase.SchemaProxy{highbase.CreateSchemaProxyRef("#/components/schemas/BaseRequest")},
	}))
	operation := operationWithSuccess("create")
	operation.RequestBody = jsonBody(highbase.CreateSchemaProxyRef("#/components/schemas/AliasRequest"))
	contract := contractWith(operation)
	contract.Schemas = components
	workflow := &sdk.Workflow{
		ID: "createWorkflow", Operation: operation, Inputs: workflowInputs(t, `type: object
required: [name]
properties: {name: {type: string}}`), SuccessStatuses: []string{"204"},
		PayloadBindings: []*sdk.PayloadBinding{{Property: "name", Input: "name"}},
	}
	result, err := GenerateContract(contract, Options{PackageName: "aliased", Workflows: []*sdk.Workflow{workflow}})
	if err != nil {
		t.Fatal(err)
	}
	if models := generatedFile(t, result.Files, "models.gen.go"); !strings.Contains(models, "type AliasRequest = BaseRequest") {
		t.Fatalf("wrapper component is not an alias:\n%s", models)
	}
	if workflows := generatedFile(t, result.Files, "workflows.gen.go"); !strings.Contains(workflows, "body.Name = input.Name") {
		t.Fatalf("aliased field was not assigned:\n%s", workflows)
	}
	compileGeneratedFiles(t, result.Files)
}

const referenceWrapperSpec = `openapi: 3.1.0
info: {title: wrappers, version: 1.0.0}
paths:
  /routines:
    get:
      operationId: listRoutines
      responses:
        '200':
          description: routines
          content:
            application/json:
              schema:
                type: array
                items: {$ref: '#/components/schemas/Routine'}
components:
  schemas:
    Routine:
      type: object
      required: [grant]
      properties:
        grant:
          description: The grant that runs the routine.
          example: {scope: read}
          allOf: [{$ref: '#/components/schemas/RoutineGrant'}]
        lastRun:
          allOf: [{$ref: '#/components/schemas/RoutineLastRun'}]
        fit:
          anyOf: [{$ref: '#/components/schemas/RoutineFit'}, {type: 'null'}]
        owner:
          oneOf: [{$ref: '#/components/schemas/RoutineOwner'}]
    RoutineGrant:
      type: object
      properties: {scope: {type: string}}
    RoutineLastRun:
      type: object
      properties: {at: {type: string}}
    RoutineFit:
      type: string
      enum: [strong, weak]
    RoutineOwner:
      type: object
      properties: {id: {type: string}}
`

// TestReferenceWrappersUseTheReferencedType covers properties that only wrap a
// reference to annotate it. They are the referenced type and claim no name, so
// they cannot collide with the component they name.
func TestReferenceWrappersUseTheReferencedType(t *testing.T) {
	result := generateSpec(t, referenceWrapperSpec)
	requireNoDiagnostics(t, result)
	models := generatedFile(t, result.Files, "models.gen.go")
	for _, expected := range []string{
		"// The grant that runs the routine.\n\tGrant RoutineGrant `json:\"grant\"`",
		"LastRun *RoutineLastRun `json:\"lastRun,omitempty\"`",
		"Owner *RoutineOwner `json:\"owner,omitempty\"`",
		"Fit *RoutineFit `json:\"fit,omitempty\"`",
	} {
		if !containsCode(models, expected) {
			t.Errorf("models.gen.go does not contain %q:\n%s", expected, models)
		}
	}
	if strings.Contains(models, "RoutineGrant2") || strings.Contains(models, "RoutineLastRun2") {
		t.Fatalf("a reference wrapper declared its own type:\n%s", models)
	}
	compileGeneratedFiles(t, result.Files)
}

const stableNestedNameSpec = `openapi: 3.1.0
info: {title: stable names, version: 1.0.0}
paths:
  /origins:
    get:
      operationId: getOrigin
      responses:
        '200':
          description: origin
          content:
            application/json:
              schema: {$ref: '#/components/schemas/JobOrigin'}
  /jobs:
    get:
      operationId: getJob
      responses:
        '200':
          description: job
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Job'}
components:
  schemas:
    Job:
      type: object
      properties:
        originKind: {type: string, enum: [manual, api]}
        origin: {$ref: '#/components/schemas/JobOrigin'}
    JobOrigin:
      type: object
      properties:
        kind: {type: string, enum: [manual, api, coach]}
`

// TestNestedTypeNamesDoNotDependOnSelectedOperations covers two components
// whose nested types want one name: Job.originKind and JobOrigin.kind both
// want JobOriginKind. The component declared first in the document keeps the
// name whatever operations are selected and in whatever order.
func TestNestedTypeNamesDoNotDependOnSelectedOperations(t *testing.T) {
	for _, operations := range [][]string{{"getOrigin"}, {"getJob"}, {"getOrigin", "getJob"}, {"getJob", "getOrigin"}} {
		result, err := generateSpecResult(t, stableNestedNameSpec, sdk.PrepareOptions{Operations: operations})
		if err != nil {
			t.Fatal(err)
		}
		models := generatedFile(t, result.Files, "models.gen.go")
		if !containsCode(models, "Kind *JobOriginKind2 `json:\"kind,omitempty\"`") {
			t.Errorf("%v: JobOrigin.kind is not JobOriginKind2:\n%s", operations, models)
		}
		if strings.Contains(models, "type Job struct") && !containsCode(models, "OriginKind *JobOriginKind `json:\"originKind,omitempty\"`") {
			t.Errorf("%v: Job.originKind is not JobOriginKind:\n%s", operations, models)
		}
		for _, diagnostic := range result.Diagnostics {
			if diagnostic.Path == "Job.originKind" {
				t.Errorf("%v: the first declared component reported a collision: %s", operations, diagnostic.Message)
			}
		}
		compileGeneratedFiles(t, result.Files)
	}
}

const constrainedObjectSpec = `openapi: 3.1.0
info: {title: constrained objects, version: 1.0.0}
paths:
  /feedback:
    post:
      operationId: sendFeedback
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              additionalProperties: false
              required: [verdict]
              properties:
                verdict: {type: string, enum: [up, down, set]}
                versionId: {type: string}
                correctionId: {type: string}
              oneOf:
                - properties: {verdict: {enum: [up]}}
                  required: [versionId]
                  not: {required: [correctionId]}
                - properties: {verdict: {enum: [set]}}
                  required: [correctionId]
                  not: {required: [versionId]}
                - type: object
                  properties: {verdict: {enum: [down]}, versionId: {minLength: 1}}
      responses:
        '200':
          description: saved
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Account'}
components:
  schemas:
    Account:
      type: object
      required: [source]
      properties:
        source: {type: [string, 'null'], enum: [crm, sheet, null]}
        tier: {type: [string, 'null'], enum: [gold, silver, null]}
        settings: {type: array, items: {type: string}}
        journey: {$ref: '#/components/schemas/Journey'}
      anyOf:
        - required: [settings]
          properties: {settings: {minItems: 1}}
        - required: [journey]
          properties: {journey: {$ref: '#/components/schemas/Journey'}}
    Journey:
      type: object
      properties: {name: {type: string}}
`

// TestConstrainedObjectsAndNullableEnumsGenerate covers two shapes that only
// add validation. An object whose oneOf/anyOf members restate subsets of its
// properties is the declared struct. A nullable enum property is a pointer, so
// nil holds null without loss.
func TestConstrainedObjectsAndNullableEnumsGenerate(t *testing.T) {
	result := generateSpec(t, constrainedObjectSpec)
	requireNoDiagnostics(t, result, modelgen.DiagnosticValidationKeyword, modelgen.DiagnosticAdditionalPropertiesFalse)
	models := generatedFile(t, result.Files, "models.gen.go")
	for _, expected := range []string{
		"type SendFeedbackRequest struct",
		"Verdict Verdict `json:\"verdict\"`",
		"CorrectionID *string `json:\"correctionId,omitempty\"`",
		"Source *AccountSource `json:\"source\"`",
		"Tier *AccountTier `json:\"tier,omitempty\"`",
		"Journey *Journey `json:\"journey,omitempty\"`",
	} {
		if !containsCode(models, expected) {
			t.Errorf("models.gen.go does not contain %q:\n%s", expected, models)
		}
	}
	if strings.Contains(models, "Union") {
		t.Fatalf("a constrained object was generated as a union:\n%s", models)
	}
	compileGeneratedFiles(t, result.Files)
}

const pointerReferenceSpec = `openapi: 3.1.0
info: {title: pointers, version: 1.0.0}
paths:
  /installations/{installationId}:
    put:
      operationId: answerMapping
      parameters:
        - name: installationId
          in: path
          required: true
          schema: {$ref: '#/components/schemas/Installation/properties/installationId'}
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [role]
              properties:
                role: {$ref: '#/components/schemas/MappingRole/properties/role'}
      responses:
        '200':
          description: summary
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Summary'}
components:
  schemas:
    Installation:
      type: object
      properties:
        installationId: {type: string, maxLength: 64}
        state: {type: string, enum: [active, paused]}
        owner:
          type: object
          properties: {id: {$ref: '#/components/schemas/OwnerId'}}
    OwnerId: {type: string}
    MappingRole:
      type: object
      properties:
        role: {type: string}
    Summary:
      type: object
      required: [installationId]
      properties:
        installationId: {$ref: '#/components/schemas/Installation/properties/installationId'}
        state: {$ref: '#/components/schemas/Installation/properties/state'}
        owner: {$ref: '#/components/schemas/Installation/properties/owner'}
`

// TestPointerReferencesBuildTheirTargetAtThePointOfUse covers references into
// a component's properties. Go cannot name a type inside another type, so each
// target is built where it is used: a scalar is its Go scalar, and an enum or
// object is a type named for its use.
func TestPointerReferencesBuildTheirTargetAtThePointOfUse(t *testing.T) {
	result := generateSpec(t, pointerReferenceSpec)
	requireNoDiagnostics(t, result, modelgen.DiagnosticValidationKeyword)
	models := generatedFile(t, result.Files, "models.gen.go")
	for _, expected := range []string{
		"InstallationID string `json:\"installationId\"`",
		"State *SummaryState `json:\"state,omitempty\"`",
		"Owner *SummaryOwner `json:\"owner,omitempty\"`",
		"ID *OwnerID `json:\"id,omitempty\"`",
		"Role string `json:\"role\"`",
	} {
		if !containsCode(models, expected) {
			t.Errorf("models.gen.go does not contain %q:\n%s", expected, models)
		}
	}
	resources := generatedFile(t, result.Files, "resources.gen.go")
	if !containsCode(resources, "InstallationID string") {
		t.Errorf("path parameter is not a string:\n%s", resources)
	}
	compileGeneratedFiles(t, result.Files)

	for _, ref := range []string{"#/components/responses/Problem", "#/$defs/Pet", "other.yaml#/components/schemas/Pet/properties/name"} {
		if err := pointerReferenceSupported(ref); err == nil {
			t.Errorf("pointerReferenceSupported(%q) = nil", ref)
		}
	}
}

// TestWireBodiesAndResponsesRejectWhatTheyCannotSend covers the request bodies
// and responses that the client still cannot send or read, and reports which.
func TestWireBodiesAndResponsesRejectWhatTheyCannotSend(t *testing.T) {
	nilMedia := func(mediaType string) *orderedmap.Map[string, *highv3.MediaType] {
		content := orderedmap.New[string, *highv3.MediaType]()
		content.Set(mediaType, nil)
		return content
	}
	object := func(properties *orderedmap.Map[string, *highbase.SchemaProxy]) *highbase.SchemaProxy {
		return highbase.CreateSchemaProxy(&highbase.Schema{Type: []string{"object"}, Properties: properties})
	}
	external := highbase.CreateSchemaProxyRef("other.yaml#/components/schemas/Thing")
	mapped := schema("string", "decimal")
	tests := []struct {
		name      string
		body      *sdk.RequestBody
		responses []*sdk.Response
		want      string
	}{
		{name: "undefined JSON body media", body: &sdk.RequestBody{Content: nilMedia("application/json")}, want: "has no definition"},
		{name: "undefined binary body media", body: &sdk.RequestBody{Content: nilMedia("image/png")}, want: "has no definition"},
		{name: "empty body content", body: &sdk.RequestBody{Content: orderedmap.New[string, *highv3.MediaType]()}, want: "request body has no schema"},
		{name: "absent body content", body: &sdk.RequestBody{}, want: "request body has no schema"},
		{name: "multipart without properties", body: &sdk.RequestBody{Content: media("multipart/form-data", object(nil))}, want: "object schema with properties"},
		{name: "multipart without schema", body: &sdk.RequestBody{Content: media("multipart/form-data", nil)}, want: "object schema with properties"},
		{name: "unresolved multipart property", body: &sdk.RequestBody{Content: media("multipart/form-data", object(schemaMap("part", &highbase.SchemaProxy{})))}, want: `multipart property "part": schema could not be resolved`},
		{name: "external multipart property", body: &sdk.RequestBody{Content: media("multipart/form-data", object(schemaMap("part", arraySchema(external))))}, want: "external schema reference"},
		{name: "mapped multipart scalar", body: &sdk.RequestBody{Content: media("multipart/form-data", object(schemaMap("amount", mapped)))}, want: "custom scalar format"},
		{name: "external error body", responses: []*sdk.Response{{Status: "204"}, {Status: "400", Content: jsonContent(external)}}, want: "response 400: external schema reference"},
		{name: "invalid stream status", responses: []*sdk.Response{
			{Status: "200", Content: jsonContent(schema("string", ""))},
			{Status: "2ab", Content: media(eventStreamMedia, schema("string", ""))},
		}, want: "success responses"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			operation := operationWithSuccess("probe")
			operation.RequestBody = test.body
			if test.responses != nil {
				operation.Responses = test.responses
			}
			_, _, err := newEmitter(contractWith(operation), "client", nil, modelgen.NewGenerator(modelgen.WithFormatMapping("decimal", "big.Float", "math/big"))).prepareOperation(operation, things, "Probe")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected error containing %q, got %v", test.want, err)
			}
		})
	}
}

// TestWireNamesAndSchemalessBodies covers a binary body without a schema, a
// result field for a status range, and a stream method whose name another
// operation already has.
func TestWireNamesAndSchemalessBodies(t *testing.T) {
	upload := operationWithSuccess("upload")
	upload.RequestBody = &sdk.RequestBody{Required: true, Content: media("application/octet-stream", nil)}
	upload.Responses = []*sdk.Response{
		{Status: "200", Content: jsonContent(schema("string", ""))},
		{Status: "2XX", Content: jsonContent(schema("integer", ""))},
	}
	view, _, err := newTestEmitter(contractWith(upload), "client", nil).prepareOperation(upload, things, "Upload")
	if err != nil || view.Body.Type != "io.Reader" || view.Body.FieldType != "io.Reader" || len(view.SuccessCases) != 2 ||
		view.SuccessCases[0].Field != "OK" || view.SuccessCases[1].Field != "Success" {
		t.Fatalf("binary body or range result = %+v, %v", view, err)
	}

	start := &sdk.Operation{ID: "start", Method: "POST", Path: "/runs", Resource: "Runs", Name: "Start", Responses: []*sdk.Response{
		{Status: "201", Content: jsonContent(schema("string", ""))},
		{Status: "200", Content: media(eventStreamMedia, schema("string", ""))},
	}}
	for _, order := range [][]*sdk.Operation{
		{start, {ID: "startStream", Method: "GET", Path: "/stream", Resource: "Runs", Name: "StartStream", Responses: successResponses()}},
		{{ID: "startStream", Method: "GET", Path: "/stream", Resource: "Runs", Name: "StartStream", Responses: successResponses()}, start},
	} {
		_, err := newTestEmitter(contractWith(order...), "client", nil).prepareView()
		if err == nil || !strings.Contains(err.Error(), "both map to Runs.StartStream") {
			t.Fatalf("expected stream method collision, got %v", err)
		}
	}
}

// TestPointerCyclesStop covers a local pointer reference that leads back to
// itself, in a request and a response body. Each schema walk follows a pointer
// once, and the model generator renders the cycle as any.
func TestPointerCyclesStop(t *testing.T) {
	result := generateSpec(t, `openapi: 3.1.0
info: {title: cycle, version: 1.0.0}
paths:
  /nodes:
    put:
      operationId: putNodes
      requestBody:
        required: true
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Node/properties/children'}
      responses:
        '200':
          description: nodes
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Node/properties/children'}
components:
  schemas:
    Node:
      type: object
      properties:
        children:
          type: array
          items: {$ref: '#/components/schemas/Node/properties/children'}
`)
	if resources := generatedFile(t, result.Files, "resources.gen.go"); !containsCode(resources, "Body PutNodesRequest") {
		t.Fatalf("pointer body is not a model:\n%s", resources)
	}
	compileGeneratedFiles(t, result.Files)
}

func TestSingleTypeIgnoresNull(t *testing.T) {
	for types, want := range map[string]string{"string": "string", "null,string": "string", "string,integer": "", "null": ""} {
		if got := singleType(&highbase.Schema{Type: strings.Split(types, ",")}); got != want {
			t.Errorf("singleType(%s) = %q, want %q", types, got, want)
		}
	}
}
