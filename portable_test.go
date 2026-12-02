package scorium

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPortableASTUsesStableNumericAndHeaderShapes(t *testing.T) {
	document, err := Parse("server \"primary\" {\n port = 8000 + 80\n}\n", ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(PortableAST(document))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(encoded, &result); err != nil {
		t.Fatal(err)
	}
	if result["language_version"] != "0.2.1" {
		t.Fatalf("language version = %v", result["language_version"])
	}
	items := result["items"].([]any)
	node := items[0].(map[string]any)
	if node["kind"] != "node" || node["header"].(map[string]any)["kind"] != "quoted" {
		t.Fatalf("node = %#v", node)
	}
}

// A parameterless fn used to encode "parameters": null.
func TestPortableASTEmptyParametersIsAnArray(t *testing.T) {
	document, err := Parse("fn f() {\n}\n", ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(PortableAST(document))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"parameters":[]`) {
		t.Fatalf("encoded = %s", encoded)
	}
}

func TestPortableASTFloatsHaveNoExponent(t *testing.T) {
	document, err := Parse("x = 100000000000000000000000.0\ny = 0.0000001\nz = 1.0\n", ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(PortableAST(document))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"100000000000000000000000"`, `"0.0000001"`, `"value":"1"`} {
		if !strings.Contains(string(encoded), want) {
			t.Errorf("missing %s in %s", want, encoded)
		}
	}
}
