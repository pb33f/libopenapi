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
	if err != nil {
		return nil, err
	}
	if mediaType == "" && body.Content != nil {
		for candidate, definition := range body.Content.FromOldest() {
			if definition == nil {
				return nil, fmt.Errorf("media type %q has no definition", candidate)
			}
			if strings.EqualFold(candidate, multipartMedia) {
				mediaType, schema, view.Encoding = candidate, definition.Schema, bodyMultipart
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
		if err := e.prepareMultipart(view, schema, base, method); err != nil {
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
// from. A binary property is a File, an array of them is a []File, a scalar or
// an array of scalars is a text part for each value, and anything else is a
// JSON part.
func (e *emitter) prepareMultipart(view *bodyView, proxy *highbase.SchemaProxy, base, method string) error {
	var schema *highbase.Schema
	if proxy != nil {
		schema = proxy.Schema()
	}
	if schema == nil || schema.Properties == nil || schema.Properties.Len() == 0 {
		return errors.New("multipart/form-data request body must be an object schema with properties")
	}
	view.Type = e.claim(base + "Request")
	view.Comment = goComment("", gocomment.Lines(view.Type+" is the multipart/form-data request body of "+method+"."))
	required := make(map[string]struct{}, len(schema.Required))
	for _, name := range schema.Required {
		required[name] = struct{}{}
	}
	var sources []string
	for name, property := range schema.Properties.FromOldest() {
		field := multipartFieldView{Name: name}
		_, field.Required = required[name]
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
	switch {
	case fileSchema(schema):
		field.Part, field.Type = partFile, optional+"File"
		return nil
	case singleType(schema) == "array" && schema.Items != nil && schema.Items.IsA() && fileSchema(schema.Items.A.Schema()):
		field.Part, field.Type = partFiles, "[]File"
		return nil
	}
	typeName, err := e.describedType(proxy, hint, "The "+field.Name+" part of "+method+".")
	if err != nil {
		return err
	}
	field.Part = partJSON
	if parameterSchemaSupported(proxy) {
		encoder, array, err := e.parameterEncoder(proxy)
		if err != nil {
			return err
		}
		field.Part, field.Encoder = partText, encoder
		if array {
			field.Part = partTexts
		}
	}
	if field.Part != partTexts && !strings.HasPrefix(typeName, "[]") {
		typeName = optional + typeName
	}
	field.Type = typeName
	return nil
}

// fileSchema reports whether a multipart property is a file: a binary string,
// or a schema that names the media type of its content.
func fileSchema(schema *highbase.Schema) bool {
	return schema != nil && ((singleType(schema) == "string" && schema.Format == "binary") || schema.ContentMediaType != "")
}

// successResponse is one declared 2xx response of an operation.
type successResponse struct {
	status string
	kind   string
	media  []string
	typ    string
}

// successKind classifies a success response by its content. JSON media is
// decoded; text/event-stream is read as events; any other media is returned as
// bytes. A response without content suits every kind and returns "".
func successKind(content *orderedmap.Map[string, *highv3.MediaType]) (string, []string) {
	if content == nil || content.Len() == 0 {
		return "", nil
	}
	if mediaType, _, _ := jsonMedia(content); mediaType != "" {
		return responseJSON, nil
	}
	kind := responseBinary
	media := make([]string, 0, content.Len())
	for mediaType := range content.KeysFromOldest() {
		media = append(media, mediaType)
		if strings.EqualFold(mediaType, eventStreamMedia) {
			kind = responseStream
		}
	}
	return kind, media
}

// prepareResponses types an operation's responses and sets how its method reads
// success statuses. An operation with JSON and event-stream success responses
// gets a second method that asks for the stream, which is returned.
func (e *emitter) prepareResponses(operation *sdk.Operation, base, method string, view *operationView) (*operationView, error) {
	var successes []successResponse
	var errorCases []errorResponseView
	kinds := make(map[string]bool)
	// Success bodies are compared by hash only when there are two or more.
	var typesByHash map[uint64]string
	successCount := 0
	for _, response := range operation.Responses {
		if response != nil && statusIsSuccess(normalizeStatus(response.Status)) {
			successCount++
		}
	}
	if successCount > 1 {
		typesByHash = make(map[uint64]string)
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
		success.kind, success.media = successKind(response.Content)
		if success.kind != "" {
			kinds[success.kind] = true
		}
		success.typ, err = e.responseType(schema, base+"Response", "The "+status+" response body of "+method+".", typesByHash)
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
		if err := e.prepareSuccess(method, successes, base); err != nil {
			return nil, fmt.Errorf("gosdk: operation %q %w", operation.ID, err)
		}
	}
	return stream, nil
}

// responseType types a response body. Success bodies with the same schema
// share one type.
func (e *emitter) responseType(schema *highbase.SchemaProxy, hint, role string, typesByHash map[uint64]string) (string, error) {
	if schema == nil {
		return "", nil
	}
	var hash uint64
	if typesByHash != nil && !schema.IsReference() {
		if built := schema.Schema(); built != nil && built.GoLow() != nil {
			hash = built.GoLow().Hash()
			if typeName, ok := typesByHash[hash]; ok {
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
	if hash != 0 {
		typesByHash[hash] = typeName
	}
	return typeName, nil
}

// prepareSuccess sets how a method of view.Kind reads its success statuses:
// those of its kind and those without content.
func (e *emitter) prepareSuccess(view *operationView, successes []successResponse, base string) error {
	var decoded []successResponse
	var media []string
	for _, success := range successes {
		if success.kind != "" && success.kind != view.Kind {
			continue
		}
		view.SuccessStatuses = append(view.SuccessStatuses, success.status)
		media = appendUnique(media, success.media...)
		if success.typ != "" && view.Kind == responseJSON {
			decoded = append(decoded, success)
		}
	}
	var err error
	if view.SuccessCondition, err = statusCondition(view.SuccessStatuses); err != nil {
		return fmt.Errorf("success responses: %w", err)
	}
	switch view.Kind {
	case responseBinary:
		view.ResponseType, view.Accept = "io.ReadCloser", strings.Join(media, ", ")
		return nil
	case responseStream:
		view.ResponseType, view.Accept = "*EventStream", eventStreamMedia
		return nil
	}
	view.ResponseType = "struct{}"
	if len(decoded) == 0 {
		return nil
	}
	statuses := make([]string, 0, len(decoded))
	distinct := false
	for _, success := range decoded {
		statuses = append(statuses, success.status)
		distinct = distinct || success.typ != decoded[0].typ
	}
	if !distinct {
		view.ResponseType = decoded[0].typ
		// The success statuses are checked above.
		view.DecodeCondition, _ = decodeStatusCondition(statuses, view.SuccessStatuses)
		view.DecodeAll = view.DecodeCondition == view.SuccessCondition
		return nil
	}
	view.ResponseType = e.claim(base + "Result")
	for _, success := range successOrder(decoded) {
		// prepareSuccess has already checked every status.
		condition, _ := statusCondition([]string{success.status})
		view.SuccessCases = append(view.SuccessCases, successCaseView{
			Status: success.status, Case: condition, Field: statusTypeName(success.status), Type: success.typ,
		})
	}
	return nil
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
