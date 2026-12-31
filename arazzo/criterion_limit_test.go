// Copyright 2026 Princess Beef Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package arazzo

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	high "github.com/pb33f/libopenapi/datamodel/high/arazzo"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

type bodyExecutor struct{ body any }

func (e bodyExecutor) Execute(context.Context, *ExecutionRequest) (*ExecutionResponse, error) {
	return &ExecutionResponse{StatusCode: 200, Body: e.body}, nil
}

// A JSONPath condition comes from the document. One that would run for hours has to
// stop with the context that the workflow was started with.
func TestEngine_JSONPathCriteriaStopWithTheContext(t *testing.T) {
	var body any
	require.NoError(t, json.Unmarshal([]byte(strings.Repeat(`{"a":[1,`, 40)+"1"+strings.Repeat("]}", 40)), &body))
	jsonPath := func(condition string) []*high.Criterion {
		return []*high.Criterion{{Context: "$response.body", Condition: condition, Type: "jsonpath"}}
	}
	steps := map[string]func(condition string) *high.Step{
		"success criteria": func(condition string) *high.Step {
			return &high.Step{SuccessCriteria: jsonPath(condition)}
		},
		"success action": func(condition string) *high.Step {
			return &high.Step{OnSuccess: []*high.SuccessAction{{Name: "end", Type: "end", Criteria: jsonPath(condition)}}}
		},
		"failure action": func(condition string) *high.Step {
			return &high.Step{
				SuccessCriteria: []*high.Criterion{{Condition: "$statusCode == 500"}},
				OnFailure:       []*high.FailureAction{{Name: "end", Type: "end", Criteria: jsonPath(condition)}},
			}
		},
	}
	run := func(t *testing.T, ctx context.Context, step *high.Step) (*WorkflowResult, error) {
		step.StepId, step.OperationId = "s1", "op1"
		doc := &high.Arazzo{Workflows: []*high.Workflow{{WorkflowId: "wf1", Steps: []*high.Step{step}}}}
		return NewEngine(doc, bodyExecutor{body}, nil).RunWorkflow(ctx, "wf1", nil)
	}
	for name, step := range steps {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			started := time.Now()
			result, err := run(t, ctx, step("$"+strings.Repeat("..*", 12)+"[?@.z]"))
			if err == nil {
				require.NotNil(t, result)
				assert.False(t, result.Success)
				err = result.Error
			}
			assert.ErrorIs(t, err, context.DeadlineExceeded)
			assert.Less(t, time.Since(started), 5*time.Second)

			// The same step with a condition that is quick to check.
			ctx, cancel = context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			result, err = run(t, ctx, step("$..a[?@ == 1]"))
			require.NoError(t, err)
			assert.Equal(t, name != "failure action", result.Success)
			assert.NotErrorIs(t, result.Error, context.DeadlineExceeded)
		})
	}
}

type slowExecutor struct{}

func (slowExecutor) Execute(ctx context.Context, _ *ExecutionRequest) (*ExecutionResponse, error) {
	<-ctx.Done()
	return nil, errors.New("GET /slow: no answer")
}

// Looking for a failure action needs time as well. When there is none left, the
// workflow still says what went wrong with the step.
func TestEngine_DeadlineKeepsTheErrorOfTheStep(t *testing.T) {
	step := &high.Step{StepId: "s1", OperationId: "op1", OnFailure: []*high.FailureAction{{
		Name: "end", Type: "end", Criteria: []*high.Criterion{{Context: "$inputs.a", Condition: "$[?@.a]", Type: "jsonpath"}},
	}}}
	doc := &high.Arazzo{Workflows: []*high.Workflow{{WorkflowId: "wf1", Steps: []*high.Step{step}}}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	result, err := NewEngine(doc, slowExecutor{}, nil).RunWorkflow(ctx, "wf1", map[string]any{"a": []any{}})
	require.NoError(t, err)
	assert.False(t, result.Success)
	assert.ErrorContains(t, result.Error, "GET /slow: no answer")
	assert.ErrorIs(t, result.Error, context.DeadlineExceeded)
}
