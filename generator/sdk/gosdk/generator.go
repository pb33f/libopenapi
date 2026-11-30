// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package gosdk

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"go/format"
	"go/token"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"text/template"

	"github.com/pb33f/go-yaml"
	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	highv3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	lowbase "github.com/pb33f/libopenapi/datamodel/low/base"
	modelgen "github.com/pb33f/libopenapi/generator/golang"
	"github.com/pb33f/libopenapi/generator/internal/gocomment"
	"github.com/pb33f/libopenapi/generator/sdk"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/orderedmap"
)

//go:embed templates/client.tmpl
var clientTemplateSource string

//go:embed templates/resources.tmpl
var resourcesTemplateSource string

//go:embed templates/workflows.tmpl
var workflowsTemplateSource string

var templateFunctions = template.FuncMap{
	"quote": strconv.Quote,
}

var clientTemplate = template.Must(template.New("client").Funcs(templateFunctions).Parse(clientTemplateSource))
var resourcesTemplate = template.Must(template.New("resources").Funcs(templateFunctions).Parse(resourcesTemplateSource))
var workflowsTemplate = template.Must(template.New("workflows").Funcs(templateFunctions).Parse(workflowsTemplateSource))

// Generate prepares an OpenAPI document and emits a Go SDK without workflows.
// Call sdk.Prepare, sdk.PrepareArazzo, and GenerateContract when generating
// finite Arazzo workflow helpers.
func Generate(document *highv3.Document, options Options) (*sdk.Result, error) {
	if len(options.Workflows) > 0 {
		return nil, errors.New("gosdk: Generate does not accept workflows; prepare the contract and call GenerateContract")
	}
	contract, err := sdk.Prepare(document, options.Prepare)
	if err != nil {
		return nil, err
	}
	return GenerateContract(contract, options)
}

// GenerateContract emits a Go SDK from a prepared contract.
func GenerateContract(contract *sdk.Contract, options Options) (*sdk.Result, error) {
	if contract == nil {
		return nil, errors.New("gosdk: contract is required")
	}
	if len(contract.Operations) == 0 {
		return nil, errors.New("gosdk: contract contains no selected operations")
	}
	packageName := options.packageName()
	if !token.IsIdentifier(packageName) || token.Lookup(packageName).IsKeyword() {
		return nil, fmt.Errorf("gosdk: invalid package name %q", packageName)
	}
	sdkEmitter := newEmitter(contract, packageName, options.Workflows, modelgen.NewGenerator(options.Models...))
	view, err := sdkEmitter.prepareView()
	if err != nil {
		return nil, err
	}
	// SDK defaults come first so options.Models can change them; the package,
	// pointer shape and names the SDK runtime depends on come last.
	modelOptions := []modelgen.Option{
		modelgen.WithNameStyle(modelgen.NameStyleIdiomatic),
		modelgen.WithUntypedAsRawMessage(true),
		modelgen.WithEnumConstants(true),
	}
	modelOptions = append(modelOptions, options.Models...)
	modelOptions = append(modelOptions,
		modelgen.WithPackageName(packageName),
		modelgen.WithGeneratedComment(true),
		modelgen.WithOptionalNullableAsDoublePointer(true),
		modelgen.WithTypeNameResolver(func(name string) string { return sdkEmitter.typeNames[name] }),
		modelgen.WithInlineRoots(sdkEmitter.inlineRoots...),
		modelgen.WithDecodeOnlyRoots(sdkEmitter.decodeOnlyRoots()...),
		modelgen.WithFallbackDescriptions(sdkEmitter.descriptions),
		modelgen.WithReservedTypeNames(sdkEmitter.reserved...),
		modelgen.WithNamingSchemas(sdkEmitter.componentSchemas),
	)
	models, err := modelgen.NewGenerator(modelOptions...).RenderSchemas(sdkEmitter.schemas)
	if err != nil {
		return nil, fmt.Errorf("gosdk: generate models: %w", err)
	}
	sdkEmitter.resolveModelTypes(view, models.References)
	if err := resolveWorkflowFieldTypes(models.Types, view.Workflows); err != nil {
		return nil, err
	}
	client, err := render(clientTemplate, view)
	if err != nil {
		return nil, err
	}
	resources, err := render(resourcesTemplate, view)
	if err != nil {
		return nil, err
	}
	result := &sdk.Result{Files: []sdk.File{
		{Path: "models.gen.go", Content: models.Source},
		{Path: "client.gen.go", Content: client},
		{Path: "resources.gen.go", Content: resources},
	}}
	if len(view.Workflows) > 0 {
		workflows, err := render(workflowsTemplate, view)
		if err != nil {
			return nil, err
		}
		result.Files = append(result.Files, sdk.File{Path: "workflows.gen.go", Content: workflows})
	}
	for _, diagnostic := range models.Diagnostics {
		result.Diagnostics = append(result.Diagnostics, sdk.Diagnostic{
			Code: diagnostic.Code, Path: diagnostic.Path, Message: diagnostic.Message,
		})
	}
	return result, nil
}

func render(tmpl *template.Template, value any) ([]byte, error) {
	var output bytes.Buffer
	if err := tmpl.Execute(&output, value); err != nil {
		return nil, fmt.Errorf("gosdk: execute %s template: %w", tmpl.Name(), err)
	}
	formatted, err := format.Source(output.Bytes())
	if err != nil {
		return nil, fmt.Errorf("gosdk: format %s: %w\n%s", tmpl.Name(), err, output.Bytes())
	}
	return formatted, nil
}

type emitter struct {
	contract            *sdk.Contract
	packageName         string
	componentSchemas    *orderedmap.Map[string, *highbase.SchemaProxy]
	schemas             *orderedmap.Map[string, *highbase.SchemaProxy]
	typeNames           map[string]string
	names               *modelgen.NameRegistry
	reserved            []string
	inlineRoots         []string
	inlineTypes         map[*highbase.SchemaProxy]string
	responseRoots       []string
	roles               map[string]string
	descriptions        map[string]string
	collectedComponents map[string]struct{}
	reachableComponents map[string]struct{}
	visitedSchemas      map[*highbase.SchemaProxy]struct{}
	visitedPointers     map[string]struct{}
	collectErr          error
	workflows           []*sdk.Workflow
	scalars             *modelgen.Generator
}

