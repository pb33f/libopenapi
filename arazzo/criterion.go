// Copyright 2022-2026 Princess Beef Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package arazzo

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/pb33f/jsonpath/pkg/jsonpath"
	jsonpathconfig "github.com/pb33f/jsonpath/pkg/jsonpath/config"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/arazzo/expression"
	high "github.com/pb33f/libopenapi/datamodel/high/arazzo"
	"github.com/pb33f/libopenapi/internal/yamlvalue"
)

type cachedCriterionRegex struct {
	regex *regexp.Regexp
	err   error
}

type cachedCriterionJSONPath struct {
	path *jsonpath.JSONPath
	err  error
}

type criterionJSONPathDialect string

const (
	criterionJSONPathRFC9535 criterionJSONPathDialect = "rfc9535"
	criterionJSONPathLegacy  criterionJSONPathDialect = "draft-goessner-dispatch-jsonpath-00"
)

// criterionCaches holds per-Engine caches for compiled criterion patterns and
// simple conditions. Using plain maps instead of sync.Map because Engine is not
// safe for concurrent use.
type criterionCaches struct {
	regex     map[string]cachedCriterionRegex
	jsonPath  map[string]cachedCriterionJSONPath
	simple    map[string]cachedSimpleCondition
	parseExpr func(string) (expression.Expression, error)
}

func newCriterionCaches() *criterionCaches {
	return &criterionCaches{
		regex:    make(map[string]cachedCriterionRegex),
		jsonPath: make(map[string]cachedCriterionJSONPath),
		simple:   make(map[string]cachedSimpleCondition),
	}
}

// ClearCriterionCaches is a no-op retained for backward compatibility.
// Criterion caches are now scoped per-Engine instance and cleared via Engine.ClearCaches().
//
// Deprecated: Use Engine.ClearCaches() instead.
func ClearCriterionCaches() {}

// EvaluateCriterion evaluates a single criterion against an expression context.
// This standalone function does not use caching. For cached evaluation, use an Engine.
func EvaluateCriterion(criterion *high.Criterion, exprCtx *expression.Context) (bool, error) {
	return evaluateCriterionImpl(criterion, exprCtx, nil)
}

// evaluateCriterionImpl is the shared implementation that optionally uses caches.
func evaluateCriterionImpl(criterion *high.Criterion, exprCtx *expression.Context, caches *criterionCaches) (bool, error) {
	effectiveType := criterion.GetEffectiveType()

	switch effectiveType {
	case "simple":
		return evaluateSimpleCriterion(criterion, exprCtx, caches)
	case "regex":
		return evaluateRegexCriterion(criterion, exprCtx, caches)
	case "jsonpath":
		return evaluateJSONPathCriterion(criterion, exprCtx, caches)
	case "xpath":
		return false, fmt.Errorf("xpath criterion evaluation is not yet supported")
	default:
		return false, fmt.Errorf("unknown criterion type: %q", effectiveType)
	}
}

func evaluateSimpleCriterion(criterion *high.Criterion, exprCtx *expression.Context, caches *criterionCaches) (bool, error) {
	condition := criterion.Condition

	if criterion.Context != "" {
		val, err := evaluateExprString(criterion.Context, exprCtx, caches)
		if err != nil {
			return false, fmt.Errorf("failed to evaluate context expression: %w", err)
		}
		text := "null"
		if val != nil {
			text = sprintValue(val)
		}
		// A condition that equals the context value matches, ignoring case as
		// Arazzo requires for strings. Otherwise only a condition with runtime
		// expressions is evaluated; a bare value, including true or false, is not.
		if text == condition || strings.EqualFold(text, condition) {
			return true, nil
		}
		if !referencesRuntimeExpr(condition) {
			return false, nil
		}
	}

	return evaluateSimpleConditionString(condition, exprCtx, caches)
}

// referencesRuntimeExpr reports whether any operand of condition is a runtime
// expression. A "$" inside a string literal does not count. A runtime expression
// before a syntax error does, so evaluating the condition reports that error.
func referencesRuntimeExpr(condition string) bool {
	// Most conditions reaching here are bare values, which need no tokenizing.
	if strings.IndexByte(condition, '$') < 0 {
		return false
	}
	var buf [16]boolToken
	tokens, _ := tokenizeSimpleConditionInto(buf[:0], condition)
	for _, t := range tokens {
		if t.kind == tokOperand && strings.HasPrefix(t.raw, "$") {
			return true
		}
	}
	return false
}

