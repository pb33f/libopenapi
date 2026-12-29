// Copyright 2022-2026 Princess Beef Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package arazzo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pb33f/libopenapi/arazzo/expression"
	high "github.com/pb33f/libopenapi/datamodel/high/arazzo"
)

const maxWorkflowDepth = 32
const maxStepTransitions = 1024

// Executor defines the interface for executing API calls.
type Executor interface {
	Execute(ctx context.Context, req *ExecutionRequest) (*ExecutionResponse, error)
}

// ResolvedParameter is a step parameter after component and expression resolution.
type ResolvedParameter struct {
	Name  string // Parameter name.
	In    string // Parameter location, as declared in the workflow.
	Value any    // Evaluated value, preserving its type for serialization by the Executor.
}

// ExecutionRequest represents a request to execute an API operation.
type ExecutionRequest struct {
	Source        *ResolvedSource
	OperationID   string
	OperationPath string
	Method        string
	// Parameters is the legacy name-keyed view. For duplicate names, the last
	// parameter wins. Use ResolvedParameters when parameter locations are needed.
	Parameters  map[string]any
	RequestBody any
	ContentType string
	// ResolvedParameters preserves each parameter's name, location, and value,
	// including names shared by different locations. Workflow-level parameters
	// the step does not override come first, then the step's parameters in order.
	// It is nil when no parameters apply. Values are shared with Parameters.
	ResolvedParameters []ResolvedParameter
}

// ExecutionResponse represents the response from an API operation execution.
type ExecutionResponse struct {
	StatusCode int
	Headers    map[string][]string
	Body       any
	URL        string // Actual request URL (populated by Executor)
	Method     string // HTTP method used (populated by Executor)
}

// EngineConfig configures engine behavior.
type EngineConfig struct {
	RetainResponseBodies bool // If false, nil out response bodies after extracting outputs

	// SleepFunc, when non-nil, replaces the engine's default wait between
	// retry attempts (a failure action's retryAfter). The engine calls it
	// with the workflow context and the retryAfter duration; returning an
	// error aborts the workflow, exactly as a cancelled context does with
	// the default sleeper.
	//
	// Injecting it lets a host substitute its own timer: a durable workflow
	// runtime (Temporal, DBOS, Restate) passes its replay-safe durable
	// sleep — a real time.Timer inside a replayed workflow body would block
	// the scheduler or break determinism — and tests pass a recording fake
	// to avoid real waits. Nil uses the default context-aware timer.
	SleepFunc func(ctx context.Context, d time.Duration) error
}

// Engine orchestrates the execution of Arazzo workflows.
// An Engine is NOT safe for concurrent use from multiple goroutines.
type Engine struct {
	document      *high.Arazzo
	executor      Executor
	sources       map[string]*ResolvedSource
	defaultSource *ResolvedSource // cached for single-source fast path
	sourceOrder   []string        // deterministic source ordering from document
	workflows     map[string]*high.Workflow
	config        *EngineConfig
	// exprCache is keyed by expression text alone. That is safe only because
	// exprVersion is written once in NewEngine and never mutated, so one engine
	// always parses under a single grammar. Making the version mutable would
	// require adding it to the cache key.
	exprCache        map[string]expression.Expression
	exprVersion      expression.SpecVersion // grammar selected from the document's arazzo version
	criterionCaches  *criterionCaches
	cachedComponents *expression.ComponentsContext // immutable component maps, built once
	actionErrors     []error                       // criteria errors from the action selection in progress
}

// expressionVersionForDocument selects the runtime-expression grammar matching the
// document's declared Arazzo version. A 1.0 document may use the general
// "$components." name production, which the 1.1 grammar no longer permits; anything
// that is not 1.0.x (including an absent version) parses under 1.1.
func expressionVersionForDocument(doc *high.Arazzo) expression.SpecVersion {
	if doc != nil && strings.HasPrefix(doc.Arazzo, "1.0.") {
		return expression.Arazzo10
	}
	return expression.Arazzo11
}

