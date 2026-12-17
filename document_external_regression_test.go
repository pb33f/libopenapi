// Copyright 2026 Dave Shanley / Quobix
// SPDX-License-Identifier: MIT

package libopenapi

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pb33f/libopenapi/datamodel"
	"github.com/pb33f/testify/require"
)

func TestCompareNamedRootReportsSharedDeclarationOnce(t *testing.T) {
	for _, alias := range []bool{false, true} {
		for _, quick := range []bool{false, true} {
			t.Run(fmt.Sprintf("alias=%t/quick=%t", alias, quick), func(t *testing.T) {
				doc := func(limit int) Document {
					cfg := externalRegressionConfig(t, nil)
					cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
					cfg.UseSchemaQuickHash = quick
					source := fmt.Sprintf(`openapi: 3.1.0
info: {title: Stock, version: '1'}
paths:
  /order:
    post:
      requestBody:
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Order'}
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Stock'}
components:
  schemas:
    Order:
      description: Order with a %d character code
      allOf:
        - $ref: '#/components/schemas/Stock'
    Stock:
      type: object
      properties:
        code: {type: string, maxLength: %d}
`, limit, limit)
					if alias {
						source = strings.Replace(source, "    Stock:", "    Alias: {$ref: '#/components/schemas/Stock'}\n    Stock:", 1)
						source = strings.Replace(source, "- $ref: '#/components/schemas/Stock'", "- $ref: '#/components/schemas/Alias'", 1)
					}
					d, err := NewDocumentWithConfiguration([]byte(source), cfg)
					require.NoError(t, err)
					t.Cleanup(d.Release)
					return d
				}
				changes, err := CompareDocuments(doc(10), doc(8))
				require.NoError(t, err)
				require.Len(t, changes.GetAllChanges(), 2)
				require.Equal(t, 1, changes.TotalBreakingChanges())
				schemas := changes.ComponentsChanges.SchemaChanges
				require.Len(t, schemas["Order"].GetAllChanges(), 1)
				require.Equal(t, "description", schemas["Order"].GetAllChanges()[0].Property)
				change := schemas["Stock"].GetAllChanges()[0]
				require.Equal(t, "maxLength", change.Property)
				uses := change.GetUses()
				require.Len(t, uses, 2)
				require.True(t, uses[0].Breaking)
				refs := []string{"#/components/schemas/Order"}
				if alias {
					refs = append(refs, "#/components/schemas/Alias")
				}
				require.Equal(t, append(refs, "#/components/schemas/Stock"), uses[0].References)
				require.False(t, uses[1].Breaking)
				require.Equal(t, []string{"#/components/schemas/Stock"}, uses[1].References)
			})
		}
	}
}

func externalRegressionConfig(t *testing.T, files map[string]string) *datamodel.DocumentConfiguration {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0600))
	}
	return &datamodel.DocumentConfiguration{BasePath: dir, AllowFileReferences: true}
}

func TestCompareNamedRootItemSchemaAndPartialComponents(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprintf("partial=%t", partial), func(t *testing.T) {
			doc := func(n int) Document {
				cfg := externalRegressionConfig(t, nil)
				cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
				other, field := "", "itemSchema"
				if partial {
					other, field = "  examples: []\n", "schema"
				}
				source := fmt.Sprintf(`openapi: 3.2.0
info: {title: Stock, version: '1'}
paths:
  /item:
    post:
      requestBody:
        content:
          application/jsonl:
            example: item-%d
            %s: {$ref: '#/components/schemas/Stock'}
      responses:
        '200': {description: OK}
components:
%s  schemas:
    Stock:
      type: string
      maxLength: %d
`, n, field, other, n)
				d, err := NewDocumentWithConfiguration([]byte(source), cfg)
				require.NoError(t, err)
				t.Cleanup(d.Release)
				return d
			}
			changes, err := CompareDocuments(doc(10), doc(8))
			if partial {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.NotNil(t, changes)
			require.Len(t, changes.GetAllChanges(), 2)
			require.Equal(t, 1, changes.TotalBreakingChanges())
			var fields []string
			for _, change := range changes.GetAllChanges() {
				fields = append(fields, change.Property)
			}
			require.ElementsMatch(t, []string{"example", "maxLength"}, fields)
		})
	}
}

