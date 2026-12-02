# Embedding Scorium

`scorium-go` is the native Go implementation for parsing, evaluating,
and formatting `.scor` configuration. It implements the same versioned
language contract as every conforming Scorium implementation and
provides an idiomatic API for Go hosts.

## The pipeline

```text
source text
  -> Parse -> typed AST (*Document)
  -> Evaluate -> ordered entries ([]Entry)
  -> validate / inspect / apply (host decides)
```

Parsing and formatting do not access the filesystem. Evaluation accesses
it only when the document contains `include`, under the configured
include policy. Scorium does not mutate application state; only host
functions can perform host-defined effects.

## Install

```bash
go get github.com/Scorium-lang/scorium-go
```

```go
import scorium "github.com/Scorium-lang/scorium-go"
```

## 1. Parse

```go
source := `
server {
    port = 8080
    enabled = true
}
`

doc, err := scorium.Parse(source, scorium.ParseOptions{SourceName: "config.scor"})
```

The returned `*Document` is the exported AST -- `Item`/`Expr` are
interfaces implemented by one concrete struct per variant (`*LeafDecl`,
`*NodeDecl`, `IntExpr`, `BinaryExpr`, ...); use a type switch to inspect
one. Integer literals use `int64`, Go's native signed 64-bit range.

`Parse` returns a `*ScoriumError` (as a plain `error`) with `Code`
`scorium::lex::*` or `scorium::parse::*` on failure:

```go
doc, err := scorium.Parse("port = 8*2", scorium.ParseOptions{})
if err != nil {
    var se *scorium.ScoriumError
    if errors.As(err, &se) {
        fmt.Println(se.Code, se.Message)
    }
}
```

Diagnostic codes are stable API. Message text is intended for people and
may improve between releases.

## 2. Evaluate

```go
entries, err := scorium.Evaluate(doc, scorium.EvalOptions{})
```

`Entry` is an interface implemented by one concrete struct per kind:

```go
type Entry interface {
    entryNode()
    EntrySpan() Span
}
// *LeafEntry{Key string, Value Value, Span Span}
// *NodeEntry{Name string, Header *string, Children []Entry, Span Span}
// *IncludeEntry{Path string, Span Span}
// *HostCallEntry{Name string, Args []Value, Result Value, Span Span}
```

`HostCallEntry` appears only for a standalone call to a *host*-registered
function used as a full statement (not part of an assignment) --
matching `scorium-rust`'s `Entry::HostCall`. A call to a Scorium `fn`
this way produces no such entry, only what the `fn` body itself emits.

Do not immediately convert entries to a map unless duplicate keys and
repeated nodes have a deliberate policy in your application.

### Values

```go
type Value struct {
    Kind  ValueKind // VInt, VFloat, VBool, VNil, VString, VColor, VDuration, VList
    Int   int64
    Float float64
    Bool  bool
    Str   string
    R, G, B, A uint8              // set when Kind == VColor
    DurationAmount float64        // set when Kind == VDuration
    DurationUnit   string         // "ms", "s", or "m"
    List  []Value                 // set when Kind == VList
}
```

Only the field(s) matching `Kind` are meaningful; switch on `Kind`
before reading a payload field. Keep the tag (`Kind`) when moving values
across JSON boundaries -- see `cmd/scorium`'s `--json` encoding, which
matches `scorium-spec`'s conformance tagged-value scheme exactly.

## 3. Register host capabilities

Values and functions are passed per evaluation:

```go
entries, err := scorium.Evaluate(doc, scorium.EvalOptions{
    HostFunctions: map[string]scorium.HostFunction{
        "double": func(args []scorium.Value) (scorium.Value, error) {
            if len(args) > 0 && args[0].Kind == scorium.VInt {
                return scorium.IntValue(args[0].Int * 2), nil
            }
            return scorium.Value{}, fmt.Errorf("double() expects an integer")
        },
    },
    HostValues: map[string]scorium.Value{
        "environment": scorium.StringValue("production"),
    },
})
```

Scorium `fn` definitions take priority over same-named host functions.
An error returned by a host function is wrapped as
`scorium::eval::type_error`.

Every host function is a capability granted to the configuration. Prefer
pure functions, validate arguments, and do not expose process, network,
secret, or unrestricted filesystem access by accident.

## 4. Validate against a schema

```go
import "github.com/Scorium-lang/scorium-go/schema"

sch := schema.NewSchemaBuilder().
    Node("server", schema.NewNodeSchemaBuilder().
        RequiredKey("host", schema.TypeString).
        RequiredKey("port", schema.TypeInteger).
        Key("timeout", schema.TypeDuration).
        Key("enabled", schema.TypeBoolean).
        Build()).
    Build()

result := sch.Validate(entries)
if result.IsValid() {
    fmt.Println("configuration is valid")
} else {
    for _, e := range result.Errors {
        fmt.Println(e.Format())
    }
}
```

`Validate` collects **every** problem, not just the first. Each
`*schema.SchemaError` embeds `scorium.ScoriumError` (a
`scorium::schema::*` code matching `scorium-rs`'s `scorium-schema` crate
exactly, a structured span) and adds a Levenshtein-based typo
`.Suggestion` for unknown nodes/keys.

### Built-in value types