// NewEngine creates a new Engine for executing Arazzo workflows.
func NewEngine(doc *high.Arazzo, executor Executor, sources []*ResolvedSource) *Engine {
	sourceMap := make(map[string]*ResolvedSource, len(sources))
	for _, s := range sources {
		sourceMap[s.Name] = s
	}

	// Cache a default source for the single-source fast path to avoid map iteration per step.
	var defaultSource *ResolvedSource
	if len(sourceMap) == 1 {
		for _, s := range sourceMap {
			defaultSource = s
		}
	}

	// Build deterministic source ordering from the document's ordered SourceDescriptions list.
	var sourceOrder []string
	if doc != nil {
		sourceOrder = make([]string, 0, len(doc.SourceDescriptions))
		for _, sd := range doc.SourceDescriptions {
			if sd != nil {
				sourceOrder = append(sourceOrder, sd.Name)
			}
		}
	}

	var workflowMap map[string]*high.Workflow
	if doc != nil {
		workflowMap = make(map[string]*high.Workflow, len(doc.Workflows))
		for _, wf := range doc.Workflows {
			if wf == nil {
				continue
			}
			workflowMap[wf.WorkflowId] = wf
		}
	} else {
		workflowMap = make(map[string]*high.Workflow)
	}
	e := &Engine{
		document:        doc,
		executor:        executor,
		sources:         sourceMap,
		defaultSource:   defaultSource,
		sourceOrder:     sourceOrder,
		workflows:       workflowMap,
		config:          &EngineConfig{},
		exprCache:       make(map[string]expression.Expression),
		exprVersion:     expressionVersionForDocument(doc),
		criterionCaches: newCriterionCaches(),
	}
	e.criterionCaches.parseExpr = e.parseExpression
	e.cachedComponents = e.buildCachedComponents()
	return e
}

// NewEngineWithConfig creates a new Engine with custom configuration.
func NewEngineWithConfig(doc *high.Arazzo, executor Executor, sources []*ResolvedSource, config *EngineConfig) *Engine {
	e := NewEngine(doc, executor, sources)
	if config != nil {
		e.config = config
	}
	return e
}

// ClearCaches resets all per-engine caches (expressions, regex, JSONPath).
func (e *Engine) ClearCaches() {
	e.exprCache = make(map[string]expression.Expression)
	e.criterionCaches = newCriterionCaches()
	e.criterionCaches.parseExpr = e.parseExpression
}

// RunWorkflow executes a single workflow by its ID.
func (e *Engine) RunWorkflow(ctx context.Context, workflowId string, inputs map[string]any) (*WorkflowResult, error) {
	if err := e.preflightExecution(workflowId); err != nil {
		return nil, err
	}
	state := &executionState{
		workflowResults:  make(map[string]*WorkflowResult),
		workflowContexts: make(map[string]*expression.WorkflowContext),
		activeWorkflows:  make(map[string]struct{}),
		depth:            0,
	}

	return e.runWorkflow(ctx, workflowId, inputs, state)
}

// RunAll executes all workflows in dependency order.
func (e *Engine) RunAll(ctx context.Context, inputs map[string]map[string]any) (*RunResult, error) {
	if err := e.preflightExecution(); err != nil {
		return nil, err
	}
	start := time.Now()
	result := &RunResult{
		Success: true,
	}

	state := &executionState{
		workflowResults:  make(map[string]*WorkflowResult),
		workflowContexts: make(map[string]*expression.WorkflowContext),
		activeWorkflows:  make(map[string]struct{}),
		depth:            0,
	}

	// Topological sort on dependsOn
	order, err := e.topologicalSort()
	if err != nil {
		return nil, err
	}
	for _, wfId := range order {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		wf := e.workflows[wfId]
		if wf != nil {
			if depErr := dependencyExecutionError(wf, state.workflowResults); depErr != nil {
				result.Success = false
				wfResult := &WorkflowResult{
					WorkflowId: wfId,
					Success:    false,
					Error:      depErr,
				}
				state.workflowResults[wfId] = wfResult
				result.Workflows = append(result.Workflows, wfResult)
				continue
			}
		}

		wfInputs := inputs[wfId]
		wfResult, execErr := e.runWorkflow(ctx, wfId, wfInputs, state)
		if failedResult := workflowExecutionFailureResult(wfId, wfInputs, execErr); failedResult != nil {
			result.Success = false
			state.workflowResults[wfId] = failedResult
			result.Workflows = append(result.Workflows, failedResult)
			continue
		}
		result.Workflows = append(result.Workflows, wfResult)
		if !wfResult.Success {
			result.Success = false
		}
	}

	result.Duration = time.Since(start)
	return result, nil
}

