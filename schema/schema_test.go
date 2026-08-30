package schema_test

import (
	"testing"

	scorium "github.com/Scorium-lang/scorium-go"
	"github.com/Scorium-lang/scorium-go/schema"
)

func evalSource(t *testing.T, src string) []scorium.Entry {
	t.Helper()
	doc, err := scorium.Parse(src, scorium.ParseOptions{})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	entries, err := scorium.Evaluate(doc, scorium.EvalOptions{})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	return entries
}

func TestValidDocumentPasses(t *testing.T) {
	sch := schema.NewSchemaBuilder().
		Node("server", schema.NewNodeSchemaBuilder().
			RequiredKey("host", schema.TypeString).
			RequiredKey("port", schema.TypeInteger).
			Key("timeout", schema.TypeDuration).
			Key("enabled", schema.TypeBoolean).
			Build()).
		Build()

	entries := evalSource(t, "server {\n    host = localhost\n    port = 8080\n    timeout = 5s\n    enabled = true\n}\n")
	result := sch.Validate(entries)
	if !result.IsValid() {
		for _, e := range result.Errors {
			t.Logf("unexpected error: %s", e.Format())
		}
		t.Fatalf("expected valid document, got %d errors", len(result.Errors))
	}
}

func TestBooleanTypeAcceptsRealBool(t *testing.T) {
	// Regression: Value.TypeName() for a bool is "bool", not "boolean" --
	// checkType must map the schema's "boolean" builtin to that, the way
	// this exact bug was found and fixed in scorium-js's schema.ts.
	sch := schema.NewSchemaBuilder().RequiredKey("enabled", schema.TypeBoolean).Build()
	entries := evalSource(t, "enabled = true")
	result := sch.Validate(entries)
	if !result.IsValid() {
		t.Fatalf("expected valid, got errors: %v", result.Errors)
	}
}

func TestUnknownKeyReportsSuggestion(t *testing.T) {
	// "name" is required and never actually provided (only "nam" was),
	// so both unknown_key (for "nam") and missing_required_key (for
	// "name") legitimately fire -- this only checks the unknown_key one
	// carries the right suggestion.
	sch := schema.NewSchemaBuilder().RequiredKey("name", schema.TypeString).Build()
	entries := evalSource(t, `nam = "demo"`)
	result := sch.Validate(entries)
	var unknownKeyErr *schema.SchemaError
	for _, e := range result.Errors {
		if e.Code == "scorium::schema::unknown_key" {
			unknownKeyErr = e
		}
	}
	if unknownKeyErr == nil {
		t.Fatalf("expected an unknown_key error, got %v", result.Errors)
	}
	if unknownKeyErr.Suggestion != "name" {
		t.Fatalf("expected suggestion \"name\", got %q", unknownKeyErr.Suggestion)
	}
}

func TestMissingRequiredKey(t *testing.T) {
	sch := schema.NewSchemaBuilder().RequiredKey("name", schema.TypeString).Build()
	entries := evalSource(t, "other = 1")
	result := sch.Validate(entries)
	found := false
	for _, e := range result.Errors {
		if e.Code == "scorium::schema::missing_required_key" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected missing_required_key error, got %v", result.Errors)
	}
}

func TestWrongType(t *testing.T) {
	sch := schema.NewSchemaBuilder().RequiredKey("port", schema.TypeInteger).Build()
	entries := evalSource(t, `port = "not a number"`)
	result := sch.Validate(entries)
	if len(result.Errors) != 1 || result.Errors[0].Code != "scorium::schema::wrong_type" {
		t.Fatalf("expected 1 wrong_type error, got %v", result.Errors)
	}
}

func TestFloatAcceptsInt(t *testing.T) {
	sch := schema.NewSchemaBuilder().RequiredKey("ratio", schema.TypeFloat).Build()
	entries := evalSource(t, "ratio = 1")
	result := sch.Validate(entries)
	if !result.IsValid() {
		t.Fatalf("expected valid (float accepts int), got %v", result.Errors)
	}
}

func TestCustomType(t *testing.T) {
	percentage := schema.NewCustomType("percentage", func(v scorium.Value) (bool, string) {
		if v.Kind == scorium.VInt && v.Int >= 0 && v.Int <= 100 {
			return true, ""
		}
		if v.Kind == scorium.VFloat && v.Float >= 0 && v.Float <= 100 {
			return true, ""
		}
		return false, "expected a percentage 0..100, found " + v.TypeName()
	})
	sch := schema.NewSchemaBuilder().Key("opacity", percentage).Build()
	entries := evalSource(t, "opacity = 150")
	result := sch.Validate(entries)
	if len(result.Errors) != 1 || result.Errors[0].Code != "scorium::schema::wrong_type" {
		t.Fatalf("expected 1 wrong_type error, got %v", result.Errors)
	}
}

func TestDuplicateKeyPolicy(t *testing.T) {
	sch := schema.NewSchemaBuilder().
		Node("server", schema.NewNodeSchemaBuilder().
			Key("port", schema.TypeInteger).
			SetDuplicateKeyPolicy(schema.DuplicateLastWins).
			Build()).
		Build()
	entries := evalSource(t, "server {\n    port = 1\n    port = 2\n}\n")
	result := sch.Validate(entries)
	if !result.IsValid() {
		t.Fatalf("expected valid under last-wins policy, got %v", result.Errors)
	}
}
