# SDK generation

`generator/sdk` prepares client contracts from OpenAPI and finite workflows from
Arazzo. Language emitters consume that prepared contract. Generated clients do
not import libopenapi or parse specifications at runtime.

The first emitter is `generator/sdk/gosdk`. It generates:

- reachable models through `generator/golang`;
- one shared HTTP client and security runtime;
- resource-oriented methods such as `client.Widgets.List`;
- typed success values, declared API errors, raw unknown errors, status and
  response headers;
- a narrow generated helper for supported finite Arazzo workflows.

## Generate a Go client

```go
contract, err := sdk.Prepare(openAPIDocument, sdk.PrepareOptions{
    Operations: []string{"listWidgets", "getWidget"},
    Names: map[string]sdk.OperationName{
        "listWidgets": {Resource: "Widgets", Method: "List"},
        "getWidget":  {Resource: "Widgets", Method: "Get"},
    },
})
if err != nil {
    return err
}

result, err := gosdk.GenerateContract(contract, gosdk.Options{
    PackageName: "exampleapi",
})
```

`result.Files` is deterministic and caller-owned. The caller decides where to
write it. `result.Diagnostics` contains notable model-generation decisions.
Unsupported selected wire behavior returns an error naming the operation and
feature; the emitter does not silently drop parameters, bodies, responses, or
security requirements.

## Generated names

Types generated for an operation take the public name chosen in
`PrepareOptions.Names`. Without a chosen method name they take the
operationId. For `people-enrichment` named `People.Match`:

- parameters: `PeopleMatchParams`;
- request body: `PeopleMatchRequest`;
- success body: `PeopleMatchResponse`; when the success statuses have
  different types, `PeopleMatchResult` has one field for each status (`OK`,
  `Created`, `Accepted`, `Success` for `2XX`), and the client sets the field
  for the status it receives;
- error bodies: the HTTP status text, such as `PeopleMatchBadRequest` and
  `PeopleMatchTooManyRequests`; ranges are `ClientError`, `ServerError`,
  `Redirect`, and `Informational`; the default response is `PeopleMatchError`.

Inline schemas inside an operation's bodies are named for their property when
no other type has that name (`Person`, `Organization`, `EmploymentHistoryItem`),
and are qualified by their parent otherwise. Inline schemas inside components
are always qualified by their parent (`AccountStatus`). Names never contain
underscores, and parameter fields that collide are told apart readably
(`_id` is `UnderscoreID`). Enums declare a constant for each value.

A property that only wraps a reference, such as `allOf: [$ref: Grant]` with a
description or `anyOf: [$ref: Grant, {type: null}]`, is the referenced type
(`Grant`, or `*Grant` when nullable). A local reference into a schema, such as
`#/components/schemas/Installation/properties/state`, is that schema at its
point of use. An object whose `oneOf` or `anyOf` members only require or
narrow its own properties is the declared struct; the members are validation
that the server enforces.

Nested type names do not change when the selected operations change. Every
component claims its nested names in document order, also components that
the SDK does not write. When two schemas want one name, the one in the
component declared first keeps it and the other takes a numeric suffix
(`JobOriginKind2`), with a `typeNameCollision` diagnostic.

Schema descriptions become Go doc comments: Markdown and inline HTML become
plain text and paragraphs wrap. Types that the SDK names get a comment saying
what they are, such as `PeopleMatchResponse is the 200 response body of
[PeopleResource.Match].` Each method comment names its request and lists the
typed values a declared error can carry.

Schemas that do not describe their JSON shape, such as `{}` or an object
without properties, are `json.RawMessage`: the bytes arrive as sent and the
caller decodes them into its own types. Pass
`modelgen.WithUntypedAsRawMessage(false)` in `Options.Models` to use `any` and
`map[string]any` instead. The other model defaults, the idiomatic name style
and enum constants, can be changed the same way.

## Generated runtime

The generated client accepts an absolute server URL, an injected `HTTPDoer`,
named credentials, default headers, a response-size bound, and a timeout for the
default `http.Client`. Configuration is copied during construction and resource
methods are safe to share between goroutines. Per-call request options operate
on a new request.

Security keeps OpenAPI semantics: requirement objects are alternatives (OR),
while every scheme inside one object is required (AND). Bearer, Basic, API-key,
OAuth/OpenID bearer-token, and mutual-TLS hooks are represented as named
credentials. The default redirect policy returns a cross-origin redirect
response without following it. This also prevents 307 and 308 redirects from
replaying request bodies to another origin. A caller-supplied HTTP client owns
its redirect and TLS policy.

The wire surface supports JSON request and response bodies, scalar and array
path/query/header parameters using their standard styles, explicit 2xx
statuses, declared errors, cancellation, and bounded response buffering. A
declared error with a JSON body is decoded into `APIError.Value`; a declared
error with any other body, such as `text/plain`, keeps it raw in
`APIError.Body`.

Bodies that are not JSON:

- A request body whose media is not JSON and whose schema is absent or a string
  is `Body io.Reader`. The client sends it as it is, with the first declared
  media type as `Content-Type`.
- A `multipart/form-data` request body is a generated struct
  (`PeopleMatchRequest`). A `format: binary` property is a `File` (`Name`,
  `ContentType`, `Content io.Reader`), an array of them is `[]File`, a scalar
  or an array of scalars is one text part for each value, and any other
  property is a JSON part. The client buffers the form, so the request has a
  length.
- A success response whose media is not JSON returns `Response[io.ReadCloser]`.
  The body is not buffered and has no size limit, and the caller must close
  it. `Accept` lists the declared media types.
- A `text/event-stream` success response returns `Response[*EventStream]`.
  Call `Next` until it returns false, read each `Event` (`ID`, `Event`, `Data`,
  `Retry`), then check `Err`, and close the stream. When an operation also has
  JSON success responses, its method stays JSON and a second method,
  `<Method>Stream`, sends `Accept: text/event-stream`. Each method returns an
  `APIError` for a success status of the other method.

Cookie parameters, object/deep-object parameters, `allowReserved`,
`application/x-www-form-urlencoded` bodies, and binary success responses beside
other success media produce generation errors.

Optional nullable fields of models that requests encode use a double-pointer
shape:

- `nil` outer pointer: omit the field;
- non-nil outer pointer containing `nil`: encode JSON `null`;
- two non-nil pointers: encode the value, including its zero value.

The generated runtime provides `Null[T]` and `NullableValue[T]` helpers.
Decoding cannot tell `null` from an absent field, so models that only
responses use keep a single pointer. The client declares only the unexported
encoding and decoding helpers that the generated operations call.

## Finite Arazzo workflows

`sdk.PrepareArazzo` currently accepts one operation step with direct
`$inputs.<name>` JSON payload bindings and simple status-code success criteria.
The Go emitter turns it into a typed client method using the same generated
resource operation. Unsupported workflow control flow is an error at generation
time.

The finite subset is deliberately explicit: one operation step, direct input
bindings for an object request body, and simple equality checks against HTTP
status codes. Runtime orchestration and long-running observation remain
consumer concerns rather than generated control flow.

## Ownership and next work

OpenAPI remains the HTTP and schema contract. Arazzo remains the finite workflow
contract. Stable runtime code is emitted once per SDK from standard-library
templates; templates receive prepared values and contain no schema traversal.

The next Go increments are URL-encoded forms, explicit pagination mappings, and
consumer observation adapters. TypeScript
models are available from `generator/typescript`; a TypeScript SDK should reuse
the prepared contract and behavior fixtures after the Go surface is proven.
External SDK repositories and publication remain consumer concerns.
