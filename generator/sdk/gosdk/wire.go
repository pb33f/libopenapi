// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package gosdk

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	highv3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	modelgen "github.com/pb33f/libopenapi/generator/golang"
	"github.com/pb33f/libopenapi/generator/internal/gocomment"
	"github.com/pb33f/libopenapi/generator/sdk"
	"github.com/pb33f/libopenapi/orderedmap"
)

// How a method reads its success response.
const (
	responseJSON   = "json"
	responseBinary = "binary"
	responseStream = "stream"
)

// How a method sends its request body.
const (
	bodyJSON      = "json"
	bodyBinary    = "binary"
	bodyMultipart = "multipart"
)

// How a multipart property is written.
const (
	partText  = "text"
	partTexts = "texts"
	partFile  = "file"
	partFiles = "files"
	partJSON  = "json"
	partJSONs = "jsons"
)

const (
	eventStreamMedia = "text/event-stream"
	multipartMedia   = "multipart/form-data"
)

// prepareRequestBody chooses how the client sends an operation's request body.
// JSON media is encoded from a model. Otherwise the first media type the
// client can send is used: multipart/form-data is written from a generated
// struct, and media whose schema is absent or a string is sent as it is from
// an io.Reader.
func (e *emitter) prepareRequestBody(operation *sdk.Operation, base, method string) (*bodyView, error) {
	body := operation.RequestBody
	view := &bodyView{Required: body.Required, Description: body.Description, Encoding: bodyJSON}
	mediaType, schema, err := jsonMedia(body.Content)
	var encoding *orderedmap.Map[string, *highv3.Encoding]
	if err != nil {
		return nil, err
	}
	if mediaType == "" && body.Content != nil {
		for candidate, definition := range body.Content.FromOldest() {
			if definition == nil {
				return nil, fmt.Errorf("media type %q has no definition", candidate)
			}
			if strings.EqualFold(candidate, multipartMedia) {
				mediaType, schema, view.Encoding, encoding = candidate, definition.Schema, bodyMultipart, definition.Encoding
				break
			}
			if rawSchema(definition.Schema) {
				mediaType, schema, view.Encoding = candidate, definition.Schema, bodyBinary
				break
			}
		}
		if mediaType == "" {
			return nil, unsupportedMedia(body.Content)
		}
	}
	view.ContentType = mediaType
	switch view.Encoding {
	case bodyBinary:
		view.Type = "io.Reader"
	case bodyMultipart:
		if err := e.prepareMultipart(view, schema, encoding, base, method); err != nil {
			return nil, err
		}
	default:
		if schema == nil {
			return nil, errors.New("request body has no schema")
		}
		view.Type, err = e.describedType(schema, base+"Request", "The request body of "+method+".")
		if err != nil {
			return nil, err
		}
	}
	view.FieldType = view.Type
	if !body.Required && view.Encoding != bodyBinary {
		view.FieldType = "*" + view.Type
	}
	return view, nil
}

// rawSchema reports whether a body schema describes bytes sent or received as
// they are: no schema, or a string.
func rawSchema(proxy *highbase.SchemaProxy) bool {
	if proxy == nil {
		return true
	}
	schema := proxy.Schema()
	return schema != nil && singleType(schema) == "string"
}

// singleType returns the one JSON type a schema allows besides null, or ""
// when it allows none or several.
func singleType(schema *highbase.Schema) string {
	single := ""
	for _, schemaType := range schema.Type {
		if schemaType == "null" {
			continue
		}
		if single != "" {
			return ""
		}
		single = schemaType
	}
	return single
}

func unsupportedMedia(content *orderedmap.Map[string, *highv3.MediaType]) error {
	if content.Len() == 0 {
		return errors.New("request body has no schema")
	}
	keys := make([]string, 0, content.Len())
	for mediaType := range content.KeysFromOldest() {
		keys = append(keys, mediaType)
	}
	sort.Strings(keys)
	return fmt.Errorf("unsupported media types %s", strings.Join(keys, ", "))
}

