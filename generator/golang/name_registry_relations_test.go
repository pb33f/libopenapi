// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package golang

import (
	"testing"

	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/pb33f/libopenapi/orderedmap"
)

func TestNameRelationsMatchEitherStart(t *testing.T) {
	rendered := orderedmap.New[string, *highbase.SchemaProxy]()
	rendered.Set("Job", nil)
	rendered.Set("TaskRun", nil)
	relations := newNameRelations(NewGenerator(), rendered)
	for name, related := range map[string]bool{"Jo": true, "Job": true, "JobOrigin": true, "TaskRunOrigin": true, "Task": true, "Other": false, "Jab": false} {
		if got := relations.prefixes(name); got != related {
			t.Errorf("prefixes(%q) = %v, want %v", name, got, related)
		}
	}
	resolved := NewGenerator(WithTypeNameResolver(func(name string) string {
		if name == "page-item" {
			return "PageItemModel"
		}
		return ""
	}))
	if resolved.resolvedName("page-item") != "PageItemModel" || resolved.resolvedName("job_run") != "JobRun" {
		t.Fatal("resolvedName did not use the resolver first")
	}
}
