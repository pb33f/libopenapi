// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package gosdk

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/pb33f/libopenapi/generator/sdk"
)

// runGeneratedTests writes a generated SDK and a test file into a module and
// runs the test against the generated code.
func runGeneratedTests(t *testing.T, files []sdk.File, testSource string) {
	t.Helper()
	directory := t.TempDir()
	for _, file := range files {
		if err := os.WriteFile(filepath.Join(directory, file.Path), file.Content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(directory, "go.mod"), []byte("module generated.example/wire\n\ngo 1.25.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "wire_test.go"), []byte(testSource), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("go", "test", "./...")
	command.Dir = directory
	command.Env = append(os.Environ(), "GOWORK=off")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("generated SDK test failed: %v\n%s", err, output)
	}
}

const wireSpec = `openapi: 3.1.0
info: {title: wire, version: 1.0.0}
servers: [{url: 'https://wire.example'}]
paths:
  /files/{id}:
    parameters:
      - {name: id, in: path, required: true, schema: {type: string}}
    get:
      operationId: downloadFile
      responses:
        '200':
          description: file
          content:
            image/png: {schema: {type: string, format: binary}}
            image/jpeg: {schema: {type: string, format: binary}}
        '404':
          description: missing
          content:
            application/json: {schema: {$ref: '#/components/schemas/Problem'}}
    put:
      operationId: putFileContent
      requestBody:
        required: true
        content:
          application/octet-stream: {schema: {type: string, format: binary}}
      responses:
        '200':
          description: stored
          content:
            application/json: {schema: {$ref: '#/components/schemas/Stored'}}
  /uploads:
    post:
      operationId: uploadFiles
      requestBody:
        required: true
        content:
          multipart/form-data:
            schema:
              type: object
              required: [file, version]
              properties:
                file: {type: string, format: binary, description: The main file.}
                attachments: {type: array, items: {type: string, format: binary}}
                version: {type: integer, format: int64}
                part: {type: string, enum: [logo, mark]}
                tags: {type: array, items: {type: string}}
                meta: {type: object, properties: {source: {type: string}}}
                preview: {type: string, contentMediaType: image/png}
      responses:
        '201':
          description: created
          content:
            application/json: {schema: {$ref: '#/components/schemas/Stored'}}
  /profiles:
    post:
      operationId: authorProfile
      requestBody:
        content:
          multipart/form-data:
            schema: {$ref: '#/components/schemas/ProfileForm'}
      responses:
        '204': {description: done}
  /actions/{id}/accept:
    post:
      operationId: acceptAction
      parameters:
        - {name: id, in: path, required: true, schema: {type: string}}
      responses:
        '200':
          description: done
          content:
            application/json: {schema: {type: object}}
        '202':
          description: queued
          content:
            application/json: {schema: {type: object}}
  /decisions:
    post:
      operationId: answerDecision
      parameters:
        - {name: X-Status, in: header, required: true, schema: {type: string}}
      responses:
        '200':
          description: answered
          content:
            application/json:
              schema:
                type: object
                properties: {situation: {type: string}}
        '202':
          description: queued
          content:
            application/json: {schema: {$ref: '#/components/schemas/Insights'}}
        '204': {description: nothing}
  /runs:
    post:
      operationId: startRun
      requestBody:
        required: true
        content:
          application/json: {schema: {$ref: '#/components/schemas/RunStart'}}
      responses:
        '200':
          description: stream
          content:
            text/event-stream: {schema: {type: string}}
        '201':
          description: created
          content:
            application/json: {schema: {$ref: '#/components/schemas/Run'}}
        '409':
          description: conflict
          content:
            application/json: {schema: {$ref: '#/components/schemas/Problem'}}
  /runs/events:
    get:
      operationId: watchRuns
      responses:
        '200':
          description: stream
          content:
            text/event-stream: {schema: {type: string}}
components:
  schemas:
    Problem: {type: object, properties: {title: {type: string}}}
    Stored: {type: object, properties: {id: {type: string}}}
    ProfileForm:
      type: object
      required: [action]
      properties:
        action: {type: string, enum: [enrich, correct]}
        evidence: {type: string, format: binary}
    Insights: {type: object, properties: {count: {type: integer}}}
    RunStart: {type: object, properties: {name: {type: string}}}
    Run: {type: object, properties: {id: {type: string}}}
`

// TestGeneratedWireRuntime covers the wire shapes beyond JSON: binary
// downloads and uploads, multipart forms, success statuses with different
// types, and server-sent events, against a live test server.
func TestGeneratedWireRuntime(t *testing.T) {
	result := generateSpec(t, wireSpec)
	requireNoDiagnostics(t, result)
	runGeneratedTests(t, result.Files, wireRuntimeTest)
}

const wireRuntimeTest = `package wire

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func server(t *testing.T) *Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /files/{id}", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Accept"); got != "image/png, image/jpeg" {
			t.Errorf("download Accept = %q", got)
		}
		if r.PathValue("id") == "missing" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(` + "`" + `{"title":"gone"}` + "`" + `))
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("PNGDATA"))
	})
	mux.HandleFunc("PUT /files/{id}", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != "raw bytes" || r.Header.Get("Content-Type") != "application/octet-stream" {
			t.Errorf("upload = %q as %q", body, r.Header.Get("Content-Type"))
		}
		_, _ = w.Write([]byte(` + "`" + `{"id":"stored"}` + "`" + `))
	})
	mux.HandleFunc("POST /uploads", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		form := r.MultipartForm
		file := form.File["file"][0]
		content, _ := file.Open()
		data, _ := io.ReadAll(content)
		if file.Filename != "main \"one\".txt" || file.Header.Get("Content-Type") != "text/plain" || string(data) != "main" {
			t.Errorf("file part = %q %q %q", file.Filename, file.Header.Get("Content-Type"), data)
		}
		if len(form.File["attachments"]) != 2 || form.File["attachments"][1].Header.Get("Content-Type") != "application/octet-stream" {
			t.Errorf("attachments = %+v", form.File["attachments"])
		}
		if len(form.File["preview"]) != 0 {
			t.Errorf("optional file was sent")
		}
		if got := strings.Join(form.Value["version"], ","); got != "7" {
			t.Errorf("version = %q", got)
		}
		if got := strings.Join(form.Value["part"], ","); got != "logo" {
			t.Errorf("part = %q", got)
		}
		if got := strings.Join(form.Value["tags"], ","); got != "a,b" {
			t.Errorf("tags = %q", got)
		}
		if got := strings.Join(form.Value["meta"], ","); got != ` + "`" + `{"source":"test"}` + "`" + ` {
			t.Errorf("meta = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(` + "`" + `{"id":"upload"}` + "`" + `))
	})
	mux.HandleFunc("POST /profiles", func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > 0 {
			if err := r.ParseMultipartForm(1 << 20); err != nil || r.MultipartForm.Value["action"][0] != "enrich" {
				t.Errorf("profile form = %v %+v", err, r.MultipartForm)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /actions/{id}/accept", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(` + "`" + `{"queued":true}` + "`" + `))
	})
	mux.HandleFunc("POST /decisions", func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("X-Status") {
		case "200":
			_, _ = w.Write([]byte(` + "`" + `{"situation":"open"}` + "`" + `))
		case "202":
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(` + "`" + `{"count":3}` + "`" + `))
		case "bad":
			_, _ = w.Write([]byte("not json"))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("POST /runs", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") == "text/event-stream" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(": heartbeat\n\nevent: result\nid: 7\ndata: {\"id\":\"r1\"}\r\ndata: more\n\nretry: 1500\ndata: next\n\nretry: soon\nid: bad\x00id\ndata\n\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(` + "`" + `{"id":"r1"}` + "`" + `))
	})
	mux.HandleFunc("GET /runs/events", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("data: complete\n\ndata: cut off"))
	})
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)
	client, err := NewClient(httpServer.URL)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestBinaryDownloadAndUpload(t *testing.T) {
	client := server(t)
	ctx := context.Background()
	download, err := client.Default.DownloadFile(ctx, &DownloadFileParams{ID: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(download.Value)
	if err := download.Value.Close(); err != nil || string(data) != "PNGDATA" || download.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("download = %q %v", data, err)
	}
	_, err = client.Default.DownloadFile(ctx, &DownloadFileParams{ID: "missing"})
	var apiError *APIError
	if !errors.As(err, &apiError) || apiError.StatusCode != 404 || apiError.Value.(*Problem).Title == nil {
		t.Fatalf("missing download error = %v", err)
	}
	stored, err := client.Default.PutFileContent(ctx, &PutFileContentParams{ID: "abc", Body: strings.NewReader("raw bytes")})
	if err != nil || *stored.Value.ID != "stored" {
		t.Fatalf("upload = %+v %v", stored, err)
	}
}

func TestMultipartForms(t *testing.T) {
	client := server(t)
	ctx := context.Background()
	part := "logo"
	source := "test"
	response, err := client.Default.UploadFiles(ctx, &UploadFilesParams{Body: UploadFilesRequest{
		File:        File{Name: "main \"one\".txt", ContentType: "text/plain", Content: strings.NewReader("main")},
		Attachments: []File{{Name: "a.bin", Content: bytes.NewReader([]byte{1})}, {Name: "b.bin"}},
		Version:     7,
		Part:        &part,
		Tags:        []string{"a", "b"},
		Meta:        &UploadFilesRequestMeta{Source: &source},
	}})
	if err != nil || response.StatusCode != 201 || *response.Value.ID != "upload" {
		t.Fatalf("upload = %+v %v", response, err)
	}
	if _, err := client.Default.AuthorProfile(ctx, &AuthorProfileParams{}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Default.AuthorProfile(ctx, &AuthorProfileParams{Body: &AuthorProfileRequest{Action: "enrich"}}); err != nil {
		t.Fatal(err)
	}
	failing := errors.New("read failed")
	_, err = client.Default.UploadFiles(ctx, &UploadFilesParams{Body: UploadFilesRequest{File: File{Content: failingReader{failing}}}})
	if !errors.Is(err, failing) {
		t.Fatalf("file read error = %v", err)
	}
	_, err = client.Default.AuthorProfile(ctx, &AuthorProfileParams{Body: &AuthorProfileRequest{Evidence: &File{Content: failingReader{failing}}}})
	if !errors.Is(err, failing) {
		t.Fatalf("optional file read error = %v", err)
	}
}

type failingReader struct{ err error }

func (reader failingReader) Read([]byte) (int, error) { return 0, reader.err }

func TestSuccessStatusesWithDifferentTypes(t *testing.T) {
	client := server(t)
	ctx := context.Background()
	accepted, err := client.Default.AcceptAction(ctx, &AcceptActionParams{ID: "1"})
	if err != nil || string(accepted.Value) != ` + "`" + `{"queued":true}` + "`" + ` {
		t.Fatalf("accept = %+v %v", accepted, err)
	}
	answered, err := client.Default.AnswerDecision(ctx, &AnswerDecisionParams{XStatus: "200"})
	if err != nil || answered.Value.OK == nil || *answered.Value.OK.Situation != "open" || answered.Value.Accepted != nil {
		t.Fatalf("200 = %+v %v", answered, err)
	}
	queued, err := client.Default.AnswerDecision(ctx, &AnswerDecisionParams{XStatus: "202"})
	if err != nil || queued.Value.Accepted == nil || *queued.Value.Accepted.Count != 3 || queued.Value.OK != nil {
		t.Fatalf("202 = %+v %v", queued, err)
	}
	empty, err := client.Default.AnswerDecision(ctx, &AnswerDecisionParams{XStatus: "204"})
	if err != nil || empty.StatusCode != 204 || empty.Value.OK != nil || empty.Value.Accepted != nil {
		t.Fatalf("204 = %+v %v", empty, err)
	}
	_, err = client.Default.AnswerDecision(ctx, &AnswerDecisionParams{XStatus: "bad"})
	var decodeError *ResponseDecodeError
	if !errors.As(err, &decodeError) || decodeError.StatusCode != 200 {
		t.Fatalf("bad body = %v", err)
	}
}

func TestEventStreams(t *testing.T) {
	client := server(t)
	ctx := context.Background()
	created, err := client.Default.StartRun(ctx, &StartRunParams{Body: RunStart{}})
	if err != nil || created.StatusCode != 201 || *created.Value.ID != "r1" {
		t.Fatalf("start = %+v %v", created, err)
	}
	stream, err := client.Default.StartRunStream(ctx, &StartRunParams{Body: RunStart{}})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Value.Close()
	var events []Event
	for stream.Value.Next() {
		events = append(events, stream.Value.Event())
	}
	if stream.Value.Err() != nil || len(events) != 3 {
		t.Fatalf("events = %+v %v", events, stream.Value.Err())
	}
	if events[0] != (Event{ID: "7", Event: "result", Data: "{\"id\":\"r1\"}\nmore"}) ||
		events[1] != (Event{ID: "7", Data: "next", Retry: 1500}) || events[2] != (Event{ID: "7"}) {
		t.Fatalf("events = %+v", events)
	}
	watch, err := client.Default.WatchRuns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var data []string
	for watch.Value.Next() {
		data = append(data, watch.Value.Event().Data)
	}
	if strings.Join(data, ",") != "complete" || watch.Value.Next() {
		t.Fatalf("watched = %q", data)
	}
	if err := watch.Value.Close(); err != nil {
		t.Fatal(err)
	}
	broken := newEventStream(io.NopCloser(failingReader{errors.New("dropped")}))
	if broken.Next() || broken.Err() == nil || broken.Next() {
		t.Fatalf("a read error did not stop the stream")
	}
}
`
