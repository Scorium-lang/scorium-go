// Package conformance runs scorium-go against scorium-spec's shared
// conformance fixture corpus, vendored under fixtures/v0.2.1 (scorium-spec
// has no GitHub repo of its own to check out from CI yet, matching
// scorium-js's fixtures/ vendoring pattern exactly). Set
// SCORIUM_SPEC_FIXTURES to a live scorium-spec checkout's
// conformance/v0.2.1 directory to test against that instead (see
// scorium-spec/conformance/README.md for the fixture encoding this file
// decodes).
package conformance

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	scorium "github.com/Scorium-lang/scorium-go"
	"github.com/Scorium-lang/scorium-go/schema"
)

type schemaValueType struct {
	Builtin string
	List    *schemaValueType
}

func (v *schemaValueType) UnmarshalJSON(data []byte) error {
	var builtin string
	if err := json.Unmarshal(data, &builtin); err == nil {
		v.Builtin = builtin
		return nil
	}
	var list struct {
		List json.RawMessage `json:"list"`
	}
	if err := json.Unmarshal(data, &list); err != nil || list.List == nil {
		return fmt.Errorf("invalid schema value type")
	}
	v.List = &schemaValueType{}
	return json.Unmarshal(list.List, v.List)
}

type schemaKeyFixture struct {
	Type     schemaValueType `json:"type"`
	Required bool            `json:"required"`
}

type schemaNodeFixture struct {
	Keys               map[string]schemaKeyFixture  `json:"keys"`
	Nodes              map[string]schemaNodeFixture `json:"nodes"`
	AllowUnknownKeys   bool                         `json:"allow_unknown_keys"`
	DuplicateKeyPolicy string                       `json:"duplicate_key_policy"`
	AllowedHeaders     []*string                    `json:"allowed_headers"`
}

type schemaFixture struct {
	RootKeys          map[string]schemaKeyFixture  `json:"root_keys"`
	Nodes             map[string]schemaNodeFixture `json:"nodes"`
	AllowUnknownNodes bool                         `json:"allow_unknown_nodes"`
}

type expectedSchemaError struct {
	Code       string `json:"code"`
	Node       string `json:"node"`
	Key        string `json:"key"`
	Suggestion string `json:"suggestion"`
}

type fixture struct {
	Name        string            `json:"name"`
	Source      *string           `json:"source"`
	Files       map[string]string `json:"files"`
	Entry       *string           `json:"entry"`
	Expect      json.RawMessage   `json:"expect"`
	ExpectError *struct {
		Code string `json:"code"`
	} `json:"expect_error"`
	Requires     []string              `json:"requires"`
	Excludes     []string              `json:"excludes"`
	Schema       *schemaFixture        `json:"schema"`
	ExpectValid  *bool                 `json:"expect_valid"`
	ExpectErrors []expectedSchemaError `json:"expect_errors"`
	Options      *struct {
		MaxLoopIterations    *int                       `json:"max_loop_iterations"`
		MaxFunctionCallDepth *int                       `json:"max_function_call_depth"`
		IncludesEnabled      *bool                      `json:"includes_enabled"`
		AllowParentTraversal *bool                      `json:"allow_parent_traversal"`
		MaxNestingDepth      *int                       `json:"max_nesting_depth"`
		MaxEvalSteps         *int                       `json:"max_eval_steps"`
		MaxStringBytes       *int                       `json:"max_string_bytes"`
		MaxListItems         *int                       `json:"max_list_items"`
		HostValues           map[string]json.RawMessage `json:"host_values"`
		HostFunctions        []string                   `json:"host_functions"`
	} `json:"options"`
	Input  *string `json:"input"`
	Output *string `json:"output"`
}

func fixturesRoot(t *testing.T) string {
	t.Helper()
	if dir := os.Getenv("SCORIUM_SPEC_FIXTURES"); dir != "" {
		return dir
	}
	root, err := filepath.Abs("../fixtures/v0.2.1")
	if err != nil {
		t.Fatalf("resolve default fixtures root: %v", err)
	}
	return root
}