func evaluateSimpleConditionString(condition string, exprCtx *expression.Context, caches *criterionCaches) (bool, error) {
	trimmed := strings.TrimSpace(condition)
	// Bare boolean literals skip compilation and the cache lookup. Only the
	// exact words are booleans, matching initOperandNode.
	switch trimmed {
	case "":
		return false, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	// The standalone EvaluateCriterion has no cache, so compiling would repeat on
	// every call. A lone operand or single comparison is by far the common shape;
	// evaluate it without building a token slice or heap nodes.
	if caches == nil {
		if ok, err, handled := evaluateSingleComparison(trimmed, exprCtx); handled {
			return ok, err
		}
	}
	// Compound simple conditions may combine literals, operators, and runtime
	// expressions with &&, ||, and parentheses (Arazzo 1.0.1 Criterion Object).
	return evaluateBooleanExpr(trimmed, exprCtx, caches)
}

// scanConditionOperand returns the end of the operand starting at input[start],
// using the same boundaries as tokenizeSimpleCondition at paren depth zero.
// It returns -1 if the operand is unterminated.
func scanConditionOperand(input string, start int) int {
	i := start
	switch input[i] {
	case '\'', '"':
		return quotedEnd(input, i)
	case '$':
		return runtimeOperandEnd(input, i, 0)
	}
	for i < len(input) && !isBoolOpStart(input[i:]) && input[i] != '(' && input[i] != ')' && !isASCIISpace(input[i]) {
		i++
	}
	return i
}

// evaluateSingleComparison handles a condition that is one operand or one
// `operand op operand` comparison, with the same semantics as the compiled
// path. handled is false for anything else (&&, ||, groups, syntax errors), and
// the caller then compiles the condition.
func evaluateSingleComparison(input string, exprCtx *expression.Context) (result bool, err error, handled bool) {
	skip := func(i int) int {
		for i < len(input) && isASCIISpace(input[i]) {
			i++
		}
		return i
	}
	i := skip(0)
	if i >= len(input) || isBoolOpStart(input[i:]) || input[i] == '(' || input[i] == ')' {
		return false, nil, false
	}
	end := scanConditionOperand(input, i)
	if end < 0 {
		return false, nil, false
	}
	left := input[i:end]

	i = skip(end)
	if i >= len(input) {
		// lone operand case
		operand, err := parseSingleOperand(left)
		if err != nil {
			return false, err, true
		}
		v, err := operand.value(exprCtx)
		if err != nil {
			return false, err, true
		}
		res, err := operandTruth(v, input)
		return res, err, true
	}

	var op string
	switch rest := input[i:]; {
	case strings.HasPrefix(rest, "=="):
		op = "=="
	case strings.HasPrefix(rest, "!="):
		op = "!="
	case strings.HasPrefix(rest, ">="):
		op = ">="
	case strings.HasPrefix(rest, "<="):
		op = "<="
	case rest[0] == '>':
		op = ">"
	case rest[0] == '<':
		op = "<"
	default:
		return false, nil, false // &&, ||, parentheses or stray text
	}
	i = skip(i + len(op))
	if i >= len(input) || isBoolOpStart(input[i:]) || input[i] == '(' || input[i] == ')' {
		return false, nil, false
	}
	end = scanConditionOperand(input, i)
	if end < 0 || skip(end) != len(input) {
		return false, nil, false
	}
	// Parse both sides before evaluating either, as the compiled path does, so a
	// malformed expression wins over a runtime error from the other side.
	lo, err := parseSingleOperand(left)
	if err != nil {
		return false, err, true
	}
	ro, err := parseSingleOperand(input[i:end])
	if err != nil {
		return false, err, true
	}

	lv, err := lo.value(exprCtx)
	if err != nil {
		return false, err, true
	}
	rv, err := ro.value(exprCtx)
	if err != nil {
		return false, err, true
	}
	res, err := compareSimpleValues(lv, rv, op)
	return res, err, true
}

// singleOperand is one side of an uncompiled comparison: a parsed runtime
// expression or a literal. It is much smaller to set up than a conditionNode.
type singleOperand struct {
	expr    expression.Expression
	literal any
	isExpr  bool
}

func parseSingleOperand(raw string) (o singleOperand, err error) {
	op := strings.TrimSpace(raw)
	if !strings.HasPrefix(op, "$") {
		o.literal = simpleLiteral(op)
		return o, nil
	}
	o.isExpr = true
	o.expr, err = expression.Parse(op)
	return o, err
}

func (o *singleOperand) value(exprCtx *expression.Context) (any, error) {
	if !o.isExpr {
		return o.literal, nil
	}
	return runtimeValue(o.expr, exprCtx)
}

// quotedEnd returns the index after the string literal opening at input[start],
// or -1 if it is unterminated. A doubled single quote does not close it.
func quotedEnd(input string, start int) int {
	q := input[start]
	for i := start + 1; i < len(input); i++ {
		if input[i] != q {
			continue
		}
		if q == '\'' && i+1 < len(input) && input[i+1] == q {
			i++
			continue
		}
		return i + 1
	}
	return -1
}

// simpleLiteral converts an already-trimmed literal operand of a simple
// condition: a quoted string, a boolean, null, a number, or otherwise bare text.
// Runtime expressions are handled by the caller, never here.
func simpleLiteral(op string) any {
	if len(op) >= 2 && ((op[0] == '"' && op[len(op)-1] == '"') || (op[0] == '\'' && op[len(op)-1] == '\'')) {
		inner := op[1 : len(op)-1]
		// Arazzo escapes a quote inside a single-quoted literal by doubling it.
		// Most literals hold no quote, which IndexByte rules out cheaply.
		if op[0] == '\'' && strings.IndexByte(inner, '\'') >= 0 {
			return strings.ReplaceAll(inner, "''", "'")
		}
		return inner
	}

	switch op {
	case "true":
		return true
	case "false":
		return false
	case "null":
		return nil
	}
	if i, err := strconv.ParseInt(op, 10, 64); err == nil {
		return i
	}
	if f, err := strconv.ParseFloat(op, 64); err == nil {
		return f
	}

	return op
}

func compareSimpleValues(left, right any, op string) (bool, error) {
	// A null or missing operand has no ordering, so only equality is meaningful.
	// Without this, nil falls through to the string comparison below as "<nil>",
	// which sorts after digits and makes `$response.body#/count > 0` pass on a 204.
	if left == nil || right == nil {
		bothNil := left == nil && right == nil
		switch op {
		case "==":
			return bothNil, nil
		case "!=":
			return !bothNil, nil
		case ">", "<", ">=", "<=":
			return false, nil
		default:
			return false, fmt.Errorf("unsupported operator %q", op)
		}
	}

	// Go's operators give NaN its IEEE meaning: unequal to everything, unordered.
	if ln, rn, ok := numericPair(left, right, op); ok {
		switch op {
		case "==":
			return ln == rn, nil
		case "!=":
			return ln != rn, nil
		case ">":
			return ln > rn, nil
		case "<":
			return ln < rn, nil
		case ">=":
			return ln >= rn, nil
		case "<=":
			return ln <= rn, nil
		}
	}

	// Arazzo requires string comparisons to be case insensitive.
	ls := sprintValue(left)
	rs := sprintValue(right)
	switch op {
	case "==":
		return strings.EqualFold(ls, rs), nil
	case "!=":
		return !strings.EqualFold(ls, rs), nil
	case ">":
		return strings.ToLower(ls) > strings.ToLower(rs), nil
	case "<":
		return strings.ToLower(ls) < strings.ToLower(rs), nil
	case ">=":
		return strings.ToLower(ls) >= strings.ToLower(rs), nil
	case "<=":
		return strings.ToLower(ls) <= strings.ToLower(rs), nil
	default:
		return false, fmt.Errorf("unsupported operator %q", op)
	}
}

// numericPair returns two operands as numbers to compare. A numeric
// string is coerced when the other side is a number, and for ordering operators
// also when both sides are strings. Two strings tested with == or != stay text,
// so identifiers such as "01" and "1" remain distinct.
func numericPair(left, right any, op string) (float64, float64, bool) {
	ordering := op != "==" && op != "!="
	// Two strings tested for equality are the common case; leave early.
	if !ordering {
		if _, ls := left.(string); ls {
			if _, rs := right.(string); rs {
				return 0, 0, false
			}
		}
	}
	ln, lok := numericValue(left)
	rn, rok := numericValue(right)
	if lok && rok {
		return ln, rn, true
	}
	if !ordering && !lok && !rok {
		return 0, 0, false
	}
	if !lok {
		if ln, lok = numericString(left); !lok {
			return 0, 0, false
		}
	}
	if !rok {
		if rn, rok = numericString(right); !rok {
			return 0, 0, false
		}
	}
	// Compare integers exactly: float64 rounds large identifiers together.
	li, lerr := strconv.ParseInt(sprintValue(left), 10, 64)
	ri, rerr := strconv.ParseInt(sprintValue(right), 10, 64)
	if lerr == nil && rerr == nil {
		return float64(cmp.Compare(li, ri)), 0, true
	}
	return ln, rn, true
}

// numericString parses a string holding a decimal number. The character check
// excludes the other forms ParseFloat accepts, such as "NaN", "Inf" and hex.
func numericString(v any) (float64, bool) {
	s, ok := v.(string)
	if !ok || s == "" || strings.Trim(s, "0123456789+-.eE") != "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

func numericValue(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	default:
		return 0, false
	}
}

func evaluateRegexCriterion(criterion *high.Criterion, exprCtx *expression.Context, caches *criterionCaches) (bool, error) {
	if criterion.Context == "" {
		return false, fmt.Errorf("regex criterion requires a context expression")
	}

	val, err := evaluateExprString(criterion.Context, exprCtx, caches)
	if err != nil {
		return false, fmt.Errorf("failed to evaluate context expression: %w", err)
	}

	re, err := compileCriterionRegex(criterion.Condition, caches)
	if err != nil {
		return false, fmt.Errorf("invalid regex pattern %q: %w", criterion.Condition, err)
	}

	valStr := sprintValue(val)
	return re.MatchString(valStr), nil
}

func evaluateJSONPathCriterion(criterion *high.Criterion, exprCtx *expression.Context, caches *criterionCaches) (bool, error) {
	if criterion.Context == "" {
		return false, fmt.Errorf("jsonpath criterion requires a context expression")
	}

	target, err := evaluateExprString(criterion.Context, exprCtx, caches)
	if err != nil {
		return false, fmt.Errorf("failed to evaluate context expression: %w", err)
	}

	dialect := criterionJSONPathRFC9535
	if criterion.ExpressionType != nil && criterion.ExpressionType.Version != "" {
		dialect = criterionJSONPathDialect(criterion.ExpressionType.Version)
	}
	path, err := compileCriterionJSONPath(criterion.Condition, dialect, caches)
	if err != nil {
		return false, fmt.Errorf("invalid jsonpath %q: %w", criterion.Condition, err)
	}
	node, err := toYAMLNode(target)
	if err != nil {
		return false, fmt.Errorf("failed to prepare context for jsonpath evaluation: %w", err)
	}
	if node == nil {
		return false, nil
	}

	matches := path.Query(node)
	return len(matches) > 0, nil
}

func compileCriterionRegex(raw string, caches *criterionCaches) (*regexp.Regexp, error) {
	if caches != nil {
		if cached, ok := caches.regex[raw]; ok {
			return cached.regex, cached.err
		}
	}
	re, err := regexp.Compile(raw)
	if caches != nil {
		caches.regex[raw] = cachedCriterionRegex{regex: re, err: err}
	}
	return re, err
}

func compileCriterionJSONPath(
	raw string,
	dialect criterionJSONPathDialect,
	caches *criterionCaches,
) (*jsonpath.JSONPath, error) {
	cacheKey := string(dialect) + "\x00" + raw
	if caches != nil {
		if cached, ok := caches.jsonPath[cacheKey]; ok {
			return cached.path, cached.err
		}
	}
	var path *jsonpath.JSONPath
	var err error
	switch dialect {
	case criterionJSONPathRFC9535:
		path, err = jsonpath.NewPath(
			raw,
			jsonpathconfig.WithStrictRFC9535(),
			jsonpathconfig.WithLazyContextTracking(),
		)
	case criterionJSONPathLegacy:
		err = fmt.Errorf("%w: %s", ErrUnsupportedExpressionDialect, dialect)
	default:
		err = fmt.Errorf("unknown JSONPath dialect %q", dialect)
	}
	if caches != nil {
		caches.jsonPath[cacheKey] = cachedCriterionJSONPath{path: path, err: err}
	}
	return path, err
}

// evaluateExprString evaluates a runtime expression string, using the cached parser when available.
func evaluateExprString(input string, ctx *expression.Context, caches *criterionCaches) (any, error) {
	// This runs for every criterion with a context, so it skips parseRuntimeExpr,
	// which would copy the parsed expression once more.
	if caches == nil || caches.parseExpr == nil {
		return expression.EvaluateString(input, ctx)
	}
	expr, err := caches.parseExpr(input)
	if err != nil {
		return nil, err
	}
	return expression.Evaluate(expr, ctx)
}

// parseRuntimeExpr parses a runtime expression, using the cached parser when available.
func parseRuntimeExpr(input string, caches *criterionCaches) (expression.Expression, error) {
	if caches != nil && caches.parseExpr != nil {
		return caches.parseExpr(input)
	}
	return expression.Parse(input)
}

// sprintValue converts a value to its string representation using type-specific fast paths
// to avoid the overhead of fmt.Sprintf for common types.
func sprintValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	default:
		return fmt.Sprintf("%v", v)
	}
}

