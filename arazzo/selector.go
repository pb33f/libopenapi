// Copyright 2022-2026 Princess Beef Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package arazzo

import (
	"fmt"
	"regexp"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/arazzo/expression"
	high "github.com/pb33f/libopenapi/datamodel/high/arazzo"
)

var jsonPointerRegex = regexp.MustCompile(`^(/([^~]|~[01])*)*$`)

func outputSupported(output *high.OutputValue) bool {
	if output.IsExpression() {
		return true
	}
	selector, ok := output.GetSelector()
	return ok && selectorSupported(selector)
}

func selectorSupported(selector *high.Selector) bool {
	version := ""
	if selector.ExpressionType != nil {
		version = selector.ExpressionType.Version
	}
	switch selector.GetEffectiveType() {
	case "jsonpath":
		return version == "" || version == string(criterionJSONPathRFC9535)
	case "jsonpointer":
		return version == "" || version == "rfc6901"
	default:
		return false
	}
}

func (e *Engine) checkSelector(selector *high.Selector) error {
	if !selectorSupported(selector) {
		return ErrUnsupportedSelectorOutput
	}
	raw := selector.Selector
	if selector.GetEffectiveType() == "jsonpointer" {
		if !jsonPointerRegex.MatchString(raw) {
			return fmt.Errorf("invalid JSON pointer %q", raw)
		}
		return nil
	}
	if _, err := compileCriterionJSONPath(raw, criterionJSONPathRFC9535, e.criterionCaches); err != nil {
		return fmt.Errorf("invalid jsonpath %q: %w", raw, err)
	}
	return nil
}

func (e *Engine) evaluateOutputValue(output *high.OutputValue, exprCtx *expression.Context) (any, error) {
	if selector, ok := output.GetSelector(); ok {
		return e.evaluateSelector(selector, exprCtx)
	}
	expressionValue, _ := output.GetExpression()
	return e.evaluateStringValue(expressionValue, exprCtx)
}

func (e *Engine) evaluateSelector(selector *high.Selector, exprCtx *expression.Context) (any, error) {
	value, err := e.evaluateStringValue(selector.Context, exprCtx)
	if err != nil {
		return nil, fmt.Errorf("failed to evaluate selector context %q: %w", selector.Context, err)
	}
	root, err := toYAMLNode(value)
	if err != nil {
		return nil, fmt.Errorf("failed to prepare selector context %q: %w", selector.Context, err)
	}
	if root == nil {
		return nil, fmt.Errorf("selector context %q has no value", selector.Context)
	}

	if selector.GetEffectiveType() == "jsonpointer" {
		return expression.ResolvePointer(root, selector.Selector)
	}

	path, err := compileCriterionJSONPath(selector.Selector, criterionJSONPathRFC9535, e.criterionCaches)
	if err != nil {
		return nil, fmt.Errorf("invalid jsonpath %q: %w", selector.Selector, err)
	}
	matches := path.Query(root)
	if path.IsSingular() {
		if len(matches) == 0 {
			return nil, fmt.Errorf("jsonpath %q matched nothing", selector.Selector)
		}
		return expression.NodeValue(matches[0]), nil
	}
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: matches}, nil
}
