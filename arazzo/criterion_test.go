// Copyright 2022-2026 Princess Beef Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package arazzo

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"

	"github.com/pb33f/libopenapi/arazzo/expression"
	high "github.com/pb33f/libopenapi/datamodel/high/arazzo"
)

func TestEvaluateCriterion_SimpleCondition_StatusCodeComparison(t *testing.T) {
	criterion := &high.Criterion{
		Condition: "$statusCode == 200",
	}

	ok, err := EvaluateCriterion(criterion, &expression.Context{StatusCode: 200})
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = EvaluateCriterion(criterion, &expression.Context{StatusCode: 500})
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestEvaluateCriterion_SimpleCondition_StringComparison(t *testing.T) {
	criterion := &high.Criterion{
		Condition: "$method == \"POST\"",
	}

	ok, err := EvaluateCriterion(criterion, &expression.Context{Method: "POST"})
	require.NoError(t, err)
	assert.True(t, ok)
}

func TestEvaluateCriterion_SimpleCondition_NumberAndBooleanLiterals(t *testing.T) {
	var body yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(`{"zero": 0, "one": 1, "yes": true, "no": false}`), &body))
	ctx := &expression.Context{ResponseBody: &body}

	for condition, want := range map[string]bool{
		"$response.body#/zero == 0":     true,
		"$response.body#/one == 1":      true,
		"$response.body#/one != 1":      false,
		"$response.body#/one > 0":       true,
		"$response.body#/yes == true":   true,
		"$response.body#/no == false":   true,
		"$response.body#/yes == 1":      false,
		"$response.body#/no == 0":       false,
		"$response.body#/one == true":   false,
		"$response.body#/zero == false": false,
	} {
		ok, err := EvaluateCriterion(&high.Criterion{Condition: condition}, ctx)
		require.NoError(t, err, condition)
		assert.Equal(t, want, ok, condition)
	}
}

func TestEvaluateCriterion_SimpleCondition_BooleanOperators(t *testing.T) {
	criterion := &high.Criterion{
		Condition: `$statusCode == 204 || ($statusCode == 200 && ($response.body#/challengeName == 'NEW_PASSWORD_REQUIRED' || $response.body#/challengeName == 'SOFTWARE_TOKEN_MFA'))`,
	}

	ok, err := EvaluateCriterion(criterion, &expression.Context{StatusCode: 204})
	require.NoError(t, err)
	assert.True(t, ok, "204 with an empty body should pass")

	ok, err = EvaluateCriterion(criterion, &expression.Context{
		StatusCode:   200,
		ResponseBody: yamlMapping(t, map[string]any{"challengeName": "NEW_PASSWORD_REQUIRED"}),
	})
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = EvaluateCriterion(criterion, &expression.Context{
		StatusCode:   200,
		ResponseBody: yamlMapping(t, map[string]any{"challengeName": "MFA_SETUP"}),
	})
	require.NoError(t, err)
	assert.False(t, ok, "unsupported challenge must fail")
}

func yamlMapping(t *testing.T, v any) *yaml.Node {
	t.Helper()
	b, err := yaml.Marshal(v)
	require.NoError(t, err)
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal(b, &node))
	if node.Kind == yaml.DocumentNode && len(node.Content) > 0 {
		return node.Content[0]
	}
	return &node
}

// A missing runtime value resolves to null. Null has no ordering, so every
// ordering comparison against it must fail; only == and != are meaningful.
func TestEvaluateCriterion_MissingValueComparisons(t *testing.T) {
	cases := []struct {
		condition string
		want      bool
	}{
		{"$response.body#/count > 0", false},
		{"$response.body#/count >= 0", false},
		{"$response.body#/count < 5", false},
		{"$response.body#/count <= 0", false},
		{"$response.body#/count == 0", false},
		{"$response.body#/count != 0", true},
		{"$response.body#/name == ''", false},
		{"$response.header.X-Count > 0", false},
		{"$statusCode == 204 && $response.body#/count > 0", false},
		{"$statusCode == 204 || $response.body#/count > 0", true},
		{"$response.body#/count > 0 || $statusCode == 204", true},
		// Parentheses must not change the value being compared.
		{"($response.body#/count) == false", false},
		{"(($response.body#/count)) == false", false},
		{"false == ($response.body#/count)", false},
		{"($statusCode) == 204", true},
		// The whole body is null, not only a value inside it.
		{"$response.body < 0", false},
		{"$response.body <= 0", false},
		{"$response.body > 0", false},
		{"$response.body >= 0", false},
		{"$response.body == 0", false},
		{"$response.body != 0", true},
		{"($response.body) < 0", false},
		{"$response.body || $statusCode == 204", true},
	}
	null := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	contexts := map[string]*expression.Context{
		"no body":   {StatusCode: 204},
		"null body": {StatusCode: 204, ResponseBody: null},
		"null document body": {StatusCode: 204, ResponseBody: &yaml.Node{
			Kind: yaml.DocumentNode, Content: []*yaml.Node{null},
		}},
	}
	for name, ctx := range contexts {
		for _, tc := range cases {
			t.Run(name+"/"+tc.condition, func(t *testing.T) {
				ok, err := EvaluateCriterion(&high.Criterion{Condition: tc.condition}, ctx)
				require.NoError(t, err)
				assert.Equal(t, tc.want, ok)
			})
		}
	}
}

// Every kind of absent response or request value is null, whether the source
// map is nil or present without the key, and whether a JSON Pointer misses a
// key, overruns an array or walks into a scalar.
func TestEvaluateCriterion_AbsentRuntimeValuesAreNull(t *testing.T) {
	body := yamlMapping(t, map[string]any{"items": []any{}, "data": nil})
	noHeaders := &expression.Context{StatusCode: 200, ResponseBody: body}
	otherHeaders := &expression.Context{
		StatusCode:     200,
		ResponseBody:   body,
		RequestHeaders: map[string]string{"Other": "1"},
		RequestQuery:   map[string]string{"other": "1"},
		RequestPath:    map[string]string{"other": "1"},
	}
	// An executor's Go map is converted directly, without a YAML round trip.
	converted, err := toYAMLNode(map[string]any{"items": []any{}, "data": nil})
	require.NoError(t, err)
	convertedBody := &expression.Context{StatusCode: 200, ResponseBody: converted}
	// A null operand is unequal to any literal and falsy as a bare operand.
	var conditions []string
	for _, operand := range []string{
		"$response.body#/items/0/id",
		"$response.body#/data/id",
		"$request.header.X",
		"$request.query.x",
		"$request.path.x",
	} {
		conditions = append(conditions,
			operand+" != 0",
			"$statusCode == 200 && "+operand+" != 0",
			operand+" || $statusCode == 200",
		)
	}
	for name, ctx := range map[string]*expression.Context{"no sources": noHeaders, "other keys": otherHeaders, "converted body": convertedBody} {
		for _, condition := range conditions {
			t.Run(name+"/"+condition, func(t *testing.T) {
				ok, err := EvaluateCriterion(&high.Criterion{Condition: condition}, ctx)
				require.NoError(t, err)
				assert.True(t, ok)
			})
		}
	}
}