// preflightExecution rejects modeled 1.1 features whose execution semantics are
// deferred before any workflow step can invoke the external executor. With no
// roots it checks every workflow; otherwise it follows workflow-targeting steps
// from the selected root.
func (e *Engine) preflightExecution(roots ...string) error {
	if e == nil {
		return nil
	}
	if len(roots) == 0 {
		roots = make([]string, 0, len(e.workflows))
		if e.document != nil {
			for _, workflow := range e.document.Workflows {
				if workflow != nil {
					roots = append(roots, workflow.WorkflowId)
				}
			}
		}
	}
	seen := make(map[string]struct{}, len(e.workflows))
	var visit func(string) error
	unsupported := func(workflowId, stepId, field string) error {
		return &UnsupportedExecutionFeatureError{
			WorkflowId: workflowId,
			StepId:     stepId,
			Field:      field,
		}
	}
	hasSelectorParameter := func(parameters []*high.Parameter) bool {
		for _, parameter := range parameters {
			if parameter != nil && parameter.IsSelector() {
				return true
			}
		}
		return false
	}
	// An action whose reusable reference cannot be resolved is skipped rather than
	// reported. Reference integrity belongs to validation, and a broken onFailure
	// reference is never resolved unless the step actually fails.
	collectSuccessTargets := func(workflowId, stepId string, actions []*high.SuccessAction, targets *[]string) error {
		for _, action := range actions {
			resolved, err := e.resolveSuccessAction(action)
			if err != nil || resolved == nil {
				continue
			}
			if len(resolved.Parameters) > 0 {
				return unsupported(workflowId, stepId, "successAction.parameters")
			}
			if resolved.Type == "goto" && resolved.WorkflowId != "" {
				*targets = append(*targets, resolved.WorkflowId)
			}
		}
		return nil
	}
	collectFailureTargets := func(workflowId, stepId string, actions []*high.FailureAction, targets *[]string) error {
		for _, action := range actions {
			resolved, err := e.resolveFailureAction(action)
			if err != nil || resolved == nil {
				continue
			}
			if len(resolved.Parameters) > 0 {
				return unsupported(workflowId, stepId, "failureAction.parameters")
			}
			if resolved.Type == "goto" && resolved.WorkflowId != "" {
				*targets = append(*targets, resolved.WorkflowId)
			}
		}
		return nil
	}
	visit = func(workflowId string) error {
		if _, ok := seen[workflowId]; ok {
			return nil
		}
		seen[workflowId] = struct{}{}
		workflow := e.workflows[workflowId]
		if workflow == nil {
			return nil
		}
		if workflow.Outputs != nil {
			for name, output := range workflow.Outputs.FromOldest() {
				if output != nil && output.IsSelector() {
					return &UnsupportedSelectorOutputError{
						WorkflowId: workflowId,
						OutputName: name,
					}
				}
			}
		}
		if hasSelectorParameter(workflow.Parameters) {
			return unsupported(workflowId, "", "parameters.value")
		}
		var targets []string
		if err := collectSuccessTargets(workflowId, "", workflow.SuccessActions, &targets); err != nil {
			return err
		}
		if err := collectFailureTargets(workflowId, "", workflow.FailureActions, &targets); err != nil {
			return err
		}
		for _, step := range workflow.Steps {
			if step == nil {
				continue
			}
			if step.Outputs != nil {
				for name, output := range step.Outputs.FromOldest() {
					if output != nil && output.IsSelector() {
						return &UnsupportedSelectorOutputError{
							WorkflowId: workflowId,
							StepId:     step.StepId,
							OutputName: name,
						}
					}
				}
			}
			switch {
			case step.ChannelPath != "":
				return unsupported(workflowId, step.StepId, "channelPath")
			case step.Action != "":
				return unsupported(workflowId, step.StepId, "action")
			case step.CorrelationId != "":
				return unsupported(workflowId, step.StepId, "correlationId")
			case step.Timeout != nil:
				return unsupported(workflowId, step.StepId, "timeout")
			case len(step.DependsOn) > 0:
				return unsupported(workflowId, step.StepId, "dependsOn")
			case hasSelectorParameter(step.Parameters):
				return unsupported(workflowId, step.StepId, "parameters.value")
			}
			if step.RequestBody != nil {
				if len(step.RequestBody.GetSelectors()) > 0 {
					return unsupported(workflowId, step.StepId, "requestBody.payload")
				}
				for _, replacement := range step.RequestBody.Replacements {
					if replacement == nil {
						continue
					}
					if replacement.TargetSelectorType != "" || replacement.TargetSelectorExpressionType != nil {
						return unsupported(workflowId, step.StepId, "requestBody.replacements.targetSelectorType")
					}
					if len(replacement.GetSelectors()) > 0 {
						return unsupported(workflowId, step.StepId, "requestBody.replacements.value")
					}
				}
			}
			if err := collectSuccessTargets(workflowId, step.StepId, step.OnSuccess, &targets); err != nil {
				return err
			}
			if err := collectFailureTargets(workflowId, step.StepId, step.OnFailure, &targets); err != nil {
				return err
			}
			if step.WorkflowId != "" {
				targets = append(targets, step.WorkflowId)
			}
		}
		for _, target := range targets {
			if err := visit(target); err != nil {
				return err
			}
		}
		return nil
	}
	for _, root := range roots {
		if err := visit(root); err != nil {
			return err
		}
	}
	return nil
}