func TestCompareNamedRootMergedItemSchema(t *testing.T) {
	for _, quick := range []bool{false, true} {
		t.Run(fmt.Sprintf("quick=%t", quick), func(t *testing.T) {
			doc := func(example, values string) Document {
				cfg := externalRegressionConfig(t, nil)
				cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
				cfg.UseSchemaQuickHash = quick
				source := fmt.Sprintf(`openapi: 3.2.0
info: {title: Stock, version: '1'}
x-base: &base {type: string}
paths:
  /items:
    get:
      responses:
        '200':
          description: OK
          content:
            application/jsonl:
              example: %s
              itemSchema: {$ref: '#/components/schemas/Stock'}
components:
  schemas:
    Stock:
      <<: *base
      enum: [%s]
`, example, values)
				d, err := NewDocumentWithConfiguration([]byte(source), cfg)
				require.NoError(t, err)
				t.Cleanup(d.Release)
				return d
			}
			changes, err := CompareDocuments(doc("ready", "ready"), doc("late", "ready, late"))
			require.NoError(t, err)
			require.Len(t, changes.GetAllChanges(), 2)
			edits := changes.ComponentsChanges.SchemaChanges["Stock"].GetAllChanges()
			require.Len(t, edits, 1)
			require.Equal(t, "enum", edits[0].Property)
			uses := edits[0].GetUses()
			require.Len(t, uses, 1)
			use := uses[0]
			require.Equal(t, "/paths/~1items/get/responses/200/content/application~1jsonl/itemSchema", use.At)
			require.Equal(t, []string{"#/components/schemas/Stock"}, use.References)
			require.Equal(t, 13, *use.Context.OriginalLine)
			require.Equal(t, 13, *use.Context.NewLine)
			require.Equal(t, "output", use.Flow)
			require.Equal(t, "widened", use.Effect)
			require.True(t, use.Breaking)
			require.Equal(t, 1, changes.TotalBreakingChanges())
		})
	}
}