// Only request, response and message values are optional. A pointer miss inside
// a step output or a nil context is still an error.
func TestEvaluateCriterion_NonExchangeMissingValuesError(t *testing.T) {
	ctx := &expression.Context{
		StatusCode: 200,
		Steps: map[string]*expression.StepContext{
			"s": {Outputs: map[string]any{"body": map[string]any{}}},
		},
	}
	cases := []struct {
		condition string
		ctx       *expression.Context
		errText   string
	}{
		{"$steps.s.outputs.body#/missing == 1", ctx, `JSON pointer segment "missing" not found`},
		{"$response.header.X == 1", nil, "nil context"},
	}
	for _, tc := range cases {
		t.Run(tc.condition, func(t *testing.T) {
			_, err := EvaluateCriterion(&high.Criterion{Condition: tc.condition}, tc.ctx)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.errText)
		})
	}
}

// An explicit JSON null in a body has no ordering and is falsy as a bare operand.
func TestEvaluateCriterion_NullBodyValueComparisons(t *testing.T) {
	body := yamlMapping(t, map[string]any{"count": nil})
	ctx := &expression.Context{StatusCode: 200, ResponseBody: body}

	ok, err := EvaluateCriterion(&high.Criterion{Condition: "$response.body#/count > 0"}, ctx)
	require.NoError(t, err)
	assert.False(t, ok)

	ok, err = EvaluateCriterion(&high.Criterion{Condition: "$response.body#/count != 0"}, ctx)
	require.NoError(t, err)
	assert.True(t, ok)

	// A bare null operand is falsy, leaving the rest of the condition to decide.
	ok, err = EvaluateCriterion(&high.Criterion{Condition: "$response.body#/count"}, ctx)
	require.NoError(t, err)
	assert.False(t, ok)

	ok, err = EvaluateCriterion(&high.Criterion{Condition: "$response.body#/count || $statusCode == 200"}, ctx)
	require.NoError(t, err)
	assert.True(t, ok)
}

func TestCompareSimpleValues_Nil(t *testing.T) {
	ok, err := compareSimpleValues(nil, nil, "==")
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = compareSimpleValues(nil, nil, "!=")
	require.NoError(t, err)
	assert.False(t, ok)

	ok, err = compareSimpleValues(nil, int64(1), ">")
	require.NoError(t, err)
	assert.False(t, ok)

	_, err = compareSimpleValues(nil, int64(1), "~=")
	assert.Error(t, err)
}

// A missing value used as a bare boolean operand is falsy rather than an error,
// so the rest of the condition still decides the outcome.
func TestEvaluateCriterion_MissingBareOperandIsFalse(t *testing.T) {
	cases := []struct {
		condition string
		want      bool
	}{
		{"$response.body#/flag", false},
		{"$response.header.X-Flag", false},
		{"$statusCode == 204 || $response.body#/flag", true},
		{"$response.body#/flag || $statusCode == 204", true},
		{"$statusCode == 204 && $response.body#/flag", false},
		{"($response.body#/flag) || $statusCode == 204", true},
	}
	for _, tc := range cases {
		t.Run(tc.condition, func(t *testing.T) {
			ok, err := EvaluateCriterion(&high.Criterion{Condition: tc.condition},
				&expression.Context{StatusCode: 204})
			require.NoError(t, err)
			assert.Equal(t, tc.want, ok)
		})
	}
}

// && and || stop once the left side decides the result. Each right side here
// would fail if evaluated: an unknown step, or a non-boolean bare operand.
func TestEvaluateCriterion_ShortCircuit(t *testing.T) {
	cases := []struct {
		condition string
		want      bool
	}{
		{"$statusCode == 204 || $steps.nope.outputs.x == 1", true},
		{"$statusCode == 200 && $steps.nope.outputs.x == 1", false},
		{"true || $statusCode", true},
		{"false && $statusCode", false},
		{"$statusCode == 200 || $statusCode == 204 || $steps.nope.outputs.x == 1", true},
		{"$statusCode == 200 && $steps.nope.outputs.x == 1 || $statusCode == 204", true},
		{"$statusCode == 204 || ($steps.nope.outputs.x == 1 && $statusCode)", true},
		{"($statusCode == 200 && $statusCode) || $method == 'GET'", true},
	}
	for _, tc := range cases {
		t.Run(tc.condition, func(t *testing.T) {
			ok, err := EvaluateCriterion(&high.Criterion{Condition: tc.condition},
				&expression.Context{StatusCode: 204, Method: "GET", Steps: map[string]*expression.StepContext{}})
			require.NoError(t, err)
			assert.Equal(t, tc.want, ok)
		})
	}
}

// Bare true and false take the fast path; other spellings are not booleans.
func TestEvaluateCriterion_BareBooleanLiterals(t *testing.T) {
	for condition, want := range map[string]bool{"true": true, "false": false, "  true\t": true, "\nfalse ": false} {
		ok, err := EvaluateCriterion(&high.Criterion{Condition: condition}, &expression.Context{})
		require.NoError(t, err, condition)
		assert.Equal(t, want, ok, condition)
	}
	for _, condition := range []string{"TRUE", "True", "t", "1", "0"} {
		_, err := EvaluateCriterion(&high.Criterion{Condition: condition}, &expression.Context{})
		assert.ErrorContains(t, err, "did not evaluate to a boolean", condition)
	}
}

// A present but non-boolean bare operand is still an authoring error.
func TestEvaluateCriterion_NonBooleanBareOperandErrors(t *testing.T) {
	_, err := EvaluateCriterion(&high.Criterion{Condition: "$statusCode"},
		&expression.Context{StatusCode: 204})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "did not evaluate to a boolean")
}

