package scorium_test

import (
	"testing"

	scorium "github.com/Scorium-lang/scorium-go"
)

func nodeHeader(t *testing.T, src string) *string {
	t.Helper()
	entries, code := evalCode(t, src, scorium.EvalOptions{})
	if code != "" {
		t.Fatalf("%q: unexpected %s", src, code)
	}
	node, ok := entries[0].(*scorium.NodeEntry)
	if !ok {
		t.Fatalf("%q: first entry is %T", src, entries[0])
	}
	return node.Header
}

// The node header used to accept any single token: `n ) {`, `m 42 {`,
// `k if {` all parsed.
func TestNodeHeaderMustBeABareWordOrQuotedString(t *testing.T) {
	for _, src := range []string{"n ) {\n}\n", "m 42 {\n}\n", "k if {\n}\n", "f 1.5 {\n}\n", "c #ffffff {\n}\n", "b true {\n}\n", "e , {\n}\n"} {
		if code := parseCode(t, src, scorium.ParseOptions{}); code != "scorium::parse::unexpected_token" {
			t.Errorf("%q: got %q, want scorium::parse::unexpected_token", src, code)
		}
	}
	headers := map[string]string{
		"server primary {\n}\n":        "primary",
		"server \"a b\" {\n}\n":        "a b",
		"display 1920x1080 {\n}\n":     "1920x1080",
		"n a.b {\n}\n":                 "a.b",
		"cert site.example.pem {\n}\n": "site.example.pem",
		"node-1 web-2 {\n}\n":          "web-2",
	}
	for src, want := range headers {
		if got := nodeHeader(t, src); got == nil || *got != want {
			t.Errorf("%q: header = %v, want %q", src, got, want)
		}
	}
	if got := nodeHeader(t, "n {\n}\n"); got != nil {
		t.Errorf("headerless node got header %q", *got)
	}
}

// `a.b.c` used to evaluate `a.b` to a string and then fail with "string
// has no field c"; a dotted bare string of any length is one string.
func TestDottedBareStringOfThreeParts(t *testing.T) {
	if v := evalLeaf(t, "x = a.b.c\n", "x"); v.Kind != scorium.VString || v.Str != "a.b.c" {
		t.Fatalf("a.b.c = %+v", v)
	}
	if v := evalLeaf(t, "x = site.example.pem\n", "x"); v.Str != "site.example.pem" {
		t.Fatalf("site.example.pem = %+v", v)
	}
	if _, code := evalCode(t, "@c = #808080\nx = c.r.g\n", scorium.EvalOptions{}); code != "scorium::eval::type_error" {
		t.Fatalf("field access on a bound color: got %q", code)
	}
}

// Behaviour the spec draft pins and this port already had (B6, B9, B15,
// B17, B18): kept as regression tests.
func TestSpecPinnedBehaviour(t *testing.T) {
	for _, src := range []string{"x = 1 < 2 < 3\n", "x = 1 == 1 == true\n", "a = 1 b = 2\n", "f() g()\n"} {
		if code := parseCode(t, src, scorium.ParseOptions{}); code != "scorium::parse::unexpected_token" {
			t.Errorf("%q: got %q, want unexpected_token", src, code)
		}
	}
	if v := evalLeaf(t, "x = (1 < 2) == true\n", "x"); !v.Bool {
		t.Error("grouped comparison")
	}
	if v := evalLeaf(t, "x = \"😀\" > \"ﬀ\"\n", "x"); !v.Bool {
		t.Error("strings compare by code point, not UTF-16 unit")
	}
	if v := evalLeaf(t, "fn f() {\n    return\n}\nx = f()\n", "x"); v.Kind != scorium.VNil {
		t.Errorf("bare return = %+v", v)
	}
	if v := evalLeaf(t, "fn g() {\n    return 7\n}\nfn f() {\n    return\n    g()\n}\nx = f()\n", "x"); v.Kind != scorium.VNil {
		t.Errorf("return read its value from the next line: %+v", v)
	}
	if v := evalLeaf(t, "@a-b = 2\nx = v$a-b\n", "x"); v.Str != "v2" {
		t.Errorf("$a-b = %+v", v)
	}
	if _, code := evalCode(t, "@a = 1\nx = $a-b\n", scorium.EvalOptions{}); code != "scorium::eval::undefined_interpolation" {
		t.Errorf("$a-b with only a defined: got %q", code)
	}
	if v := evalLeaf(t, "@mod = SUPER\nx = $mod+Return\n", "x"); v.Str != "SUPER+Return" {
		t.Errorf("$mod+Return = %+v", v)
	}
	if v := evalLeaf(t, "@c = #808080\nx = c.darken(0.5).lighten(0.5)\ny = (c).darken(1)\nz = [1] == [1]\n", "x"); v.Kind != scorium.VColor {
		t.Errorf("method chain = %+v", v)
	}
}