type boolTokenKind int

const (
	tokEOF boolTokenKind = iota
	tokOperand
	tokAnd
	tokOr
	tokEq
	tokNeq
	tokGt
	tokLt
	tokGte
	tokLte
	tokLParen
	tokRParen
)

type boolToken struct {
	kind boolTokenKind
	raw  string
}

// compiledCondition is a simple condition parsed once into an evaluation tree.
// Literal operands are converted and runtime expressions parsed at compile time.
// The parsed expressions are evaluated against the current context on every call,
// so a cached tree holds no runtime values.
type compiledCondition struct {
	root  *conditionNode
	input string
}

type conditionNodeKind uint8

const (
	condOperand conditionNodeKind = iota
	condGroup
	condOr
	condAnd
	condCompare
)

type conditionNode struct {
	kind  conditionNodeKind
	op    string         // comparison operator, condCompare only
	left  *conditionNode // condOr, condAnd, condCompare; the inner node for condGroup
	right *conditionNode // condOr, condAnd, condCompare
	// Operand fields.
	raw     string // runtime expression text when isExpr is true
	isExpr  bool
	expr    expression.Expression // parsed raw, so syntax errors surface even in short-circuited branches
	literal any                   // pre-converted literal when isExpr is false
}

type cachedSimpleCondition struct {
	cond *compiledCondition
	err  error
}

