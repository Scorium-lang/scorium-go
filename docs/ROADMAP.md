# Roadmap

This document separates what `scorium-go` implements from deferred work
so planned features are not mistaken for shipped behavior.

## Status

The native non-Lua ("Core") language core, canonical formatter, schema
validation, and a CLI are implemented. The module passes all 34 vendored
conformance fixtures for stable language version `0.2.0`. It is pre-1.0,
so its public Go API may change between minor versions.

`scorium-go` started as a direct port of `scorium-js`'s `src/` -- the
other Lua-free/Core-only implementation, already correct and
conformance-verified -- translated file-by-file into idiomatic Go rather
than re-derived from the spec independently. See "Porting notes" below
for the deliberate points of departure from a literal translation.

## Implemented

### Language

- nodes, optional headers, leaves, and nested nodes;
- integers (Go's native `int64`, checked against overflow), floats,
  booleans, nil, strings, lists, colors, and durations;
- `@` definitions, `$` interpolation, locals, sibling values, and host
  values;
- arithmetic, comparisons, booleans, calls, and color methods;
- `if`/`elseif`/`else`, numeric `for`, `while`, `return`, and `fn`;
- includes with path containment and cycle detection;
- all three comment forms;
- parsing and byte-preserving formatting of raw `script { }` bodies.

### Tooling and integration

- native Go lexer, parser, evaluator, and formatter (package `scorium`);
- a schema-validation package (`schema.Schema`/`schema.NodeSchema`
  builders, `scorium::schema::*` diagnostic codes matching
  `scorium-rs`'s `scorium-schema` crate);
- catchable `scorium::*` diagnostic codes on `*scorium.ScoriumError`,
  each carrying a structured span and line/column location, plus a
  rendered excerpt via `.Format()`;
- host value and function registration;
- configurable loop, call-depth, and include policies;
- canonical, idempotent formatting;
- a vendored, versioned copy of `scorium-spec`'s conformance fixtures,
  run in CI (`SCORIUM_SPEC_FIXTURES` overrides to a live checkout);
- a `scorium` CLI (`check`/`parse`/`fmt`/`fmt --check`/`eval`/`eval --json`),
  matching `scorium-cli`'s and `scorium-js`'s CLI subcommands and
  generic-runtime framing exactly, including the line-diff `fmt --check`
  and tagged-value JSON `eval --json` both other CLIs have.

## Porting notes

Points where this port deliberately departs from a literal translation
of `scorium-js`, and why:

- **Byte offsets, not UTF-16.** `scorium-js`'s spans use UTF-16 offsets
  (a JS-ism). Go strings are native UTF-8 byte sequences, matching
  `scorium-rs`'s own byte-offset spans -- `scorium-go` uses byte offsets.
- **`(Value, error)` returns, not throw/catch.** Go has no exceptions.
  The evaluator and parser propagate errors explicitly, closer to
  `scorium-rs`'s `Result`/`?` than `scorium-js`'s throw-based control
  flow.
- **Diagnostic codes set directly**, not extracted from a message-string
  convention via regex (`scorium-js`'s `ScoriumError` does this as a
  workaround for its constructor shape; Go has no such constraint).
- **Deterministic schema-validation error ordering.** Go map iteration
  order is randomized; `schema.Validate` sorts keys before iterating so
  results are reproducible, unlike `scorium-js`'s `Map`-insertion-order
  iteration (which is naturally deterministic in JS).

## Deferred

These are directions, not release promises.

### Language-family decisions

- **`script { }` execution -- frozen, not just deferred.** No Lua VM is
  embedded, and none is currently planned. `scorium-go` is itself the
  project's designated vehicle for gathering evidence (via a real
  consumer, AquaTTY) on whether Core alone is sufficient before this is
  reconsidered -- see `scorium-spec/spec/07-conformance-levels.md`.
- **Host-pluggable literal syntax.** Hosts can supply values and
  functions, but cannot register new lexer token shapes.
- **Generic iteration.** Only numeric `for` is specified.
- **Additional escapes and nested comments.** These require a later
  language version and matching conformance fixtures.

### Documentation

- **A full prose language guide and grammar reference**, matching
  `scorium-rs`'s `docs/LANGUAGE.md`/`docs/GRAMMAR.md` depth. Not written
  yet -- `docs/EMBEDDING.md`, this file, and the README's examples are
  the current starting points.

### Go API

- Async/context-aware include loading (`context.Context` support) --
  today `include` uses blocking `os.ReadFile`, matching `scorium-js`'s
  synchronous-by-default approach.
- Richer generated API reference beyond `go doc`/pkg.go.dev's default
  rendering.

### Tooling

- an LSP for diagnostics, completion, hover, and navigation;
- editor syntax packages;
- source maps between formatted output and the original source;
- release/publish automation (tagged Go module releases, GitHub
  Releases) -- deliberately not added yet, before there's a real version
  to release; see `.github/workflows/ci.yml`.

### Integration

- **AquaTTY.** `scorium-go` isn't wired into AquaTTY yet -- that's a
  separate, deliberate next step (replacing AquaTTY's own bespoke
  `internal/scorium` parser and reworking `internal/config/config.go`'s
  mapping/`extends` logic against this package's types), not part of
  this module's own scope.

## Non-goals

Scorium is not intended to be:

- a general-purpose programming language;
- a machine-interchange replacement for JSON;
- a format tied to one application or operating system;
- an API that silently ignores unsupported language constructs.