func TestCompareRetainedExternalSchema(t *testing.T) {
	const spec = `openapi: 3.1.0
info: {title: Rail, version: '1'}
paths:
  /bookings:
    get:
      responses:
        '200':
          description: Booking
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Booking'}
  /tickets:
    get:
      responses:
        '200':
          description: Ticket
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Ticket'}
components:
  schemas:
    Booking: {$ref: './booking.json'}
    Ticket:
      type: object
      properties:
        booking: {$ref: '#/components/schemas/Booking'}
`
	const booking = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://rail.example.com/booking.json",
  "type": "object",
  "required": ["seat"],
  "properties": {
    "seat": {"type": "string"}
  }
}`
	const ref = "./booking.json"
	direct := strings.ReplaceAll(spec, "#/components/schemas/Booking", ref)
	direct = strings.Replace(direct, "    Booking: {$ref: './booking.json'}\n", "", 1)
	for _, quick := range []bool{false, true} {
		doc := func(root, schema string) Document {
			cfg := externalRegressionConfig(t, map[string]string{"booking.json": schema})
			cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
			cfg.UseSchemaQuickHash = quick
			d, err := NewDocumentWithConfiguration([]byte(root), cfg)
			require.NoError(t, err)
			t.Cleanup(d.Release)
			return d
		}
		for _, tc := range []struct {
			name, root, schema, effect string
			uses, breaks               int
		}{
			{"component", spec, strings.Replace(booking, "string", "integer", 1), "replaced", 2, 1},
			{"direct and nested", direct, strings.Replace(booking, "string", "integer", 1), "replaced", 2, 1},
			{"repair", spec, strings.Replace(booking, `"seat":`, `"seatNumber": {"type": "integer"}, "seat":`, 1), "narrowed", 2, 0},
			{"unused", spec[:strings.Index(spec, "paths:")] + "paths: {}\n" + spec[strings.Index(spec, "components:\n"):], strings.Replace(booking, "string", "integer", 1), "", 0, 1},
		} {
			t.Run(fmt.Sprintf("%s/quick=%t", tc.name, quick), func(t *testing.T) {
				changes, err := CompareDocuments(doc(tc.root, booking), doc(tc.root, tc.schema))
				require.NoError(t, err)
				require.Equal(t, 1, changes.TotalChanges())
				require.Equal(t, tc.breaks, changes.TotalBreakingChanges())
				ch := changes.GetAllChanges()[0]
				require.Equal(t, "booking.json", filepath.Base(ch.Context.DocumentLocation))
				require.Len(t, ch.GetUses(), tc.uses)
				if tc.breaks != 0 {
					require.Equal(t, "type", ch.Property)
					require.Equal(t, "integer", ch.New)
					require.Equal(t, "$.properties.seat", ch.Path)
				} else {
					require.Equal(t, "seatNumber", ch.New)
				}
				for i, use := range ch.GetUses() {
					require.Equal(t, tc.effect, use.Effect)
					require.Equal(t, "output", use.Flow)
					require.Equal(t, tc.breaks != 0, use.Breaking)
					require.Equal(t, []int{11, 19}[i], *use.Context.NewLine)
					require.Equal(t, *use.Context.OriginalLine, *use.Context.NewLine)
					require.Contains(t, use.At, []string{"~1bookings/", "~1tickets/"}[i])
					want := []string{ref}
					if tc.root == spec {
						want = append([]string{"#/components/schemas/Booking"}, want...)
					}
					if i == 1 {
						want = append([]string{"#/components/schemas/Ticket"}, want...)
					}
					require.Equal(t, want, use.References)
				}
				same, err := CompareDocuments(doc(tc.root, booking), doc(tc.root, booking))
				require.NoError(t, err)
				require.Nil(t, same)
			})
		}
	}
}

func TestExternalFragmentsAndRefSpelling(t *testing.T) {
	const source = `openapi: 3.1.0
info: {title: Rail, version: '1'}
paths: {}
components:
  schemas:
    Seat: {$ref: './fields.yaml#/$defs/Seat'}
    Alias: {$ref: './fields.yaml#/$defs/Seat'}
    Ticket: {$ref: './fields.yaml#/$defs/Ticket'}
    Other: {$ref: './other.yaml#/$defs/Seat'}
`
	for _, quick := range []bool{false, true} {
		doc := func(api, typ string) Document {
			content := "$defs:\n  Seat: {type: " + typ + "}\n  Ticket: {type: " + typ + "}\n"
			cfg := externalRegressionConfig(t, map[string]string{"fields.yaml": content, "other.yaml": content})
			cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
			cfg.UseSchemaQuickHash = quick
			d, err := NewDocumentWithConfiguration([]byte(api), cfg)
			require.NoError(t, err)
			t.Cleanup(d.Release)
			return d
		}
		left := doc(source, "string")
		right := doc(strings.Replace(source, "./other.yaml", "other.yaml", 1), "integer")
		result, err := CompareDocuments(left, right)
		require.NoError(t, err)
		require.Equal(t, 4, result.TotalChanges())
		require.Equal(t, 3, result.TotalBreakingChanges())
		var names []string
		for _, edit := range result.GetAllChanges() {
			if edit.Property == "$ref" {
				require.Equal(t, "other.yaml#/$defs/Seat", edit.New)
				continue
			}
			require.Equal(t, "type", edit.Property)
			require.NotEmpty(t, edit.Path)
			names = append(names, edit.SchemaResource)
		}
		require.ElementsMatch(t, []string{"./fields.yaml#/$defs/Seat", "./fields.yaml#/$defs/Ticket", "other.yaml#/$defs/Seat"}, names)
	}
}

func TestTransitiveExternalSchemaComparison(t *testing.T) {
	const spec = `openapi: 3.1.0
