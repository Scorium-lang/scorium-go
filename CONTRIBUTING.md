# Contributing to Scorium

Thank you for your interest in contributing to Scorium. This document
covers the practical side of contributing. The legal side is covered in
[CONTRIBUTION_PERMISSION.md](./CONTRIBUTION_PERMISSION.md) and
[CONTRIBUTOR_TERMS.md](./CONTRIBUTOR_TERMS.md); please read both before
opening a pull request.

## Project status and scope

`scorium-go` is a young, Core-scope implementation: the full
declarative-becomes-programmable language (nodes, leaves, typed values,
variables, expressions, control flow, `fn`, `include`), the canonical
formatter, schema validation, and a CLI are implemented and tested. No
`script { }` execution -- see `docs/ROADMAP.md` and
`scorium-spec/spec/07-conformance-levels.md` for why that's a deliberate,
not-yet-decided scope boundary, not a gap to casually fill.

Good first contributions:

- Bug fixes with a regression test.
- New test fixtures that exercise documented behavior.
- Documentation improvements.
- Clearer diagnostic messages.

Please open an issue before large feature work, so the design can be
agreed before you invest time in it. `script { }` execution work in
particular should not be started without that decision being resolved
first -- see the House rules note in this family's other repos.

## How to contribute

1. Fork the repository on GitHub (this is explicitly permitted by
   [CONTRIBUTION_PERMISSION.md](./CONTRIBUTION_PERMISSION.md)).
2. Create a branch whose primary purpose is preparing a contribution back
   to the official project.
3. Make your change. Match the surrounding style; keep packages focused.
4. Add or update tests. Do not weaken tests to make the build pass.
5. Make sure everything passes (see "Verification" below).
6. Open a pull request describing what changed and why.

## Verification

Before submitting, run from the repository root:

```bash
gofmt -l .
go vet ./...
go test ./...
go build ./...
```

`gofmt -l .` must print nothing. The CI workflow enforces the same.

`go test ./...` also runs all 55 applicable fixtures from the vendored
56-fixture stable Scorium `0.2.1` corpus. Set `SCORIUM_SPEC_FIXTURES` to a specification
checkout's `conformance/v0.2.1` directory to test that corpus instead.

## Code quality expectations

- **No unchecked type assertions in library code** unless the invariant
  is provable and documented (e.g. a type switch that already excludes
  the impossible case); prefer the two-result form and handle the
  `false` case.
- **No panics in library code** for anything an ordinary caller could
  trigger -- parse/evaluate/format/validate errors are always returned,
  never panicked.
- **Documented exported identifiers.** Every exported type and function
  carries a doc comment.
- **Small, focused files.** One file per concern, mirroring
  `scorium-js`'s `src/` layout (this package started as a direct port of
  it -- see `docs/ROADMAP.md` for the porting notes).
- **`gofmt`-clean and `go vet`-clean.**
- **Deterministic tests.** No network, no reliance on wall-clock time, no
  hidden filesystem assumptions beyond `t.TempDir()`.

## Tests

Unit tests live alongside the code they test (`eval_test.go`,
`schema/schema_test.go`). The shared language corpus lives under
`fixtures/v0.2.1/` and runs via `conformance/conformance_test.go`. When
you add a feature, add a test that fails without it.

## Commit messages and history

Write clear commit messages in the imperative mood ("add color darken
method", not "added"). Keep history readable; the maintainers may squash
or rebase before merging.

## Maintainer release process

Update `PackageVersion` in `version.go` (independent of
`SCORIUM_LANGUAGE_VERSION`, the language version this module implements),
and move the release notes into a non-empty
`## [<PackageVersion>] - YYYY-MM-DD` section in `CHANGELOG.md`, then merge or
push the release commit to `main`.

Unlike `scorium-rs`/`scorium-js`, there is no package registry step: a Go
module is "published" simply by a Git tag existing, discovered lazily by
`go get`/the Go module proxy. Once formatting, vet, tests, and the build
pass, CI checks whether a `v<PackageVersion>` GitHub Release already exists.
If not, it creates that tag (at the release commit) and a GitHub Release
whose body is copied from that version's changelog section -- a missing or
empty section fails release creation. Documentation-only pushes and an
unchanged `PackageVersion` do not create tags or releases.

The release job has GitHub `contents: write` only, to create the tag and
Release; it needs no registry token, since there is no registry.

## Licensing of contributions

By submitting a pull request, you agree to
[CONTRIBUTOR_TERMS.md](./CONTRIBUTOR_TERMS.md), which grants @fi3w0 the
rights needed to maintain, distribute, relicense, and commercially license
Scorium. Scorium is source-available under PolyForm Strict 1.0.0; it is
**not OSI-approved open source**, and contributors must be comfortable with
that.

## Conduct

Be kind and technical. Assume good faith. Critique the work, not the
person.

---

**Legal notice.** These contribution instructions are initial project
terms. They have not been reviewed by a lawyer.