type executionState struct {
	workflowResults  map[string]*WorkflowResult
	workflowContexts map[string]*expression.WorkflowContext
	activeWorkflows  map[string]struct{}
	depth            int
}

func (e *Engine) runWorkflow(ctx context.Context, workflowId string, inputs map[string]any, state *executionState) (*WorkflowResult, error) {
	if _, active := state.activeWorkflows[workflowId]; active {
		return nil, fmt.Errorf("%w: %s", ErrCircularDependency, workflowId)
	}

	if state.depth >= maxWorkflowDepth {
		return nil, fmt.Errorf("maximum workflow depth %d exceeded", maxWorkflowDepth)
	}

	wf := e.workflows[workflowId]
	if wf == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnresolvedWorkflowRef, workflowId)
	}

	state.activeWorkflows[workflowId] = struct{}{}
	state.depth++
	defer func() {
		delete(state.activeWorkflows, workflowId)
		state.depth--
	}()

	start := time.Now()
	result := &WorkflowResult{
		WorkflowId: workflowId,
		Success:    true,
		Inputs:     inputs,
		Outputs:    make(map[string]any),
	}

	exprCtx, _ := e.newExpressionContext(inputs, state)
	// Error is non-fatal: unresolvable component input expressions fall back to raw YAML nodes.

	stepIdx := 0
	stepTransitions := 0
	stepIndexByID := make(map[string]int, len(wf.Steps))
	retryCounts := make(map[string]int, len(wf.Steps))
	for i, step := range wf.Steps {
		stepIndexByID[step.StepId] = i
	}

	for stepIdx < len(wf.Steps) {
		if err := ctx.Err(); err != nil {
			result.Success = false
			result.Error = err
			break
		}

		stepTransitions++
		if stepTransitions > maxStepTransitions {
			result.Success = false
			result.Error = fmt.Errorf("%w: exceeded max step transitions for workflow %q", ErrCircularDependency, wf.WorkflowId)
			break
		}

		step := wf.Steps[stepIdx]
		stepResult := e.executeStep(ctx, step, wf, exprCtx, state)
		stepResult.Retries = retryCounts[step.StepId]
		result.Steps = append(result.Steps, stepResult)

		nextStepIdx := stepIdx + 1
		if stepResult.Success {
			retryCounts[step.StepId] = 0
			actionResult, actionErr := e.processSuccessActions(ctx, step, wf, exprCtx, state, stepIndexByID)
			if actionResult != nil {
				stepResult.ActionErrors = actionResult.actionErrors
			}
			if actionErr != nil {
				result.Success = false
				result.Error = actionErr
				break
			}
			if actionResult.endWorkflow {
				break
			}
			if actionResult.jumpToStepIdx >= 0 {
				nextStepIdx = actionResult.jumpToStepIdx
			}
			stepIdx = nextStepIdx
			continue
		}

		actionResult, actionErr := e.processFailureActions(ctx, step, wf, exprCtx, state, stepIndexByID, retryCounts[step.StepId])
		if actionResult != nil {
			stepResult.ActionErrors = actionResult.actionErrors
		}
		if actionErr != nil {
			result.Success = false
			result.Error = actionErr
			break
		}
		if actionResult.retryCurrent {
			retryCounts[step.StepId]++
			if err := e.sleep(ctx, actionResult.retryAfter); err != nil {
				result.Success = false
				result.Error = err
				break
			}
			continue
		}
		if actionResult.endWorkflow {
			result.Success = false
			result.Error = stepFailureOrDefault(step.StepId, stepResult.Error)
			break
		}
		if actionResult.jumpToStepIdx >= 0 {
			stepIdx = actionResult.jumpToStepIdx
			continue
		}

		result.Success = false
		result.Error = stepFailureOrDefault(step.StepId, stepResult.Error)
		break
	}
	if result.Success {
		if err := e.populateWorkflowOutputs(wf, result, exprCtx); err != nil {
			result.Success = false
			result.Error = err
		}
	}

	result.Duration = time.Since(start)
	state.workflowResults[workflowId] = result
	state.workflowContexts[workflowId] = &expression.WorkflowContext{
		Inputs:  result.Inputs,
		Outputs: result.Outputs,
	}
	return result, nil
}