func TestConformance(t *testing.T) {
	root := fixturesRoot(t)
	if _, err := os.Stat(root); err != nil {
		t.Skipf("fixtures not found at %s (set SCORIUM_SPEC_FIXTURES): %v", root, err)
	}

	// script/ exists from the next corpus on; a corpus without a category
	// directory simply has no fixtures in it.
	categories := []string{"values", "evaluation", "diagnostics", "sandbox", "formatter", "schema", "script"}
	total := 0
	for _, category := range categories {
		dir := filepath.Join(root, category)
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
				continue
			}
			total++
			path := filepath.Join(dir, entry.Name())
			t.Run(category+"/"+entry.Name(), func(t *testing.T) {
				runFixture(t, path)
			})
		}
	}
	t.Logf("%d fixtures run from %s", total, root)
}

func runFixture(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var fx fixture
	if err := json.Unmarshal(data, &fx); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	if skipForCapabilities(fx, map[string]bool{}) {
		t.Skip("fixture capability filter does not match scorium-go")
	}

	if fx.Input != nil {
		runFormatterFixture(t, fx)
		return
	}
	if fx.Schema != nil {
		runSchemaFixture(t, fx)
		return
	}

	source, sourceName, cleanup := loadFixtureSource(t, fx)
	defer cleanup()

	parseOptions := scorium.ParseOptions{SourceName: sourceName}
	if fx.Options != nil && fx.Options.MaxNestingDepth != nil {
		parseOptions.MaxNestingDepth = *fx.Options.MaxNestingDepth
	}
	doc, err := scorium.Parse(source, parseOptions)
	if err != nil {
		checkError(t, fx, err)
		return
	}

	options := scorium.EvalOptions{BaseDir: filepath.Dir(sourceName)}
	if fx.Options != nil {
		sandbox := &scorium.SandboxOptions{MaxLoopIterations: 1_000_000, MaxFunctionCallDepth: 256}
		if fx.Options.MaxLoopIterations != nil {
			sandbox.MaxLoopIterations = *fx.Options.MaxLoopIterations
		}
		if fx.Options.MaxFunctionCallDepth != nil {
			sandbox.MaxFunctionCallDepth = *fx.Options.MaxFunctionCallDepth
		}
		if fx.Options.MaxEvalSteps != nil {
			sandbox.MaxEvalSteps = *fx.Options.MaxEvalSteps
		}
		if fx.Options.MaxStringBytes != nil {
			sandbox.MaxStringBytes = *fx.Options.MaxStringBytes
		}
		if fx.Options.MaxListItems != nil {
			sandbox.MaxListItems = *fx.Options.MaxListItems
		}
		options.Sandbox = sandbox
		if fx.Options.IncludesEnabled != nil || fx.Options.AllowParentTraversal != nil {
			policy := &scorium.IncludePolicy{Enabled: true, AllowParentTraversal: false}
			if fx.Options.IncludesEnabled != nil {
				policy.Enabled = *fx.Options.IncludesEnabled
			}
			if fx.Options.AllowParentTraversal != nil {
				policy.AllowParentTraversal = *fx.Options.AllowParentTraversal
			}
			options.IncludePolicy = policy
		}
	}

	if fx.Options != nil {
		options.HostValues = map[string]scorium.Value{}
		for name, raw := range fx.Options.HostValues {
			options.HostValues[name] = taggedToValue(t, raw)
		}
		options.HostFunctions = map[string]scorium.HostFunction{}
		for _, name := range fx.Options.HostFunctions {
			fn, ok := fixtureHostFunctions[name]
			if !ok {
				t.Skipf("fixture host function %q is not in the harness catalog", name)
			}
			options.HostFunctions[name] = fn
		}
	}

	entries, err := scorium.Evaluate(doc, options)
	if err != nil {
		checkError(t, fx, err)
		return
	}
	if fx.ExpectError != nil {
		t.Fatalf("expected error %s, evaluation succeeded", fx.ExpectError.Code)
	}
	if fx.Expect == nil {
		t.Fatalf("fixture has neither expect nor expect_error")
	}
	got := entriesToJSON(entries)
	assertJSONEqual(t, fx.Expect, got)
}

// fixtureHostFunctions is the conformance README's fixed catalog of
// fixture-only host functions. `capture` is only asserted by script
// fixtures, which need Lua, so its recording is not implemented here.
var fixtureHostFunctions = map[string]scorium.HostFunction{
	"capture": func([]scorium.Value) (scorium.Value, error) { return scorium.NilValue(), nil },
	// Go's null for a Value is its zero value.
	"returns_null": func([]scorium.Value) (scorium.Value, error) { return scorium.Value{}, nil },
}