// prepareMultipart declares the struct a multipart/form-data body is written
// from, with the properties and required names the schema declares or takes
// through allOf. A binary property is a File, an array of them is a []File, a
// scalar or an array of scalars is a text part for each value, an array of
// anything else is a JSON part for each item, and any other property is a JSON
// part. encoding gives a part its declared content type.
func (e *emitter) prepareMultipart(view *bodyView, proxy *highbase.SchemaProxy, encoding *orderedmap.Map[string, *highv3.Encoding], base, method string) error {
	properties := orderedmap.New[string, *highbase.SchemaProxy]()
	required := make(map[string]struct{})
	if proxy != nil {
		collectMembers(proxy.Schema(), properties, required, make(map[*highbase.Schema]struct{}))
	}
	if properties.Len() == 0 {
		return errors.New("multipart/form-data request body must be an object schema with properties")
	}
	view.Type = e.claim(base + "Request")
	view.Comment = goComment("", gocomment.Lines(view.Type+" is the multipart/form-data request body of "+method+"."))
	var sources []string
	for name, property := range properties.FromOldest() {
		field := multipartFieldView{Name: name}
		_, field.Required = required[name]
		if encoding != nil {
			if declared, ok := encoding.Get(name); ok && declared != nil {
				// A list of content types allows any of them; the first is sent.
				field.ContentType = strings.TrimSpace(strings.Split(declared.ContentType, ",")[0])
			}
		}
		if err := e.prepareMultipartField(&field, property, view.Type+modelgen.PublicName(name), method); err != nil {
			return fmt.Errorf("multipart property %q: %w", name, err)
		}
		view.Fields = append(view.Fields, field)
		sources = append(sources, name)
	}
	for index, name := range modelgen.FieldNames(sources) {
		view.Fields[index].Field = name
	}
	return nil
}

// collectMembers adds the properties and required names of schema and of the
// schemas it takes through allOf, members first, as Go struct embedding
// orders them.
func collectMembers(schema *highbase.Schema, properties *orderedmap.Map[string, *highbase.SchemaProxy], required map[string]struct{}, seen map[*highbase.Schema]struct{}) {
	if schema == nil {
		return
	}
	if _, visited := seen[schema]; visited {
		return
	}
	seen[schema] = struct{}{}
	for _, member := range schema.AllOf {
		if member != nil {
			collectMembers(member.Schema(), properties, required, seen)
		}
	}
	if schema.Properties != nil {
		for name, property := range schema.Properties.FromOldest() {
			properties.Set(name, property)
		}
	}
	for _, name := range schema.Required {
		required[name] = struct{}{}
	}
}

func (e *emitter) prepareMultipartField(field *multipartFieldView, proxy *highbase.SchemaProxy, hint, method string) error {
	schema := proxy.Schema()
	if schema == nil {
		return errors.New("schema could not be resolved")
	}
	field.Comment = goComment("\t", gocomment.Lines(schema.Description))
	optional := ""
	if !field.Required {
		optional = "*"
	}
	var items *highbase.SchemaProxy
	if singleType(schema) == "array" && schema.Items != nil && schema.Items.IsA() {
		items = schema.Items.A
	}
	switch {
	case fileSchema(schema):
		field.Part, field.Type = partFile, optional+"File"
		return nil
	case items != nil && fileSchema(items.Schema()):
		field.Part, field.Type = partFiles, "[]File"
		return nil
	}
	typeName, err := e.describedType(proxy, hint, "The "+field.Name+" part of "+method+".")
	if err != nil {
		return err
	}
	switch {
	case items != nil && textSchema(items):
		field.Part = partTexts
		field.Encoder, _, err = e.parameterEncoder(items)
	case items != nil:
		field.Part = partJSONs
	case textSchema(proxy):
		field.Part = partText
		field.Encoder, _, err = e.parameterEncoder(proxy)
		typeName = optional + typeName
	default:
		field.Part = partJSON
		typeName = optional + typeName
	}
	field.Type = typeName
	return err
}

// textSchema reports whether a multipart value is written as text: a scalar,
// or an enum without a type.
func textSchema(proxy *highbase.SchemaProxy) bool {
	return parameterSchemaSupported(proxy) && singleType(proxy.Schema()) != "array"
}