func (e *Engine) topologicalSort() ([]string, error) {
	if e.document == nil || len(e.document.Workflows) == 0 {
		return nil, nil
	}

	adj := make(map[string][]string)
	inDegree := make(map[string]int)
	workflowIds := make(map[string]struct{}, len(e.document.Workflows))

	for _, wf := range e.document.Workflows {
		if wf == nil {
			continue
		}
		id := wf.WorkflowId
		workflowIds[id] = struct{}{}
		if _, ok := inDegree[id]; !ok {
			inDegree[id] = 0
		}
	}
	for _, wf := range e.document.Workflows {
		if wf == nil {
			continue
		}
		id := wf.WorkflowId
		for _, dep := range wf.DependsOn {
			if _, ok := workflowIds[dep]; !ok {
				continue
			}
			adj[dep] = append(adj[dep], id)
			inDegree[id]++
		}
	}

	var queue []string
	for _, wf := range e.document.Workflows {
		if wf == nil {
			continue
		}
		id := wf.WorkflowId
		if inDegree[id] == 0 {
			queue = append(queue, id)
		}
	}

	var order []string
	for head := 0; head < len(queue); head++ {
		id := queue[head]
		order = append(order, id)

		for _, dependent := range adj[id] {
			inDegree[dependent]--
			if inDegree[dependent] == 0 {
				queue = append(queue, dependent)
			}
		}
	}

	if len(order) != len(inDegree) {
		return nil, fmt.Errorf("%w in workflow dependencies", ErrCircularDependency)
	}

	return order, nil
}

func dependencyExecutionError(wf *high.Workflow, workflowResults map[string]*WorkflowResult) error {
	for _, depId := range wf.DependsOn {
		depResult, ok := workflowResults[depId]
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnresolvedWorkflowRef, depId)
		}
		if !depResult.Success {
			if depResult.Error != nil {
				return fmt.Errorf("dependency %q failed: %w", depId, depResult.Error)
			}
			return fmt.Errorf("dependency %q failed", depId)
		}
	}
	return nil
}

func workflowExecutionFailureResult(workflowID string, inputs map[string]any, execErr error) *WorkflowResult {
	if execErr == nil {
		return nil
	}
	return &WorkflowResult{
		WorkflowId: workflowID,
		Success:    false,
		Inputs:     inputs,
		Error:      execErr,
	}
}

func stepFailureOrDefault(stepID string, stepErr error) error {
	if stepErr != nil {
		return stepErr
	}
	return &StepFailureError{StepId: stepID, CriterionIndex: -1}
}

