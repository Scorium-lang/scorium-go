package scorium_test

import (
	"errors"
	"os"
	"testing"

	scorium "github.com/Scorium-lang/scorium-go"
)

func mustParse(t *testing.T, src string) *scorium.Document {
	t.Helper()
	doc, err := scorium.Parse(src, scorium.ParseOptions{})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return doc
}

func TestReturnOutsideFunctionIsRejected(t *testing.T) {
	doc := mustParse(t, "return 1")
	_, err := scorium.Evaluate(doc, scorium.EvalOptions{})
	var se *scorium.ScoriumError
	if !errors.As(err, &se) || se.Code != "scorium::eval::return_outside_function" {
		t.Fatalf("expected scorium::eval::return_outside_function, got %v", err)
	}
}

func TestReturnPropagatesThroughNestedNodeBody(t *testing.T) {
	doc := mustParse(t, "fn choose() {\n    wrapper {\n        return 7\n    }\n    return 9\n}\nanswer = choose()")
	entries, err := scorium.Evaluate(doc, scorium.EvalOptions{})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	leaf, ok := entries[0].(*scorium.LeafEntry)
	if !ok {
		t.Fatalf("expected a leaf entry, got %T", entries[0])
	}
	if leaf.Key != "answer" || leaf.Value.Kind != scorium.VInt || leaf.Value.Int != 7 {
		t.Fatalf("expected answer = 7, got %+v", leaf)
	}
}

func TestStandaloneHostCallEmitsHostCallEntry(t *testing.T) {
	doc := mustParse(t, `log("hi", 1)`)
	entries, err := scorium.Evaluate(doc, scorium.EvalOptions{
		HostFunctions: map[string]scorium.HostFunction{
			"log": func(args []scorium.Value) (scorium.Value, error) {
				return scorium.StringValue("logged"), nil
			},
		},
	})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	call, ok := entries[0].(*scorium.HostCallEntry)
	if !ok {
		t.Fatalf("expected a hostCall entry, got %T", entries[0])
	}
	if call.Name != "log" || len(call.Args) != 2 {
		t.Fatalf("unexpected hostCall entry: %+v", call)
	}
	if call.Result.Kind != scorium.VString || call.Result.Str != "logged" {
		t.Fatalf("unexpected hostCall result: %+v", call.Result)
	}
}

func TestStandaloneFnCallEmitsNoHostCallEntry(t *testing.T) {
	doc := mustParse(t, "fn announce() {\n    said = true\n}\nannounce()")
	entries, err := scorium.Evaluate(doc, scorium.EvalOptions{})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if _, ok := entries[0].(*scorium.LeafEntry); !ok {
		t.Fatalf("expected only the fn body's own leaf entry, got %T", entries[0])
	}
}

func TestIncludeCycleIsDetected(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir+"/a.scor", `include "b.scor"`)
	writeFile(t, dir+"/b.scor", `include "a.scor"`)
	doc := mustParse(t, `include "b.scor"`)
	_, err := scorium.Evaluate(doc, scorium.EvalOptions{BaseDir: dir})
	var se *scorium.ScoriumError
	if !errors.As(err, &se) || se.Code != "scorium::eval::include_cycle" {
		t.Fatalf("expected scorium::eval::include_cycle, got %v", err)
	}
}

// mapResolver is a minimal in-memory IncludeResolver: keys are plain
// names (no directories), and Resolve just looks the target up
// directly -- demonstrating that a resolver owns its own addressing
// scheme entirely, unrelated to filesystem paths.
type mapResolver map[string]string

func (m mapResolver) Resolve(_, path string) (scorium.ResolvedInclude, error) {
	if _, ok := m[path]; !ok {
		return scorium.ResolvedInclude{}, errors.New("no such virtual document `" + path + "`")
	}
	return scorium.ResolvedInclude{Key: path, Base: path}, nil
}

func (m mapResolver) Load(key string) (string, error) {
	text, ok := m[key]
	if !ok {
		return "", errors.New("no such virtual document `" + key + "`")
	}
	return text, nil
}