// inlineSchemaKey prefixes the model key of a schema declared inline in an
// operation or workflow. OpenAPI component keys cannot contain "#" or "/", so
// these keys never meet a component's.
const inlineSchemaKey = "#/inline/"

func newEmitter(contract *sdk.Contract, packageName string, workflows []*sdk.Workflow, scalars *modelgen.Generator) *emitter {
	reserved := []string{
		"APIError", "APIKey", "BasicAuth", "BearerToken", "Client", "Credential", "CredentialFunc",
		"DefaultServer", "File", "HTTPDoer", "MutualTLS", "NewClient", "Null", "NullableValue",
		"Option", "RequestOption", "Response", "ResponseDecodeError", "SecurityScheme",
		"WithCredential", "WithDefaultHeader", "WithHTTPClient", "WithMaxResponseBody", "WithRequestHeader", "WithTimeout",
	}
	if usesEventStream(contract) {
		reserved = append(reserved, "Event", "EventStream")
	}
	names := modelgen.NewIdiomaticNameRegistry(reserved...)
	components := contract.Schemas
	if components == nil {
		components = orderedmap.New[string, *highbase.SchemaProxy]()
	}
	emitter := &emitter{
		contract: contract, packageName: packageName, componentSchemas: components,
		schemas: orderedmap.New[string, *highbase.SchemaProxy](), typeNames: make(map[string]string),
		names: names, reserved: reserved, inlineTypes: make(map[*highbase.SchemaProxy]string),
		roles: make(map[string]string), descriptions: make(map[string]string),
		collectedComponents: make(map[string]struct{}),
		reachableComponents: make(map[string]struct{}), visitedSchemas: make(map[*highbase.SchemaProxy]struct{}),
		visitedPointers: make(map[string]struct{}),
		workflows:       workflows, scalars: scalars,
	}
	emitter.findReachableComponents()
	// Every component takes its name in document order, so its name does not
	// depend on the selected operations. Only reachable components reserve
	// their names against the SDK's other declarations.
	componentNames := modelgen.NewIdiomaticNameRegistry(reserved...)
	for name := range components.FromOldest() {
		typeName := componentNames.Claim(modelgen.PublicName(name), "Model")
		if _, reachable := emitter.reachableComponents[name]; reachable {
			typeName = emitter.names.ClaimFirst(typeName)
		}
		emitter.typeNames[name] = typeName
	}
	return emitter
}

func (e *emitter) findReachableComponents() {
	visited := make(map[*highbase.SchemaProxy]struct{})
	pointers := make(map[string]struct{})
	var walk func(*highbase.SchemaProxy)
	walk = func(proxy *highbase.SchemaProxy) {
		if proxy == nil {
			return
		}
		if _, seen := visited[proxy]; seen {
			return
		}
		visited[proxy] = struct{}{}
		if proxy.IsReference() {
			name, component := componentSchemaRefName(proxy.GetReference())
			if component {
				e.reachableComponents[name] = struct{}{}
				if target, ok := e.componentSchemas.Get(name); ok {
					walk(target)
				}
				return
			}
			if !pointerReference(proxy.GetReference()) || !followPointer(pointers, proxy) {
				return
			}
		}
		schema := proxy.Schema()
		if schema == nil {
			return
		}
		forEachShapeChild(schema, walk)
	}
	for _, operation := range e.contract.Operations {
		if operation == nil {
			continue
		}
		for _, parameter := range operation.Parameters {
			if parameter != nil {
				walk(parameter.Schema)
			}
		}
		if operation.RequestBody != nil && operation.RequestBody.Content != nil {
			for _, mediaType := range operation.RequestBody.Content.FromOldest() {
				if mediaType != nil {
					walk(mediaType.Schema)
				}
			}
		}
		for _, response := range operation.Responses {
			if response != nil && response.Content != nil {
				for _, mediaType := range response.Content.FromOldest() {
					if mediaType != nil {
						walk(mediaType.Schema)
					}
				}
			}
		}
	}
}

const componentSchemaPrefix = "#/components/schemas/"

func componentSchemaRefName(ref string) (string, bool) {
	name, ok := strings.CutPrefix(ref, componentSchemaPrefix)
	if !ok || name == "" || strings.Contains(name, "/") {
		return "", false
	}
	return modelgen.RefName(ref), true
}

// claim reserves a name for an SDK declaration that is not a model, so the
// model generator keeps clear of it.
func (e *emitter) claim(candidates ...string) string {
	name := e.names.ClaimFirst(candidates...)
	e.reserved = append(e.reserved, name)
	return name
}

