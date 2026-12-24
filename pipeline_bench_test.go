// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package libopenapi_test

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"testing"

	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi/bundler"
	"github.com/pb33f/libopenapi/datamodel"
	"github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/pb33f/testify/require"
)

// Pipeline benchmarks exercise the full public entry points against large, real-world specifications.
// Each benchmark also reports "retained-B/op": the live heap left behind by one iteration's result after a
// forced GC, which is the memory a long-lived consumer pays to hold the model.

func pipelineSpec(b testing.TB, path string) []byte {
	b.Helper()
	spec, err := os.ReadFile(path)
	if err != nil {
		b.Fatalf("read %s: %v", path, err)
	}
	return spec
}

func pipelineConfig() *datamodel.DocumentConfiguration {
	return &datamodel.DocumentConfiguration{
		IgnorePolymorphicCircularReferences: true,
		IgnoreArrayCircularReferences:       true,
		// keep resolution errors out of the benchmark output, where they break benchstat parsing.
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func heapInUse() uint64 {
	runtime.GC()
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.HeapAlloc
}

func benchmarkPipelineV3(b *testing.B, path string) {
	spec := pipelineSpec(b, path)
	b.ReportAllocs()
	b.ResetTimer()
	var keep any
	for i := 0; i < b.N; i++ {
		doc, err := libopenapi.NewDocumentWithConfiguration(spec, pipelineConfig())
		if err != nil {
			b.Fatal(err)
		}
		m, _ := doc.BuildV3Model()
		if m == nil {
			b.Fatal("nil model")
		}
		keep = m
	}
	b.StopTimer()
	keep = nil
	before := heapInUse()
	doc, _ := libopenapi.NewDocumentWithConfiguration(spec, pipelineConfig())
	m, _ := doc.BuildV3Model()
	keep = m
	after := heapInUse()
	runtime.KeepAlive(keep)
	runtime.KeepAlive(doc)
	b.ReportMetric(float64(after-before), "retained-B/op")
}

func benchmarkPipelineV2(b *testing.B, path string) {
	spec := pipelineSpec(b, path)
	b.ReportAllocs()
	b.ResetTimer()
	var keep any
	for i := 0; i < b.N; i++ {
		doc, err := libopenapi.NewDocumentWithConfiguration(spec, pipelineConfig())
		if err != nil {
			b.Fatal(err)
		}
		m, _ := doc.BuildV2Model()
		if m == nil {
			b.Fatal("nil model")
		}
		keep = m
	}
	b.StopTimer()
	keep = nil
	before := heapInUse()
	doc, _ := libopenapi.NewDocumentWithConfiguration(spec, pipelineConfig())
	m, _ := doc.BuildV2Model()
	keep = m
	after := heapInUse()
	runtime.KeepAlive(keep)
	runtime.KeepAlive(doc)
	b.ReportMetric(float64(after-before), "retained-B/op")
}

func BenchmarkPipeline_BuildV3_Stripe(b *testing.B) { benchmarkPipelineV3(b, "test_specs/stripe.yaml") }
func BenchmarkPipeline_BuildV3_DocuSign(b *testing.B) {
	benchmarkPipelineV3(b, "test_specs/docusignv3.1.json")
}
func BenchmarkPipeline_BuildV3_Asana(b *testing.B) { benchmarkPipelineV3(b, "test_specs/asana.yaml") }
func BenchmarkPipeline_BuildV2_K8s(b *testing.B)   { benchmarkPipelineV2(b, "test_specs/k8s.json") }
func BenchmarkPipeline_BuildV2_Xsoar(b *testing.B) { benchmarkPipelineV2(b, "test_specs/xsoar.json") }

func BenchmarkPipeline_Render_Stripe(b *testing.B) {
	spec := pipelineSpec(b, "test_specs/stripe.yaml")
	doc, err := libopenapi.NewDocumentWithConfiguration(spec, pipelineConfig())
	if err != nil {
		b.Fatal(err)
	}
	if m, _ := doc.BuildV3Model(); m == nil {
		b.Fatal("nil model")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, rErr := doc.Render()
		if rErr != nil || len(out) == 0 {
			b.Fatal(rErr)
		}
	}
}

func BenchmarkPipeline_Render_DocuSignJSON(b *testing.B) {
	spec := pipelineSpec(b, "test_specs/docusignv3.1.json")
	doc, err := libopenapi.NewDocumentWithConfiguration(spec, pipelineConfig())
	if err != nil {
		b.Fatal(err)
	}
	if m, _ := doc.BuildV3Model(); m == nil {
		b.Fatal("nil model")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, rErr := doc.Render()
		if rErr != nil || len(out) == 0 {
			b.Fatal(rErr)
		}
	}
}

func stripeComparisonPair(t testing.TB) ([]byte, []byte) {
	t.Helper()
	left := pipelineSpec(t, "test_specs/stripe.yaml")
	// Match the same four multiline required lists after a Windows checkout.
	left = bytes.ReplaceAll(left, []byte("\r\n"), []byte("\n"))
	right := bytes.Replace(left, []byte("type: string"), []byte("type: integer"), 200)
	right = bytes.Replace(right, []byte("nullable: true"), []byte("nullable: false"), 300)
	right = bytes.Replace(right, []byte("      required:\n        - id\n        - object\n"),
		[]byte("      required:\n        - id\n        - object\n        - livemode\n"), 100)
	return left, right
}

// All changed fields in this benchmark are outputs.
// Replacing a string with an integer breaks the contract. Removing null or
// requiring a field cannot widen the response, even at a shared alternative.
func TestPipelineCompareStripe(t *testing.T) {
	left, right := stripeComparisonPair(t)
	doc := func(spec []byte) libopenapi.Document {
		d, err := libopenapi.NewDocumentWithConfiguration(spec, pipelineConfig())
		require.NoError(t, err)
		t.Cleanup(d.Release)
		return d
	}
	result, err := libopenapi.CompareDocuments(doc(left), doc(right))
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 504, result.TotalChanges())
	require.Equal(t, 200, result.TotalBreakingChanges())
	fields := make(map[string]int)
	effects := make(map[[2]string]int)
	sites := make(map[string]bool)
	for _, change := range result.GetAllChanges() {
		fields[change.Property]++
		breaks := change.Property == "type"
		require.Equal(t, breaks, change.Breaking)
		uses := change.GetUses()
		require.NotEmpty(t, uses)
		clear(sites)
		for _, u := range uses {
			if u.At == "" || sites[u.At] || u.Flow != "output" || u.Breaking != breaks ||
				u.Context == nil || u.Context.OriginalLine == nil || u.Context.NewLine == nil ||
				u.Context.OriginalColumn == nil || u.Context.NewColumn == nil {
				t.Fatalf("invalid or repeated %s use at %q", change.Property, u.At)
			}
			sites[u.At] = true
			effects[[2]string{change.Property, u.Effect}]++
		}
	}
	require.Equal(t, map[string]int{"type": 200, "nullable": 300, "required": 4}, fields)
	require.Equal(t, map[[2]string]int{
		{"type", "replaced"}:      121_073,
		{"nullable", "narrowed"}:  119_869,
		{"nullable", "unchanged"}: 37_289,
		{"required", "narrowed"}:  2_371,
	}, effects)
}

func BenchmarkPipeline_Compare_Stripe(b *testing.B) {
	left, right := stripeComparisonPair(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l, err := libopenapi.NewDocumentWithConfiguration(left, pipelineConfig())
		if err != nil {
			b.Fatal(err)
		}
		r, err := libopenapi.NewDocumentWithConfiguration(right, pipelineConfig())
		if err != nil {
			b.Fatal(err)
		}
		changes, _ := libopenapi.CompareDocuments(l, r)
		if changes == nil {
			b.Fatal("no changes")
		}
	}
}

func BenchmarkPipeline_Bundle_Stripe(b *testing.B) {
	spec := pipelineSpec(b, "test_specs/stripe.yaml")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, _ := bundler.BundleBytes(spec, pipelineConfig())
		if len(out) == 0 {
			b.Fatal("empty bundle")
		}
	}
}

