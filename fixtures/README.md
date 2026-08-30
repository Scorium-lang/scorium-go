# Vendored conformance fixtures

`v0.2.0/` is a **vendored copy** of `scorium-spec/conformance/v0.2.0/`,
not a live reference -- vendoring keeps this repo self-contained and its
CI runnable from a fresh clone, matching `scorium-js`'s `fixtures/`
vendoring pattern exactly.

Vendored from `scorium-spec` commit `f4dca9dc35cb4f63da0a205abcf4fd31a621f3ab`
(2026-08-30).

## Keeping this in sync

There's no automation for this yet -- when `scorium-spec`'s
`conformance/` changes, re-copy it by hand:

```sh
rm -rf fixtures/v0.2.0
cp -r ../scorium-spec/conformance/v0.2.0 fixtures/
```

(assumes `scorium-spec` is checked out as a sibling directory).

For local development against a `scorium-spec` you're actively editing,
set `SCORIUM_SPEC_FIXTURES` to point at its live `conformance/<version>/`
directory instead of using this vendored copy:

```sh
SCORIUM_SPEC_FIXTURES=../scorium-spec/conformance/v0.2.0 go test ./conformance/...
```
