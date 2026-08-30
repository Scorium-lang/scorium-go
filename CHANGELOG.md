# Changelog

All notable changes to Scorium are recorded here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html)
once it reaches 1.0. Until then, the public API may change between minor
versions.

## [Unreleased]

### Added

- Initial `scorium-go` implementation: a direct port of `scorium-js`'s
  Core-scope language core (lexer, parser, evaluator, canonical
  formatter) to idiomatic Go, plus a `schema` package matching
  `scorium-rs`'s `scorium-schema` crate and a `scorium` CLI matching
  both other implementations' subcommands (`check`/`parse`/`fmt`/
  `fmt --check`/`eval`/`eval --json`).
- Passes all 34 vendored `scorium-spec` `0.2.0` conformance fixtures.
- No `script { }` execution -- deliberately frozen at Core scope; see
  `docs/ROADMAP.md` and `scorium-spec/spec/07-conformance-levels.md`.