func TestEvaluateCriterion_SimpleConditionSyntaxErrors(t *testing.T) {
	cases := []struct {
		condition string
		errText   string
	}{
		{"$statusCode == 'abc", "unterminated string"},
		{"$statusCode == 204 )", `unexpected token ")"`},
		{"($statusCode == 204", "missing closing parenthesis"},
		{"&& $statusCode == 204", `unexpected token "&&"`},
		{"$statusCode ==", "unexpected token"},
		// A syntax error after ||, after && or inside a group propagates out.
		{"$statusCode == 204 ||", "unexpected token"},
		{"$statusCode == 204 &&", "unexpected token"},
		{"($statusCode == 204 &&", "unexpected token"},
		// Non-optional errors still propagate from every position in the parse.
		{"($steps.nope.outputs.x == 1)", `step "nope" not found`},
		{"$statusCode == 200 || $steps.nope.outputs.x == 1", `step "nope" not found`},
		{"$statusCode == 204 && $steps.nope.outputs.x == 1", `step "nope" not found`},
		{"$steps.nope.outputs.x == 1 || $statusCode == 204", `step "nope" not found`},
		{"$statusCode == $steps.nope.outputs.x", `step "nope" not found`},
	}
	for _, tc := range cases {
		t.Run(tc.condition, func(t *testing.T) {
			_, err := EvaluateCriterion(&high.Criterion{Condition: tc.condition},
				&expression.Context{StatusCode: 204, Steps: map[string]*expression.StepContext{}})
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.errText)
		})
	}
}

func TestTokenizeSimpleCondition_TrailingWhitespace(t *testing.T) {
	tokens, err := tokenizeSimpleCondition("$statusCode == 204 \t")
	require.NoError(t, err)
	require.Len(t, tokens, 3)
	assert.Equal(t, tokOperand, tokens[0].kind)
	assert.Equal(t, tokEq, tokens[1].kind)
	assert.Equal(t, "204", tokens[2].raw)
}

func TestIsBoolOpStart(t *testing.T) {
	assert.False(t, isBoolOpStart(""))
	assert.False(t, isBoolOpStart("abc"))
	for _, s := range []string{"&&", "||", "==", "!=", ">=", "<=", ">", "<"} {
		assert.True(t, isBoolOpStart(s+" x"), s)
	}
}

// Comparison operator characters are legal in JSON Pointer reference tokens,
// so they belong to the runtime expression rather than splitting the condition.
func TestEvaluateCriterion_OperatorCharsInsideJSONPointer(t *testing.T) {
	body := yamlMapping(t, map[string]any{"a>b": 1, "x==y": "ok", "p<=q": 3})
	ctx := &expression.Context{StatusCode: 200, ResponseBody: body}

	cases := []struct {
		condition string
		want      bool
	}{
		{"$response.body#/a>b == 1", true},
		{"$response.body#/a>b == 2", false},
		{"$response.body#/x==y == 'ok'", true},
		{"$response.body#/p<=q > 2", true},
		{"$statusCode == 200 && $response.body#/a>b == 1", true},
	}
	for _, tc := range cases {
		t.Run(tc.condition, func(t *testing.T) {
			ok, err := EvaluateCriterion(&high.Criterion{Condition: tc.condition}, ctx)
			require.NoError(t, err)
			assert.Equal(t, tc.want, ok)
		})
	}
}

func TestCompileSimpleCondition_CachesTreeAndErrors(t *testing.T) {
	caches := newCriterionCaches()

	first, err := compileSimpleCondition("$statusCode == 200", caches)
	require.NoError(t, err)
	second, err := compileSimpleCondition("$statusCode == 200", caches)
	require.NoError(t, err)
	assert.Same(t, first, second, "a repeated condition must reuse the compiled tree")

	_, err = compileSimpleCondition("$statusCode == 'abc", caches)
	require.ErrorContains(t, err, "unterminated string")
	_, err = compileSimpleCondition("$statusCode == 'abc", caches)
	require.ErrorContains(t, err, "unterminated string")
	assert.Len(t, caches.simple, 2, "syntax errors are cached alongside compiled trees")

	// Without caches every call compiles a fresh tree.
	a, err := compileSimpleCondition("$statusCode == 200", nil)
	require.NoError(t, err)
	b, err := compileSimpleCondition("$statusCode == 200", nil)
	require.NoError(t, err)
	assert.NotSame(t, a, b)
}

// The cached tree holds only literals and expression text, never runtime values,
// so reusing it across contexts must not leak a previous evaluation's result.
func TestEvaluateCriterion_CachedSimpleConditionUsesCurrentContext(t *testing.T) {
	caches := newCriterionCaches()
	criterion := &high.Criterion{Condition: "$statusCode == 200 && ($method == 'POST' || $method == 'PUT')"}

	cases := []struct {
		ctx  *expression.Context
		want bool
	}{
		{&expression.Context{StatusCode: 200, Method: "POST"}, true},
		{&expression.Context{StatusCode: 500, Method: "POST"}, false},
		{&expression.Context{StatusCode: 200, Method: "PUT"}, true},
		{&expression.Context{StatusCode: 200, Method: "GET"}, false},
	}
	for _, tc := range cases {
		ok, err := evaluateCriterionImpl(criterion, tc.ctx, caches)
		require.NoError(t, err)
		assert.Equal(t, tc.want, ok, "%d %s", tc.ctx.StatusCode, tc.ctx.Method)
	}
	assert.Len(t, caches.simple, 1)
}

func TestEvaluateCriterion_SimpleConditionGroupsAndLiterals(t *testing.T) {
	ctx := &expression.Context{StatusCode: 200}
	cases := []struct {
		condition string
		want      bool
	}{
		// A parenthesised expression is a boolean operand of the outer comparison.
		{"($statusCode == 200) == true", true},
		{"($statusCode == 500) != false", false},
		{"(true)", true},
		{"((false) || ($statusCode >= 200 && $statusCode < 300))", true},
		// Literals compare by their pre-converted types.
		{"1 == 1.0", true},
		{"2 > 10", false},
		{"false == false", true},
	}
	for _, tc := range cases {
		t.Run(tc.condition, func(t *testing.T) {
			for _, caches := range []*criterionCaches{nil, newCriterionCaches()} {
				ok, err := evaluateCriterionImpl(&high.Criterion{Condition: tc.condition}, ctx, caches)
				require.NoError(t, err)
				assert.Equal(t, tc.want, ok)
			}
		})
	}
}

// Conditions compile before any operand is evaluated, so a syntax error wins
// over a runtime error from an operand earlier in the string.
func TestEvaluateCriterion_SyntaxErrorReportedBeforeEvaluation(t *testing.T) {
	_, err := EvaluateCriterion(&high.Criterion{Condition: "$steps.nope.outputs.x == 1 )"},
		&expression.Context{Steps: map[string]*expression.StepContext{}})
	require.ErrorContains(t, err, `unexpected token ")"`)
}

// A grouped non-boolean compares like a bare one, but still cannot stand alone.
func TestEvaluateCriterion_ParenthesisedNonBoolean(t *testing.T) {
	ctx := &expression.Context{StatusCode: 200}
	ok, err := EvaluateCriterion(&high.Criterion{Condition: "($statusCode) == true"}, ctx)
	require.NoError(t, err)
	assert.False(t, ok)

	_, err = EvaluateCriterion(&high.Criterion{Condition: "($statusCode)"}, ctx)
	require.ErrorContains(t, err, "did not evaluate to a boolean")
}

