# Roadmap

The cross-language roadmap lives in `scorium-spec/ROADMAP.md`. This document
records the Go implementation's role and its intentional idioms.

## Status

`scorium-go` implements the non-Lua behavior of language version `0.2.1` and
passes every applicable fixture: 55 pass and the one Lua-required fixture is
capability-skipped. Errors use Go returns, native AST spans use UTF-8 byte
offsets, and machine CLI ranges are converted to UTF-16 as tooling contract v1
requires.

## Delivered roadmap 1-6

1. The fixture runner covers diagnostics, include policies, schema, and
   explicit capability requirements.
2. Reserved-word parsing and schema behavior now match Rust and JavaScript.
3. `scorium check --json` and `scorium parse --json` provide the shared machine
   diagnostic and portable syntax-tree contracts.
4. `LoadFile` and `LoadSource` provide the common read, parse, evaluate, and
   file-relative include path while preserving Go's explicit error style.
5. Editor support comes from the shared `scorium-lsp` executable; a second Go
   server would duplicate protocol behavior without helping users.
6. AquaTTY now uses the upstream module through a thin application adapter.
   Its full tests pass with expressions and contained includes, providing the
   intended real-host evidence without adding Lua.

## Intentional port differences

- Native spans are UTF-8 byte offsets; tooling JSON uses UTF-16 positions.
- Functions return `(value, error)` instead of throwing.
- Diagnostic codes are stored directly on `ScoriumError`.
- Schema traversal sorts Go map keys for deterministic results.
- `script {}` execution remains intentionally unavailable and explicit.

## Next evidence gates

- Add `context.Context` or a host include resolver when blocking filesystem
  access is a demonstrated integration problem.
- Add schema-aware editor diagnostics through the shared LSP after host schema
  discovery is specified.
- Add release automation only alongside a real release decision.

New syntax, generic iteration, extra escapes, nested comments, and Lua remain
deferred until a real workflow and matching specification fixtures justify
them.

## Non-goals

Scorium is not a general-purpose language, a JSON replacement, or a format
tied to AquaTTY or any other single host.