// BenchmarkPipeline_RenderSchemasInline_Stripe renders every component schema inline in validation mode,
// the way request/response validators compile schemas.
func BenchmarkPipeline_RenderSchemasInline_Stripe(b *testing.B) {
	spec := pipelineSpec(b, "test_specs/stripe.yaml")
	doc, err := libopenapi.NewDocumentWithConfiguration(spec, pipelineConfig())
	if err != nil {
		b.Fatal(err)
	}
	m, _ := doc.BuildV3Model()
	if m == nil {
		b.Fatal("nil model")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, proxy := range m.Model.Components.Schemas.FromOldest() {
			if _, rErr := proxy.Schema().RenderInlineWithContext(base.NewInlineRenderContextForValidation()); rErr != nil {
				b.Fatal(rErr)
			}
		}
	}
}

// BenchmarkCompareWideUnion changes one sibling, leaving the union intact.
// Each branch can overlap the others but requires a different field.
func BenchmarkCompareWideUnion(b *testing.B) {
	for _, kind := range []string{"oneOf", "anyOf"} {
		for _, width := range []int{128, 512, 1024} {
			b.Run(fmt.Sprintf("%s/%d", kind, width), func(b *testing.B) {
				var branches bytes.Buffer
				for i := 0; i < width; i++ {
					if i != 0 {
						branches.WriteByte(',')
					}
					fmt.Fprintf(&branches, `{"type":"object","required":["key%d"],"properties":{"key%d":{"type":"string"}}}`, i, i)
				}
				before := fmt.Appendf(nil, `{"openapi":"3.1.0","info":{"title":"events","version":"1"},"paths":{"/events":{"post":{"responses":{"204":{"description":"ok"}},"requestBody":{"content":{"application/json":{"schema":{"type":"object","properties":{"id":{"type":"string","minLength":1},"payload":{"%s":[%s]}}}}}}}}}}`, kind, branches.Bytes())
				after := bytes.Replace(before, []byte(`"minLength":1`), []byte(`"minLength":2`), 1)
				b.ReportAllocs()
				for b.Loop() {
					left, err := libopenapi.NewDocument(before)
					require.NoError(b, err)
					right, err := libopenapi.NewDocument(after)
					require.NoError(b, err)
					diff, err := libopenapi.CompareDocuments(left, right)
					require.NoError(b, err)
					require.Equal(b, 1, diff.TotalBreakingChanges())
					require.Len(b, diff.GetAllChanges()[0].GetUses(), 1)
					left.Release()
					right.Release()
				}
			})
		}
	}
}