func evaluateBooleanExpr(condition string, exprCtx *expression.Context, caches *criterionCaches) (bool, error) {
	cond, err := compileSimpleCondition(condition, caches)
	if err != nil {
		return false, err
	}
	return cond.truth(cond.root, exprCtx)
}

// compileSimpleCondition returns the compiled tree for condition, caching both
// successful compiles and syntax errors when caches is non-nil.
func compileSimpleCondition(condition string, caches *criterionCaches) (*compiledCondition, error) {
	if caches != nil {
		if cached, ok := caches.simple[condition]; ok {
			return cached.cond, cached.err
		}
	}
	cond, err := parseSimpleCondition(condition, caches)
	if caches != nil {
		caches.simple[condition] = cachedSimpleCondition{cond: cond, err: err}
	}
	return cond, err
}

// parseSimpleCondition compiles condition. Every runtime expression operand is
// parsed here, so a malformed expression is reported even when && or ||
// short-circuit past it at evaluation time. Failures that need the context,
// such as an unknown step, still surface only when the operand is evaluated.
func parseSimpleCondition(condition string, caches *criterionCaches) (*compiledCondition, error) {
	// Most conditions have a handful of tokens, so the scratch buffer keeps the
	// token slice off the heap. The parser never retains it past this call.
	var buf [16]boolToken
	tokens, err := tokenizeSimpleConditionInto(buf[:0], condition)
	if err != nil {
		return nil, err
	}
	// Every node comes from one token (operand, operator or open paren), so the
	// slab is never outgrown and the node pointers stay valid.
	p := conditionParser{tokens: tokens, input: condition, nodes: make([]conditionNode, 0, len(tokens))}
	root, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tokEOF {
		return nil, fmt.Errorf("unexpected token %q in simple condition %q", p.peek().raw, condition)
	}
	// Compile the runtime expressions only once the structure is known to be
	// valid, so structural errors keep taking precedence over expression errors.
	for i := range p.nodes {
		n := &p.nodes[i]
		if !n.isExpr {
			continue
		}
		expr, err := parseRuntimeExpr(n.raw, caches)
		if err != nil {
			return nil, err
		}
		n.expr = expr
	}
	return &compiledCondition{root: root, input: condition}, nil
}