info: {title: Rail, version: '1'}
paths:
  /bookings:
    get:
      responses:
        '200':
          description: Booking
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Booking'}
components:
  schemas:
    Booking: {$ref: './rail/booking.yaml'}
`
	for _, quick := range []bool{false, true} {
		doc := func(api, typ string) Document {
			cfg := externalRegressionConfig(t, map[string]string{
				"rail/booking.yaml": "type: object\nproperties:\n  data: {$ref: './fields.yaml'}\n",
				"rail/fields.yaml":  "type: object\nproperties:\n  seat: {type: " + typ + "}\n",
			})
			cfg.UseSchemaQuickHash = quick
			cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
			d, err := NewDocumentWithConfiguration([]byte(api), cfg)
			require.NoError(t, err)
			t.Cleanup(d.Release)
			return d
		}
		for _, extra := range []string{"", "    Fields: {$ref: './rail/fields.yaml'}\n", "    Seat: {$ref: './rail/fields.yaml#/properties/seat'}\n"} {
			changes, err := CompareDocuments(doc(spec+extra, "string"), doc(spec+extra, "integer"))
			require.NoError(t, err)
			require.Equal(t, 1, changes.TotalChanges(), "quick %v %s", quick, extra)
			ch := changes.GetAllChanges()[0]
			require.Equal(t, "fields.yaml", filepath.Base(ch.Context.DocumentLocation))
			require.Contains(t, ch.SchemaResource, "rail/fields.yaml")
			require.Equal(t, "$.properties.seat", ch.Path)
			require.Len(t, ch.GetUses(), 1)
			require.Equal(t, []string{"#/components/schemas/Booking", "./rail/booking.yaml", "./fields.yaml"}, ch.GetUses()[0].References)
		}
		renamed := strings.Replace(spec, "./rail/booking.yaml", "rail/booking.yaml", 1)
		changes, err := CompareDocuments(doc(spec, "integer"), doc(renamed, "integer"))
		require.NoError(t, err)
		require.Equal(t, 1, changes.TotalChanges())
		require.Equal(t, "$ref", changes.GetAllChanges()[0].Property)
	}
}

func TestExternalSchemaEditPaths(t *testing.T) {
	const spec = `openapi: 3.1.0
info: {title: Rail, version: '1'}
paths:
  /bookings:
    get:
      responses:
        '200':
          description: Booking
          content:
            application/json:
              schema: {$ref: './booking.yaml'}
`
	const schema = `type: object
properties:
  first: {enum: [a, b]}
  last: {enum: [a, b]}
  outbound: {$ref: '#/$defs/Seat'}
  inbound: {$ref: '#/$defs/Seat'}
  traveller:
    type: object
    properties: {name: {type: string}}
    required: [name]
$defs:
  Seat: {type: string}
  Unused: {type: boolean}
`
	for _, quick := range []bool{false, true} {
		doc := func(content string) Document {
			cfg := externalRegressionConfig(t, map[string]string{"booking.yaml": content})
			cfg.UseSchemaQuickHash = quick
			cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
			d, err := NewDocumentWithConfiguration([]byte(spec), cfg)
			require.NoError(t, err)
			t.Cleanup(d.Release)
			return d
		}
		for _, tc := range []struct {
			old, new string
			count    int
		}{
			{"[a, b]", "[a]", 2},
			{"Seat: {type: string}", "Seat: {type: integer}", 1},
			{"required: [name]", "required: []", 1},
			{"Unused: {type: boolean}", "Unused: {type: number}", 0},
		} {
			changes, err := CompareDocuments(doc(schema), doc(strings.ReplaceAll(schema, tc.old, tc.new)))
			require.NoError(t, err)
			require.Equal(t, tc.count, changes.TotalChanges(), "%s quick=%t", tc.old, quick)
			var paths []string
			for _, ch := range changes.GetAllChanges() {
				require.Len(t, ch.GetUses(), 1)
				switch ch.Property {
				case "type":
					require.Contains(t, ch.Path, "Seat")
					require.Equal(t, []string{"./booking.yaml", "#/$defs/Seat"}, ch.GetUses()[0].References)
				case "required":
					require.Contains(t, ch.Path, "traveller")
				case "enum":
					paths = append(paths, ch.Path)
				default:
					t.Fatalf("unexpected %s", ch.Property)
				}
			}
			if tc.count == 2 {
				require.ElementsMatch(t, []string{"$.properties.first", "$.properties.last"}, paths)
			}
		}
	}
}

func TestExternalStreamItemWithAliasedDefinition(t *testing.T) {
	const api = `openapi: 3.2.0