// A runtime expression runs to whitespace, so a ')' it does not balance itself
// closes an open group, while parentheses inside a pointer stay in the pointer.
func TestEvaluateCriterion_RuntimeOperandParentheses(t *testing.T) {
	body := yamlMapping(t, map[string]any{"flag": true, "f(x)": 1, "g)": 2, "display name": "Ada"})
	ctx := &expression.Context{StatusCode: 200, ResponseBody: body}

	cases := []struct {
		condition string
		want      bool
	}{
		{"($response.body#/flag)", true},
		{"(($response.body#/flag))", true},
		{"($statusCode == 500 || $response.body#/flag)", true},
		{"$response.body#/f(x) == 1", true},
		{"($response.body#/f(x) == 1)", true},
		{"(($response.body#/f(x) == 1))", true},
		// Outside any group a trailing ')' belongs to the pointer.
		{"$response.body#/g) == 2", true},
		// A pointer may contain spaces, on either side and inside groups.
		{"$response.body#/display name == 'Ada'", true},
		{"'Ada' == $response.body#/display name", true},
		{"$response.body#/display name=='Ada'", true},
		{"$response.body#/display name != 'Ada'", false},
		{"($response.body#/display name) == 'Ada'", true},
		{"($response.body#/display name == 'Ada') && $statusCode == 200", true},
		{"$response.body#/display name == 'Ada' || $statusCode == 500", true},
	}
	for _, tc := range cases {
		t.Run(tc.condition, func(t *testing.T) {
			ok, err := EvaluateCriterion(&high.Criterion{Condition: tc.condition}, ctx)
			require.NoError(t, err)
			assert.Equal(t, tc.want, ok)
		})
	}
}

// A pointer may contain spaces, so a mistyped operator reads as part of the field
// name. That must be an error: as null it would satisfy !=.
func TestEvaluateCriterion_UnresolvedSpacedPointerIsError(t *testing.T) {
	body := yamlMapping(t, map[string]any{"v": "ok", "flag": true, "empty value": nil})
	ctx := &expression.Context{StatusCode: 200, ResponseBody: body}

	for _, condition := range []string{
		"$response.body#/v 'bad' != 'ok'",
		"$response.body#/v = 'bad'",
		"$response.body#/flag and $statusCode == 200",
		"$response.body#/flag and $statusCode != 500",
		"$response.body#/flag\tand $statusCode != 500",
		"$response.body#/display name == null",
		"$statusCode == 200 && $response.body#/display name != 'Ada'",
	} {
		for _, caches := range []*criterionCaches{nil, newCriterionCaches()} {
			ok, err := evaluateCriterionImpl(&high.Criterion{Condition: condition}, ctx, caches)
			require.ErrorContains(t, err, "not found", condition)
			assert.False(t, ok, condition)
		}
	}

	// A present null and an absent field without spaces are still null.
	for _, condition := range []string{
		"$response.body#/empty value == null",
		"$response.body#/gone == null",
		"$statusCode == 200 || $response.body#/display name == 'Ada'",
	} {
		for _, caches := range []*criterionCaches{nil, newCriterionCaches()} {
			ok, err := evaluateCriterionImpl(&high.Criterion{Condition: condition}, ctx, caches)
			require.NoError(t, err, condition)
			assert.True(t, ok, condition)
		}
	}
}

func TestEvaluateCriterion_NonASCIIOperands(t *testing.T) {
	// "Å" is C3 85 and "à" is C3 A0; the continuation bytes must not split tokens.
	body := yamlMapping(t, map[string]any{"Åsa": "à"})
	ctx := &expression.Context{ResponseBody: body}

	for condition, want := range map[string]bool{
		"$response.body#/Åsa == 'à'": true,
		"$response.body#/Åsa == à":   true,
		"Å == à":                     false,
		"Å == Å":                     true,
	} {
		ok, err := EvaluateCriterion(&high.Criterion{Condition: condition}, ctx)
		require.NoError(t, err, condition)
		assert.Equal(t, want, ok, condition)
	}
}

func TestTokenizeSimpleCondition_RuntimeOperandEndsAtWhitespace(t *testing.T) {
	cases := map[string][]string{
		"$response.body#/a>b == 1":      {"$response.body#/a>b", "==", "1"},
		"$response.header.X&&Y != 'z'":  {"$response.header.X&&Y", "!=", "'z'"},
		"($response.body#/flag)":        {"(", "$response.body#/flag", ")"},
		"(($response.body#/f(x)))":      {"(", "(", "$response.body#/f(x)", ")", ")"},
		"$response.body#/g)":            {"$response.body#/g)"},
		"$statusCode == 1&&$statusCode": {"$statusCode", "==", "1", "&&", "$statusCode"},
		"$statusCode\t==\n200":          {"$statusCode", "==", "200"},
	}
	for input, want := range cases {
		tokens, err := tokenizeSimpleCondition(input)
		require.NoError(t, err, input)
		got := make([]string, len(tokens))
		for i, tok := range tokens {
			got[i] = tok.raw
		}
		assert.Equal(t, want, got, input)
	}
}

func TestIsASCIISpace(t *testing.T) {
	for _, c := range []byte(" \t\n\r\v\f") {
		assert.True(t, isASCIISpace(c), "%q", c)
	}
	for _, c := range []byte{'a', '$', ')', 0x85, 0xA0} {
		assert.False(t, isASCIISpace(c), "%q", c)
	}
}

// A runtime expression runs to whitespace, so an operator written directly
// after one is part of the expression: `$statusCode==200` is a single operand
// and fails to parse, as on main. A literal stops at an operator, so the
// operator may follow it without a space.
func TestEvaluateCriterion_OperatorsWithoutSpaces(t *testing.T) {
	ctx := &expression.Context{StatusCode: 200}

	cases := []struct {
		condition string
		want      bool
	}{
		{"$statusCode ==200", true},
		{"200==$statusCode", true},
		{"201!=$statusCode", true},
		{"$statusCode == 200&&true", true},
		{"$statusCode == 201||true", true},
	}
	for _, tc := range cases {
		t.Run(tc.condition, func(t *testing.T) {
			ok, err := EvaluateCriterion(&high.Criterion{Condition: tc.condition}, ctx)
			require.NoError(t, err)
			assert.Equal(t, tc.want, ok)
		})
	}

	errorCases := []struct {
		condition string
		errText   string
	}{
		// The whole string is one runtime expression.
		{"$statusCode==200", `unknown expression: "$statusCode==200"`},
		{"$statusCode&&true", `unknown expression: "$statusCode&&true"`},
		// The expression is `$statusCode==`; `200` is left over.
		{"$statusCode== 200", `unexpected token "200"`},
	}
	for _, tc := range errorCases {
		t.Run(tc.condition, func(t *testing.T) {
			_, err := EvaluateCriterion(&high.Criterion{Condition: tc.condition}, ctx)
			require.ErrorContains(t, err, tc.errText)
		})
	}
}

