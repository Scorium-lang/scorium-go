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