// truth evaluates n in a boolean position.
func (c *compiledCondition) truth(n *conditionNode, exprCtx *expression.Context) (bool, error) {
	switch n.kind {
	case condOr, condAnd:
		left, err := c.truth(n.left, exprCtx)
		if err != nil {
			return false, err
		}
		// Short-circuit: a true left side decides ||, a false one decides &&,
		// and the right side is never evaluated, so its errors cannot surface.
		if n.kind == condOr && left {
			return true, nil
		}
		if n.kind == condAnd && !left {
			return false, nil
		}
		return c.truth(n.right, exprCtx)
	case condCompare:
		left, err := c.value(n.left, exprCtx)
		if err != nil {
			return false, err
		}
		right, err := c.value(n.right, exprCtx)
		if err != nil {
			return false, err
		}
		return compareSimpleValues(left, right, n.op)
	case condGroup:
		return c.truth(n.left, exprCtx)
	default:
		v, err := c.value(n, exprCtx)
		if err != nil {
			return false, err
		}
		return operandTruth(v, c.input)
	}
}

// operandTruth coerces a bare operand's value to a boolean.
func operandTruth(v any, input string) (bool, error) {
	// A missing runtime value (value maps it to nil) or an explicit null
	// used as a bare operand is falsy, so `$statusCode == 204 || $response.body#/flag`
	// still passes on an empty 204 response.
	if v == nil {
		return false, nil
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("simple condition %q did not evaluate to a boolean", input)
	}
	return b, nil
}