// A runtime expression runs to whitespace. Trailing ')' characters it does not
// balance itself close open groups first, one per open group; any left over
// stay in the pointer. Inside a group, a pointer ending in an unbalanced ')'
// is therefore only reachable as the group's last operand, with the closing
// ')' written directly after it. The body holds both "h" and "h)" so each case
// shows which key was read.
func TestEvaluateCriterion_PointerEndingInParen(t *testing.T) {
	body := yamlMapping(t, map[string]any{"g)": 2, "h": true, "h)": false})
	ctx := &expression.Context{StatusCode: 200, ResponseBody: body}

	cases := []struct {
		condition string
		want      bool
	}{
		// Outside any group the ')' belongs to the pointer.
		{"$response.body#/g) == 2", true},
		{"$response.body#/h) || $statusCode == 404", false},
		// One open group takes one trailing ')', so the pointer is /h.
		{"($response.body#/h)", true},
		{"(($response.body#/h))", true},
		// A ')' beyond the open groups stays in the pointer, so it is /h).
		{"($response.body#/h))", false},
		{"(($response.body#/h)))", false},
		{"(2 == $response.body#/g))", true},
		{"($statusCode == 200 && 2 == $response.body#/g))", true},
		{"($response.body#/h)) || $statusCode == 200", true},
	}
	for _, tc := range cases {
		t.Run(tc.condition, func(t *testing.T) {
			ok, err := EvaluateCriterion(&high.Criterion{Condition: tc.condition}, ctx)
			require.NoError(t, err)
			assert.Equal(t, tc.want, ok)
		})
	}

	// Followed by more of the group, the pointer's ')' closes the group instead,
	// leaving the group's real ')' unmatched.
	_, err := EvaluateCriterion(&high.Criterion{Condition: "($response.body#/g) == 2 )"}, ctx)
	require.ErrorContains(t, err, `unexpected token ")"`)
}

// TestEvaluateSingleComparison_MatchesCompiledPath proves the allocation-free
// fast path used by the uncached EvaluateCriterion agrees with the compiled path.
func TestEvaluateSingleComparison_MatchesCompiledPath(t *testing.T) {
	var body yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(`{"status": "ok", "count": 3, "flag": true, "nothing": null}`), &body))
	ctx := &expression.Context{StatusCode: 200, Method: "POST", ResponseBody: body.Content[0]}

	conditions := []string{
		"$statusCode == 200", "$statusCode==200", "  $statusCode  !=  404  ", "$statusCode >= 200",
		"$statusCode <= 199", "$statusCode > 100", "$statusCode < 100", "$method == 'POST'",
		`$method == "POST"`, "$method == POST", "$response.body#/status == 'ok'", "$response.body#/count > 0",
		"$response.body#/missing > 0", "$response.body#/missing == 1", "$response.body#/nothing == 1",
		"$response.body#/flag", "$response.body#/missing", "$response.body#/status", "$statusCode",
		"true", "false", "'a b' == 'a b'", "'a>b' == 'a>b'", "1 < 2", "1.5 >= 1", "abc", "$bogus == 1",
		"$statusCode ==", "== 200", "$statusCode == == 200", "$statusCode 200", "'unterminated == 1",
		"$statusCode == 200 && $method == 'POST'", "$statusCode == 404 || $method == 'POST'",
		"($statusCode == 200)", "($statusCode) == 200", "$statusCode == (200)", "$response.body#/f(x) == 1",
		"$statusCode == 200 extra", "&& $statusCode == 200", "$statusCode == 200 &&", "!x == 1",
	}
	for _, c := range conditions {
		fastRes, fastErr, handled := evaluateSingleComparison(c, ctx)
		if !handled {
			continue
		}
		cond, perr := parseSimpleCondition(c, nil)
		if perr != nil {
			// Compiling rejects a malformed expression up front; the fast path
			// reports the same error when it evaluates that operand.
			assert.Equal(t, perr, fastErr, c)
			continue
		}
		wantRes, wantErr := cond.truth(cond.root, ctx)
		assert.Equal(t, wantRes, fastRes, c)
		assert.Equal(t, wantErr, fastErr, c)
	}
}

func TestScanConditionOperand(t *testing.T) {
	tests := []struct {
		name  string
		input string
		start int
		want  int
	}{
		{"single quoted", `'a b' == 1`, 0, 5},
		{"double quoted", `"a b" == 1`, 0, 5},
		{"quoted holds operator", `'a>b' == 1`, 0, 5},
		{"unterminated single", `'abc == 1`, 0, -1},
		{"unterminated double", `"abc`, 0, -1},
		{"runtime expression stops at space", `$statusCode == 200`, 0, 11},
		{"runtime expression keeps pointer operators", `$response.body#/a>b == 1`, 0, 19},
		{"runtime expression to end", `$statusCode`, 0, 11},
		{"bare literal stops at space", `200 == 200`, 0, 3},
		{"bare literal stops at operator", `200==200`, 0, 3},
		{"bare literal stops at paren", `abc(def`, 0, 3},
		{"bare literal stops at close paren", `abc)`, 0, 3},
		{"bare literal to end", `abc`, 0, 3},
		{"starts mid string", `$a == 'x'`, 6, 9},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, scanConditionOperand(tc.input, tc.start))
		})
	}
}

func TestOperandTruth(t *testing.T) {
	ok, err := operandTruth(true, "$flag")
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = operandTruth(false, "$flag")
	require.NoError(t, err)
	assert.False(t, ok)

	// A nil operand (missing or null runtime value) is falsy, not an error.
	ok, err = operandTruth(nil, "$flag")
	require.NoError(t, err)
	assert.False(t, ok)

	for _, v := range []any{"yes", int64(1), 1.5} {
		ok, err = operandTruth(v, "$count")
		assert.False(t, ok)
		require.Error(t, err)
	}
}

