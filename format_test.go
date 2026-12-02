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

// A blank line right after `{` survived formatting, comments right
// before a closing `}`/`end` were deleted, and "\n\nx = 1" formatted to
// "\nx = 1" and then to "x = 1".
func TestFormatBlockEdges(t *testing.T) {
	assertFormats(t, "n {\n\n    x = 1\n}\n", "n {\n    x = 1\n}\n")
	assertFormats(t, "n {\n\n    # c\n    x = 1\n}\n", "n {\n    # c\n    x = 1\n}\n")
	assertFormats(t, "\n\nx = 1\n", "x = 1\n")
	assertFormats(t, "x = 1\n\ny = 2\n", "x = 1\n\ny = 2\n")
	assertFormats(t, "n {\n    x = 1\n    # tail\n}\n", "n {\n    x = 1\n    # tail\n}\n")
	assertFormats(t, "fn f() {\n    # only\n}\n", "fn f() {\n    # only\n}\n")
	assertFormats(t,
		"if a then\n    x = 1\n    # then tail\nelseif b then\n    -- elif tail\nelse\n    # e\nend\n",
		"if a then\n    x = 1\n    # then tail\nelseif b then\n    # elif tail\nelse\n    # e\nend\n")
	assertFormats(t, "for i = 1, 2 do\n    x = i\n    --[[ keep ]]\nend\n", "for i = 1, 2 do\n    x = i\n    --[[ keep ]]\nend\n")
	assertFormats(t, "while false do\n# w\nend\n", "while false do\n    # w\nend\n")
	assertFormats(t, "a {\n    b {\n        x = 1\n        # inner\n    }\n    # outer\n}\n", "a {\n    b {\n        x = 1\n        # inner\n    }\n    # outer\n}\n")
}

// Whole floats printed their exact binary expansion (1e23 became
// 99999999999999991611392.0); parse --json used exponent notation.
func TestFormatFloatDigits(t *testing.T) {
	assertFormats(t, "x = 100000000000000000000000.0\n", "x = 100000000000000000000000.0\n")
	assertFormats(t, "y = 0.0000001\n", "y = 0.0000001\n")
	assertFormats(t, "z = 1.0\n", "z = 1.0\n")
	assertFormats(t, "w = 0.1\n", "w = 0.1\n")
	assertFormats(t, "v = -0.0\n", "v = -0.0\n")
	assertFormats(t, "d = 100000000000000000000000ms\n", "d = 100000000000000000000000ms\n")
	assertFormats(t, "e = 10000000000000000000ms\n", "e = 10000000000000000000ms\n")
	assertFormats(t, "f = 1.5s\n", "f = 1.5s\n")
}
