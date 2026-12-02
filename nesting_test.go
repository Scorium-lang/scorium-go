package scorium_test

import (
	"errors"
	"strings"
	"testing"

	scorium "github.com/Scorium-lang/scorium-go"
)

func parseCode(t *testing.T, src string, options scorium.ParseOptions) string {
	t.Helper()
	_, err := scorium.Parse(src, options)
	if err == nil {
		return ""
	}
	var se *scorium.ScoriumError
	if !errors.As(err, &se) {
		t.Fatalf("non-ScoriumError: %v", err)
	}
	return se.Code
}

// Deep nesting used to be a fatal, unrecoverable Go stack overflow. It is
// now a normal diagnostic for every construct that recurses in the parser.
func TestDeepNestingIsADiagnostic(t *testing.T) {
	const n = 200_000
	cases := map[string]string{
		"parens": "x = " + strings.Repeat("(", n) + "1" + strings.Repeat(")", n) + "\n",
		"unary":  "x = " + strings.Repeat("- ", n) + "1\n",
		"not":    "x = " + strings.Repeat("not ", n) + "true\n",
		"lists":  "x = " + strings.Repeat("[", n) + strings.Repeat("]", n) + "\n",
		"calls":  "x = " + strings.Repeat("f(", n) + strings.Repeat(")", n) + "\n",
		"nodes":  strings.Repeat("a {\n", n) + strings.Repeat("}\n", n),
		"ifs":    strings.Repeat("if true then\n", n) + strings.Repeat("end\n", n),
	}
	for name, src := range cases {
		if code := parseCode(t, src, scorium.ParseOptions{}); code != "scorium::parse::nesting_too_deep" {
			t.Errorf("%s: got %q, want scorium::parse::nesting_too_deep", name, code)
		}
	}
}

func TestNestingLimitBoundary(t *testing.T) {
	limit := scorium.DefaultMaxNestingDepth
	atLimit := "x = " + strings.Repeat("(", limit) + "1" + strings.Repeat(")", limit) + "\n"
	if code := parseCode(t, atLimit, scorium.ParseOptions{}); code != "" {
		t.Fatalf("%d levels should parse, got %s", limit, code)
	}
	over := "x = " + strings.Repeat("(", limit+1) + "1" + strings.Repeat(")", limit+1) + "\n"
	if code := parseCode(t, over, scorium.ParseOptions{}); code != "scorium::parse::nesting_too_deep" {
		t.Fatalf("%d levels: got %q", limit+1, code)
	}
	// Mixed constructs share one budget.
	mixed := strings.Repeat("a {\n", 100) + "x = " + strings.Repeat("[", 100) + strings.Repeat("(", 57) + "1" +
		strings.Repeat(")", 57) + strings.Repeat("]", 100) + "\n" + strings.Repeat("}\n", 100)
	if code := parseCode(t, mixed, scorium.ParseOptions{}); code != "scorium::parse::nesting_too_deep" {
		t.Fatalf("mixed nesting: got %q", code)
	}
	if code := parseCode(t, over, scorium.ParseOptions{MaxNestingDepth: limit + 1}); code != "" {
		t.Fatalf("a raised MaxNestingDepth should accept %d levels, got %s", limit+1, code)
	}
}

// Newlines inside brackets were skipped by one recursive call each.
func TestManyNewlinesInsideBrackets(t *testing.T) {
	src := "x = [1," + strings.Repeat("\n", 2_000_000) + "2]\n"
	if code := parseCode(t, src, scorium.ParseOptions{}); code != "" {
		t.Fatalf("got %s", code)
	}
}