// sleep waits between retry attempts, through the configured SleepFunc when
// one is set (see EngineConfig.SleepFunc) and the default context-aware
// timer otherwise.
func (e *Engine) sleep(ctx context.Context, d time.Duration) error {
	if e.config != nil && e.config.SleepFunc != nil {
		return e.config.SleepFunc(ctx, d)
	}
	return sleepWithContext(ctx, d)
}

// parseExpression parses and caches an expression.
func (e *Engine) parseExpression(input string) (expression.Expression, error) {
	if cached, ok := e.exprCache[input]; ok {
		return cached, nil
	}
	expr, err := expression.ParseWithVersion(input, e.exprVersion)
	if err != nil {
		return expression.Expression{}, err
	}
	e.exprCache[input] = expr
	return expr, nil
}

// buildCachedComponents builds the immutable portion of the components context once.
// Parameters, SuccessActions, and FailureActions are read-only and shared across workflow runs.
// Inputs are resolved per-run because they may contain runtime expressions.
func (e *Engine) buildCachedComponents() *expression.ComponentsContext {
	if e.document == nil || e.document.Components == nil {
		return nil
	}
	components := &expression.ComponentsContext{}
	if e.document.Components.Parameters != nil {
		components.Parameters = make(map[string]any, e.document.Components.Parameters.Len())
		for name, parameter := range e.document.Components.Parameters.FromOldest() {
			components.Parameters[name] = parameter
		}
	}
	if e.document.Components.SuccessActions != nil {
		components.SuccessActions = make(map[string]any, e.document.Components.SuccessActions.Len())
		for name, action := range e.document.Components.SuccessActions.FromOldest() {
			components.SuccessActions[name] = action
		}
	}
	if e.document.Components.FailureActions != nil {
		components.FailureActions = make(map[string]any, e.document.Components.FailureActions.Len())
		for name, action := range e.document.Components.FailureActions.FromOldest() {
			components.FailureActions[name] = action
		}
	}
	return components
}

func (e *Engine) newExpressionContext(inputs map[string]any, state *executionState) (*expression.Context, error) {
	ctx := &expression.Context{
		Inputs:      inputs,
		Outputs:     make(map[string]any),
		Steps:       make(map[string]*expression.StepContext),
		Workflows:   copyWorkflowContexts(state.workflowContexts),
		SourceDescs: make(map[string]*expression.SourceDescContext),
	}
	if e.document != nil {
		ctx.Self = e.document.Self
		if e.document.Self != "" {
			if origin := e.document.GetDocumentOrigin(); origin != nil && origin.ResolvedIdentity != "" {
				ctx.Self = origin.ResolvedIdentity
			}
		}
	}
	for name, source := range e.sources {
		ctx.SourceDescs[name] = &expression.SourceDescContext{URL: source.URL, Type: source.Type}
	}
	if e.cachedComponents != nil {
		components := &expression.ComponentsContext{
			Parameters:     e.cachedComponents.Parameters,
			SuccessActions: e.cachedComponents.SuccessActions,
			FailureActions: e.cachedComponents.FailureActions,
		}
		var inputErrors []error
		if e.document.Components.Inputs != nil {
			components.Inputs = make(map[string]any, e.document.Components.Inputs.Len())
			for name, input := range e.document.Components.Inputs.FromOldest() {
				decoded, err := e.resolveYAMLNodeValue(input, ctx)
				if err != nil {
					inputErrors = append(inputErrors, fmt.Errorf("component input %q: %w", name, err))
					components.Inputs[name] = input
					continue
				}
				components.Inputs[name] = decoded
			}
		}
		ctx.Components = components
		if len(inputErrors) > 0 {
			return ctx, fmt.Errorf("failed to resolve component inputs: %w", errors.Join(inputErrors...))
		}
	}
	return ctx, nil
}

func copyWorkflowContexts(src map[string]*expression.WorkflowContext) map[string]*expression.WorkflowContext {
	if len(src) == 0 {
		return make(map[string]*expression.WorkflowContext)
	}
	dst := make(map[string]*expression.WorkflowContext, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
