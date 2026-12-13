// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package gosdk

import (
	"testing"

	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/pb33f/libopenapi/generator/sdk"
	"github.com/pb33f/libopenapi/orderedmap"
)

// TestResultOnlyClientCompiles covers a client whose only JSON decoding is a
// result type: decodeValue needs decodeJSON.
func TestResultOnlyClientCompiles(t *testing.T) {
	operation := operationWithSuccess("accept")
	operation.Responses = []*sdk.Response{
		{Status: "200", Content: jsonContent(schema("string", ""))},
		{Status: "202", Content: jsonContent(schema("integer", ""))},
	}
	result, err := GenerateContract(contractWith(operation), Options{PackageName: "result"})
	if err != nil {
		t.Fatal(err)
	}
	compileGeneratedFiles(t, result.Files)
}

// TestBinaryWorkflowClosesRejectedBodies covers a workflow over a binary
// download. It imports io for its signature, and closes the body of a status
// it rejects.
func TestBinaryWorkflowClosesRejectedBodies(t *testing.T) {
	operation := operationWithSuccess("download")
	operation.Responses = []*sdk.Response{
		{Status: "200", Content: media("application/pdf", schema("string", "binary"))},
		{Status: "206", Content: media("application/pdf", schema("string", "binary"))},
	}
	workflow := &sdk.Workflow{
		ID: "fetchWhole", Operation: operation, SuccessStatuses: []string{"200"},
		Inputs: workflowInputs(t, "type: object\nproperties: {note: {type: string}}"),
	}
	result, err := GenerateContract(contractWith(operation), Options{PackageName: "binaryflow", Workflows: []*sdk.Workflow{workflow}})
	if err != nil {
		t.Fatal(err)
	}
	compileGeneratedFiles(t, result.Files, sdk.File{Path: "workflow_test.go", Content: []byte(binaryWorkflowTest)})
}

const binaryWorkflowTest = `package binaryflow

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type closeRecorder struct {
	io.Reader
	closed bool
}

func (body *closeRecorder) Close() error {
	body.closed = true
	return nil
}

type partialDoer struct{ body *closeRecorder }

func (doer partialDoer) Do(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 206, Header: http.Header{}, Body: doer.body}, nil
}

func TestRejectedStatusClosesTheBody(t *testing.T) {
	body := &closeRecorder{Reader: strings.NewReader("part")}
	client, err := NewClient("https://files.example", WithHTTPClient(partialDoer{body}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.FetchWhole(context.Background(), &FetchWholeInput{}); err == nil || !body.closed {
		t.Fatalf("rejected 206: err %v, closed %v", err, body.closed)
	}
}
`

const successMediaSpec = `openapi: 3.1.0
info: {title: success media, version: 1.0.0}
paths:
  /runs:
    post:
      operationId: startRun
      responses:
        '200':
          description: run or stream
          content:
            application/json: {schema: {$ref: '#/components/schemas/Run'}}
            text/event-stream: {schema: {type: string}}
  /decisions:
    post:
      operationId: answer
      parameters:
        - {name: X-Status, in: header, required: true, schema: {type: string}}
      responses:
        '200':
          description: answered
          content:
            application/json: {schema: {$ref: '#/components/schemas/Run'}}
        '204': {description: nothing}
        2XX:
          description: other
          content:
            application/json: {schema: {$ref: '#/components/schemas/Count'}}
  /watch:
    get:
      operationId: watch
      responses:
        '200':
          description: stream
          content:
            text/event-stream: {schema: {type: string}}
        2XX:
          description: count
          content:
            application/json: {schema: {$ref: '#/components/schemas/Count'}}
components:
  schemas:
    Run: {type: object, properties: {id: {type: string}}}
    Count: {type: object, properties: {count: {type: integer}}}
`

// TestSuccessMediaAndRanges covers a status that offers JSON and an event
// stream, an empty exact status beside a typed range, and a range that must
// leave out the exact status another method reads.
func TestSuccessMediaAndRanges(t *testing.T) {
	result := generateSpec(t, successMediaSpec)
	compileGeneratedFiles(t, result.Files, sdk.File{Path: "media_test.go", Content: []byte(successMediaTest)})
}