func (e *emitter) prepareView() (*clientView, error) {
	view := &clientView{PackageName: e.packageName, Uses: make(map[string]bool)}
	if len(e.contract.Servers) > 0 {
		view.DefaultServer = e.contract.Servers[0]
	}
	knownSchemes := make(map[string]struct{}, len(e.contract.SecuritySchemes))
	for _, scheme := range e.contract.SecuritySchemes {
		if scheme == nil {
			continue
		}
		view.SecuritySchemes = append(view.SecuritySchemes, securitySchemeView{
			Name: scheme.Name, Type: scheme.Type, In: scheme.In,
			ParameterName: scheme.ParameterName, Scheme: scheme.Scheme,
		})
		knownSchemes[scheme.Name] = struct{}{}
	}
	resourceIndexes := make(map[string]int)
	resourceMethods := make(map[string]map[string]string)
	for _, operation := range e.contract.Operations {
		if operation == nil {
			continue
		}
		if view.DefaultServer == "" && len(operation.Servers) > 0 {
			view.DefaultServer = operation.Servers[0]
		}
		if len(operation.Servers) > 0 && view.DefaultServer != "" && operation.Servers[0] != view.DefaultServer {
			return nil, fmt.Errorf("gosdk: operation %q uses unsupported operation-specific server %q", operation.ID, operation.Servers[0])
		}
		for _, alternative := range operation.Security {
			if alternative == nil {
				continue
			}
			for _, scheme := range alternative.Schemes {
				if scheme == nil {
					continue
				}
				if _, ok := knownSchemes[scheme.Name]; !ok {
					return nil, fmt.Errorf("gosdk: operation %q references undefined security scheme %q", operation.ID, scheme.Name)
				}
			}
		}
		resourceName := modelgen.PublicName(operation.Resource)
		resourceIndex, exists := resourceIndexes[resourceName]
		if !exists {
			resourceIndex = len(view.Resources)
			resourceIndexes[resourceName] = resourceIndex
			resourceMethods[resourceName] = make(map[string]string)
			view.Resources = append(view.Resources, resourceView{Name: resourceName, TypeName: e.claim(resourceName + "Resource")})
		}
		claimMethod := func(name string) error {
			if prior, exists := resourceMethods[resourceName][name]; exists {
				return fmt.Errorf("gosdk: operations %q and %q both map to %s.%s", prior, operation.ID, resourceName, name)
			}
			resourceMethods[resourceName][name] = operation.ID
			return nil
		}
		methodName := modelgen.PublicName(operation.Name)
		if err := claimMethod(methodName); err != nil {
			return nil, err
		}
		primary, stream, err := e.prepareOperation(operation, view.Resources[resourceIndex], methodName)
		if err != nil {
			return nil, err
		}
		prepared := []operationView{primary}
		if stream != nil {
			if err := claimMethod(stream.MethodName); err != nil {
				return nil, err
			}
			prepared = append(prepared, *stream)
		}
		for _, method := range prepared {
			view.HasQueryParams = view.HasQueryParams || method.HasQueryParams
			recordUses(view.Uses, method)
			view.Resources[resourceIndex].Operations = append(view.Resources[resourceIndex].Operations, method)
		}
	}
	operationViews := make(map[string]*operationView, len(e.contract.Operations))
	for resourceIndex := range view.Resources {
		for operationIndex := range view.Resources[resourceIndex].Operations {
			operation := &view.Resources[resourceIndex].Operations[operationIndex]
			if operation.Declares {
				operationViews[operation.ID] = operation
			}
		}
	}
	for _, workflow := range e.workflows {
		prepared, err := e.prepareWorkflow(workflow, operationViews)
		if err != nil {
			return nil, err
		}
		view.Workflows = append(view.Workflows, prepared)
		view.WorkflowsUseIO = view.WorkflowsUseIO || prepared.ResponseType == "io.ReadCloser"
	}
	if e.collectErr != nil {
		return nil, e.collectErr
	}
	return view, nil
}

// typeBase is the prefix of every type generated for an operation. A caller
// who names the operation (People.Match) names its types (PeopleMatchParams);
// otherwise the operationId does (PeopleEnrichmentParams).
func typeBase(operation *sdk.Operation, resourceName, methodName string) string {
	if operation.Named {
		return resourceName + methodName
	}
	return modelgen.PublicName(operation.ID)
}

func (e *emitter) prepareOperation(operation *sdk.Operation, resource resourceView, methodName string) (operationView, *operationView, error) {
	base := typeBase(operation, resource.Name, methodName)
	method := "[" + resource.TypeName + "." + methodName + "]"
	view := operationView{
		ID: operation.ID, ResourceName: resource.Name, ResourceType: resource.TypeName, MethodName: methodName,
		ParamsType: e.claim(base + "Params"),
		HTTPMethod: operation.Method, Path: operation.Path,
		Declares: true,
	}
	var sources []string
	for _, parameter := range operation.Parameters {
		if parameter == nil {
			continue
		}
		if parameter.Schema == nil {
			return view, nil, fmt.Errorf("gosdk: operation %q parameter %q has no schema", operation.ID, parameter.Name)
		}
		if !parameterSchemaSupported(parameter.Schema) {
			return view, nil, fmt.Errorf("gosdk: operation %q parameter %q uses unsupported object or tuple serialization", operation.ID, parameter.Name)
		}
		if parameter.In == "cookie" {
			return view, nil, fmt.Errorf("gosdk: operation %q parameter %q uses unsupported cookie serialization", operation.ID, parameter.Name)
		}
		if parameter.In != "path" && parameter.In != "query" && parameter.In != "header" {
			return view, nil, fmt.Errorf("gosdk: operation %q parameter %q has unsupported location %q", operation.ID, parameter.Name, parameter.In)
		}
		if parameter.AllowReserved {
			return view, nil, fmt.Errorf("gosdk: operation %q parameter %q uses unsupported allowReserved serialization", operation.ID, parameter.Name)
		}
		if !supportedStyle(parameter.In, parameter.Style) {
			return view, nil, fmt.Errorf("gosdk: operation %q parameter %q uses unsupported %s style %q", operation.ID, parameter.Name, parameter.In, parameter.Style)
		}
		typeName, err := e.describedType(parameter.Schema, base+modelgen.PublicName(parameter.Name), "The "+parameter.Name+" parameter of "+method+".")
		if err != nil {
			return view, nil, fmt.Errorf("gosdk: operation %q parameter %q: %w", operation.ID, parameter.Name, err)
		}
		if !parameter.Required {
			typeName = "*" + typeName
		}
		encoder, array, err := e.parameterEncoder(parameter.Schema)
		if err != nil {
			return view, nil, fmt.Errorf("gosdk: operation %q parameter %q: %w", operation.ID, parameter.Name, err)
		}
		view.Parameters = append(view.Parameters, parameterView{
			Name: parameter.Name, Type: typeName, In: parameter.In,
			Required: parameter.Required, Explode: parameter.Explode, Description: parameter.Description,
			Encoder: encoder, Array: array,
		})
		sources = append(sources, parameter.Name)
		view.HasQueryParams = view.HasQueryParams || parameter.In == "query"
		view.HasPathParams = view.HasPathParams || parameter.In == "path"
	}
	var reserved []string
	if operation.RequestBody != nil {
		reserved = append(reserved, "Body")
		body, err := e.prepareRequestBody(operation, base, method)
		if err != nil {
			return view, nil, fmt.Errorf("gosdk: operation %q request body: %w", operation.ID, err)
		}
		view.Body = body
	}
	for index, fieldName := range modelgen.FieldNames(sources, reserved...) {
		view.Parameters[index].FieldName = fieldName
		view.Fields = append(view.Fields, fieldView{Name: fieldName, Type: view.Parameters[index].Type, Doc: view.Parameters[index].Description})
	}
	if view.Body != nil {
		view.Fields = append(view.Fields, fieldView{Name: "Body", Type: view.Body.FieldType, Doc: view.Body.Description})
	}
	for index := range view.Fields {
		view.Fields[index].Comment = goComment("\t", gocomment.Lines(view.Fields[index].Doc))
		// A documented field after the first stands apart, as hand-written
		// structs do, so each comment reads with its own field.
		view.Fields[index].Spaced = index > 0 && view.Fields[index].Comment != ""
	}
	view.HasParameters = len(view.Fields) > 0
	view.Summary = operation.Summary
	for _, alternative := range operation.Security {
		if alternative == nil {
			view.Security = append(view.Security, nil)
			continue
		}
		prepared := make([]securityRequirementView, 0, len(alternative.Schemes))
		for _, scheme := range alternative.Schemes {
			if scheme != nil {
				prepared = append(prepared, securityRequirementView{Name: scheme.Name, Scopes: append([]string(nil), scheme.Scopes...)})
			}
		}
		view.Security = append(view.Security, prepared)
	}
	stream, err := e.prepareResponses(operation, base, method, &view)
	if err != nil {
		return view, nil, err
	}
	return view, stream, nil
}

