// Copyright 2022-2025 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package libopenapi

import (
	"bytes"
	gocontext "context"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel"
	highoverlay "github.com/pb33f/libopenapi/datamodel/high/overlay"
	"github.com/pb33f/libopenapi/datamodel/low"
	lowoverlay "github.com/pb33f/libopenapi/datamodel/low/overlay"
	"github.com/pb33f/libopenapi/overlay"
)

// OverlayResult contains the result of applying an overlay to a target document.
type OverlayResult struct {
	// Bytes raw YAML bytes of the modified document after the overlay has been applied.
	Bytes []byte

	// OverlayDocument is the modified document, ready to have a model built from it.
	// The document is created using the same configuration as the input document
	// (for ApplyOverlay and ApplyOverlayFromBytes), or with a default configuration
	// (for ApplyOverlayToSpecBytes and ApplyOverlayFromBytesToSpecBytes).
	OverlayDocument Document

	// Warnings that occurred during overlay application.
	Warnings []*overlay.Warning
}

// NewOverlayDocument creates a new overlay document from the provided bytes.
// The overlay document can then be applied to a target OpenAPI document using ApplyOverlay.
func NewOverlayDocument(overlayBytes []byte) (*highoverlay.Overlay, error) {
	if len(bytes.TrimSpace(overlayBytes)) == 0 {
		return nil, overlay.ErrInvalidOverlay
	}

	var node yaml.Node
	if err := yaml.Unmarshal(overlayBytes, &node); err != nil {
		return nil, err
	}

	if len(node.Content) == 0 {
		return nil, overlay.ErrInvalidOverlay
	}

	var lowOv lowoverlay.Overlay
	if err := low.BuildModel(node.Content[0], &lowOv); err != nil {
		return nil, err
	}

	if err := lowOv.Build(gocontext.Background(), nil, node.Content[0], nil); err != nil {
		return nil, err
	}

	return highoverlay.NewOverlay(&lowOv), nil
}

// ApplyOverlay applies the overlay to the target document and returns the modified document.
// This is the primary entry point for an overlay application when working with Document objects.
//
// The returned OverlayDocument uses the same configuration as the input document.
func ApplyOverlay(document Document, ov *highoverlay.Overlay) (*OverlayResult, error) {
	return ApplyOverlayWithContext(gocontext.Background(), document, ov)
}

// ApplyOverlayWithContext is ApplyOverlay, but applying the overlay stops when ctx is done.
// Use it with a deadline for an overlay that comes from somebody else, because the paths in
// one can take hours to run.
func ApplyOverlayWithContext(ctx gocontext.Context, document Document, ov *highoverlay.Overlay) (*OverlayResult, error) {
	specBytes := document.GetSpecInfo().SpecBytes
	if specBytes == nil {
		return nil, overlay.ErrNoTargetDocument
	}

	result, err := overlay.ApplyWithContext(ctx, *specBytes, ov)
	if err != nil {
		return nil, err
	}

	newDoc, err := NewDocumentWithConfiguration(result.Bytes, document.GetConfiguration())
	if err != nil {
		return nil, err
	}

	return &OverlayResult{
		Bytes:           result.Bytes,
		OverlayDocument: newDoc,
		Warnings:        result.Warnings,
	}, nil
}

// ApplyOverlayFromBytes applies an overlay (provided as bytes) to the target document.
// This is a convenience function when you have a Document but the overlay as raw bytes.
//
// The returned OverlayDocument uses the same configuration as the input document.
func ApplyOverlayFromBytes(document Document, overlayBytes []byte) (*OverlayResult, error) {
	return ApplyOverlayFromBytesWithContext(gocontext.Background(), document, overlayBytes)
}

// ApplyOverlayFromBytesWithContext is ApplyOverlayFromBytes, but applying the overlay stops
// when ctx is done. See ApplyOverlayWithContext.
func ApplyOverlayFromBytesWithContext(ctx gocontext.Context, document Document, overlayBytes []byte) (*OverlayResult, error) {
	ov, err := NewOverlayDocument(overlayBytes)
	if err != nil {
		return nil, err
	}
	return ApplyOverlayWithContext(ctx, document, ov)
}

// ApplyOverlayToSpecBytes applies the overlay to the target document bytes.
// Use this when you have raw spec bytes and a parsed Overlay object.
//
// The returned OverlayDocument uses a default document configuration.
func ApplyOverlayToSpecBytes(docBytes []byte, ov *highoverlay.Overlay) (*OverlayResult, error) {
	return ApplyOverlayToSpecBytesWithContext(gocontext.Background(), docBytes, ov)
}

// ApplyOverlayToSpecBytesWithContext is ApplyOverlayToSpecBytes, but applying the overlay
// stops when ctx is done. See ApplyOverlayWithContext.
func ApplyOverlayToSpecBytesWithContext(ctx gocontext.Context, docBytes []byte, ov *highoverlay.Overlay) (*OverlayResult, error) {
	return applyOverlayToBytesWithConfig(ctx, docBytes, ov, nil)
}

// ApplyOverlayFromBytesToSpecBytes applies an overlay to target document bytes,
// where both the overlay and target document are provided as raw bytes.
// This is the most convenient function when you don't need to configure either document.
//
// The returned OverlayDocument uses a default document configuration.
func ApplyOverlayFromBytesToSpecBytes(docBytes, overlayBytes []byte) (*OverlayResult, error) {
	return ApplyOverlayFromBytesToSpecBytesWithContext(gocontext.Background(), docBytes, overlayBytes)
}

// ApplyOverlayFromBytesToSpecBytesWithContext is ApplyOverlayFromBytesToSpecBytes, but
// applying the overlay stops when ctx is done. See ApplyOverlayWithContext.
func ApplyOverlayFromBytesToSpecBytesWithContext(ctx gocontext.Context, docBytes, overlayBytes []byte) (*OverlayResult, error) {
	ov, err := NewOverlayDocument(overlayBytes)
	if err != nil {
		return nil, err
	}
	return applyOverlayToBytesWithConfig(ctx, docBytes, ov, nil)
}

// applyOverlayToBytesWithConfig is the internal function that applies the overlay to bytes
// and creates a Document with the specified configuration (nil for default).
func applyOverlayToBytesWithConfig(ctx gocontext.Context, targetBytes []byte, ov *highoverlay.Overlay, config *datamodel.DocumentConfiguration) (*OverlayResult, error) {
	result, err := overlay.ApplyWithContext(ctx, targetBytes, ov)
	if err != nil {
		return nil, err
	}

	newDoc, err := NewDocumentWithConfiguration(result.Bytes, config)
	if err != nil {
		return nil, err
	}

	return &OverlayResult{
		Bytes:           result.Bytes,
		OverlayDocument: newDoc,
		Warnings:        result.Warnings,
	}, nil
}