func TestIncludeResolverReadsFromANonFilesystemSource(t *testing.T) {
	doc := mustParse(t, `include "child"`)
	entries, err := scorium.Evaluate(doc, scorium.EvalOptions{IncludeResolver: mapResolver{"child": "value = 1\n"}})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries (include + leaf), got %d", len(entries))
	}
	leaf, ok := entries[1].(*scorium.LeafEntry)
	if !ok || leaf.Key != "value" || leaf.Value.Kind != scorium.VInt || leaf.Value.Int != 1 {
		t.Fatalf("expected value = 1, got %+v", entries[1])
	}
}

func TestIncludeResolverDenialIsIncludePathDenied(t *testing.T) {
	doc := mustParse(t, `include "missing"`)
	_, err := scorium.Evaluate(doc, scorium.EvalOptions{IncludeResolver: mapResolver{}})
	var se *scorium.ScoriumError
	if !errors.As(err, &se) || se.Code != "scorium::eval::include_path_denied" {
		t.Fatalf("expected scorium::eval::include_path_denied, got %v", err)
	}
}

func TestIncludeResolverCycleIsDetected(t *testing.T) {
	doc := mustParse(t, `include "a"`)
	_, err := scorium.Evaluate(doc, scorium.EvalOptions{IncludeResolver: mapResolver{"a": `include "a"`}})
	var se *scorium.ScoriumError
	if !errors.As(err, &se) || se.Code != "scorium::eval::include_cycle" {
		t.Fatalf("expected scorium::eval::include_cycle, got %v", err)
	}
}

func TestLoopBudgetExceeded(t *testing.T) {
	doc := mustParse(t, "local n = 0\nwhile true do\n    n = n + 1\nend")
	limit := 16
	_, err := scorium.Evaluate(doc, scorium.EvalOptions{Sandbox: &scorium.SandboxOptions{MaxLoopIterations: limit, MaxFunctionCallDepth: 256}})
	var se *scorium.ScoriumError
	if !errors.As(err, &se) || se.Code != "scorium::eval::loop_budget_exceeded" {
		t.Fatalf("expected scorium::eval::loop_budget_exceeded, got %v", err)
	}
}

func TestIdentifierResolutionFiveSteps(t *testing.T) {
	// step 1 (local) beats step 2 (@-var) beats step 4 (host value) beats step 5 (fallback string).
	doc := mustParse(t, "@x = at_value\nresult = x")
	entries, err := scorium.Evaluate(doc, scorium.EvalOptions{
		HostValues: map[string]scorium.Value{"x": scorium.StringValue("host_value")},
	})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	leaf := entries[0].(*scorium.LeafEntry)
	if leaf.Value.Str != "at_value" {
		t.Fatalf("expected @-var to win over host value, got %q", leaf.Value.Str)
	}

	doc2 := mustParse(t, "result = undefined_name")
	entries2, err := scorium.Evaluate(doc2, scorium.EvalOptions{})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	leaf2 := entries2[0].(*scorium.LeafEntry)
	if leaf2.Value.Kind != scorium.VString || leaf2.Value.Str != "undefined_name" {
		t.Fatalf("expected fallback-to-string, got %+v", leaf2.Value)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// A host may raise MaxFunctionCallDepth far past what the Go stack can
// hold; deep recursion must still end in a diagnostic, not a crash.
func TestHugeCallDepthLimitDoesNotOverflowTheStack(t *testing.T) {
	src := "fn f(n) {\n  if n > 0 then\n    return f(n - 1)\n  end\n  return 0\n}\nx = f(10000000)\n"
	_, code := evalCode(t, src, scorium.EvalOptions{
		Sandbox: &scorium.SandboxOptions{MaxLoopIterations: 1_000_000, MaxFunctionCallDepth: 1 << 30},
	})
	if code != "scorium::eval::call_depth_exceeded" {
		t.Fatalf("got %q, want scorium::eval::call_depth_exceeded", code)
	}
}