info: {title: Live departures, version: '1'}
paths:
  /stream:
    get:
      responses:
        '200':
          description: Departures
          content:
            text/event-stream:
              itemSchema: {$ref: './stream.yaml'}
`
	for _, quick := range []bool{false, true} {
		doc := func(typ string) Document {
			cfg := externalRegressionConfig(t, map[string]string{
				"stream.yaml": "type: object\nproperties:\n  event: {$ref: '#/$defs/Event'}\n$defs:\n  Event: {$ref: './event.yaml'}\n",
				"event.yaml":  "type: object\nproperties:\n  seat: {type: " + typ + "}\n",
			})
			cfg.UseSchemaQuickHash = quick
			cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
			d, err := NewDocumentWithConfiguration([]byte(api), cfg)
			require.NoError(t, err)
			t.Cleanup(d.Release)
			return d
		}
		result, err := CompareDocuments(doc("string"), doc("integer"))
		require.NoError(t, err)
		require.Equal(t, 1, result.TotalChanges())
		ch := result.GetAllChanges()[0]
		require.Equal(t, "event.yaml", filepath.Base(ch.Context.DocumentLocation))
		require.Equal(t, "$.properties.seat", ch.Path)
		require.Len(t, ch.GetUses(), 1)
		require.Contains(t, ch.GetUses()[0].At, "/itemSchema")
		require.Equal(t, []string{"./stream.yaml", "#/$defs/Event", "./event.yaml"}, ch.GetUses()[0].References)
	}
}

func TestDirectExternalOperationComponent(t *testing.T) {
	const api = `openapi: 3.0.3
info: {title: Pets, version: '1'}
paths:
  /pets:
    get:
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: './pet.yaml#/components/schemas/Pet'
`
	const component = `components:
  schemas:
    Pet:
      type: object
      required: [id]
      properties: {id: {type: integer}}
`
	for _, quick := range []bool{false, true} {
		doc := func(spec, file string) Document {
			cfg := externalRegressionConfig(t, map[string]string{"pet.yaml": file})
			cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
			cfg.UseSchemaQuickHash = quick
			d, err := NewDocumentWithConfiguration([]byte(spec), cfg)
			require.NoError(t, err)
			t.Cleanup(d.Release)
			return d
		}
		both := api + strings.Replace(api[strings.Index(api, "  /pets:"):], "/pets", "/adoptions", 1)
		for _, spec := range []string{api, both} {
			updated := strings.Replace(component, "[id]", "[id, name]", 1)
			updated = strings.Replace(updated, "integer}}", "integer}, name: {type: string}}", 1)
			result, err := CompareDocuments(doc(spec, component), doc(spec, updated))
			require.NoError(t, err)
			require.Equal(t, 2, result.TotalChanges())
			require.Equal(t, 1, result.TotalBreakingChanges())
			for _, edit := range result.GetAllChanges() {
				require.Equal(t, "pet.yaml", filepath.Base(edit.Context.DocumentLocation))
				require.Len(t, edit.GetUses(), strings.Count(spec, "$ref"))
			}
			if spec == both {
				require.Len(t, result.ExternalSchemaChanges, 1)
			} else if quick {
				// Existing clients render direct external components under
				// their operation when the path comparison visits the proxy.
				require.NotNil(t, result.PathsChanges)
				require.Equal(t, 2, result.PathsChanges.TotalChanges())
				require.Empty(t, result.ExternalSchemaChanges)
				for _, edit := range result.PathsChanges.GetAllChanges() {
					require.Empty(t, edit.SchemaResource)
					require.Equal(t, []string{"./pet.yaml#/components/schemas/Pet"}, edit.GetUses()[0].References)
				}
			}
		}
	}
}

func TestSchemaExampleReferencesAreData(t *testing.T) {
	const api = `openapi: 3.1.0