const successMediaTest = `package wire

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing/iotest"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSuccessMedia(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /runs", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") == "text/event-stream" {
			_, _ = w.Write([]byte("data: started\n\n"))
			return
		}
		_, _ = w.Write([]byte(` + "`" + `{"id":"r1"}` + "`" + `))
	})
	mux.HandleFunc("POST /decisions", func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("X-Status") {
		case "204":
			w.WriteHeader(http.StatusNoContent)
		case "201":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(` + "`" + `{"count":2}` + "`" + `))
		default:
			_, _ = w.Write([]byte(` + "`" + `{"id":"r2"}` + "`" + `))
		}
	})
	mux.HandleFunc("GET /watch", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("data: tick\n\n"))
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client, err := NewClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	run, err := client.Default.StartRun(ctx)
	if err != nil || *run.Value.ID != "r1" {
		t.Fatalf("JSON 200 = %+v, %v", run, err)
	}
	stream, err := client.Default.StartRunStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !stream.Value.Next() || stream.Value.Event().Data != "started" {
		t.Fatalf("stream 200 did not read its event")
	}
	_ = stream.Value.Close()
	empty, err := client.Default.Answer(ctx, &AnswerParams{XStatus: "204"})
	if err != nil || empty.Value.OK != nil || empty.Value.Success != nil {
		t.Fatalf("204 = %+v, %v", empty, err)
	}
	counted, err := client.Default.Answer(ctx, &AnswerParams{XStatus: "201"})
	if err != nil || counted.Value.Success == nil || *counted.Value.Success.Count != 2 {
		t.Fatalf("201 = %+v, %v", counted, err)
	}
	_, err = client.Default.Watch(ctx)
	var apiError *APIError
	if !errors.As(err, &apiError) || apiError.StatusCode != 200 {
		t.Fatalf("the JSON method read the stream status: %v", err)
	}
}

func TestEventStreamLineEndings(t *testing.T) {
	for name, payload := range map[string]string{
		"CR":  "data: one\r\rdata: two\r\r",
		"CRLF": "data: one\r\n\r\ndata: two\r\n\r\n",
		"mixed and BOM": "\uFEFFdata: one\n\r\ndata: two\r\n",
	} {
		reader := iotest.OneByteReader(strings.NewReader(payload))
		stream := newEventStream(io.NopCloser(reader))
		var data []string
		for stream.Next() {
			data = append(data, stream.Event().Data)
		}
		want := "one,two"
		if name == "mixed and BOM" {
			want = "one"
		}
		if got := strings.Join(data, ","); got != want || stream.Err() != nil {
			t.Errorf("%s: events %q, err %v", name, got, stream.Err())
		}
	}
}
`

// TestSuccessTypesFollowTheCurrentModel covers a model changed after it was
// built. Two success bodies that started equal no longer share a type once one
// of them changes.
func TestSuccessTypesFollowTheCurrentModel(t *testing.T) {
	operation := operationWithSuccess("read")
	first := highbase.CreateSchemaProxy(&highbase.Schema{Type: []string{"object"}, Properties: schemaMap("value", schema("string", ""))})
	second := highbase.CreateSchemaProxy(&highbase.Schema{Type: []string{"object"}, Properties: schemaMap("value", schema("string", ""))})
	operation.Responses = []*sdk.Response{{Status: "200", Content: jsonContent(first)}, {Status: "202", Content: jsonContent(second)}}
	view, _, err := newTestEmitter(contractWith(operation), "client", nil).prepareOperation(operation, things, "Read")
	if err != nil || view.ResponseType != "ReadResponse" {
		t.Fatalf("equal bodies = %q, %v", view.ResponseType, err)
	}
	value, _ := second.Schema().Properties.Get("value")
	value.Schema().Type = []string{"integer"}
	view, _, err = newTestEmitter(contractWith(operation), "client", nil).prepareOperation(operation, things, "Read")
	if err != nil || len(view.SuccessCases) != 2 {
		t.Fatalf("changed bodies share a type: %+v, %v", view.SuccessCases, err)
	}
}

const multipartReviewSpec = `openapi: 3.1.0
info: {title: multipart, version: 1.0.0}
paths:
  /profiles:
    post:
      operationId: saveProfile
      requestBody:
        required: true
        content:
          multipart/form-data:
            schema:
              allOf: [{$ref: '#/components/schemas/Identified'}]
              type: object
              properties:
                note: {type: string}
                addresses: {type: array, items: {$ref: '#/components/schemas/Address'}}
                grid: {type: array, items: {type: array, items: {type: string}}}
                profile: {type: object, properties: {name: {type: string}}}
                avatar: {type: string, format: binary}
            encoding:
              profile: {contentType: application/vnd.profile+json}
              avatar: {contentType: 'image/png, image/jpeg'}
      responses:
        '204': {description: saved}
components:
  schemas:
    Identified:
      type: object
      required: [id]
      properties: {id: {type: string}}
    Address:
      type: object
      properties: {city: {type: string}}
`

// TestMultipartReviewCases covers inherited properties, arrays of objects and
// of arrays, declared part content types, part headers that a name cannot
// change, and an upload whose context is already done.
func TestMultipartReviewCases(t *testing.T) {
	result := generateSpec(t, multipartReviewSpec)
	compileGeneratedFiles(t, result.Files, sdk.File{Path: "multipart_test.go", Content: []byte(multipartReviewTest)})
}