// value evaluates n in a comparison-operand position.
func (c *compiledCondition) value(n *conditionNode, exprCtx *expression.Context) (any, error) {
	// Parentheses only group, so a comparison sees the inner value, not its truth.
	for n.kind == condGroup {
		n = n.left
	}
	if n.kind != condOperand {
		return c.truth(n, exprCtx)
	}
	return operandValue(n, exprCtx)
}

// operandValue evaluates a compiled operand node.
func operandValue(n *conditionNode, exprCtx *expression.Context) (any, error) {
	if !n.isExpr {
		return n.literal, nil
	}
	return runtimeValue(n.expr, exprCtx)
}

// runtimeValue evaluates a runtime expression as a simple condition operand.
func runtimeValue(expr expression.Expression, exprCtx *expression.Context) (any, error) {
	v, err := expression.Evaluate(expr, exprCtx)
	if err != nil {
		// An unresolved pointer containing a space is more likely a mistyped
		// operator than an absent field: `#/v 'x' != 'y'` reads as the field
		// "v 'x'", and null would make that comparison pass.
		if exprCtx != nil && isOptionalRuntimeValue(expr.Type) && !containsASCIISpace(expr.Raw) {
			return nil, nil
		}
		return nil, err
	}
	// A pointer-less body resolves to its node, so a scalar one must become its value.
	if node, ok := v.(*yaml.Node); ok {
		return rootValue(node), nil
	}
	return v, nil
}

// rootValue converts a node, possibly wrapped in a document, as a pointer result would be.
func rootValue(node *yaml.Node) any {
	if node != nil && node.Kind == yaml.DocumentNode && len(node.Content) > 0 {
		node = node.Content[0]
	}
	return yamlvalue.FromNode(node)
}

// maxConditionNesting bounds parenthesis depth in a simple condition, and with it
// the recursion of the parser and evaluator.
const maxConditionNesting = 100

type conditionParser struct {
	nodes  []conditionNode // slab with capacity for every node the tokens can produce
	tokens []boolToken
	pos    int
	depth  int // parenthesised groups currently open
	input  string
}

func (p *conditionParser) peek() boolToken {
	if p.pos >= len(p.tokens) {
		return boolToken{kind: tokEOF}
	}
	return p.tokens[p.pos]
}

func (p *conditionParser) next() boolToken {
	tok := p.peek()
	if tok.kind != tokEOF {
		p.pos++
	}
	return tok
}

// newNode places n in the slab and returns a pointer to it.
func (p *conditionParser) newNode(n conditionNode) *conditionNode {
	p.nodes = append(p.nodes, n)
	return &p.nodes[len(p.nodes)-1]
}

func (p *conditionParser) parseOr() (*conditionNode, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOr {
		p.next()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = p.newNode(conditionNode{kind: condOr, left: left, right: right})
	}
	return left, nil
}

