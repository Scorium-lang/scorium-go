# API stability

**Status: pre-1.0, and not yet tagged.** `scorium-go` has no Git tag or
Go module release yet -- `CHANGELOG.md` is still entirely under
`[Unreleased]`. This document describes how the API will change once
tagging starts. It is unrelated to the Scorium *language* version
(`scorium-spec`'s `0.2.1`), which follows its own scheme (`scorium-spec`'s
`spec/00-overview.md`, "Versioning").

## Right now: pinned by commit, not by version

Until the first tag, a consumer (like AquaTTY today) depends on a specific
commit via Go's pseudo-version scheme:

```
require github.com/Scorium-lang/scorium-go v0.0.0-20260830214252-7b2a4f681a64
```

That pins an exact commit. `go get -u` moves it forward with no compatibility
promise at all -- there is no version number to reason about yet, only a
commit hash. This is expected for a pre-release module, not a bug to fix
before the first tag.

## After the first tag: what a version bump means

Go's own tooling enforces nothing for `v0.x.y` (Go's minor-version-suffix
import-path rule only starts at `v2+`), so this project states its own rule
explicitly: `v0.x` -> `v0.(x+1)` MAY break the public API; `v0.x.y` ->
`v0.x.(y+1)` MUST NOT. Anything exported (capitalized) from a non-`internal`
package is the public surface.

## Stability tiers (once tagged)

- **Established** -- `Parse`, `Evaluate`, `Format`, and their option/error
  types, ported from `scorium-js` and exercised by the full conformance
  corpus from the start.
- **Newer, less exposed** -- the `schema` package (including the
  `HeaderValidator` parity work), `LoadFile`/`LoadSource`, and the CLI's
  `--json` output shapes. Behavior is intentional and tested, but has had
  one real external consumer (AquaTTY) for a matter of days.

`scorium.ast/1` (`parse --json`) and the `check --json` diagnostic envelope
are versioned independently as part of
[scorium-spec's tooling contract](https://github.com/Scorium-lang/scorium-spec/blob/main/tooling/README.md)
rather than by this module's own version.

## Deprecation policy (once tagged)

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
- Pin an exact tag (`go get github.com/Scorium-lang/scorium-go@v0.x.y`) once
  tags exist, the same way AquaTTY currently pins an exact commit.
- `go build` and `go vet` fail loudly on a removed or renamed identifier;
  there is no silent runtime breakage from an API removal.