info: {title: Ledger, version: '1'}
paths:
  /ledger:
    post:
      requestBody:
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Entry'}
            examples:
              live: {$ref: '#/components/examples/Entry'}
      responses: {'204': {description: saved}}
components:
  examples:
    Entry: {value: {amount: 10}}
  schemas:
    Entry:
      type: object
      examples:
        - {$ref: 'account.json'}
        - {nested: [{$ref: 'missing.json'}]}
`
	for _, quick := range []bool{false, true} {
		build := func(name string) Document {
			cfg := externalRegressionConfig(t, nil)
			cfg.UseSchemaQuickHash = quick
			cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
			d, err := NewDocumentWithConfiguration([]byte(strings.Replace(api, "account.json", name, 1)), cfg)
			require.NoError(t, err)
			t.Cleanup(d.Release)
			return d
		}
		changes, err := CompareDocuments(build("before.json"), build("after.json"))
		require.NoError(t, err)
		require.NotNil(t, changes)
		require.Equal(t, 1, changes.TotalChanges())
		edit := changes.GetAllChanges()[0]
		require.False(t, edit.Breaking)
		require.Empty(t, edit.GetUses())
		require.Equal(t, "examples", edit.Property)
		require.Contains(t, edit.OriginalEncoded, "before.json")
		require.Contains(t, edit.NewEncoded, "after.json")
		require.Equal(t, *edit.Context.OriginalLine, *edit.Context.NewLine)
		same, err := CompareDocuments(build("same.json"), build("same.json"))
		require.NoError(t, err)
		require.Nil(t, same)
	}
}

func TestInlineSchemaExamplesDoNotHideConstraints(t *testing.T) {
	const api = `openapi: 3.1.0
info: {title: Checkout, version: '1'}
paths:
  /checkout:
    post:
      parameters:
        - name: page
          in: query
          schema: {examples: [1, {$ref: 'page.json'}]}
      requestBody:
        content:
          application/json:
            schema: {maximum: %d, examples: [%s, {$ref: 'amount.json'}]}
      responses:
        '200':
          description: saved
          headers:
            RateLimit:
              schema: {examples: [10, {$ref: 'rate.json'}]}
`
	for _, quick := range []bool{false, true} {
		build := func(limit int, example string) Document {
			cfg := externalRegressionConfig(t, nil)
			cfg.UseSchemaQuickHash = quick
			cfg.SpecFilePath = filepath.Join(cfg.BasePath, "api.yaml")
			d, err := NewDocumentWithConfiguration([]byte(fmt.Sprintf(api, limit, example)), cfg)
			require.NoError(t, err)
			t.Cleanup(d.Release)
			return d
		}
		changes, err := CompareDocuments(build(10, `"1"`), build(9, "1"))
		require.NoError(t, err)
		require.NotNil(t, changes)
		require.Equal(t, 2, changes.TotalChanges())
		require.Equal(t, 1, changes.TotalBreakingChanges())
		for _, c := range changes.GetAllChanges() {
			switch c.Property {
			case "examples":
				require.False(t, c.Breaking)
				require.Equal(t, `"1"`, c.OriginalEncoded)
				require.Equal(t, "1", c.NewEncoded)
			case "maximum":
				require.True(t, c.Breaking)
				require.Len(t, c.GetUses(), 1)
			default:
				t.Fatalf("unexpected property %s", c.Property)
			}
		}
	}
}
