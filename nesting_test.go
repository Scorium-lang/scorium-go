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

// The operands of a binary operator open one level (spec §6), so long
// operator chains are bounded too: a million-term sum would otherwise
// reach the evaluator and formatter as a million-deep tree.
func TestBinaryOperandsCountTowardNesting(t *testing.T) {
	if code := parseCode(t, "x = 1 + 2 + 3\n", scorium.ParseOptions{MaxNestingDepth: 2}); code != "" {
		t.Fatalf("1 + 2 + 3 is two levels, got %s", code)
	}
	if code := parseCode(t, "x = 1 + 2 + 3\n", scorium.ParseOptions{MaxNestingDepth: 1}); code != "scorium::parse::nesting_too_deep" {
		t.Fatalf("1 + 2 + 3 with a limit of 1: got %q", code)
	}
	if code := parseCode(t, "x = (1 + 2) * 3\n", scorium.ParseOptions{MaxNestingDepth: 2}); code != "scorium::parse::nesting_too_deep" {
		t.Fatalf("(1 + 2) * 3 is three levels, got %q", code)
	}
	if code := parseCode(t, "x = 1 * 2 + 3 * 4\n", scorium.ParseOptions{MaxNestingDepth: 2}); code != "" {
		t.Fatalf("1 * 2 + 3 * 4 is two levels, got %s", code)
	}
	if code := parseCode(t, "n {\n    x = 1 + 2\n}\n", scorium.ParseOptions{MaxNestingDepth: 1}); code != "scorium::parse::nesting_too_deep" {
		t.Fatalf("a binary inside a node body is two levels, got %q", code)
	}
	chain := "x = 1" + strings.Repeat(" + 1", 1_000_000) + "\n"
	if code := parseCode(t, chain, scorium.ParseOptions{}); code != "scorium::parse::nesting_too_deep" {
		t.Fatalf("million-term sum: got %q", code)
	}
	limit := scorium.DefaultMaxNestingDepth
	atLimit := "x = 1" + strings.Repeat(" + 1", limit) + "\n"
	if code := parseCode(t, atLimit, scorium.ParseOptions{}); code != "" {
		t.Fatalf("%d-operator sum: got %s", limit, code)
	}
	if code := parseCode(t, atLimit+"y = [x"+strings.Repeat(" - 1", limit)+"]\n", scorium.ParseOptions{}); code != "scorium::parse::nesting_too_deep" {
		t.Fatalf("a %d-operator chain inside a list: got %q", limit, code)
	}
}