func TestEvaluateSingleComparison(t *testing.T) {
	var body yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(`{"status": "ok", "count": 3, "flag": true, "nothing": null}`), &body))
	ctx := &expression.Context{StatusCode: 200, Method: "POST", ResponseBody: body.Content[0]}

	handled := []struct {
		name, input string
		want        bool
	}{
		{"equal status", "$statusCode == 200", true},
		{"not equal status", "$statusCode != 200", false},
		{"literals without spaces", "1==1", true},
		{"extra whitespace", "  $statusCode   >=   200  ", true},
		{"less than", "$statusCode < 100", false},
		{"less or equal", "$statusCode <= 200", true},
		{"greater than", "$statusCode > 100", true},
		{"single quoted string", "$method == 'POST'", true},
		{"double quoted string", `$method == "POST"`, true},
		{"case insensitive single quoted string", "$method == 'post'", true},
		{"case insensitive double quoted string", `$method == "post"`, true},
		{"case insensitive not equal", "$method != 'post'", false},
		{"case insensitive greater than", "$method > 'oscar'", true},
		{"case insensitive less than", "$method < 'oscar'", false},
		{"case insensitive greater or equal", "$method >= 'post'", true},
		{"case insensitive less or equal", "$method <= 'post'", true},
		{"body pointer", "$response.body#/status == 'ok'", true},
		{"body numeric", "$response.body#/count > 2", true},
		{"missing body value ordered", "$response.body#/missing > 0", false},
		{"missing body value equality", "$response.body#/missing == 1", false},
		{"null body value", "$response.body#/nothing != 1", true},
		{"bare true operand", "$response.body#/flag", true},
		{"bare missing operand is falsy", "$response.body#/missing", false},
		{"literal comparison", "1 < 2", true},
		{"literal true", "true", true},
		{"literal false", "false", false},
	}
	for _, tc := range handled {
		t.Run(tc.name, func(t *testing.T) {
			got, err, ok := evaluateSingleComparison(tc.input, ctx)
			require.True(t, ok, "expected the fast path to handle %q", tc.input)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("operand error is reported", func(t *testing.T) {
		got, err, ok := evaluateSingleComparison("$bogus == 1", ctx)
		assert.True(t, ok)
		assert.False(t, got)
		assert.Error(t, err)
	})

	t.Run("right operand error is reported", func(t *testing.T) {
		got, err, ok := evaluateSingleComparison("1 == $bogus", ctx)
		assert.True(t, ok)
		assert.False(t, got)
		assert.Error(t, err)
	})

	t.Run("bare operand error is reported", func(t *testing.T) {
		got, err, ok := evaluateSingleComparison("$bogus", ctx)
		assert.True(t, ok)
		assert.False(t, got)
		assert.Error(t, err)
	})

	t.Run("non boolean bare operand", func(t *testing.T) {
		got, err, ok := evaluateSingleComparison("$statusCode", ctx)
		assert.True(t, ok)
		assert.False(t, got)
		assert.Error(t, err)
	})

	// These shapes belong to the compiled path, which also reports their errors.
	declined := []string{
		"",
		"   ",
		"== 200",
		"&& $statusCode == 200",
		"(",
		")",
		"'unterminated == 1",
		"$statusCode == 200 && $method == 'POST'",
		"$statusCode == 404 || $method == 'POST'",
		"($statusCode == 200)",
		"$statusCode == (200)",
		"$statusCode ==",
		"$statusCode == == 200",
		"$statusCode == 'unterminated",
		"$statusCode 200",
		"$statusCode == 200 extra",
		"$statusCode == 200 &&",
	}
	for _, input := range declined {
		t.Run("declines "+input, func(t *testing.T) {
			_, _, ok := evaluateSingleComparison(input, ctx)
			assert.False(t, ok)
		})
	}
}

// A malformed runtime expression is a compile error, so short-circuiting cannot
// hide it. Failures that need the context, such as an unknown step, stay lazy
// (see TestEvaluateCriterion_ShortCircuit).
func TestEvaluateCriterion_MalformedExpressionInSkippedBranch(t *testing.T) {
	ctx := &expression.Context{StatusCode: 204, Method: "GET"}
	for _, condition := range []string{
		"$statusCode == 204 || $statusCod == 1",
		"$statusCode == 200 && $statusCod == 1",
		"$statusCode == 204 || ($method == 'GET' && $bogus.thing == 1)",
		"true || $typo",
		"false && $typo",
		"$typo == 1 || $statusCode == 204",
		"$statusCode == 204 || $statusCode == 200 || $typo",
	} {
		t.Run(condition, func(t *testing.T) {
			ok, err := EvaluateCriterion(&high.Criterion{Condition: condition}, ctx)
			assert.False(t, ok)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "unknown expression")
		})
	}
}

func TestEvaluateCriterion_MalformedExpressionErrorIsCached(t *testing.T) {
	caches := newCriterionCaches()
	criterion := &high.Criterion{Condition: "$statusCode == 204 || $statusCod == 1"}
	ctx := &expression.Context{StatusCode: 204}

	_, first := evaluateCriterionImpl(criterion, ctx, caches)
	_, second := evaluateCriterionImpl(criterion, ctx, caches)
	require.Error(t, first)
	assert.Equal(t, first, second)
	assert.Len(t, caches.simple, 1)
}

// Compiling parses through the engine's parser, so the engine's expression
// cache still sees every operand.
func TestEvaluateCriterion_CompileUsesCachedExpressionParser(t *testing.T) {
	caches := newCriterionCaches()
	var parsed []string
	caches.parseExpr = func(input string) (expression.Expression, error) {
		parsed = append(parsed, input)
		return expression.Parse(input)
	}
	criterion := &high.Criterion{Condition: "$statusCode == 204 || $method == 'GET'"}
	ok, err := evaluateCriterionImpl(criterion, &expression.Context{StatusCode: 204, Method: "GET"}, caches)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, []string{"$statusCode", "$method"}, parsed, "both operands compile, including the skipped one")

	// The compiled tree is reused, so evaluating again parses nothing.
	_, err = evaluateCriterionImpl(criterion, &expression.Context{StatusCode: 500, Method: "GET"}, caches)
	require.NoError(t, err)
	assert.Len(t, parsed, 2)
}

// Context-dependent failures still surface lazily from the compiled path: left
// and right comparison operands and bare operands, when they are evaluated.
func TestEvaluateCriterion_CompiledOperandEvaluationErrors(t *testing.T) {
	ctx := &expression.Context{StatusCode: 200, Steps: map[string]*expression.StepContext{}}
	for _, condition := range []string{
		"$steps.nope.outputs.x == 1 && $statusCode == 200",
		"$statusCode == 200 && 1 == $steps.nope.outputs.x",
		"$statusCode == 200 && $steps.nope.outputs.x",
		"($steps.nope.outputs.x) && $statusCode == 200",
	} {
		t.Run(condition, func(t *testing.T) {
			ok, err := EvaluateCriterion(&high.Criterion{Condition: condition}, ctx)
			assert.False(t, ok)
			assert.Error(t, err)
		})
	}
}

