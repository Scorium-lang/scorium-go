package scorium_test

import (
	"testing"

	scorium "github.com/Scorium-lang/scorium-go"
)

func formatSource(t *testing.T, src string) string {
	t.Helper()
	doc, err := scorium.Parse(src, scorium.ParseOptions{})
	if err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	return scorium.Format(doc, scorium.FormatOptions{IndentWidth: 4})
}

// assertFormats checks the canonical output and that it is a fixed point.
func assertFormats(t *testing.T, src, want string) {
	t.Helper()
	got := formatSource(t, src)
	if got != want {
		t.Errorf("format %q:\n got %q\nwant %q", src, got, want)
		return
	}
	if again := formatSource(t, got); again != got {
		t.Errorf("format is not idempotent for %q: %q", got, again)
	}
}

// `- -1` used to format as `--1`, which re-parses as `-` plus a comment,
// and `(1 == 1) == true` lost its parentheses, which then fails to parse.
func TestFormatNestedUnaryAndComparisons(t *testing.T) {
	assertFormats(t, "a = -(-1)\n", "a = -(-1)\n")
	assertFormats(t, "x = - -y\n", "x = -(-y)\n")
	assertFormats(t, "b = not (not true)\n", "b = not (not true)\n")
	assertFormats(t, "b = not not true\n", "b = not (not true)\n")
	assertFormats(t, "c = -(not x)\n", "c = -(not x)\n")
	assertFormats(t, "d = -(1 + 2)\n", "d = -(1 + 2)\n")
	assertFormats(t, "e = -f(1)\n", "e = -f(1)\n")
	assertFormats(t, "x = (1 == 1) == true\n", "x = (1 == 1) == true\n")
	assertFormats(t, "y = 1 < (2 < 3)\n", "y = 1 < (2 < 3)\n")
	assertFormats(t, "z = (a < b) ~= (c >= d)\n", "z = (a < b) ~= (c >= d)\n")
	assertFormats(t, "w = 1 + 2 == 3\n", "w = 1 + 2 == 3\n")
	assertFormats(t, "v = a == b and c == d\n", "v = a == b and c == d\n")
	assertFormats(t, "u = (a - b) - c\n", "u = a - b - c\n")
	assertFormats(t, "u = a - (b - c)\n", "u = a - (b - c)\n")
}

// Comments inside an expression used to be a parse error ("expected a
// value, found comment"). They are accepted and dropped by fmt (spec §4).
func TestCommentsInsideExpressions(t *testing.T) {
	src := "x = 1 + --[[ c ]] 2\ny = [1, -- c\n2]\nfn f(a, b) {\n    return a + b\n}\nz = f(--[[ a ]] 1, 2 --[[ b ]])\nw = (--[[ p ]] 3) # trailing\n"
	if v := evalLeaf(t, src, "x"); v.Int != 3 {
		t.Fatalf("x = %+v", v)
	}
	if v := evalLeaf(t, src, "y"); len(v.List) != 2 || v.List[1].Int != 2 {
		t.Fatalf("y = %+v", v)
	}
	assertFormats(t, src, "x = 1 + 2\ny = [1, 2]\nfn f(a, b) {\n    return a + b\n}\nz = f(1, 2)\nw = 3 # trailing\n")
	// `#` after a value is a comment, not a colour.
	assertFormats(t, "x = 1 #ffffff\n", "x = 1 # ffffff\n")
	if v := evalLeaf(t, "x = 1 #ffffff\n", "x"); v.Kind != scorium.VInt || v.Int != 1 {
		t.Fatalf("x = %+v", v)
	}
}