func (e *emitter) prepareWorkflow(workflow *sdk.Workflow, operations map[string]*operationView) (workflowView, error) {
	if workflow == nil || workflow.Operation == nil {
		return workflowView{}, errors.New("gosdk: workflow and operation are required")
	}
	operation, ok := operations[workflow.Operation.ID]
	if !ok {
		return workflowView{}, fmt.Errorf("gosdk: workflow %q operation %q is not generated", workflow.ID, workflow.Operation.ID)
	}
	view := workflowView{
		ID: workflow.ID, MethodName: e.names.ClaimFirst(modelgen.PublicName(workflow.ID), modelgen.PublicName(workflow.ID)+"Workflow"),
		InputType:    e.names.ClaimFirst(modelgen.PublicName(workflow.ID) + "Input"),
		ResourceName: operation.ResourceName, OperationMethod: operation.MethodName,
		OperationParams: operation.ParamsType, HasParameters: operation.HasParameters,
		ResponseType: operation.ResponseType, Closes: operation.Kind != responseJSON,
	}
	inputSchema, inputShape, err := workflowInputSchema(workflow.Inputs)
	if err != nil {
		return workflowView{}, fmt.Errorf("gosdk: workflow %q inputs: %w", workflow.ID, err)
	}
	view.Comment = goComment("", workflowDoc(view.MethodName, workflow))
	inputKey := inlineSchemaKey + view.InputType
	e.descriptions[inputKey] = "The input of [Client." + view.MethodName + "]."
	e.schemas.Set(inputKey, inputSchema)
	e.typeNames[inputKey] = view.InputType
	e.inlineRoots = append(e.inlineRoots, inputKey)
	e.collectSchema(inputSchema)
	view.SuccessCondition, err = statusCondition(workflow.SuccessStatuses)
	if err != nil {
		return workflowView{}, fmt.Errorf("gosdk: workflow %q success responses: %w", workflow.ID, err)
	}
	operationSuccess := make(map[string]struct{}, len(operation.SuccessStatuses))
	for _, status := range operation.SuccessStatuses {
		operationSuccess[status] = struct{}{}
	}
	for _, status := range workflow.SuccessStatuses {
		if _, ok := operationSuccess[status]; !ok {
			return workflowView{}, fmt.Errorf("gosdk: workflow %q accepts status %s but operation %q does not", workflow.ID, status, workflow.Operation.ID)
		}
	}
	declaredInputs := make(map[string]struct{}, inputShape.Properties.Len())
	for name := range inputShape.Properties.FromOldest() {
		declaredInputs[name] = struct{}{}
	}
	operationParameters := make(map[string]parameterView, len(operation.Parameters))
	for _, parameter := range operation.Parameters {
		operationParameters[parameter.In+"\x00"+parameter.Name] = parameter
	}
	for _, binding := range workflow.ParameterBindings {
		if binding == nil {
			continue
		}
		parameter, exists := operationParameters[binding.In+"\x00"+binding.Name]
		if !exists {
			return workflowView{}, fmt.Errorf("gosdk: workflow %q parameter %s %q is not generated", workflow.ID, binding.In, binding.Name)
		}
		if _, exists := declaredInputs[binding.Input]; !exists {
			return workflowView{}, fmt.Errorf("gosdk: workflow %q parameter input %q is not declared by workflow inputs", workflow.ID, binding.Input)
		}
		view.ParameterFields = append(view.ParameterFields, workflowAssignmentView{
			Target: parameter.FieldName, Input: binding.Input, ExpectedType: parameter.Type,
		})
	}
	if len(workflow.PayloadBindings) > 0 {
		if operation.Body == nil || !operation.Body.Required {
			return workflowView{}, fmt.Errorf("gosdk: workflow %q requires a declared required JSON request body", workflow.ID)
		}
		view.BodyType = operation.Body.Type
		for _, binding := range workflow.PayloadBindings {
			if binding == nil {
				continue
			}
			if strings.Contains(binding.Input, ".") {
				return workflowView{}, fmt.Errorf("gosdk: workflow %q payload input %q is nested; only direct workflow inputs are supported", workflow.ID, binding.Input)
			}
			if _, exists := declaredInputs[binding.Input]; !exists {
				return workflowView{}, fmt.Errorf("gosdk: workflow %q payload input %q is not declared by workflow inputs", workflow.ID, binding.Input)
			}
			view.BodyFields = append(view.BodyFields, workflowAssignmentView{
				Input: binding.Input, ExpectedModel: operation.Body.Type, ExpectedField: binding.Property,
			})
		}
	}
	return view, nil
}