const multipartReviewTest = `package wire

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type part struct {
	name, filename, contentType, body string
	header                            map[string][]string
}

type countingReader struct{ reads int }

func (reader *countingReader) Read([]byte) (int, error) {
	reader.reads++
	return 0, io.EOF
}

func TestMultipartParts(t *testing.T) {
	var parts []part
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reader, err := r.MultipartReader()
		if err != nil {
			t.Fatal(err)
		}
		for {
			next, err := reader.NextPart()
			if err != nil {
				break
			}
			body, _ := io.ReadAll(next)
			_, parameters, _ := mime.ParseMediaType(next.Header.Get("Content-Disposition"))
			parts = append(parts, part{name: parameters["name"], filename: parameters["filename"], contentType: next.Header.Get("Content-Type"), body: string(body), header: next.Header})
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	client, err := NewClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	city, other, name := "Leeds", "York", "Ada"
	_, err = client.Default.SaveProfile(context.Background(), &SaveProfileParams{Body: SaveProfileRequest{
		ID:        "p1",
		Addresses: []Address{{City: &city}, {City: &other}},
		Grid:      [][]string{{"a", "b"}, {"c"}},
		Profile:   &SaveProfileRequestProfile{Name: &name},
		Avatar:    &File{Name: "me.png\r\nX-Injected: yes", Content: strings.NewReader("png")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, received := range parts {
		names = append(names, received.name)
		if len(received.header["X-Injected"]) > 0 {
			t.Fatalf("a file name added a part header: %+v", received.header)
		}
	}
	if got := strings.Join(names, ","); got != "id,addresses,addresses,grid,grid,profile,avatar" {
		t.Fatalf("parts = %s", got)
	}
	if parts[0].body != "p1" || parts[1].body != ` + "`" + `{"city":"Leeds"}` + "`" + ` || parts[4].body != ` + "`" + `["c"]` + "`" + ` {
		t.Fatalf("part bodies = %+v", parts)
	}
	if parts[5].contentType != "application/vnd.profile+json" || parts[6].contentType != "image/png" || parts[6].filename != "me.png\r\nX-Injected: yes" {
		t.Fatalf("declared content types or file name = %+v", parts[5:])
	}

	_, err = client.Default.SaveProfile(context.Background(), &SaveProfileParams{Body: SaveProfileRequest{
		ID: "p2", Avatar: &File{Name: "a.png", ContentType: "image/png\r\nX-Injected: yes"},
	}})
	if err == nil || !strings.Contains(err.Error(), "invalid header") {
		t.Fatalf("a content type with a line break was sent: %v", err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	content := &countingReader{}
	_, err = client.Default.SaveProfile(canceled, &SaveProfileParams{Body: SaveProfileRequest{ID: "p3", Avatar: &File{Name: "a.png", Content: content}}})
	if !errors.Is(err, context.Canceled) || content.reads != 0 {
		t.Fatalf("canceled upload: err %v, reads %d", err, content.reads)
	}
}
`

// TestResultCasesSkipOtherMethodsAndEmptyRanges covers a result type beside
// an event-stream status and an untyped status range: neither has a case.
func TestResultCasesSkipOtherMethodsAndEmptyRanges(t *testing.T) {
	operation := operationWithSuccess("answer")
	operation.Responses = []*sdk.Response{
		{Status: "200", Content: jsonContent(schema("string", ""))},
		{Status: "201", Content: jsonContent(schema("integer", ""))},
		{Status: "202", Content: media(eventStreamMedia, schema("string", ""))},
		{Status: "2XX"},
	}
	view, stream, err := newTestEmitter(contractWith(operation), "client", nil).prepareOperation(operation, things, "Answer")
	if err != nil || stream == nil || len(view.SuccessCases) != 2 || view.SuccessCases[1].Status != "201" {
		t.Fatalf("result cases = %+v, stream %v, %v", view.SuccessCases, stream != nil, err)
	}
}

// TestCollectMembersStopsAtCyclesAndUnresolvedMembers covers allOf members
// that cannot be built and an allOf that leads back to its own schema.
func TestCollectMembersStopsAtCyclesAndUnresolvedMembers(t *testing.T) {
	looped := &highbase.Schema{Type: []string{"object"}, Required: []string{"id"}, Properties: schemaMap("id", schema("string", ""))}
	looped.AllOf = []*highbase.SchemaProxy{nil, highbase.CreateSchemaProxy(nil), highbase.CreateSchemaProxy(looped)}
	properties := orderedmap.New[string, *highbase.SchemaProxy]()
	required := make(map[string]struct{})
	collectMembers(looped, properties, required, make(map[*highbase.Schema]struct{}))
	if _, ok := required["id"]; !ok || properties.Len() != 1 {
		t.Fatalf("members = %d properties, required %v", properties.Len(), required)
	}
}