// Every request, response and message source is optional: when it is absent the
// operand reads as null instead of failing the condition.
func TestEvaluateCriterion_AbsentOptionalSourcesReadAsNull(t *testing.T) {
	sources := []string{
		"$request.header.h", "$request.query.q", "$request.path.p", "$request.body#/x", "$request.payload#/x",
		"$response.header.h", "$response.query.q", "$response.path.p", "$response.body#/x", "$response.payload#/x",
		"$message.header.h", "$message.query.q", "$message.path.p", "$message.body#/x", "$message.payload#/x",
	}
	ctx := &expression.Context{StatusCode: 200}
	for _, src := range sources {
		t.Run(src, func(t *testing.T) {
			// Single comparison, compiled comparison and bare operand.
			for condition, want := range map[string]bool{
				src + " == 1":                            false,
				src + " != 1":                            true,
				src + " == 1 || $statusCode == 200":      true,
				src + " && $statusCode == 200":           false,
				"$statusCode == 200 && " + src + " == 1": false,
			} {
				ok, err := EvaluateCriterion(&high.Criterion{Condition: condition}, ctx)
				require.NoError(t, err, condition)
				assert.Equal(t, want, ok, condition)
			}
		})
	}
}

// A body that is a single scalar compares as its value, alone or in a compound
// condition, with or without the engine's cache.
func TestEvaluateCriterion_ScalarBodyRoot(t *testing.T) {
	cases := []struct {
		body      any
		condition string
		want      bool
	}{
		{"ok", "$response.body == 'ok'", true},
		{"ok", "($response.body) == 'OK'", true},
		{"ok", "$statusCode == 200 && $response.body == 'ok'", true},
		{"ok", "$response.body != 'ok' || $statusCode == 500", false},
		{5, "$response.body > 10", false},
		{5, "($response.body < 10 && $response.body >= 5)", true},
		{2.5, "$response.body == 2.5 && $statusCode == 200", true},
		{true, "$response.body", true},
		{true, "$response.body && $statusCode == 200", true},
		{false, "($response.body) || $statusCode == 500", false},
		{nil, "$response.body < 0 || $statusCode == 500", false},
		{nil, "$statusCode == 200 && ($response.body) == 0", false},
		{nil, "$response.body != 0 && $statusCode == 200", true},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%v/%s", tc.body, tc.condition), func(t *testing.T) {
			ctx := &expression.Context{StatusCode: 200, ResponseBody: yamlMapping(t, tc.body)}
			for _, caches := range []*criterionCaches{nil, newCriterionCaches()} {
				ok, err := evaluateSimpleConditionString(tc.condition, ctx, caches)
				require.NoError(t, err)
				assert.Equal(t, tc.want, ok)
			}
		})
	}
}

// Arazzo escapes a single quote inside a string literal by doubling it.
func TestEvaluateCriterion_DoubledSingleQuotes(t *testing.T) {
	ctx := &expression.Context{ResponseBody: yamlMapping(t, map[string]any{
		"name": "O'Brien", "quote": "'", "empty": "", "doubled": "a''b",
	})}
	cases := []struct {
		condition string
		want      bool
	}{
		{"$response.body#/name == 'O''Brien'", true},
		{"'O''Brien' == $response.body#/name", true},
		{"($response.body#/name == 'O''Brien') && $response.body#/empty == ''", true},
		{"$response.body#/name != 'O''Brien'", false},
		{"$response.body#/quote == ''''", true},
		// Doubling applies to single-quoted literals only.
		{`$response.body#/doubled == "a''b"`, true},
	}
	for _, tc := range cases {
		t.Run(tc.condition, func(t *testing.T) {
			for _, caches := range []*criterionCaches{nil, newCriterionCaches()} {
				ok, err := evaluateSimpleConditionString(tc.condition, ctx, caches)
				require.NoError(t, err)
				assert.Equal(t, tc.want, ok)
			}
		})
	}
	for condition, errText := range map[string]string{
		"$response.body#/name == 'O'Brien'": "unexpected token",
		"$response.body#/name == 'O''Brien": "unterminated string",
	} {
		_, err := EvaluateCriterion(&high.Criterion{Condition: condition}, ctx)
		require.ErrorContains(t, err, errText)
	}
}

// An unquoted null is the null literal; a quoted 'null' is a string.
func TestEvaluateCriterion_NullLiteral(t *testing.T) {
	ctx := &expression.Context{
		StatusCode:      200,
		ResponseBody:    yamlMapping(t, map[string]any{"nil": nil, "str": "null", "set": "x"}),
		ResponseHeaders: map[string]string{"X": "null"},
	}
	cases := []struct {
		condition string
		want      bool
	}{
		{"$response.body#/nil == null", true},
		{"null == $response.body#/nil", true},
		{"$response.body#/nil != null", false},
		{"$response.body#/gone == null", true},
		{"$response.body#/gone != null", false},
		{"$response.body#/set == null", false},
		{"$response.body#/set != null", true},
		{"$response.body#/set > null", false},
		{"($response.body#/nil == null) && $statusCode == 200", true},
		{"$response.body#/str == null", false},
		{"$response.body#/str == 'null'", true},
		{"$response.header.X == null", false},
		{"$response.header.X == 'null'", true},
		{"null == null", true},
		{"null", false},
		{"null || $statusCode == 200", true},
	}
	for _, tc := range cases {
		t.Run(tc.condition, func(t *testing.T) {
			for _, caches := range []*criterionCaches{nil, newCriterionCaches()} {
				ok, err := evaluateSimpleConditionString(tc.condition, ctx, caches)
				require.NoError(t, err)
				assert.Equal(t, tc.want, ok)
			}
		})
	}
}

// A malformed operand is reported before either side is evaluated, whether or
// not the condition is compiled.
func TestEvaluateCriterion_SingleComparisonParsesBothOperandsFirst(t *testing.T) {
	ctx := &expression.Context{Steps: map[string]*expression.StepContext{}}
	for _, condition := range []string{
		"$steps.lookup.outputs.x == $bad",
		"$bad == $steps.lookup.outputs.x",
	} {
		t.Run(condition, func(t *testing.T) {
			for _, caches := range []*criterionCaches{nil, newCriterionCaches()} {
				_, err := evaluateSimpleConditionString(condition, ctx, caches)
				require.ErrorContains(t, err, `unknown expression prefix: "$bad"`)
			}
		})
	}
}

func TestEvaluateCriterion_LoneOperandErrors(t *testing.T) {
	ctx := &expression.Context{Steps: map[string]*expression.StepContext{}}
	for condition, want := range map[string]string{
		"$bad":                    `unknown expression prefix: "$bad"`,
		"$steps.lookup.outputs.x": "lookup",
	} {
		for _, caches := range []*criterionCaches{nil, newCriterionCaches()} {
			_, err := evaluateSimpleConditionString(condition, ctx, caches)
			require.ErrorContains(t, err, want)
		}
	}
}