func workflowInputSchema(node *yaml.Node) (*highbase.SchemaProxy, *highbase.Schema, error) {
	if node == nil {
		return nil, nil, errors.New("an object JSON Schema is required")
	}
	wrapper := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Value: "schema"}, node,
	}}
	schemaDocument := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{node}}
	lowSchema, err := lowbase.ExtractSchema(context.Background(), wrapper, index.NewSpecIndex(schemaDocument))
	if err != nil {
		return nil, nil, fmt.Errorf("parse JSON Schema: %w", err)
	}
	proxy := highbase.NewSchemaProxy(lowSchema)
	schema, err := proxy.BuildSchema()
	if err != nil {
		return nil, nil, fmt.Errorf("build JSON Schema: %w", err)
	}
	if schema == nil || len(schema.Type) != 1 || schema.Type[0] != "object" || schema.Properties == nil {
		return nil, nil, errors.New("inputs must be an object JSON Schema with declared properties")
	}
	return proxy, schema, nil
}

func resolveWorkflowFieldTypes(types []*modelgen.GeneratedType, workflows []workflowView) error {
	if len(workflows) == 0 {
		return nil
	}
	typesByName := make(map[string]*modelgen.GeneratedType, len(types))
	for _, generatedType := range types {
		if generatedType != nil {
			typesByName[generatedType.Name] = generatedType
		}
	}
	for workflowIndex := range workflows {
		workflow := &workflows[workflowIndex]
		inputType := typesByName[workflow.InputType]
		if inputType == nil || inputType.Kind != modelgen.KindObject {
			return fmt.Errorf("gosdk: workflow %q inputs %q are not a struct model", workflow.ID, workflow.InputType)
		}
		for assignmentIndex := range workflow.ParameterFields {
			assignment := &workflow.ParameterFields[assignmentIndex]
			inputField, ok := generatedField(typesByName, inputType, assignment.Input, make(map[string]struct{}))
			if !ok {
				return fmt.Errorf("gosdk: workflow %q input %q is not present on %s", workflow.ID, assignment.Input, workflow.InputType)
			}
			if inputField.Type != assignment.ExpectedType {
				return fmt.Errorf("gosdk: workflow %q input %q has type %s, operation parameter requires %s", workflow.ID, assignment.Input, inputField.Type, assignment.ExpectedType)
			}
			assignment.Source = inputField.Name
		}
		for assignmentIndex := range workflow.BodyFields {
			assignment := &workflow.BodyFields[assignmentIndex]
			inputField, ok := generatedField(typesByName, inputType, assignment.Input, make(map[string]struct{}))
			if !ok {
				return fmt.Errorf("gosdk: workflow %q input %q is not present on %s", workflow.ID, assignment.Input, workflow.InputType)
			}
			bodyType := typesByName[assignment.ExpectedModel]
			bodyField, ok := generatedField(typesByName, bodyType, assignment.ExpectedField, make(map[string]struct{}))
			if !ok {
				return fmt.Errorf("gosdk: workflow %q payload property %q is not present on %s", workflow.ID, assignment.ExpectedField, assignment.ExpectedModel)
			}
			if inputField.Type != bodyField.Type {
				return fmt.Errorf("gosdk: workflow %q input %q has type %s, payload property %q requires %s", workflow.ID, assignment.Input, inputField.Type, assignment.ExpectedField, bodyField.Type)
			}
			assignment.Source = inputField.Name
			assignment.Target = bodyField.Name
		}
	}
	return nil
}

func generatedField(types map[string]*modelgen.GeneratedType, generatedType *modelgen.GeneratedType, source string, visited map[string]struct{}) (modelgen.GeneratedField, bool) {
	if generatedType == nil {
		return modelgen.GeneratedField{}, false
	}
	if _, seen := visited[generatedType.Name]; seen {
		return modelgen.GeneratedField{}, false
	}
	visited[generatedType.Name] = struct{}{}
	for _, field := range generatedType.Fields {
		if field.Source == source {
			return field, true
		}
	}
	for _, embedded := range generatedType.Embedded {
		if field, ok := generatedField(types, types[embedded], source, visited); ok {
			return field, true
		}
	}
	return modelgen.GeneratedField{}, false
}

// errorSwitch orders typed error responses the way OpenAPI resolves them:
// exact codes, then ranges, then default. Codes and ranges sharing a type
// share a case, and cases list their statuses in ascending order. With no
// ranges the switch is on the status code itself.
func errorSwitch(responses []errorResponseView) ([]errorResponseView, string) {
	var exact, ranges, fallback []errorResponseView
	hasTypedResponse := false
	group := func(cases []errorResponseView, response errorResponseView) []errorResponseView {
		for index := range cases {
			if cases[index].Type == response.Type {
				cases[index].Statuses = append(cases[index].Statuses, response.Statuses...)
				return cases
			}
		}
		return append(cases, response)
	}
	for _, response := range responses {
		hasTypedResponse = hasTypedResponse || response.Type != ""
		switch status := response.Statuses[0]; {
		case status == "default":
			fallback = []errorResponseView{{Type: response.Type, Default: true}}
		case strings.HasSuffix(status, "XX"):
			ranges = group(ranges, response)
		default:
			exact = group(exact, response)
		}
	}
	if !hasTypedResponse {
		return nil, ""
	}
	for _, cases := range [][]errorResponseView{exact, ranges} {
		for index := range cases {
			sort.Strings(cases[index].Statuses)
		}
		sort.Slice(cases, func(left, right int) bool { return cases[left].Statuses[0] < cases[right].Statuses[0] })
	}
	tagged := len(ranges) == 0
	cases := append(append(exact, ranges...), fallback...)
	for index := range cases {
		var conditions []string
		for _, status := range cases[index].Statuses {
			// prepareResponses has already rejected invalid statuses.
			condition, _ := statusCondition([]string{status})
			if tagged {
				condition = status
			}
			conditions = append(conditions, condition)
		}
		cases[index].Case = strings.Join(conditions, ", ")
	}
	if tagged {
		return cases, "response.StatusCode"
	}
	return cases, ""
}

