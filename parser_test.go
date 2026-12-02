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