// fileSchema reports whether a multipart property is a file: a binary string,
// or a schema that names the media type of its content.
func fileSchema(schema *highbase.Schema) bool {
	return schema != nil && ((singleType(schema) == "string" && schema.Format == "binary") || schema.ContentMediaType != "")
}

// successResponse is one declared 2xx response of an operation. kinds lists
// the ways a method can read it; a response without content suits every kind.
type successResponse struct {
	status string
	kinds  []string
	media  []string
	typ    string
}

// successKinds classifies a success response by its content. JSON media is
// decoded and text/event-stream is read as events; one response can offer
// both. A response with neither is returned as bytes, and media lists its
// media types.
func successKinds(content *orderedmap.Map[string, *highv3.MediaType]) ([]string, []string) {
	if content == nil || content.Len() == 0 {
		return nil, nil
	}
	var kinds []string
	if mediaType, _, _ := jsonMedia(content); mediaType != "" {
		kinds = append(kinds, responseJSON)
	}
	if _, stream := content.Get(eventStreamMedia); stream {
		kinds = append(kinds, responseStream)
	}
	if len(kinds) > 0 {
		return kinds, nil
	}
	return []string{responseBinary}, slices.Collect(content.KeysFromOldest())
}

// prepareResponses types an operation's responses and sets how its method reads
// success statuses. An operation with JSON and event-stream success responses
// gets a second method that asks for the stream, which is returned.
func (e *emitter) prepareResponses(operation *sdk.Operation, base, method string, view *operationView) (*operationView, error) {
	var successes []successResponse
	var errorCases []errorResponseView
	kinds := make(map[string]bool)
	// Success bodies are compared only when there are two or more.
	var typesBySchema map[string]string
	var successStatuses []string
	for _, response := range operation.Responses {
		if response != nil && statusIsSuccess(normalizeStatus(response.Status)) {
			successStatuses = append(successStatuses, normalizeStatus(response.Status))
		}
	}
	if _, err := statusCondition(successStatuses); err != nil {
		return nil, fmt.Errorf("gosdk: operation %q success responses: %w", operation.ID, err)
	}
	if len(successStatuses) > 1 {
		typesBySchema = make(map[string]string)
	}
	for _, response := range operation.Responses {
		if response == nil {
			continue
		}
		status := normalizeStatus(response.Status)
		_, schema, err := jsonMedia(response.Content)
		if err != nil {
			return nil, fmt.Errorf("gosdk: operation %q response %s: %w", operation.ID, status, err)
		}
		if !statusIsSuccess(status) {
			if _, err := statusCondition([]string{status}); err != nil {
				return nil, fmt.Errorf("gosdk: operation %q error response %s: %w", operation.ID, status, err)
			}
			typeName, err := e.responseType(schema, base+statusTypeName(status), "The "+status+" response body of "+method+".", nil)
			if err != nil {
				return nil, fmt.Errorf("gosdk: operation %q response %s: %w", operation.ID, status, err)
			}
			// Untyped responses still override a typed range or default response.
			errorCases = append(errorCases, errorResponseView{Statuses: []string{status}, Type: typeName})
			continue
		}
		success := successResponse{status: status}
		success.kinds, success.media = successKinds(response.Content)
		for _, kind := range success.kinds {
			kinds[kind] = true
		}
		success.typ, err = e.responseType(schema, base+"Response", "The "+status+" response body of "+method+".", typesBySchema)
		if err != nil {
			return nil, fmt.Errorf("gosdk: operation %q response %s: %w", operation.ID, status, err)
		}
		successes = append(successes, success)
	}
	if len(successes) == 0 {
		return nil, fmt.Errorf("gosdk: operation %q has no declared 2xx response", operation.ID)
	}
	if kinds[responseBinary] && len(kinds) > 1 {
		return nil, fmt.Errorf("gosdk: operation %q mixes binary success responses with other success media", operation.ID)
	}
	view.ErrorCases, view.ErrorSwitch = errorSwitch(errorCases)
	view.Kind = responseJSON
	switch {
	case kinds[responseBinary]:
		view.Kind = responseBinary
	case kinds[responseStream] && !kinds[responseJSON]:
		view.Kind = responseStream
	}
	methods := []*operationView{view}
	var stream *operationView
	if view.Kind == responseJSON && kinds[responseStream] {
		copied := *view
		copied.MethodName += "Stream"
		copied.Kind = responseStream
		copied.Declares = false
		stream = &copied
		methods = append(methods, stream)
	}
	for _, method := range methods {
		e.prepareSuccess(method, successes, base)
	}
	return stream, nil
}