// statusTypeName names an error response type for its status: the HTTP
// status text for a code (BadRequest), the class for a range (ClientError),
// and Error for the default response.
func statusTypeName(status string) string {
	switch status {
	case "default":
		return "Error"
	case "200":
		// Only a result field takes a success status name; OK keeps its initialism.
		return "OK"
	case "2XX":
		return "Success"
	case "1XX":
		return "Informational"
	case "3XX":
		return "Redirect"
	case "4XX":
		return "ClientError"
	case "5XX":
		return "ServerError"
	}
	code, _ := strconv.Atoi(status)
	if text := http.StatusText(code); text != "" {
		return modelgen.PublicName(text)
	}
	return "Status" + status
}

func (e *emitter) schemaType(proxy *highbase.SchemaProxy, hint string) (string, error) {
	if proxy == nil {
		return "", errors.New("schema is required")
	}
	pointer := false
	if proxy.IsReference() {
		ref := proxy.GetReference()
		if name, component := componentSchemaRefName(ref); component {
			if err := e.ensureComponent(name); err != nil {
				return "", err
			}
			return e.typeNames[name], nil
		}
		if err := pointerReferenceSupported(ref); err != nil {
			return "", err
		}
		// A local JSON Pointer into a schema is that schema at its point of use.
		pointer = true
	}
	schema := proxy.Schema()
	if schema == nil {
		return "", errors.New("schema could not be resolved")
	}
	// A schema that only wraps a reference is that reference. A pointer target
	// that is not a scalar is a model, so the model generator, which stops
	// pointers that lead back to themselves, decides its shape.
	if reference, nullable, wrapped := modelgen.WrappedReference(schema); wrapped && !pointer {
		typeName, err := e.schemaType(reference, hint)
		// A nullable wrapper keeps a pointer, so JSON null stays nil.
		if nullable && err == nil {
			typeName = "*" + typeName
		}
		return typeName, err
	}
	types := make([]string, 0, len(schema.Type))
	for _, schemaType := range schema.Type {
		if schemaType != "null" {
			types = append(types, schemaType)
		}
	}
	if len(types) == 1 {
		if goType, scalar := e.scalars.ScalarType(types[0], schema.Format); scalar {
			// A string format mapped to a named Go type is emitted as a model so
			// models.gen.go owns the import.
			if types[0] == "string" && goType != "string" {
				return e.addInlineSchema(hint, proxy), nil
			}
			return goType, nil
		}
		switch types[0] {
		case "array":
			if pointer || schema.Items == nil || !schema.Items.IsA() {
				return e.addInlineSchema(hint, proxy), nil
			}
			itemType, err := e.schemaType(schema.Items.A, hint+"Item")
			if err != nil {
				return "", err
			}
			return "[]" + itemType, nil
		case "object":
			return e.addInlineSchema(hint, proxy), nil
		}
	}
	// Anything else, including a union or a schema that leaves its JSON
	// undescribed, is a model too, so the model generator decides its Go shape
	// and the name that refers to it.
	return e.addInlineSchema(hint, proxy), nil
}

// describedType returns the Go type for one of an operation's schemas. role
// says what the schema is, such as "The 200 response body of
// [PeopleResource.Match].", and documents a model declared for it that has no
// description of its own.
func (e *emitter) describedType(proxy *highbase.SchemaProxy, name, role string) (string, error) {
	e.roles[name] = role
	defer delete(e.roles, name)
	return e.schemaType(proxy, name)
}

// addInlineSchema declares a model for a schema written inline in an
// operation, named from typeName or a numbered form of it when taken. A schema
// reached twice, as through a YAML anchor, is one model.
func (e *emitter) addInlineSchema(typeName string, proxy *highbase.SchemaProxy) string {
	if declared, ok := e.inlineTypes[proxy]; ok {
		return declared
	}
	role, described := e.roles[typeName]
	typeName = e.names.ClaimFirst(typeName)
	key := inlineSchemaKey + typeName
	if described {
		e.descriptions[key] = role
	}
	e.schemas.Set(key, proxy)
	e.typeNames[key] = typeName
	e.inlineTypes[proxy] = typeName
	e.inlineRoots = append(e.inlineRoots, key)
	e.collectSchema(proxy)
	return typeName
}

func (e *emitter) ensureComponent(name string) error {
	if _, collected := e.collectedComponents[name]; collected {
		return nil
	}
	proxy, ok := e.componentSchemas.Get(name)
	if !ok || proxy == nil {
		return fmt.Errorf("schema reference %q is not defined in components", name)
	}
	e.collectedComponents[name] = struct{}{}
	if _, reachable := e.reachableComponents[name]; !reachable {
		// A workflow input can reach a component that no operation reaches.
		e.reachableComponents[name] = struct{}{}
		e.typeNames[name] = e.names.ClaimFirst(e.typeNames[name])
	}
	e.schemas.Set(name, proxy)
	e.collectSchema(proxy)
	return nil
}

