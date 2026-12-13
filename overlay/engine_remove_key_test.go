// Copyright 2022-2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package overlay

import (
	"testing"

	"github.com/pb33f/go-yaml"
	highoverlay "github.com/pb33f/libopenapi/datamodel/high/overlay"
)

func TestApply_RemoveMappingKeyViaPropertyNameExtension(t *testing.T) {
	doc := []byte("openapi: 3.1.0\ninfo:\n  title: Demo\n  summary: Short\n  version: 1.0.0\n")

	cases := []struct {
		name     string
		doc      []byte
		target   string
		wantKeys map[string]string
	}{
		{
			name:     "first key (even index 0)",
			doc:      doc,
			target:   "$.info.title~",
			wantKeys: map[string]string{"summary": "Short", "version": "1.0.0"},
		},
		{
			name:     "middle key (even index 2)",
			doc:      doc,
			target:   "$.info.summary~",
			wantKeys: map[string]string{"title": "Demo", "version": "1.0.0"},
		},
		{
			name:     "last key (even index len-2)",
			doc:      doc,
			target:   "$.info.version~",
			wantKeys: map[string]string{"title": "Demo", "summary": "Short"},
		},
		{
			name:     "single-key mapping",
			doc:      []byte("openapi: 3.1.0\ninfo:\n  title: Only\n"),
			target:   "$.info.title~",
			wantKeys: map[string]string{},
		},
		{
			name:     "value node (odd index regression)",
			doc:      doc,
			target:   "$.info.summary",
			wantKeys: map[string]string{"title": "Demo", "version": "1.0.0"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ov := &highoverlay.Overlay{
				Overlay: "1.0.0",
				Info:    &highoverlay.Info{Title: tc.name, Version: "1.0.0"},
				Actions: []*highoverlay.Action{{Target: tc.target, Remove: true}},
			}
			res, err := Apply(tc.doc, ov)
			if err != nil {
				t.Fatalf("Apply failed: %v", err)
			}
			var parsed struct {
				OpenAPI string            `yaml:"openapi"`
				Info    map[string]string `yaml:"info"`
			}
			if err := yaml.Unmarshal(res.Bytes, &parsed); err != nil {
				t.Fatalf("result is not valid YAML: %v\n%s", err, string(res.Bytes))
			}
			if len(parsed.Info) != len(tc.wantKeys) {
				t.Fatalf("info = %v, want %v", parsed.Info, tc.wantKeys)
			}
			for k, v := range tc.wantKeys {
				if parsed.Info[k] != v {
					t.Fatalf("info[%q] = %q, want %q", k, parsed.Info[k], v)
				}
			}
		})
	}
}