func (p *conditionParser) parseAnd() (*conditionNode, error) {
	left, err := p.parseComparison()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokAnd {
		p.next()
		right, err := p.parseComparison()
		if err != nil {
			return nil, err
		}
		left = p.newNode(conditionNode{kind: condAnd, left: left, right: right})
	}
	return left, nil
}

func (p *conditionParser) parseComparison() (*conditionNode, error) {
	left, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	if op, ok := comparisonOp(p.peek().kind); ok {
		p.next()
		right, err := p.parsePrimary()
		if err != nil {
			return nil, err
		}
		return p.newNode(conditionNode{kind: condCompare, op: op, left: left, right: right}), nil
	}
	return left, nil
}

func (p *conditionParser) parsePrimary() (*conditionNode, error) {
	tok := p.next()
	switch tok.kind {
	case tokLParen:
		if p.depth == maxConditionNesting {
			return nil, fmt.Errorf("simple condition nests parentheses deeper than %d", maxConditionNesting)
		}
		p.depth++
		inner, err := p.parseOr()
		p.depth--
		if err != nil {
			return nil, err
		}
		if p.next().kind != tokRParen {
			return nil, fmt.Errorf("missing closing parenthesis in simple condition %q", p.input)
		}
		// The group node is transparent in a comparison (see value) and coerced
		// to a boolean anywhere else (see truth).
		return p.newNode(conditionNode{kind: condGroup, left: inner}), nil
	case tokOperand:
		n := p.newNode(conditionNode{})
		initOperandNode(n, tok.raw)
		return n, nil
	default:
		return nil, fmt.Errorf("unexpected token %q in simple condition %q", tok.raw, p.input)
	}
}

func initOperandNode(n *conditionNode, raw string) {
	op := strings.TrimSpace(raw)
	if strings.HasPrefix(op, "$") {
		*n = conditionNode{kind: condOperand, raw: op, isExpr: true}
		return
	}
	// Literals never touch the expression context, so they convert once here.
	*n = conditionNode{kind: condOperand, literal: simpleLiteral(op)}
}

func comparisonOp(kind boolTokenKind) (string, bool) {
	switch kind {
	case tokEq:
		return "==", true
	case tokNeq:
		return "!=", true
	case tokGte:
		return ">=", true
	case tokLte:
		return "<=", true
	case tokGt:
		return ">", true
	case tokLt:
		return "<", true
	default:
		return "", false
	}
}

func tokenizeSimpleCondition(input string) ([]boolToken, error) {
	return tokenizeSimpleConditionInto(nil, input)
}

// tokenizeSimpleConditionInto appends the tokens of input to tokens. On error it
// returns the tokens read so far.
func tokenizeSimpleConditionInto(tokens []boolToken, input string) ([]boolToken, error) {
	i := 0
	depth := 0 // open parentheses so far; the parser reports any imbalance
	for i < len(input) {
		for i < len(input) && isASCIISpace(input[i]) {
			i++
		}
		if i >= len(input) {
			break
		}
		rest := input[i:]
		switch {
		case strings.HasPrefix(rest, "&&"):
			tokens = append(tokens, boolToken{kind: tokAnd, raw: "&&"})
			i += 2
		case strings.HasPrefix(rest, "||"):
			tokens = append(tokens, boolToken{kind: tokOr, raw: "||"})
			i += 2
		case strings.HasPrefix(rest, "=="):
			tokens = append(tokens, boolToken{kind: tokEq, raw: "=="})
			i += 2
		case strings.HasPrefix(rest, "!="):
			tokens = append(tokens, boolToken{kind: tokNeq, raw: "!="})
			i += 2
		case strings.HasPrefix(rest, ">="):
			tokens = append(tokens, boolToken{kind: tokGte, raw: ">="})
			i += 2
		case strings.HasPrefix(rest, "<="):
			tokens = append(tokens, boolToken{kind: tokLte, raw: "<="})
			i += 2
		case rest[0] == '>':
			tokens = append(tokens, boolToken{kind: tokGt, raw: ">"})
			i++
		case rest[0] == '<':
			tokens = append(tokens, boolToken{kind: tokLt, raw: "<"})
			i++
		case rest[0] == '(':
			tokens = append(tokens, boolToken{kind: tokLParen, raw: "("})
			depth++
			i++
		case rest[0] == ')':
			tokens = append(tokens, boolToken{kind: tokRParen, raw: ")"})
			depth--
			i++
		default:
			start := i
			switch rest[0] {
			case '\'', '"':
				if i = quotedEnd(input, i); i < 0 {
					return tokens, fmt.Errorf("unterminated string in simple condition %q", input)
				}
			case '$':
				i = runtimeOperandEnd(input, i, depth)
			default:
				for i < len(input) && !isBoolOpStart(input[i:]) && input[i] != '(' && input[i] != ')' && !isASCIISpace(input[i]) {
					i++
				}
			}
			tokens = append(tokens, boolToken{kind: tokOperand, raw: input[start:i]})
		}
	}
	return tokens, nil
}