func (e *emitter) collectSchema(proxy *highbase.SchemaProxy) {
	if proxy == nil {
		return
	}
	if _, visited := e.visitedSchemas[proxy]; visited {
		return
	}
	e.visitedSchemas[proxy] = struct{}{}
	if proxy.IsReference() {
		ref := proxy.GetReference()
		name, component := componentSchemaRefName(ref)
		err := pointerReferenceSupported(ref)
		if component {
			err = e.ensureComponent(name)
		}
		if err != nil && e.collectErr == nil {
			e.collectErr = fmt.Errorf("gosdk: %w", err)
		}
		if component || err != nil || !followPointer(e.visitedPointers, proxy) {
			return
		}
	}
	schema := proxy.Schema()
	if schema == nil {
		return
	}
	forEachShapeChild(schema, e.collectSchema)
}

// forEachShapeChild visits the child schemas that generator/golang renders into
// Go shape. Validation-only keywords are deliberately absent: a $ref beneath
// one of them must not make a component reachable. Reachability and collection
// share this walk so the two can never disagree about what is generated.
func forEachShapeChild(schema *highbase.Schema, visit func(*highbase.SchemaProxy)) {
	for _, child := range schema.AllOf {
		visit(child)
	}
	// Members that only constrain declared properties are validation.
	if !modelgen.CompositionConstrainsOnly(schema) {
		for _, child := range schema.OneOf {
			visit(child)
		}
		for _, child := range schema.AnyOf {
			visit(child)
		}
	}
	if schema.Items != nil && schema.Items.IsA() {
		visit(schema.Items.A)
	}
	if schema.AdditionalProperties != nil && schema.AdditionalProperties.IsA() {
		visit(schema.AdditionalProperties.A)
	}
	for _, children := range []*orderedmap.Map[string, *highbase.SchemaProxy]{schema.Properties, schema.PatternProperties} {
		if children == nil {
			continue
		}
		for _, child := range children.FromOldest() {
			visit(child)
		}
	}
}

// jsonMedia returns the first JSON media type in content and its schema. It
// returns no media type when content declares no JSON media.
func jsonMedia(content *orderedmap.Map[string, *highv3.MediaType]) (string, *highbase.SchemaProxy, error) {
	if content == nil {
		return "", nil, nil
	}
	for mediaType, value := range content.FromOldest() {
		if mediaType == "application/json" || strings.HasSuffix(mediaType, "+json") {
			if value == nil {
				return "", nil, fmt.Errorf("media type %q has no definition", mediaType)
			}
			return mediaType, value.Schema, nil
		}
	}
	return "", nil, nil
}

func supportedStyle(location, style string) bool {
	switch location {
	case "path", "header":
		return style == "simple"
	case "query":
		return style == "form"
	default:
		return false
	}
}

func parameterSchemaSupported(proxy *highbase.SchemaProxy) bool {
	if proxy == nil {
		return false
	}
	schema := proxy.Schema()
	if schema == nil {
		return false
	}
	var nonNullType string
	for _, schemaType := range schema.Type {
		switch schemaType {
		case "null":
			continue
		case "string", "integer", "number", "boolean", "array":
			if nonNullType != "" {
				return false
			}
			nonNullType = schemaType
		default:
			return false
		}
	}
	if nonNullType == "array" {
		return schema.Items != nil && schema.Items.IsA() && parameterSchemaSupported(schema.Items.A)
	}
	return nonNullType != "" || len(schema.Enum) > 0
}

func (e *emitter) parameterEncoder(proxy *highbase.SchemaProxy) (string, bool, error) {
	if proxy == nil {
		return "", false, errors.New("schema is required")
	}
	schema := proxy.Schema()
	if schema == nil {
		return "", false, errors.New("schema could not be resolved")
	}
	var nonNullType string
	for _, schemaType := range schema.Type {
		if schemaType != "null" {
			nonNullType = schemaType
			break
		}
	}
	switch nonNullType {
	case "string":
		if mapped, _ := e.scalars.ScalarType("string", schema.Format); mapped != "string" {
			return "", false, fmt.Errorf("custom scalar format %q maps to %s and is not supported for parameter serialization", schema.Format, mapped)
		}
		return "encodeString", false, nil
	case "integer":
		return "encodeInteger", false, nil
	case "number":
		if schema.Format == "float" {
			return "encodeFloat32", false, nil
		}
		return "encodeFloat64", false, nil
	case "boolean":
		return "encodeBoolean", false, nil
	case "array":
		if schema.Items == nil || !schema.Items.IsA() {
			return "", false, errors.New("array parameter item schema is required")
		}
		encoder, _, err := e.parameterEncoder(schema.Items.A)
		return encoder, true, err
	default:
		if len(schema.Enum) > 0 {
			return "encodeAny", false, nil
		}
		return "", false, fmt.Errorf("unsupported parameter type %q", nonNullType)
	}
}

func statusCondition(statuses []string) (string, error) {
	conditions := make([]string, 0, len(statuses))
	for _, status := range statuses {
		canonical := strings.ToUpper(status)
		switch {
		case canonical == "DEFAULT":
			conditions = append(conditions, "true")
		case len(canonical) == 3 && canonical[1:] == "XX" && canonical[0] >= '1' && canonical[0] <= '5':
			conditions = append(conditions, fmt.Sprintf("response.StatusCode/100 == %c", canonical[0]))
		case len(canonical) == 3:
			code, err := strconv.Atoi(canonical)
			if err != nil || code < 100 || code > 599 {
				return "", fmt.Errorf("unsupported response status %q", status)
			}
			conditions = append(conditions, fmt.Sprintf("response.StatusCode == %d", code))
		default:
			return "", fmt.Errorf("unsupported response status %q", status)
		}
	}
	if len(conditions) == 0 {
		return "false", nil
	}
	return strings.Join(conditions, " || "), nil
}

