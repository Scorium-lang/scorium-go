# API stability

**Status: pre-1.0 (`scorium-go` is at `v0.1.0`).** This document describes
how the Go *implementation's* API changes over time. It is unrelated to the
Scorium *language* version (`scorium-spec`'s `0.2.1`), which follows its own
scheme (`scorium-spec`'s `spec/00-overview.md`, "Versioning") and is exposed
here as `SCORIUM_LANGUAGE_VERSION`, independent of `PackageVersion`.

## Depend on a tagged version, not a commit

```
go get github.com/Scorium-lang/scorium-go@v0.1.0
```

A consumer that instead depends on a bare commit (Go's pseudo-version
scheme, `v0.0.0-<timestamp>-<hash>`) gets no compatibility promise at all --
`go get -u` moves it forward with nothing to reason about but a hash. Once a
tag exists, prefer it.

## What a version bump means

Go's own tooling enforces nothing for `v0.x.y` (Go's minor-version-suffix
import-path rule only starts at `v2+`), so this project states its own rule
explicitly: `v0.x` -> `v0.(x+1)` MAY break the public API; `v0.x.y` ->
`v0.x.(y+1)` MUST NOT. Anything exported (capitalized) from a non-`internal`
package is the public surface.

## Stability tiers

- **Established** -- `Parse`, `Evaluate`, `Format`, and their option/error
  types, ported from `scorium-js` and exercised by the full conformance
  corpus from the start.
- **Newer, less exposed** -- the `schema` package (including the
  `HeaderValidator` parity work), `LoadFile`/`LoadSource`, `IncludeResolver`,
  and the CLI's `--json` output shapes. Behavior is intentional and tested,
  but has had one real external consumer (AquaTTY) for a matter of days.

`scorium.ast/1` (`parse --json`) and the `check --json` diagnostic envelope
are versioned independently as part of
[scorium-spec's tooling contract](https://github.com/Scorium-lang/scorium-spec/blob/main/tooling/README.md)
rather than by this module's own version.

## Deprecation policy

Before removing a public identifier:

1. Add a doc comment starting with `Deprecated:` on its own line, per Go's
   own convention -- `go vet`, `staticcheck`, and most editors surface this
   at every call site.
2. Note the deprecation in `CHANGELOG.md` under `### Deprecated`.
3. Keep it working for at least one further minor version.
4. Remove it in a subsequent minor version, noted under `### Removed`.

## Upgrading

- Read `CHANGELOG.md`'s `### Added`/`### Changed`/`### Removed` sections for
  the versions between what you have and what you're moving to.
- Pin an exact tag (`go get github.com/Scorium-lang/scorium-go@v0.x.y`) if
  you want zero surprises pre-1.0; accept `go get -u` only if you're
  prepared to read the changelog before every update.
- `go build` and `go vet` fail loudly on a removed or renamed identifier;
  there is no silent runtime breakage from an API removal.