// taggedToValue decodes the conformance tagged-value encoding.
func taggedToValue(t *testing.T, raw json.RawMessage) scorium.Value {
	t.Helper()
	var tagged struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(raw, &tagged); err != nil {
		t.Fatalf("decode tagged value: %v", err)
	}
	str := func() string {
		var s string
		if err := json.Unmarshal(tagged.Value, &s); err != nil {
			t.Fatalf("decode %s payload: %v", tagged.Type, err)
		}
		return s
	}
	switch tagged.Type {
	case "int":
		n, err := strconv.ParseInt(str(), 10, 64)
		if err != nil {
			t.Fatalf("decode int: %v", err)
		}
		return scorium.IntValue(n)
	case "float":
		f, err := strconv.ParseFloat(strings.NewReplacer("-inf", "-Inf", "inf", "Inf", "nan", "NaN").Replace(str()), 64)
		if err != nil {
			t.Fatalf("decode float: %v", err)
		}
		return scorium.FloatValue(f)
	case "bool":
		var b bool
		if err := json.Unmarshal(tagged.Value, &b); err != nil {
			t.Fatalf("decode bool: %v", err)
		}
		return scorium.BoolValue(b)
	case "nil":
		return scorium.NilValue()
	case "string":
		return scorium.StringValue(str())
	case "list":
		var items []json.RawMessage
		if err := json.Unmarshal(tagged.Value, &items); err != nil {
			t.Fatalf("decode list: %v", err)
		}
		values := make([]scorium.Value, len(items))
		for i, item := range items {
			values[i] = taggedToValue(t, item)
		}
		return scorium.ListValue(values)
	}
	doc, err := scorium.Parse("v = "+str()+"\n", scorium.ParseOptions{})
	if err != nil {
		t.Fatalf("decode %s %q: %v", tagged.Type, str(), err)
	}
	entries, err := scorium.Evaluate(doc, scorium.EvalOptions{})
	if err != nil {
		t.Fatalf("decode %s %q: %v", tagged.Type, str(), err)
	}
	return entries[0].(*scorium.LeafEntry).Value
}

func skipForCapabilities(fx fixture, capabilities map[string]bool) bool {
	for _, required := range fx.Requires {
		if !capabilities[required] {
			return true
		}
	}
	for _, excluded := range fx.Excludes {
		if capabilities[excluded] {
			return true
		}
	}
	return false
}

func runSchemaFixture(t *testing.T, fx fixture) {
	t.Helper()
	doc, err := scorium.Parse(*fx.Source, scorium.ParseOptions{SourceName: "<fixture>"})
	if err != nil {
		t.Fatalf("parse schema fixture: %v", err)
	}
	entries, err := scorium.Evaluate(doc, scorium.EvalOptions{})
	if err != nil {
		t.Fatalf("evaluate schema fixture: %v", err)
	}
	builder := schema.NewSchemaBuilder().AllowUnknownNodes(fx.Schema.AllowUnknownNodes)
	for _, name := range sortedFixtureKeys(fx.Schema.RootKeys) {
		key := fx.Schema.RootKeys[name]
		if key.Required {
			builder.RequiredKey(name, buildSchemaValueType(t, key.Type))
		} else {
			builder.Key(name, buildSchemaValueType(t, key.Type))
		}
	}
	for _, name := range sortedFixtureKeys(fx.Schema.Nodes) {
		builder.Node(name, buildNodeSchema(t, fx.Schema.Nodes[name]))
	}
	result := builder.Build().Validate(entries, schema.ValidateOptions{Source: doc.Source})
	if fx.ExpectValid != nil {
		if !result.IsValid() {
			t.Fatalf("expected valid schema result, got %v", result.Errors)
		}
		return
	}
	if len(result.Errors) != len(fx.ExpectErrors) {
		t.Fatalf("expected %d schema errors, got %d: %v", len(fx.ExpectErrors), len(result.Errors), result.Errors)
	}
	for i, want := range fx.ExpectErrors {
		got := result.Errors[i]
		if got.Code != want.Code || (want.Node != "" && got.Node != want.Node) ||
			(want.Key != "" && got.Key != want.Key) || (want.Suggestion != "" && got.Suggestion != want.Suggestion) {
			t.Fatalf("schema error %d mismatch: want %+v, got code=%s node=%q key=%q suggestion=%q", i, want, got.Code, got.Node, got.Key, got.Suggestion)
		}
	}
}

