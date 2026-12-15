// Copyright 2022-2026 Princess Beef Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package arazzo

import (
	"context"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/arazzo/expression"
	high "github.com/pb33f/libopenapi/datamodel/high/arazzo"
	"github.com/pb33f/libopenapi/orderedmap"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

func ordersExecutor() *captureExecutor {
	return &captureExecutor{response: &ExecutionResponse{StatusCode: 200, Body: map[string]any{
		"note": nil,
		"orders": []any{
			map[string]any{"id": "a1", "total": 10, "status": "open"},
			map[string]any{"id": "b2", "total": 25, "status": "closed"},
		},
	}}}
}

func plainValue(value any) any {
	node, ok := value.(*yaml.Node)
	if !ok || node.Kind != yaml.SequenceNode {
		return value
	}
	values := make([]any, 0, len(node.Content))
	for _, item := range node.Content {
		values = append(values, expression.NodeValue(item))
	}
	return values
}

func plainOutputs(outputs map[string]any) map[string]any {
	plain := make(map[string]any, len(outputs))
	for name, value := range outputs {
		plain[name] = plainValue(value)
	}
	return plain
}

func selectValue(t *testing.T, selector, selectorType string) (any, error) {
	t.Helper()
	outputs := orderedmap.New[string, *high.OutputValue]()
	outputs.Set("value", high.NewSelectorOutputValue(&high.Selector{
		Context:  "$response.body",
		Selector: selector,
		Type:     selectorType,
	}))
	document := &high.Arazzo{
		Arazzo: "1.1.0",
		Workflows: []*high.Workflow{{
			WorkflowId: "orders",
			Steps:      []*high.Step{{StepId: "list", OperationId: "listOrders", Outputs: outputs}},
		}},
	}
	result, err := NewEngine(document, ordersExecutor(), nil).RunWorkflow(context.Background(), "orders", nil)
	require.NoError(t, err)
	if result.Error != nil {
		return nil, result.Error
	}
	return plainValue(result.Steps[0].Outputs["value"]), nil
}

func ordersWorkflow() *high.Workflow {
	stepOutputs := orderedmap.New[string, *high.OutputValue]()
	stepOutputs.Set("body", high.NewExpressionOutputValue("$response.body"))
	outputs := orderedmap.New[string, *high.OutputValue]()
	outputs.Set("totals", high.NewSelectorOutputValue(&high.Selector{
		Context:  "$steps.list.outputs.body",
		Selector: "$.orders[*].total",
		Type:     "jsonpath",
	}))
	outputs.Set("firstStatus", high.NewSelectorOutputValue(&high.Selector{
		Context:  "$steps.list.outputs.body",
		Selector: "/orders/0/status",
		Type:     "jsonpointer",
	}))
	return &high.Workflow{
		WorkflowId: "orders",
		Steps:      []*high.Step{{StepId: "list", OperationId: "listOrders", Outputs: stepOutputs}},
		Outputs:    outputs,
	}
}

func TestSelectorOutput_Values(t *testing.T) {
	tests := []struct {
		selector     string
		selectorType string
		want         any
	}{
		{"$.orders[0].id", "jsonpath", "a1"},
		{"$.orders[*].id", "jsonpath", []any{"a1", "b2"}},
		{"$.orders[?@.status == 'open'].id", "jsonpath", []any{"a1"}},
		{"$.orders[?@.total > 100]", "jsonpath", []any{}},
		{"/orders/1/id", "jsonpointer", "b2"},
		{"$.note", "jsonpath", nil},
		{"/note", "jsonpointer", nil},
	}
	for _, test := range tests {
		t.Run(test.selector, func(t *testing.T) {
			value, err := selectValue(t, test.selector, test.selectorType)
			require.NoError(t, err)
			assert.Equal(t, test.want, value)
		})
	}
}

func TestEvaluateSelector_PointerOnTypedInputs(t *testing.T) {
	engine := NewEngine(&high.Arazzo{Arazzo: "1.1.0"}, nil, nil)
	exprCtx := &expression.Context{Inputs: map[string]any{
		"slice": []string{"alpha", "beta"},
		"map":   map[string]string{"name": "alpha"},
	}}
	tests := []struct {
		context  string
		selector string
		want     any
	}{
		{"$inputs.slice", "/1", "beta"},
		{"$inputs.map", "/name", "alpha"},
	}
	for _, test := range tests {
		t.Run(test.context, func(t *testing.T) {
			selector := &high.Selector{Context: test.context, Selector: test.selector, Type: "jsonpointer"}

			value, err := engine.evaluateSelector(selector, exprCtx)
			require.NoError(t, err)
			assert.Equal(t, test.want, value)
		})
	}
}

func TestSelectorOutput_Errors(t *testing.T) {
	tests := []struct {
		selector     string
		selectorType string
		wantErr      string
	}{
		{"$.note.id", "jsonpath", `jsonpath "$.note.id" matched nothing`},
		{"/note/id", "jsonpointer", `cannot traverse into scalar`},
	}
	for _, test := range tests {
		t.Run(test.selector, func(t *testing.T) {
			_, err := selectValue(t, test.selector, test.selectorType)
			assert.ErrorContains(t, err, test.wantErr)
		})
	}
}

func TestEvaluateSelector_Errors(t *testing.T) {
	engine := NewEngine(&high.Arazzo{Arazzo: "1.1.0"}, nil, nil)
	exprCtx := &expression.Context{Inputs: map[string]any{
		"nilNode":     (*yaml.Node)(nil),
		"unencodable": make(chan int),
		"catalog":     "x",
	}}
	tests := []struct {
		context  string
		selector string
		kind     string
		wantErr  string
	}{
		{"$inputs.nilNode", "/name", "jsonpointer", "has no value"},
		{"$inputs.nilNode", "$.name", "jsonpath", "has no value"},
		{"$response.body", "$.id", "jsonpath", "failed to evaluate selector context"},
		{"$inputs.unencodable", "$.id", "jsonpath", "failed to prepare selector context"},
		{"$inputs.catalog", "$[", "jsonpath", `invalid jsonpath "$["`},
	}
	for _, test := range tests {
		t.Run(test.context+" "+test.selector, func(t *testing.T) {
			selector := &high.Selector{Context: test.context, Selector: test.selector, Type: test.kind}

			_, err := engine.evaluateSelector(selector, exprCtx)
			assert.ErrorContains(t, err, test.wantErr)
		})
	}
}
func TestSelectorOutput_WorkflowOutputs(t *testing.T) {
	document := &high.Arazzo{Arazzo: "1.1.0", Workflows: []*high.Workflow{ordersWorkflow()}}

	result, err := NewEngine(document, ordersExecutor(), nil).RunWorkflow(context.Background(), "orders", nil)
	require.NoError(t, err)
	require.NoError(t, result.Error)
	assert.Equal(t, map[string]any{
		"totals":      []any{int64(10), int64(25)},
		"firstStatus": "open",
	}, plainOutputs(result.Outputs))
}

func TestSelectorOutput_AWorkflowWithSelectorOutputsCanBeCalled(t *testing.T) {
	document := &high.Arazzo{
		Arazzo: "1.1.0",
		Workflows: []*high.Workflow{
			ordersWorkflow(),
			{WorkflowId: "caller", Steps: []*high.Step{{StepId: "call", WorkflowId: "orders"}}},
		},
	}

	result, err := NewEngine(document, ordersExecutor(), nil).RunWorkflow(context.Background(), "caller", nil)
	require.NoError(t, err)
	assert.NoError(t, result.Error)
}

func TestSelectorSupported(t *testing.T) {
	tests := []struct {
		kind    string
		version string
		want    bool
	}{
		{"jsonpath", "", true},
		{"jsonpath", "rfc9535", true},
		{"jsonpath", "draft-goessner-dispatch-jsonpath-00", false},
		{"jsonpointer", "", true},
		{"jsonpointer", "rfc6901", true},
		{"jsonpointer", "draft", false},
		{"xpath", "", false},
	}
	for _, test := range tests {
		t.Run(test.kind+" "+test.version, func(t *testing.T) {
			selector := &high.Selector{ExpressionType: &high.ExpressionType{Type: test.kind, Version: test.version}}
			assert.Equal(t, test.want, selectorSupported(selector))
		})
	}
}
