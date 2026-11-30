// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package gosdk

type clientView struct {
	PackageName     string
	DefaultServer   string
	SecuritySchemes []securitySchemeView
	Resources       []resourceView
	Workflows       []workflowView
	HasQueryParams  bool
	// WorkflowsUseIO reports that a workflow returns a binary body.
	WorkflowsUseIO bool
	// Uses names the runtime helpers that generated code calls, so the client
	// declares only those.
	Uses map[string]bool
}

type securitySchemeView struct {
	Name          string
	Type          string
	In            string
	ParameterName string
	Scheme        string
}

type resourceView struct {
	Name       string
	TypeName   string
	Operations []operationView
}

type operationView struct {
	ID               string
	ResourceName     string
	ResourceType     string
	MethodName       string
	Comment          string
	Summary          string
	ParamsType       string
	HTTPMethod       string
	Path             string
	Parameters       []parameterView
	Fields           []fieldView
	HasParameters    bool
	HasQueryParams   bool
	HasPathParams    bool
	Body             *bodyView
	ResponseType     string
	SuccessStatuses  []string
	SuccessCondition string
	DecodeCondition  string
	DecodeAll        bool
	ErrorCases       []errorResponseView
	ErrorSwitch      string
	Security         [][]securityRequirementView
	// Kind is how the method reads a success response: responseJSON decodes
	// it, responseBinary returns the body, and responseStream returns an
	// EventStream over the body.
	Kind string
	// Accept is the Accept header the method sends, when it is not JSON.
	Accept string
	// SuccessCases decode each success status into its field of ResponseType
	// when the success statuses have different types.
	SuccessCases []successCaseView
	// Declares is false for the second method of an operation, which shares
	// the first method's parameter and body types.
	Declares bool
}

// successCaseView decodes one success status into its field of a result type.
type successCaseView struct {
	Status string
	Case   string
	Field  string
	Type   string
}

type securityRequirementView struct {
	Name   string
	Scopes []string
}

type workflowView struct {
	ID               string
	MethodName       string
	Comment          string
	InputType        string
	ResourceName     string
	OperationMethod  string
	OperationParams  string
	HasParameters    bool
	ParameterFields  []workflowAssignmentView
	BodyType         string
	BodyFields       []workflowAssignmentView
	ResponseType     string
	SuccessCondition string
	// Closes reports that the response value is a body the workflow must
	// close when it rejects the status.
	Closes bool
}

type workflowAssignmentView struct {
	Target        string
	Source        string
	Input         string
	ExpectedType  string
	ExpectedModel string
	ExpectedField string
}

type parameterView struct {
	Name        string
	FieldName   string
	Type        string
	In          string
	Required    bool
	Explode     bool
	Description string
	Encoder     string
	Array       bool
}

// fieldView is one field of an operation's parameters struct. Comment holds
// its rendered doc comment, and Spaced puts a blank line before it.
type fieldView struct {
	Name    string
	Type    string
	Doc     string
	Comment string
	Spaced  bool
}

type bodyView struct {
	Type        string
	FieldType   string
	Required    bool
	ContentType string
	Description string
	// Encoding is how the client sends the body: bodyJSON, bodyBinary or
	// bodyMultipart.
	Encoding string
	// Fields are the parts of a multipart body, in schema order.
	Fields  []multipartFieldView
	Comment string
}

// multipartFieldView is one property of a multipart/form-data body. Part is
// how it is written: partText and partTexts use Encoder, partFile and
// partFiles write File values, and partJSON and partJSONs write JSON.
type multipartFieldView struct {
	Name     string
	Field    string
	Type     string
	Required bool
	Part     string
	Encoder  string
	Comment  string
	// ContentType is the part's declared content type, from the media type's
	// encoding.
	ContentType string
}

// errorResponseView is one case of the switch that decodes typed error
// responses. Case is its condition; Default marks the default response.
type errorResponseView struct {
	Statuses []string
	Type     string
	Case     string
	Default  bool
}