func buildNodeSchema(t *testing.T, fixture schemaNodeFixture) *schema.NodeSchema {
	t.Helper()
	builder := schema.NewNodeSchemaBuilder().AllowUnknownKeys(fixture.AllowUnknownKeys)
	if fixture.DuplicateKeyPolicy != "" {
		builder.SetDuplicateKeyPolicy(schema.DuplicateKeyPolicy(fixture.DuplicateKeyPolicy))
	}
	if fixture.AllowedHeaders != nil {
		allowed := append([]*string(nil), fixture.AllowedHeaders...)
		builder.Header(func(header *string) (bool, string) {
			for _, candidate := range allowed {
				if candidate == nil && header == nil || candidate != nil && header != nil && *candidate == *header {
					return true, ""
				}
			}
			return false, "header is not allowed by the fixture"
		})
	}
	for _, name := range sortedFixtureKeys(fixture.Keys) {
		key := fixture.Keys[name]
		if key.Required {
			builder.RequiredKey(name, buildSchemaValueType(t, key.Type))
		} else {
			builder.Key(name, buildSchemaValueType(t, key.Type))
		}
	}
	for _, name := range sortedFixtureKeys(fixture.Nodes) {
		builder.Node(name, buildNodeSchema(t, fixture.Nodes[name]))
	}
	return builder.Build()
}

func buildSchemaValueType(t *testing.T, value schemaValueType) schema.ValueType {
	t.Helper()
	if value.List != nil {
		return schema.ListOf(buildSchemaValueType(t, *value.List))
	}
	builtins := map[string]schema.BuiltinType{
		"any": schema.TypeAny, "boolean": schema.TypeBoolean, "color": schema.TypeColor,
		"duration": schema.TypeDuration, "float": schema.TypeFloat, "integer": schema.TypeInteger,
		"string": schema.TypeString,
	}
	result, ok := builtins[value.Builtin]
	if !ok {
		t.Fatalf("unknown schema value type %q", value.Builtin)
	}
	return result
}

func sortedFixtureKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// loadFixtureSource returns the entry source text and its resolved
// source name, writing a files-fixture's members to a temp directory
// first when the fixture uses the multi-file {files, entry} shape
// (scorium-spec's include fixtures).
func loadFixtureSource(t *testing.T, fx fixture) (source, sourceName string, cleanup func()) {
	t.Helper()
	if fx.Source != nil {
		return *fx.Source, "<fixture>", func() {}
	}
	if fx.Files == nil || fx.Entry == nil {
		t.Fatalf("fixture has neither source nor files/entry")
	}
	dir, err := os.MkdirTemp("", "scorium-conformance-*")
	if err != nil {
		t.Fatalf("create temp dir: %v", err)
	}
	for name, content := range fx.Files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create fixture directory for %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write fixture file %s: %v", name, err)
		}
	}
	entryPath := filepath.Join(dir, *fx.Entry)
	data, err := os.ReadFile(entryPath)
	if err != nil {
		t.Fatalf("read entry file: %v", err)
	}
	return string(data), entryPath, func() { os.RemoveAll(dir) }
}

func checkError(t *testing.T, fx fixture, err error) {
	t.Helper()
	se, ok := err.(*scorium.ScoriumError)
	if !ok {
		t.Fatalf("non-ScoriumError: %v", err)
	}
	if fx.ExpectError == nil {
		t.Fatalf("unexpected error %s: %s", se.Code, se.Message)
	}
	if se.Code != fx.ExpectError.Code {
		t.Fatalf("expected error code %s, got %s (%s)", fx.ExpectError.Code, se.Code, se.Message)
	}
}

func runFormatterFixture(t *testing.T, fx fixture) {
	t.Helper()
	doc, err := scorium.Parse(*fx.Input, scorium.ParseOptions{SourceName: "<fixture>"})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	got := scorium.Format(doc, scorium.FormatOptions{IndentWidth: 4})
	if fx.Output == nil {
		t.Fatalf("formatter fixture has no output field")
	}
	if got != *fx.Output {
		t.Fatalf("formatter output mismatch:\n--- want ---\n%q\n--- got ---\n%q", *fx.Output, got)
	}
}

func assertJSONEqual(t *testing.T, want json.RawMessage, got any) {
	t.Helper()
	var wantAny any
	if err := json.Unmarshal(want, &wantAny); err != nil {
		t.Fatalf("decode expect: %v", err)
	}
	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal actual: %v", err)
	}
	var gotAny any
	if err := json.Unmarshal(gotJSON, &gotAny); err != nil {
		t.Fatalf("decode actual: %v", err)
	}
	if !deepEqualTagged(wantAny, gotAny) {
		wantNorm, _ := json.Marshal(wantAny)
		gotNorm, _ := json.Marshal(gotAny)
		t.Fatalf("entry mismatch:\n--- want ---\n%s\n--- got ---\n%s", wantNorm, gotNorm)
	}
}

