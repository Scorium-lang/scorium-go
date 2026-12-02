# Security model

`scorium-go` has no `script { }` execution -- it embeds no Lua VM, so
there is no arbitrary-code-execution surface to secure the way
`scorium-rs`'s sandboxed Lua state needs. The threat model is narrower:
the native language core's own resource limits, and `include` path
containment.

## What a `.scor` file can and cannot do

A `.scor` file evaluated through this package, with no host functions
registered, can only:

- define nodes, leaves, and typed values;
- read files via `include`, subject to the configured `IncludePolicy`;
- consume CPU/memory bounded by `SandboxOptions`.

It cannot spawn a process, open a network connection, read an
environment variable, or access anything outside what `include`'s path
policy allows. There is no dynamic code loading and no reflection over
host state.

## Resource limits

- **Loop budget** (`SandboxOptions.MaxLoopIterations`, default
  1,000,000): a single mutable counter shared across the *whole*
  evaluation -- not per-loop -- incremented on every `for`/`while`
  iteration. Exceeding it raises `scorium::eval::loop_budget_exceeded`.
- **Call-depth budget** (`SandboxOptions.MaxFunctionCallDepth`, default
  256): incremented on every Scorium `fn` call, decremented on return.
  Exceeding it raises `scorium::eval::call_depth_exceeded`.
- **Step budget** (`SandboxOptions.MaxEvalSteps`, default 10,000,000):
  loop iterations plus Scorium and host function calls across the whole
  evaluation. It stops exponential work that stays inside both budgets
  above, such as a doubly recursive `fn`. Exceeding it raises
  `scorium::eval::step_budget_exceeded`.
- **String size** (`SandboxOptions.MaxStringBytes`, default 16 MiB): the
  UTF-8 length of any string the evaluation produces, including
  interpolation results and host function results. Exceeding it raises
  `scorium::eval::string_size_exceeded`.
- **List size** (`SandboxOptions.MaxListItems`, default 1,000,000): the
  items of any one list value, from a literal or a host function. Nested
  lists count toward their own list. Exceeding it raises
  `scorium::eval::list_size_exceeded`.
- **Nesting depth** (`ParseOptions.MaxNestingDepth`, default 256):
  bodies, parentheses, lists, call arguments and operator operands nested
  deeper raise `scorium::parse::nesting_too_deep` instead of exhausting
  the stack. The evaluator also caps its own recursion, so a raised
  `MaxFunctionCallDepth` ends in `call_depth_exceeded`, never a crash.

A zero `MaxEvalSteps`, `MaxStringBytes` or `MaxListItems` means the
default, so a `SandboxOptions` literal written before they existed keeps
working.

These limits exist specifically to bound a `.scor` file that doesn't terminate
or recurses unboundedly -- the diagnostic on exceeding either limit is
itself part of the observable, testable contract (every conforming
implementation must raise it, not merely happen not to hang).

## `include` path policy

Default policy (`IncludePolicy` in `scorium-go`):

- `include` is enabled by default; a host may disable it entirely
  (`scorium::eval::includes_disabled`).
- Parent-directory traversal (`..` path components) is **rejected** by
  default; a host may opt in via `AllowParentTraversal`.
- Absolute paths and symlink escapes outside the allowed root are
  rejected regardless of the traversal setting -- not covered by the
  `AllowParentTraversal` opt-in, and must remain denied by default.
- Cycle detection is independent of path policy and always active.

Containment is enforced on the **canonical, symlink-resolved** path, not
just a textual prefix check -- a purely relative path can still escape
`BaseDir` through a symlink, so `checkIncludePath` makes `BaseDir`
absolute, canonicalizes both the include root and the resolved target
(via `filepath.EvalSymlinks`), and requires the target to stay under the
canonical root. The file that passed the check is the file that is read.

- The allowed root is the top-level `BaseDir`, fixed for the whole
  evaluation. An included file resolves its own include paths from its
  own directory, but containment is always checked against that root.
  With `AllowParentTraversal`, `..` can move between directories inside
  the root (`sub/a.scor` including `../theme.scor`), never out of it.
- A missing target is checked on its nearest existing ancestor: inside
  the root it reports `scorium::eval::include_io`, outside it is denied.
  Any other canonicalization failure denies the include (fail closed).
- A `BaseDir` of `/` works: everything below it is inside the root.

## The host's own responsibility

Everything beyond the native core -- reading a file outside `include`'s
policy, spawning a process, calling out to the network -- is a
**capability the host must explicitly grant** via a registered host
function. A plain `.scor` file cannot grant itself anything. Treat every
registered `HostFunction` as a capability handed to the configuration:
prefer pure functions, validate arguments, and audit what each one can
reach.

See [SECURITY.md](../SECURITY.md) for private vulnerability reporting.