func decodeStatusCondition(decoded, successes []string) (string, error) {
	condition, err := statusCondition(decoded)
	if err != nil {
		return "", err
	}
	decodedStatuses := make(map[string]struct{}, len(decoded))
	decodedRanges := make(map[byte]struct{})
	for _, status := range decoded {
		canonical := strings.ToUpper(status)
		decodedStatuses[canonical] = struct{}{}
		if len(canonical) == 3 && canonical[1:] == "XX" {
			decodedRanges[canonical[0]] = struct{}{}
		}
	}
	for _, status := range successes {
		canonical := strings.ToUpper(status)
		if _, ok := decodedStatuses[canonical]; ok || len(canonical) != 3 || canonical[1:] == "XX" {
			continue
		}
		if _, overlapsRange := decodedRanges[canonical[0]]; !overlapsRange {
			continue
		}
		code, parseErr := strconv.Atoi(canonical)
		if parseErr != nil || code < 100 || code > 599 {
			return "", fmt.Errorf("unsupported response status %q", status)
		}
		condition = fmt.Sprintf("(%s) && response.StatusCode != %d", condition, code)
	}
	return condition, nil
}

func statusIsSuccess(status string) bool {
	return len(status) == 3 && status[0] == '2'
}

func normalizeStatus(status string) string {
	if len(status) == 3 && strings.EqualFold(status[1:], "xx") {
		return strings.ToUpper(status)
	}
	return status
}

// decodeOnlyRoots returns the model keys of schemas that responses decode and
// requests never encode: inline response bodies, and components that only
// responses reach.
func (e *emitter) decodeOnlyRoots() []string {
	encoded := make(map[string]struct{})
	pointers := make(map[string]struct{})
	var walk func(*highbase.SchemaProxy)
	walk = func(proxy *highbase.SchemaProxy) {
		if proxy == nil {
			return
		}
		if name, component := componentSchemaRefName(proxy.GetReference()); component {
			if _, seen := encoded[name]; seen {
				return
			}
			encoded[name] = struct{}{}
			proxy, _ = e.componentSchemas.Get(name)
		} else if !followPointer(pointers, proxy) {
			return
		}
		if schema := proxy.Schema(); schema != nil {
			forEachShapeChild(schema, walk)
		}
	}
	for _, operation := range e.contract.Operations {
		if operation != nil && operation.RequestBody != nil {
			_, schema, _ := jsonMedia(operation.RequestBody.Content)
			walk(schema)
		}
	}
	roots := append([]string(nil), e.responseRoots...)
	for name := range e.collectedComponents {
		if _, written := encoded[name]; !written {
			roots = append(roots, name)
		}
	}
	return roots
}

// goComment renders comment lines as Go line comments, each starting with
// indent.
func goComment(indent string, lines []string) string {
	var b strings.Builder
	gocomment.Write(&b, indent, lines)
	return b.String()
}

// methodComment documents a resource method: the request it sends, the
// operation summary, and the typed values a declared error carries.
func methodComment(view operationView) string {
	lines := gocomment.Lines(view.MethodName + " calls " + view.HTTPMethod + " " + view.Path + " (" + view.ID + ").")
	if summary := gocomment.Lines(view.Summary); summary != nil {
		lines = append(append(lines, ""), summary...)
	}
	switch {
	case view.Kind == responseBinary:
		lines = append(append(lines, ""), gocomment.Lines("Value is the response body as the server sends it. The caller must close it.")...)
	case view.Kind == responseStream:
		lines = append(append(lines, ""), gocomment.Lines("It asks for "+eventStreamMedia+" and Value reads its events. The caller must close it.")...)
	case len(view.SuccessCases) > 0:
		lines = append(append(lines, ""), gocomment.Lines("The success statuses have different types, so Value has a field for each.")...)
	}
	if doc := errorDoc(view.ErrorCases); len(doc) > 0 {
		values := doc[0]
		if count := len(doc); count > 1 {
			values = strings.Join(doc[:count-1], ", ") + " or " + doc[count-1]
		}
		lines = append(append(lines, ""), gocomment.Lines("A declared error response returns an [APIError] whose Value is "+values+".")...)
	}
	return goComment("", lines)
}

// workflowDoc documents a workflow method with its summary, or with the
// workflow it runs when it has none.
func workflowDoc(methodName string, workflow *sdk.Workflow) []string {
	if workflow.Summary == "" {
		return gocomment.Lines(methodName + " runs the " + workflow.ID + " workflow.")
	}
	return gocomment.Lines(methodName + " runs the " + workflow.ID + " workflow: " + workflow.Summary)
}

// recordUses notes the runtime helpers an operation's code calls, so the
// client declares only those.
func recordUses(uses map[string]bool, operation operationView) {
	for _, parameter := range operation.Parameters {
		uses[parameter.Encoder] = true
		switch {
		case parameter.In == "path" && parameter.Array:
			uses["encodePathArray"] = true
		case parameter.In == "path":
			uses["encodePathParameter"] = true
		case parameter.In == "query" && parameter.Array && parameter.Explode:
			uses["addExplodedQueryParameter"] = true
		case parameter.Array:
			uses["encodeArray"] = true
		}
	}
	uses["replacePathParameter"] = uses["replacePathParameter"] || operation.HasPathParams
	switch operation.Kind {
	case responseBinary:
		uses["io"] = true
	case responseStream:
		uses["eventStream"] = true
	default:
		uses["decodeResponse"] = uses["decodeResponse"] || (operation.ResponseType != "struct{}" && len(operation.SuccessCases) == 0)
		uses["decodeValue"] = uses["decodeValue"] || len(operation.SuccessCases) > 0
	}
	if body := operation.Body; body != nil && body.Encoding != bodyJSON {
		uses["requestContent"] = true
		uses["io"] = uses["io"] || body.Encoding == bodyBinary
		uses["multipart"] = uses["multipart"] || body.Encoding == bodyMultipart
		for _, field := range body.Fields {
			if field.Encoder != "" {
				uses[field.Encoder] = true
			}
		}
	}
	uses["decodeErrorValue"] = uses["decodeErrorValue"] || len(operation.ErrorCases) > 0
}
