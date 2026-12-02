# Changelog

All notable changes to Scorium are recorded here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html)
once it reaches 1.0. Until then, the public API may change between minor
versions.

## [Unreleased]

### Added

- Evaluation budgets from the spec draft (§3, §6):
  `SandboxOptions.MaxEvalSteps` (loop iterations plus function calls,
  default 10,000,000, `scorium::eval::step_budget_exceeded`),
  `MaxStringBytes` (default 16 MiB, `scorium::eval::string_size_exceeded`)
  and `MaxListItems` (default 1,000,000,
  `scorium::eval::list_size_exceeded`). A zero value means the default.
  They stop exponential recursion and interpolation that doubles a string
  on every line.
- `BodyTrailing` (nodes, functions, loops, `elseif` branches) and
  `ThenTrailing`/`ElseTrailing` (`if`) hold the comments before a block's
  closing keyword.

### Fixed

- `include` works again when the base directory is relative (`scorium eval
  main.scor`, `LoadFile("main.scor")`): the base is made absolute before
  the containment check instead of denying every include.
- Deeply nested input (parentheses, lists, calls, unary chains, node and
  control-flow bodies) no longer crashes the process with a fatal stack
  overflow. Parsing stops at 256 combined levels with the new
  `scorium::parse::nesting_too_deep` diagnostic
  (`ParseOptions.MaxNestingDepth` changes the limit). The operands of a
  binary operator count as a level, so `1 + 2 + 3` is two levels and a
  very long operator chain is bounded too.
- A host that raises `MaxFunctionCallDepth` far past what the Go stack can
  hold now gets `scorium::eval::call_depth_exceeded` from deep recursion
  instead of a fatal stack overflow.
- `AllowParentTraversal` no longer switches off every containment check:
  absolute include paths and symlink escapes stay denied with it, and
  `..` may only move between directories inside the allowed root. The
  root is the top-level `BaseDir` for the whole evaluation, so a nested
  file may include `../theme.scor` (with the opt-in) as long as it stays
  inside. A `BaseDir` of `/` no longer denies every include, and a target
  that cannot be canonicalized is denied instead of read unchecked.
- An integer literal outside the signed 64-bit range is now the new
  `scorium::lex::integer_out_of_range` error instead of silently clamping
  to the maximum. `-9223372036854775808` is out of range too (write
  `-9223372036854775807 - 1`).
- A `}` inside a Lua string or comment no longer ends a `script { }`
  body early: the body is scanned with the spec's rules (short strings,
  long strings, line and long comments are skipped). Running a script
  still raises `scorium::eval::script_error`.
- `.5` lexes as `Float(0.5)` and `.5s` as a duration (spec §1), instead of
  failing on a stray `.`.
- A word that starts with a digit but is not exactly a number or duration
  is a bare string, as in Rust (spec §1 "Words"): `1920x1080`, `10.0.0.1`,
  `2024-01-15`, `1st`, `1.5e3`. `2024-01-15` used to evaluate as
  subtraction and `1920x1080` was an error. `1*2` and other squeezed
  operators stay `scorium::lex::squeezed_operator`.
- An unexpected non-ASCII character (`y = 😀`) is reported with a range
  covering the whole character instead of a zero-width range.
- A node header must be one bare word or quoted string. `n ) {`, `m 42 {`
  and `k if {` used to parse with the stray token as the header; they are
  now `scorium::parse::unexpected_token`. Dotted bare headers
  (`cert site.pem {`) are accepted.
- `parse --json` encodes a parameterless function's `parameters` as `[]`
  instead of `null`.
- `eval --json` and `parse --json` print exactly one JSON value on stdout
  even when they fail: the `check --json` result shape with `ok: false`
  and the diagnostic. JSON output no longer escapes `<`, `>` and `&`.
- `fmt` keeps the meaning of nested unary operators and chained
  comparisons: `- -1` formats as `-(-1)` (it was `--1`, a comment), `not
  not x` as `not (not x)`, and `(1 == 1) == true` keeps its parentheses.
- `for` loops whose start, stop and step are all integers run in exact
  64-bit integer arithmetic: `for i = 9007199254740993, 9007199254740993`
  runs once instead of never terminating, and a step that would overflow
  ends the loop. A whole float loop value outside the 64-bit range stays
  a float, so results no longer depend on the CPU architecture.
- Reassignment stops at node boundaries: inside a node body, `key =
  value` updates a `local` only if it was declared in that same body;
  otherwise it emits a leaf (`service { port = port }` now emits `port`
  even when an outer local is called `port`). Parameters and loop
  variables are still never reassigned.
- Comments inside an expression (`x = 1 + --[[ c ]] 2`, `[1, -- c` across
  lines) are accepted and dropped by `fmt` instead of failing to parse.
- `fmt` keeps comments that sit right before a closing `}`, `end`,
  `elseif` or `else` (they were deleted), drops a blank line directly
  after `{`, and formats a file that starts with blank lines the same way
  on every run.
- `fmt` writes whole floats and durations with their shortest round-trip
  digits (`100000000000000000000000.0`, not `99999999999999991611392.0`),
  and `parse --json` no longer uses exponent notation for floats.
- A host function that returns the zero `Value` (Go's absent value) is a
  `scorium::eval::type_error` instead of silently reading as `Int 0`.
  `ValueKind` constants now start at 1 so the zero `Value` is invalid;
  `Value.IsValid` reports it. Return `NilValue()` for nil.
- A dotted bare string with more than two parts (`a.b.c`) evaluates to
  the string `"a.b.c"` instead of failing with "string has no field".

## [0.1.0] - 2026-08-31

### Added

- Initial `scorium-go` implementation: a direct port of `scorium-js`'s
  Core-scope language core (lexer, parser, evaluator, canonical
  formatter) to idiomatic Go, plus a `schema` package matching
  `scorium-rs`'s `scorium-schema` crate and a `scorium` CLI matching
  both other implementations' subcommands (`check`/`parse`/`fmt`/
  `fmt --check`/`eval`/`eval --json`).
- Tooling contract v1 support: `check --json` diagnostics with UTF-16 ranges
  and the portable `parse --json` syntax tree shared with Rust and JavaScript.
- `LoadFile` and `LoadSource` high-level APIs for the common host workflow.
- Passes all 55 applicable fixtures in the vendored 56-fixture
  `scorium-spec` `0.2.1` corpus; the Lua-required case is capability-skipped.
- AquaTTY now consumes the upstream module through a thin adapter and passes
  its full application suite with expressions and contained includes.
- No `script { }` execution -- deliberately frozen at Core scope; see
  `docs/ROADMAP.md` and `scorium-spec/spec/07-conformance-levels.md`.
- `docs/API_STABILITY.md`, documenting the versioning and deprecation policy.
- `IncludeResolver`, letting a host override `include "..."` resolution
  for content that isn't (only) on local disk. `IncludePolicy`'s
  containment checks still apply when no resolver is set (the default,
  unchanged behavior).
- `PackageVersion`, this module's own release version, independent of
  `SCORIUM_LANGUAGE_VERSION`. CI now tags and creates a GitHub Release
  automatically when it changes on `main` -- see `CONTRIBUTING.md`
  "Maintainer release process".

### Fixed

- Reserved words are rejected consistently in every name position.
- Schema headers, required-key ordering, and CLI usage exit status match the
  Rust and JavaScript implementations.
- `scorium --version` reports this module's own release version instead of
  the Scorium language version it implements.

[Unreleased]: https://github.com/Scorium-lang/scorium-go/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/Scorium-lang/scorium-go/releases/tag/v0.1.0