// runtimeOperandEnd returns the end of the runtime expression starting at
// input[start]. JSON Pointers, header names and parameter names may contain
// operator characters, so a runtime expression runs to the next whitespace. A
// JSON Pointer may also contain spaces, so it continues past them until an
// operator, a group's closing ')' or the end of the condition. Trailing ')'
// characters the expression does not balance itself close open groups instead,
// so `($response.body#/flag)` keeps working while `#/f(x)` stays intact.
func runtimeOperandEnd(input string, start, depth int) int {
	// Most expressions hold no spaces, so find the first one with a tight loop.
	end := start + 1
	for end < len(input) && !isASCIISpace(input[end]) {
		end++
	}
	// An operator after the space ends any expression, the common case, so only
	// look for a pointer to continue when something else follows.
	next := end
	for next < len(input) && isASCIISpace(input[next]) {
		next++
	}
	if next < len(input) && !isBoolOpStart(input[next:]) && strings.Contains(input[start:end], "#/") {
		end = spacedPointerEnd(input, end, depth)
	}
	if depth > 0 && input[end-1] == ')' {
		expr := input[start:end]
		for unmatched := strings.Count(expr, ")") - strings.Count(expr, "("); unmatched > 0 && depth > 0 && input[end-1] == ')'; unmatched-- {
			end--
			depth--
		}
	}
	return end
}

// spacedPointerEnd continues a JSON Pointer expression from its first space, at
// input[end], to where the condition resumes.
func spacedPointerEnd(input string, end, depth int) int {
	spaced := false
	for end < len(input) {
		if isASCIISpace(input[end]) {
			next := end
			for next < len(input) && isASCIISpace(input[next]) {
				next++
			}
			if next == len(input) || isBoolOpStart(input[next:]) || (depth > 0 && input[next] == ')') {
				break
			}
			end, spaced = next, true
			continue
		}
		// Past a space, an operator needs no whitespace before it, as on main.
		if spaced && isBoolOpStart(input[end:]) {
			break
		}
		end++
	}
	return end
}

// isASCIISpace reports whether c is ASCII whitespace. The tokenizer works on
// bytes, and unicode.IsSpace(rune(c)) would misread UTF-8 continuation bytes
// such as 0x85 (in "Å") and 0xA0 (in "à") as NEL and NBSP.
func isASCIISpace(c byte) bool {
	// '\t', '\n', '\v', '\f' and '\r' are contiguous.
	return c == ' ' || c-'\t' <= '\r'-'\t'
}

func containsASCIISpace(s string) bool {
	for i := 0; i < len(s); i++ {
		if isASCIISpace(s[i]) {
			return true
		}
	}
	return false
}

// isBoolOpStart reports whether s starts with &&, || or a comparison operator.
// It runs once per byte of some operands, so it switches on the first byte.
func isBoolOpStart(s string) bool {
	if s == "" {
		return false
	}
	switch s[0] {
	case '<', '>':
		return true
	case '&', '|', '=':
		return len(s) > 1 && s[1] == s[0]
	case '!':
		return len(s) > 1 && s[1] == '='
	}
	return false
}

// isOptionalRuntimeValue reports whether an expression of type t reads a value
// that legitimately varies per request, response or message: a header, query or
// path parameter, or the body or payload.
func isOptionalRuntimeValue(t expression.ExpressionType) bool {
	switch t {
	case expression.RequestHeader, expression.RequestQuery, expression.RequestPath,
		expression.RequestBody, expression.RequestPayload,
		expression.ResponseHeader, expression.ResponseQuery, expression.ResponsePath,
		expression.ResponseBody, expression.ResponsePayload,
		expression.MessageHeader, expression.MessageQuery, expression.MessagePath,
		expression.MessageBody, expression.MessagePayload:
		return true
	default:
		return false
	}
}