`schema.TypeString`, `TypeInteger`, `TypeFloat`, `TypeBoolean`,
`TypeColor`, `TypeDuration`, `TypeAny`. `TypeFloat` accepts an `int`
value too (it's promoted, matching `scorium-rust`'s numeric-widening
rule). `schema.ListOf(valueType)` checks each element. `TypeAny` accepts
any typed value.

### Custom host-defined types

```go
percentage := schema.NewCustomType("percentage", func(v scorium.Value) (bool, string) {
    if v.Kind == scorium.VInt && v.Int >= 0 && v.Int <= 100 {
        return true, ""
    }
    return false, fmt.Sprintf("expected a percentage 0..100, found %s", v.TypeName())
})
sch := schema.NewSchemaBuilder().Key("opacity", percentage).Build()
```

> Scope note. A custom type validates a **value that already parsed** as
> one of Scorium's core literals -- it does not add new lexer syntax.

### Duplicate-key policy

```go
schema.NewNodeSchemaBuilder().
    Key("port", schema.TypeInteger).
    SetDuplicateKeyPolicy(schema.DuplicateLastWins). // default is DuplicateError; also DuplicateFirstWins
    Build()
```

## 5. Includes

Set `BaseDir` to the directory containing the entry file:

```go
entries, err := scorium.Evaluate(doc, scorium.EvalOptions{
    BaseDir: "/srv/example/config",
    IncludePolicy: &scorium.IncludePolicy{
        Enabled:              true,
        AllowParentTraversal: false,
    },
})
```

`IncludePolicy` is a pointer: `nil` means the documented defaults
(enabled, parent traversal denied); a non-nil value is used exactly as
given. The defaults enable includes but deny absolute paths, textual
`..` traversal, and symlink escapes outside `BaseDir`. Included files
resolve their own includes relative to their own directory. Include
cycles are always detected.

`include` currently uses Go's synchronous `os.ReadFile`, so evaluate on
a goroutine or during configuration loading rather than in a
latency-sensitive request path.

### Non-filesystem includes

A host whose content isn't (only) on local disk -- addressed by URL, held
in a database, or open as unsaved editor buffers -- can override `include`
resolution entirely by implementing `IncludeResolver` and setting
`EvalOptions.IncludeResolver`, bypassing `IncludePolicy` entirely (a
resolver owns its own path-safety policy):

```go
type myResolver struct{ /* e.g. a handle to your document store */ }

func (r myResolver) Resolve(base, path string) (scorium.ResolvedInclude, error) {
    // Combine base and path however your address space works. Key
    // identifies the target for cycle detection; Base is what nested
    // includes inside it will resolve against next. A returned error
    // denies the include (scorium::eval::include_path_denied).
    return scorium.ResolvedInclude{Key: /* ... */ path, Base: /* ... */ path}, nil
}

func (r myResolver) Load(key string) (string, error) {
    return myDocumentStore.Get(key) // scorium::eval::include_io on error
}

entries, err := scorium.Evaluate(doc, scorium.EvalOptions{IncludeResolver: myResolver{}})
```

`IncludePolicy.Enabled` still gates `include` on or off either way.

## 6. Resource limits

```go
entries, err := scorium.Evaluate(doc, scorium.EvalOptions{
    Sandbox: &scorium.SandboxOptions{
        MaxLoopIterations:    100_000,
        MaxFunctionCallDepth: 64,
    },
})
```

`Sandbox` is a pointer the same way `IncludePolicy` is -- `nil` means
the documented defaults (1,000,000 total loop iterations, 256 nested
Scorium function calls, 10,000,000 evaluation steps, 16 MiB strings and
1,000,000-item lists per evaluation). In a non-nil value, a zero
`MaxEvalSteps`, `MaxStringBytes` or `MaxListItems` means its default. A
limit applies to the whole evaluation, including included files and
nested blocks. `ParseOptions.MaxNestingDepth` (default 256) bounds syntax
nesting.

There are no script instruction or Lua-memory options because this
package does not execute `script { }`.

## 7. Format

```go
canonical := scorium.Format(doc, scorium.FormatOptions{IndentWidth: 4})
compact := scorium.Format(doc, scorium.FormatOptions{IndentWidth: 2})
```

Formatting is deterministic and idempotent. Raw script bodies are
preserved byte-for-byte.

## Safe configuration updates

A host can implement transactional reloads with the staged API:

1. parse and evaluate the new source;
2. validate every entry against application requirements (step 4 above);
3. keep the old configuration if any step fails;
4. compare the old and new entry trees;
5. apply changes only after successful validation.

## Public API at a glance

| Export | Purpose |
| --- | --- |
| `Parse`, `ParseOptions` | Source to typed AST |
| `Evaluate`, `EvalOptions` | AST to ordered entries |
| `Format`, `FormatOptions` | AST to canonical source |
| `SCORIUM_LANGUAGE_VERSION` | Implemented language revision |
| `Document`, `Item`, `Expr` and related types | AST inspection |
| `Entry`, `Value` | Evaluation output |
| `IncludePolicy`, `IncludeResolver`, `SandboxOptions` | Host policy |
| `HostFunction` | Host call contract |
| `ScoriumError` | Diagnostic error type |
| `schema.Schema`, `schema.NodeSchema`, `schema.SchemaError`, `schema.NewCustomType`, `schema.ListOf` | Schema validation |