func TestEvaluateCriterion_NestingLimit(t *testing.T) {
	nested := func(depth int) string {
		return strings.Repeat("(", depth) + "true" + strings.Repeat(")", depth)
	}
	evaluate := func(condition string) (bool, error) {
		return EvaluateCriterion(&high.Criterion{Condition: condition}, &expression.Context{})
	}

	// Sibling groups do not add up, only nesting does.
	atLimit := nested(maxConditionNesting)
	ok, err := evaluate(atLimit + " && " + atLimit)
	require.NoError(t, err)
	assert.True(t, ok)

	_, err = evaluate(nested(maxConditionNesting + 1))
	require.ErrorContains(t, err, "nests parentheses deeper than 100")
}

func TestEvaluateCriterion_SimpleConditionWithContext(t *testing.T) {
	const either = "$statusCode == 200 || $statusCode == 201"
	// An engine evaluates context expressions through its own expression cache.
	engineCaches := NewEngine(nil, nil, nil).criterionCaches
	for _, tc := range []struct {
		condition string
		status    int
		want      bool
	}{
		{either, 200, true},
		{either, 201, true},
		{either, 500, false},
		{"$statusCode == 200", 200, true},
		{"($statusCode >= 200 && $statusCode < 300)", 204, true},
		// Bare values are still matched against the context value.
		{"200", 200, true},
		{"200", 500, false},
		// That includes boolean literals and expressions of only literals.
		{"true", 200, false},
		{"false", 200, false},
		{"(true)", 200, false},
		{"200 == 200", 500, false},
		{"f(x)", 200, false},
		{"== 200", 200, false},
		// A $ inside a string literal is not a runtime expression.
		{"'costs $5'", 200, false},
		{"'unterminated", 200, false},
	} {
		for _, caches := range []*criterionCaches{nil, newCriterionCaches(), engineCaches} {
			ok, err := evaluateCriterionImpl(
				&high.Criterion{Context: "$statusCode", Condition: tc.condition},
				&expression.Context{StatusCode: tc.status}, caches)
			require.NoError(t, err, tc.condition)
			assert.Equal(t, tc.want, ok, "%s with status %d", tc.condition, tc.status)
		}
	}
}

func TestEvaluateCriterion_SimpleContextMatchIgnoresCase(t *testing.T) {
	for condition, want := range map[string]bool{"get": true, "GET": true, "Get": true, "post": false} {
		ok, err := EvaluateCriterion(
			&high.Criterion{Context: "$method", Condition: condition},
			&expression.Context{Method: "GET"})
		require.NoError(t, err, condition)
		assert.Equal(t, want, ok, condition)
	}
}

func TestEvaluateCriterion_SimpleContextMatchesNull(t *testing.T) {
	ctx := &expression.Context{ResponseBody: yamlMapping(t, map[string]any{"v": nil})}
	for condition, want := range map[string]bool{"null": true, "<nil>": false, "0": false} {
		ok, err := EvaluateCriterion(
			&high.Criterion{Context: "$response.body#/v", Condition: condition}, ctx)
		require.NoError(t, err, condition)
		assert.Equal(t, want, ok, condition)
	}
}

func TestEvaluateCriterion_SimpleContextMatchesBooleanValue(t *testing.T) {
	for _, value := range []bool{true, false} {
		ctx := &expression.Context{Inputs: map[string]any{"active": value}}
		for _, condition := range []string{"true", "false"} {
			ok, err := EvaluateCriterion(&high.Criterion{Context: "$inputs.active", Condition: condition}, ctx)
			require.NoError(t, err)
			assert.Equal(t, condition == strconv.FormatBool(value), ok, "%s with %t", condition, value)
		}
	}
}

func TestEvaluateCriterion_SimpleConditionWithContextErrors(t *testing.T) {
	_, err := EvaluateCriterion(
		&high.Criterion{Context: "$statusCode", Condition: "$statusCode =="},
		&expression.Context{StatusCode: 200})
	require.Error(t, err)

	for _, caches := range []*criterionCaches{nil, newCriterionCaches()} {
		_, err = evaluateCriterionImpl(
			&high.Criterion{Context: "$statusCode", Condition: "$statusCode == 200 && $method == 'x"},
			&expression.Context{StatusCode: 200, Method: "x"}, caches)
		require.ErrorContains(t, err, "unterminated string")
	}

	_, err = EvaluateCriterion(
		&high.Criterion{Context: "$bad", Condition: "$statusCode == 200"},
		&expression.Context{StatusCode: 200})
	require.ErrorContains(t, err, "failed to evaluate context expression")
}

func TestCompareSimpleValues_NumericStrings(t *testing.T) {
	tests := []struct {
		name        string
		left, right any
		op          string
		want        bool
	}{
		{"string greater than number", "10", int64(9), ">", true},
		{"number greater than string", int64(10), "9", ">", true},
		{"two numeric strings are ordered as numbers", "10", "9", ">", true},
		{"string less or equal number", "2.5", 2.5, "<=", true},
		{"exponent", "1e3", int64(1000), "==", true},
		{"trailing zero", "10.0", int64(10), "==", true},
		{"string not equal number", "01", int64(1), "!=", false},
		{"two strings stay text for equality", "01", "1", "==", false},
		{"two strings stay text for inequality", "1.0", "1", "!=", true},
		{"large integers stay exact", "9007199254740993", int64(9007199254740992), "==", false},
		{"non numeric string is text", "abc", int64(9), "==", false},
		{"non numeric right side is text", int64(9), "abc", "<", true},
		{"infinity is text", "Inf", int64(9), "==", false},
		{"hex is text", "0x10", int64(16), "==", false},
		{"empty is text", "", int64(0), "==", false},
		{"malformed number is text", "1.2.3", int64(1), "==", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := compareSimpleValues(tc.left, tc.right, tc.op)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestCompareSimpleValues_NaN(t *testing.T) {
	for _, right := range []any{math.NaN(), int64(5), "5"} {
		for op, want := range map[string]bool{"==": false, "!=": true, "<": false, ">": false, "<=": false, ">=": false} {
			got, err := compareSimpleValues(math.NaN(), right, op)
			require.NoError(t, err)
			assert.Equal(t, want, got, "NaN %s %v", op, right)
		}
	}
}

func TestEvaluateCriterion_HeaderNameIgnoresCase(t *testing.T) {
	ctx := &expression.Context{ResponseHeaders: map[string]string{"X-Error": "true"}}
	for condition, want := range map[string]bool{
		"$response.header.x-error != 'true'": false,
		"$response.header.X-ERROR == 'true'": true,
	} {
		ok, err := EvaluateCriterion(&high.Criterion{Condition: condition}, ctx)
		require.NoError(t, err, condition)
		assert.Equal(t, want, ok, condition)
	}
}