// deepEqualTagged compares two decoded tagged-value JSON trees. Per
// scorium-spec's conformance/README.md, a "float" tagged value's string
// spelling isn't canonical ("2", "2.0", and "2.0e0" are all fine
// spellings of the same value, except the three fixed non-finite
// tokens) -- so float values compare numerically, not byte-for-byte.
// Everything else (including "int", which has no such ambiguity)
// compares structurally.
func deepEqualTagged(want, got any) bool {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok || len(w) != len(g) {
			return false
		}
		if w["type"] == "float" {
			if g["type"] != "float" {
				return false
			}
			return floatTaggedEqual(w["value"], g["value"])
		}
		for k, wv := range w {
			gv, ok := g[k]
			if !ok || !deepEqualTagged(wv, gv) {
				return false
			}
		}
		return true
	case []any:
		g, ok := got.([]any)
		if !ok || len(w) != len(g) {
			return false
		}
		for i := range w {
			if !deepEqualTagged(w[i], g[i]) {
				return false
			}
		}
		return true
	default:
		return want == got
	}
}

func floatTaggedEqual(want, got any) bool {
	ws, wok := want.(string)
	gs, gok := got.(string)
	if !wok || !gok {
		return want == got
	}
	fixed := map[string]bool{"nan": true, "inf": true, "-inf": true}
	if fixed[ws] || fixed[gs] {
		return ws == gs
	}
	wf, werr := strconv.ParseFloat(ws, 64)
	gf, gerr := strconv.ParseFloat(gs, 64)
	if werr != nil || gerr != nil {
		return ws == gs
	}
	return wf == gf
}

// entriesToJSON encodes entries using scorium-spec's conformance
// tagged-value scheme (conformance/README.md), the same encoding
// scorium eval --json uses in both other implementations' CLIs.
func entriesToJSON(entries []scorium.Entry) map[string]any {
	values := make([]any, len(entries))
	for i, e := range entries {
		values[i] = entryToJSON(e)
	}
	return map[string]any{"type": "entries", "value": values}
}

func entryToJSON(e scorium.Entry) map[string]any {
	switch v := e.(type) {
	case *scorium.LeafEntry:
		return map[string]any{"kind": "leaf", "key": v.Key, "value": valueToJSON(v.Value)}
	case *scorium.NodeEntry:
		children := make([]any, len(v.Children))
		for i, c := range v.Children {
			children[i] = entryToJSON(c)
		}
		var header any
		if v.Header != nil {
			header = *v.Header
		}
		return map[string]any{"kind": "node", "name": v.Name, "header": header, "children": children}
	case *scorium.IncludeEntry:
		return map[string]any{"kind": "include", "path": v.Path}
	case *scorium.HostCallEntry:
		args := make([]any, len(v.Args))
		for i, a := range v.Args {
			args[i] = valueToJSON(a)
		}
		return map[string]any{"kind": "hostCall", "name": v.Name, "args": args, "result": valueToJSON(v.Result)}
	}
	return nil
}

func valueToJSON(v scorium.Value) map[string]any {
	switch v.Kind {
	case scorium.VInt:
		return map[string]any{"type": "int", "value": intToString(v)}
	case scorium.VFloat:
		return map[string]any{"type": "float", "value": scorium.FormatFloatTagged(v.Float)}
	case scorium.VBool:
		return map[string]any{"type": "bool", "value": v.Bool}
	case scorium.VNil:
		return map[string]any{"type": "nil"}
	case scorium.VString:
		return map[string]any{"type": "string", "value": v.Str}
	case scorium.VColor:
		return map[string]any{"type": "color", "value": scorium.ColorToHex8(v)}
	case scorium.VDuration:
		return map[string]any{"type": "duration", "value": scorium.DurationToString(v)}
	case scorium.VList:
		items := make([]any, len(v.List))
		for i, item := range v.List {
			items[i] = valueToJSON(item)
		}
		return map[string]any{"type": "list", "value": items}
	}
	return nil
}

func intToString(v scorium.Value) string {
	return (scorium.Value{Kind: scorium.VInt, Int: v.Int}).String()
}