// responseType types a response body. Success bodies with the same schema, as
// the document now renders it, share one type.
func (e *emitter) responseType(schema *highbase.SchemaProxy, hint, role string, typesBySchema map[string]string) (string, error) {
	if schema == nil {
		return "", nil
	}
	var rendered string
	if typesBySchema != nil && !schema.IsReference() {
		if source, err := schema.Render(); err == nil {
			rendered = string(source)
			if typeName, ok := typesBySchema[rendered]; ok {
				return typeName, nil
			}
		}
	}
	// Every model declared while typing a response body is only decoded.
	declared := len(e.inlineRoots)
	typeName, err := e.describedType(schema, hint, role)
	if err != nil {
		return "", err
	}
	e.responseRoots = append(e.responseRoots, e.inlineRoots[declared:]...)
	if rendered != "" {
		typesBySchema[rendered] = typeName
	}
	return typeName, nil
}

// prepareSuccess sets how a method of view.Kind reads its success statuses:
// those of its kind and those without content. Its conditions leave out the
// exact statuses that only another method reads, and a status range never
// decodes an exact status that has no body. prepareResponses has checked
// every status, so the conditions cannot fail.
func (e *emitter) prepareSuccess(view *operationView, successes []successResponse, base string) {
	var decoded, others, undecoded []string
	var types []string
	var media []string
	for _, success := range successes {
		if success.kinds != nil && !slices.Contains(success.kinds, view.Kind) {
			others = append(others, success.status)
			continue
		}
		view.SuccessStatuses = append(view.SuccessStatuses, success.status)
		media = appendUnique(media, success.media...)
		if success.typ != "" && view.Kind == responseJSON {
			decoded = append(decoded, success.status)
			types = appendUnique(types, success.typ)
		} else {
			undecoded = append(undecoded, success.status)
		}
	}
	view.SuccessCondition, _ = decodeStatusCondition(view.SuccessStatuses, others)
	switch view.Kind {
	case responseBinary:
		view.ResponseType, view.Accept = "io.ReadCloser", strings.Join(media, ", ")
		return
	case responseStream:
		view.ResponseType, view.Accept = "*EventStream", eventStreamMedia
		return
	}
	view.ResponseType = "struct{}"
	switch len(types) {
	case 0:
		return
	case 1:
		view.ResponseType = types[0]
		view.DecodeCondition, _ = decodeStatusCondition(decoded, append(undecoded, others...))
		view.DecodeAll = view.DecodeCondition == view.SuccessCondition
		return
	}
	view.ResponseType = e.claim(base + "Result")
	for _, success := range successOrder(successes) {
		if !slices.Contains(view.SuccessStatuses, success.status) || (success.typ == "" && strings.HasSuffix(success.status, "XX")) {
			continue
		}
		condition, _ := statusCondition([]string{success.status})
		successCase := successCaseView{Status: success.status, Case: condition, Type: success.typ}
		if success.typ != "" {
			successCase.Field = statusTypeName(success.status)
		}
		view.SuccessCases = append(view.SuccessCases, successCase)
	}
}

// successOrder puts exact statuses before ranges, as OpenAPI resolves them.
func successOrder(successes []successResponse) []successResponse {
	ordered := append([]successResponse(nil), successes...)
	sort.SliceStable(ordered, func(left, right int) bool {
		return !strings.HasSuffix(ordered[left].status, "XX") && strings.HasSuffix(ordered[right].status, "XX")
	})
	return ordered
}

func appendUnique(values []string, additions ...string) []string {
	for _, addition := range additions {
		if !slices.Contains(values, addition) {
			values = append(values, addition)
		}
	}
	return values
}
