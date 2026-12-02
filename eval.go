package scorium

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// IncludePolicy configures `include` behavior (scorium-spec §6). Matches
// scorium-rust's IncludePolicy defaults: Enabled true, AllowParentTraversal
// false.
type IncludePolicy struct {
	Enabled              bool
	AllowParentTraversal bool
}

// ResolvedInclude is the result of resolving one `include "path"` against
// a base: a canonical Key identifying the target (used for cycle
// detection and as the include entry's resolved path) and the Base that
// nested includes found inside it should resolve against next. For the
// built-in filesystem resolution these are the resolved file's path and
// its containing directory, respectively -- a custom resolver is free to
// give both any meaning suited to its own address space.
type ResolvedInclude struct {
	Key  string
	Base string
}

// IncludeResolver is a host-supplied alternative to filesystem-backed
// `include "..."` resolution, for content that isn't (only) on local
// disk -- content addressed by URL, stored in a database, or held as
// unsaved editor buffers. Overrides IncludePolicy's containment/
// traversal checks entirely: a custom resolver owns its own path-safety
// policy.
//
// When EvalOptions.IncludeResolver is nil (the default), `include`
// resolves against the local filesystem exactly as it always has,
// honoring IncludePolicy.
type IncludeResolver interface {
	// Resolve resolves path (as written in `include "path"`) against
	// base. A returned error raises scorium::eval::include_path_denied.
	Resolve(base, path string) (ResolvedInclude, error)
	// Load loads the content behind a key previously returned by
	// Resolve. A returned error raises scorium::eval::include_io.
	Load(key string) (string, error)
}

// SandboxOptions are required-but-defaults-open resource limits
// (scorium-spec §3/§6): existence, configurability, and the error path
// are normative; the default values are recommendations. Script
// instruction/memory limits aren't included -- no Lua VM is embedded, so
// they don't apply yet.
//
// MaxEvalSteps, MaxStringBytes and MaxListItems were added after the
// first release; 0 means their default, so an existing
// &SandboxOptions{MaxLoopIterations: ..., MaxFunctionCallDepth: ...}
// keeps working.
type SandboxOptions struct {
	MaxLoopIterations    int
	MaxFunctionCallDepth int
	// MaxEvalSteps bounds loop iterations plus Scorium and host function
	// calls across one evaluation (scorium::eval::step_budget_exceeded).
	MaxEvalSteps int
	// MaxStringBytes bounds the UTF-8 length of any string value
	// (scorium::eval::string_size_exceeded).
	MaxStringBytes int
	// MaxListItems bounds the items of any one list value; nested lists
	// count toward their own list (scorium::eval::list_size_exceeded).
	MaxListItems int
}

// Defaults for the SandboxOptions limits.
const (
	DefaultMaxLoopIterations    = 1_000_000
	DefaultMaxFunctionCallDepth = 256
	DefaultMaxEvalSteps         = 10_000_000
	DefaultMaxStringBytes       = 16 << 20
	DefaultMaxListItems         = 1_000_000
)

var defaultSandbox = SandboxOptions{
	MaxLoopIterations:    DefaultMaxLoopIterations,
	MaxFunctionCallDepth: DefaultMaxFunctionCallDepth,
	MaxEvalSteps:         DefaultMaxEvalSteps,
	MaxStringBytes:       DefaultMaxStringBytes,
	MaxListItems:         DefaultMaxListItems,
}

// HostFunction is a host function reachable from expressions (f(a, b))
// exactly like a Scorium fn -- "one registry, multiple surfaces"
// (scorium-spec §6). A user-defined fn of the same name takes priority
// (matches scorium-rust: it checks its own functions map before falling
// back to the host registry). An error returned here is wrapped as
// scorium::eval::type_error, matching scorium-rust's
// Result<Value, String> host-function contract. Returning the zero Value
// (Go's absent value) is a type_error too; return NilValue() for nil.
type HostFunction func(args []Value) (Value, error)

// EvalOptions configures Evaluate. IncludePolicy and Sandbox are
// pointers: nil means "use the documented defaults"; a non-nil value is
// used exactly as given (Go has no partial-struct-merge idiom, unlike
// scorium-js's Partial<T> options).
type EvalOptions struct {
	// BaseDir is the directory relative `include "..."` paths resolve
	// from. Defaults to the current working directory, matching a
	// source with no file of its own.
	BaseDir       string
	IncludePolicy *IncludePolicy
	// IncludeResolver overrides filesystem-backed `include` resolution
	// when set. See IncludeResolver.
	IncludeResolver IncludeResolver
	Sandbox         *SandboxOptions
	// HostFunctions is reachable via f(args) calls -- identifier-
	// resolution step 4 is host *values*, not functions; see HostValues.
	HostFunctions map[string]HostFunction
	// HostValues is identifier resolution step 4 (scorium-spec §1):
	// reachable as a plain identifier in expressions, after locals/
	// @-vars/sibling-leaves and before the fallback-to-string.
	HostValues map[string]Value
}

// A lexical binding. reassignable distinguishes a genuine `local`
// declaration (updatable via a later `name = expr` leaf, scorium-spec §1
// "Reassignment") from a function parameter or for-loop variable, which
// is NOT reassignable this way -- confirmed by scorium-rust's own test:
// a leaf named the same as a fn parameter still emits a leaf, it doesn't
// silently vanish into a no-op self-reassignment.
type binding struct {
	value        Value
	reassignable bool
}
type frame map[string]*binding

// evalBudget holds the mutable sandbox counters. Always shared by
// pointer across every evalCtx copy -- the loop budget is one counter
// across the *whole* evaluation (scorium-spec §3), not per-scope.
type evalBudget struct {
	loopIterationsUsed int
	stepsUsed          int
	callDepth          int
	// nesting counts evalItem/evalExpr frames currently on the Go stack,
	// so a host that raises MaxFunctionCallDepth past what the stack can
	// hold gets call_depth_exceeded instead of a fatal stack overflow.
	nesting int
}

// maxEvalNesting bounds evalItem/evalExpr recursion. Parse already caps
// syntactic nesting, so only Scorium function recursion can approach it;
// at roughly 2 KB of Go stack per level it stays far below Go's default
// 1 GB maximum stack.
const maxEvalNesting = 50_000

func enterNesting(ctx *evalCtx) error {
	ctx.budget.nesting++
	if ctx.budget.nesting > maxEvalNesting {
		ctx.budget.nesting--
		return newBareError("scorium::eval::call_depth_exceeded",
			fmt.Sprintf("evaluation nested deeper than %d levels; this function may recurse forever", maxEvalNesting))
	}
	return nil
}

type evalCtx struct {
	source *SourceFile
	// @-variables: one flat scope, global to the whole evaluation, never
	// reassignable. A shared map (Go maps are reference types), so
	// mutating it through any evalCtx copy is visible to all.
	atVars map[string]Value
	// Locals/params/loop-vars: a stack of block scopes, innermost last.
	// A pointer, since push/pop must be visible across the shallow
	// evalCtx copies made when the sink is swapped (see sink below) --
	// matches scorium-js's ctx.locals being the same array reference
	// across a `{...ctx, sink: children}` spread.
	locals *[]frame
	// nodeBoundaries holds len(*locals) at the start of each open node
	// body, innermost last. `key = value` only reassigns a local declared
	// at or above the innermost boundary (scorium-spec §1 Reassignment).
	nodeBoundaries *[]int
	// fn definitions: one flat scope (scorium-rust's own model is flat
	// too). A shared map.
	functions     map[string]*FnDef
	hostFunctions map[string]HostFunction
	hostValues    map[string]Value
	// Where node/leaf/include/hostCall entries produced right now are
	// appended. A pointer, swapped (not appended-to-globally) on
	// entering a node body, so sibling-leaf resolution only ever sees
	// the current body, never an ancestor's.
	sink *[]Entry
	// Where relative `include` paths resolve from -- changes to the
	// included file's own directory inside its evaluation (scorium-rust
	// does the same).
	baseDir         string
	includePolicy   IncludePolicy
	includeResolver IncludeResolver
	includeStack    []string
	// includeRoot is the allowed root, fixed for the whole evaluation:
	// the top-level BaseDir, canonicalized on first use (scorium-spec §6).
	includeRoot          *includeRoot
	maxLoopIterations    int
	maxFunctionCallDepth int
	maxEvalSteps         int
	maxStringBytes       int
	maxListItems         int
	budget               *evalBudget
}

type flowKind uint8

const (
	flowNormal flowKind = iota
	flowReturn
)

type flow struct {
	kind    flowKind
	value   Value
	span    Span
	hasSpan bool
}

var normalFlow = flow{kind: flowNormal}

// Evaluate evaluates the full language core (scorium-spec §1-3, §6)
// except script {} -- see README.md "Current scope".
func Evaluate(doc *Document, options EvalOptions) ([]Entry, error) {
	sandbox := defaultSandbox
	if options.Sandbox != nil {
		sandbox = *options.Sandbox
		if sandbox.MaxEvalSteps <= 0 {
			sandbox.MaxEvalSteps = DefaultMaxEvalSteps
		}
		if sandbox.MaxStringBytes <= 0 {
			sandbox.MaxStringBytes = DefaultMaxStringBytes
		}
		if sandbox.MaxListItems <= 0 {
			sandbox.MaxListItems = DefaultMaxListItems
		}
	}
	includePolicy := IncludePolicy{Enabled: true, AllowParentTraversal: false}
	if options.IncludePolicy != nil {
		includePolicy = *options.IncludePolicy
	}
	baseDir := options.BaseDir
	if baseDir == "" {
		wd, err := os.Getwd()
		if err == nil {
			baseDir = wd
		}
	}
	source := doc.Source
	if source == nil {
		source = &SourceFile{Name: "<input>", Text: ""}
	}
	locals := []frame{{}}
	boundaries := []int{}
	sink := []Entry{}
	ctx := &evalCtx{
		source:               source,
		atVars:               map[string]Value{},
		locals:               &locals,
		nodeBoundaries:       &boundaries,
		functions:            map[string]*FnDef{},
		hostFunctions:        options.HostFunctions,
		hostValues:           options.HostValues,
		sink:                 &sink,
		baseDir:              baseDir,
		includePolicy:        includePolicy,
		includeResolver:      options.IncludeResolver,
		includeRoot:          &includeRoot{dir: baseDir},
		maxLoopIterations:    sandbox.MaxLoopIterations,
		maxFunctionCallDepth: sandbox.MaxFunctionCallDepth,
		maxEvalSteps:         sandbox.MaxEvalSteps,
		maxStringBytes:       sandbox.MaxStringBytes,
		maxListItems:         sandbox.MaxListItems,
		budget:               &evalBudget{},
	}
	if ctx.hostFunctions == nil {
		ctx.hostFunctions = map[string]HostFunction{}
	}
	if ctx.hostValues == nil {
		ctx.hostValues = map[string]Value{}
	}
	f, err := evalItems(doc.Items, ctx)
	if err != nil {
		return nil, err
	}
	if f.kind == flowReturn {
		span := Span{Start: 0, End: 1}
		if f.hasSpan {
			span = f.span
		}
		return nil, newError("scorium::eval::return_outside_function", "`return` is only valid inside a Scorium function", ctx.source, span)
	}
	return *ctx.sink, nil
}

func evalItems(items []Item, ctx *evalCtx) (flow, error) {
	for _, item := range items {
		f, err := evalItem(item, ctx)
		if err != nil {
			return flow{}, err
		}
		if f.kind == flowReturn {
			return f, nil
		}
	}
	return normalFlow, nil
}

// evalBlockScoped runs body with a fresh, popped-after block scope (node
// bodies, if/while bodies) -- so a local declared inside doesn't leak to
// siblings evaluated afterward.
func evalBlockScoped(body []Item, ctx *evalCtx) (flow, error) {
	*ctx.locals = append(*ctx.locals, frame{})
	f, err := evalItems(body, ctx)
	*ctx.locals = (*ctx.locals)[:len(*ctx.locals)-1]
	return f, err
}

func currentFrame(ctx *evalCtx) frame {
	return (*ctx.locals)[len(*ctx.locals)-1]
}

func resolveLocal(ctx *evalCtx, name string) (Value, bool) {
	locals := *ctx.locals
	for idx := len(locals) - 1; idx >= 0; idx-- {
		if b, ok := locals[idx][name]; ok {
			return b.value, true
		}
	}
	return Value{}, false
}

// resolveSiblingLeaf is §1 resolution step 3: a leaf emitted earlier in
// the *same* body (ctx.sink is swapped per node body, so this never
// reaches into an enclosing/ancestor body). Most recent match wins if a
// key repeats.
func resolveSiblingLeaf(ctx *evalCtx, name string) (Value, bool) {
	sink := *ctx.sink
	for idx := len(sink) - 1; idx >= 0; idx-- {
		if leaf, ok := sink[idx].(*LeafEntry); ok && leaf.Key == name {
			return leaf.Value, true
		}
	}
	return Value{}, false
}

// isBound reports whether name resolves to anything bindable (steps 1-4
// of §1). Used to decide the uncalled-member fallback-to-string rule.
func isBound(ctx *evalCtx, name string) bool {
	if _, ok := resolveLocal(ctx, name); ok {
		return true
	}
	if _, ok := ctx.atVars[name]; ok {
		return true
	}
	if _, ok := resolveSiblingLeaf(ctx, name); ok {
		return true
	}
	if _, ok := ctx.hostValues[name]; ok {
		return true
	}
	return false
}

// setLocalIfExists implements §1's leaf-reassignment rule: only a
// `local` declared inside the innermost open node body (or anywhere, at
// top level) is updated in place. Reassignment stops at the node
// boundary, so `service { port = port }` emits a leaf even when an outer
// local is called `port`. A param/loop-var binding is never reassigned
// (the leaf still emits). Stops at the first (innermost) match either
// way -- lexical shadowing.
func setLocalIfExists(ctx *evalCtx, name string, value Value) bool {
	locals := *ctx.locals
	boundary := 0
	if bounds := *ctx.nodeBoundaries; len(bounds) > 0 {
		boundary = bounds[len(bounds)-1]
	}
	for idx := len(locals) - 1; idx >= boundary; idx-- {
		if b, ok := locals[idx][name]; ok {
			if !b.reassignable {
				return false
			}
			b.value = value
			return true
		}
	}
	return false
}

func evalItem(item Item, ctx *evalCtx) (flow, error) {
	if err := enterNesting(ctx); err != nil {
		if se, ok := err.(*ScoriumError); ok {
			se.AttachSpan(ctx.source, item.ItemSpan())
		}
		return flow{}, err
	}
	f, err := evalItemInner(item, ctx)
	ctx.budget.nesting--
	if err != nil {
		if se, ok := err.(*ScoriumError); ok {
			se.AttachSpan(ctx.source, item.ItemSpan())
		}
		return flow{}, err
	}
	return f, nil
}

func evalItemInner(item Item, ctx *evalCtx) (flow, error) {
	switch it := item.(type) {
	case *VarDef:
		v, err := evalExpr(it.Value, ctx)
		if err != nil {
			return flow{}, err
		}
		ctx.atVars[it.Name] = v
		return normalFlow, nil
	case *LocalStmt:
		v, err := evalExpr(it.Value, ctx)
		if err != nil {
			return flow{}, err
		}
		currentFrame(ctx)[it.Name] = &binding{value: v, reassignable: true}
		return normalFlow, nil
	case *LeafDecl:
		v, err := evalExpr(it.Value, ctx)
		if err != nil {
			return flow{}, err
		}
		if !setLocalIfExists(ctx, it.Key, v) {
			*ctx.sink = append(*ctx.sink, &LeafEntry{Key: it.Key, Value: v, Span: it.Span})
		}
		return normalFlow, nil
	case *NodeDecl:
		var header *string
		if it.Header != nil {
			header = &it.Header.Text
		}
		children := []Entry{}
		childCtx := *ctx
		childCtx.sink = &children
		*ctx.nodeBoundaries = append(*ctx.nodeBoundaries, len(*ctx.locals))
		f, err := evalBlockScoped(it.Body, &childCtx)
		*ctx.nodeBoundaries = (*ctx.nodeBoundaries)[:len(*ctx.nodeBoundaries)-1]
		if err != nil {
			return flow{}, err
		}
		if f.kind == flowReturn {
			return f, nil
		}
		*ctx.sink = append(*ctx.sink, &NodeEntry{Name: it.Name, Header: header, Children: children, Span: it.Span})
		return normalFlow, nil
	case *FnDef:
		ctx.functions[it.Name] = it
		return normalFlow, nil
	case *ScriptBlock:
		// Explicit-error requirement (scorium-spec §1/§5): a build that
		// doesn't embed Lua must raise a clear diagnostic on script{},
		// never silently skip it or treat the body as a no-op.
		return flow{}, newBareError("scorium::eval::script_error", "script {} execution is not implemented in scorium-go (no Lua VM embedded; see scorium-spec §7, still unapproved)")
	case *IncludeStmt:
		pathVal, err := evalExpr(it.Path, ctx)
		if err != nil {
			return flow{}, err
		}
		if pathVal.Kind != VString {
			return flow{}, newBareError("scorium::eval::type_error", "an include path must be a string, found "+pathVal.TypeName())
		}
		return execInclude(pathVal.Str, ctx, it.Span)
	case *ExprStmt:
		if err := execCallStmt(it.Expr, it.Span, ctx); err != nil {
			return flow{}, err
		}
		return normalFlow, nil
	case *IfStmt:
		if truthy, err := evalTruthy(it.Cond, ctx); err != nil {
			return flow{}, err
		} else if truthy {
			return evalBlockScoped(it.ThenBody, ctx)
		}
		for _, branch := range it.Elifs {
			truthy, err := evalTruthy(branch.Cond, ctx)
			if err != nil {
				return flow{}, err
			}
			if truthy {
				return evalBlockScoped(branch.Body, ctx)
			}
		}
		if it.HasElse {
			return evalBlockScoped(it.ElseBody, ctx)
		}
		return normalFlow, nil
	case *ForStmt:
		return evalFor(it, ctx)
	case *WhileStmt:
		for {
			truthy, err := evalTruthy(it.Cond, ctx)
			if err != nil {
				return flow{}, err
			}
			if !truthy {
				return normalFlow, nil
			}
			if err := checkLoopBudget(ctx); err != nil {
				return flow{}, err
			}
			f, err := evalBlockScoped(it.Body, ctx)
			if err != nil {
				return flow{}, err
			}
			if f.kind == flowReturn {
				return f, nil
			}
		}
	case *ReturnStmt:
		if it.Value == nil {
			return flow{kind: flowReturn, value: NilValue(), span: it.Span, hasSpan: true}, nil
		}
		v, err := evalExpr(it.Value, ctx)
		if err != nil {
			return flow{}, err
		}
		return flow{kind: flowReturn, value: v, span: it.Span, hasSpan: true}, nil
	}
	return normalFlow, nil
}

func evalTruthy(expr Expr, ctx *evalCtx) (bool, error) {
	v, err := evalExpr(expr, ctx)
	if err != nil {
		return false, err
	}
	return v.IsTruthy(), nil
}

func evalFor(it *ForStmt, ctx *evalCtx) (flow, error) {
	startV, err := evalExpr(it.Start, ctx)
	if err != nil {
		return flow{}, err
	}
	if _, err := requireNumber(startV); err != nil {
		return flow{}, err
	}
	stopV, err := evalExpr(it.Stop, ctx)
	if err != nil {
		return flow{}, err
	}
	if _, err := requireNumber(stopV); err != nil {
		return flow{}, err
	}
	stepV := IntValue(1)
	if it.Step != nil {
		stepV, err = evalExpr(it.Step, ctx)
		if err != nil {
			return flow{}, err
		}
		if _, err := requireNumber(stepV); err != nil {
			return flow{}, err
		}
	}
	if (stepV.Kind == VInt && stepV.Int == 0) || (stepV.Kind == VFloat && stepV.Float == 0) {
		return flow{}, newBareError("scorium::eval::type_error", "a `for` step of 0 is invalid")
	}
	body := func(loopVal Value) (flow, error) {
		if err := checkLoopBudget(ctx); err != nil {
			return flow{}, err
		}
		*ctx.locals = append(*ctx.locals, frame{it.VarName: &binding{value: loopVal, reassignable: false}})
		f, err := evalItems(it.Body, ctx)
		*ctx.locals = (*ctx.locals)[:len(*ctx.locals)-1]
		return f, err
	}

	// All-Int loops run in exact int64 arithmetic (scorium-spec §3): a
	// float64 counter cannot represent every value past 2^53. A step that
	// would overflow ends the loop after the current iteration.
	if startV.Kind == VInt && stopV.Kind == VInt && stepV.Kind == VInt {
		start, stop, step := startV.Int, stopV.Int, stepV.Int
		for i := start; (step > 0 && i <= stop) || (step < 0 && i >= stop); {
			f, err := body(IntValue(i))
			if err != nil || f.kind == flowReturn {
				return f, err
			}
			next, ok := checkedAddInt64(i, step)
			if !ok {
				break
			}
			i = next
		}
		return normalFlow, nil
	}

	startN, _ := numberOf(startV)
	stopN, _ := numberOf(stopV)
	stepN, _ := numberOf(stepV)
	for i := startN; (stepN > 0 && i <= stopN) || (stepN < 0 && i >= stopN); i += stepN {
		f, err := body(loopNumber(i))
		if err != nil || f.kind == flowReturn {
			return f, err
		}
	}
	return normalFlow, nil
}

// loopNumber is a float loop's variable: Int when the value is whole and
// fits in int64, Float otherwise. The range check keeps the conversion
// defined (int64 of an out-of-range float differs between CPUs).
func loopNumber(f float64) Value {
	if f == math.Trunc(f) && f >= i64MinAsF64 && f < i64MaxPlusOneAsF64 {
		return IntValue(int64(f))
	}
	return FloatValue(f)
}

// execCallStmt handles a standalone call statement (always a CallExpr --
// the parser doesn't accept any other shape at statement position).
// Matches scorium-rust's exec_call_stmt: a call to a *host* function
// (not a Scorium fn) emits a hostCall entry recording its name,
// arguments, and result; anything else (a Scorium fn call, whose body
// already emits its own entries) is just evaluated for its side effect.
func execCallStmt(expr Expr, span Span, ctx *evalCtx) error {
	if call, ok := expr.(CallExpr); ok {
		if ident, ok := call.Callee.(IdentExpr); ok {
			if _, isFn := ctx.functions[ident.Name]; !isFn {
				if hostFn, ok := ctx.hostFunctions[ident.Name]; ok {
					args := make([]Value, len(call.Args))
					for i, a := range call.Args {
						v, err := evalExpr(a, ctx)
						if err != nil {
							return err
						}
						args[i] = v
					}
					result, err := callHost(ctx, ident.Name, hostFn, args)
					if err != nil {
						return err
					}
					*ctx.sink = append(*ctx.sink, &HostCallEntry{Name: ident.Name, Args: args, Result: result, Span: span})
					return nil
				}
			}
		}
	}
	_, err := evalExpr(expr, ctx) // side effect only: any entries the callee's body produces land in ctx.sink
	return err
}

// includeTarget is a filesystem include that passed the path policy.
// Name is the lexical path used for diagnostics; Canonical is the
// symlink-free path that is actually read (so the file checked is the
// file opened) and used for cycle detection. Missing is set when the
// target does not exist inside the root: the caller reports include_io.
type includeTarget struct {
	Name      string
	Canonical string
	Missing   bool
}

// includeRoot lazily canonicalizes the evaluation's allowed root, so an
// evaluation without includes never touches the filesystem.
type includeRoot struct {
	dir       string
	resolved  bool
	canonical string
	err       error
}

func (r *includeRoot) get() (string, error) {
	if !r.resolved {
		r.resolved = true
		// A relative root ("" or "." from filepath.Dir("main.scor")) is
		// made absolute first; otherwise its canonical form never
		// prefixes a canonical target and every include is denied.
		abs, err := filepath.Abs(r.dir)
		if err == nil {
			abs, err = filepath.EvalSymlinks(abs)
		}
		r.canonical, r.err = abs, err
	}
	return r.canonical, r.err
}

// checkIncludePath enforces path containment (scorium-spec §6):
//
//  1. An absolute path is always denied. A textual `..` component is
//     denied unless the host opted into AllowParentTraversal.
//  2. The allowed root -- the top-level BaseDir, fixed for the whole
//     evaluation -- is made absolute and canonicalized; failure denies.
//  3. The target, resolved against the including file's own directory,
//     is canonicalized and must lie inside the root. With
//     AllowParentTraversal, `..` can move between directories inside the
//     root, never out of it; symlink escapes are denied either way.
//  4. A missing target is checked on its nearest existing ancestor: inside
//     the root it reports include_io, outside it is denied. Any other
//     canonicalization failure denies (fail closed).
func checkIncludePath(pathStr string, ctx *evalCtx) (includeTarget, error) {
	if !ctx.includePolicy.Enabled {
		return includeTarget{}, newBareError("scorium::eval::includes_disabled", "`include` is disabled by the host application")
	}
	denied := func(reason string) error {
		return newBareError("scorium::eval::include_path_denied", "include path `"+pathStr+"` "+reason)
	}
	if isAbsoluteIncludePath(pathStr) {
		return includeTarget{}, denied("is absolute; includes must be relative to the including file")
	}
	if !ctx.includePolicy.AllowParentTraversal && hasParentTraversalComponent(pathStr) {
		return includeTarget{}, denied("is not allowed by the host's path policy")
	}
	root, err := ctx.includeRoot.get()
	if err != nil {
		return includeTarget{}, denied("cannot be checked: the include root is unavailable")
	}
	base, err := filepath.Abs(ctx.baseDir)
	if err == nil {
		base, err = filepath.EvalSymlinks(base)
	}
	if err != nil {
		return includeTarget{}, denied("cannot be checked: the including directory is unavailable")
	}
	resolved := filepath.Join(base, pathStr)
	canonicalTarget, err := filepath.EvalSymlinks(resolved)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if ancestor, ok := nearestExistingAncestor(resolved); ok && pathWithin(ancestor, root) {
				return includeTarget{Name: resolved, Canonical: resolved, Missing: true}, nil
			}
		}
		return includeTarget{}, denied("cannot be resolved inside the include root")
	}
	if !pathWithin(canonicalTarget, root) {
		return includeTarget{}, denied("escapes the include root")
	}
	return includeTarget{Name: resolved, Canonical: canonicalTarget}, nil
}

func isAbsoluteIncludePath(p string) bool {
	return filepath.IsAbs(p) || filepath.VolumeName(p) != "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\")
}

// nearestExistingAncestor canonicalizes the closest ancestor of p that
// exists.
func nearestExistingAncestor(p string) (string, bool) {
	for dir := filepath.Dir(p); ; dir = filepath.Dir(dir) {
		if canonical, err := filepath.EvalSymlinks(dir); err == nil {
			return canonical, true
		}
		if parent := filepath.Dir(dir); parent == dir {
			return "", false
		}
	}
}

// pathWithin reports whether target is root or inside it. Both must be
// canonical. A root that already ends in a separator (`/`, `C:\`) is
// used as the prefix as is.
func pathWithin(target, root string) bool {
	if target == root {
		return true
	}
	prefix := root
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return strings.HasPrefix(target, prefix)
}

func hasParentTraversalComponent(p string) bool {
	for _, part := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return true
		}
	}
	return false
}

func execIncludeViaResolver(resolver IncludeResolver, pathStr string, ctx *evalCtx, span Span) (flow, error) {
	if !ctx.includePolicy.Enabled {
		return flow{}, newBareError("scorium::eval::includes_disabled", "`include` is disabled by the host application")
	}
	resolved, err := resolver.Resolve(ctx.baseDir, pathStr)
	if err != nil {
		return flow{}, newBareError("scorium::eval::include_path_denied", "include path `"+pathStr+"` was denied by the host resolver")
	}
	for _, c := range ctx.includeStack {
		if c == resolved.Key {
			chain := strings.Join(append(append([]string{}, ctx.includeStack...), resolved.Key), " -> ")
			return flow{}, newBareError("scorium::eval::include_cycle", "include cycle detected: "+chain)
		}
	}
	content, err := resolver.Load(resolved.Key)
	if err != nil {
		return flow{}, newBareError("scorium::eval::include_io", "failed to read include `"+pathStr+"`: "+err.Error())
	}
	includedDoc, err := Parse(content, ParseOptions{SourceName: resolved.Key})
	if err != nil {
		return flow{}, newBareError("scorium::eval::include_parse", "include `"+pathStr+"` failed to parse: "+err.Error())
	}
	*ctx.sink = append(*ctx.sink, &IncludeEntry{Path: pathStr, Span: span})
	includedSource := includedDoc.Source
	if includedSource == nil {
		includedSource = &SourceFile{Name: resolved.Key, Text: content}
	}
	childCtx := *ctx
	childCtx.source = includedSource
	childCtx.baseDir = resolved.Base
	childCtx.includeStack = append(append([]string{}, ctx.includeStack...), resolved.Key)
	return evalItems(includedDoc.Items, &childCtx)
}

func execInclude(pathStr string, ctx *evalCtx, span Span) (flow, error) {
	if ctx.includeResolver != nil {
		return execIncludeViaResolver(ctx.includeResolver, pathStr, ctx, span)
	}
	target, err := checkIncludePath(pathStr, ctx)
	if err != nil {
		return flow{}, err
	}
	if target.Missing {
		return flow{}, newBareError("scorium::eval::include_io", "failed to read include `"+pathStr+"`: no such file")
	}
	for _, c := range ctx.includeStack {
		if c == target.Canonical {
			chain := strings.Join(append(append([]string{}, ctx.includeStack...), target.Canonical), " -> ")
			return flow{}, newBareError("scorium::eval::include_cycle", "include cycle detected: "+chain)
		}
	}
	content, err := os.ReadFile(target.Canonical)
	if err != nil {
		return flow{}, newBareError("scorium::eval::include_io", "failed to read include `"+pathStr+"`: "+err.Error())
	}
	includedDoc, err := Parse(string(content), ParseOptions{SourceName: target.Name})
	if err != nil {
		return flow{}, newBareError("scorium::eval::include_parse", "include `"+pathStr+"` failed to parse: "+err.Error())
	}
	*ctx.sink = append(*ctx.sink, &IncludeEntry{Path: pathStr, Span: span})
	includedSource := includedDoc.Source
	if includedSource == nil {
		includedSource = &SourceFile{Name: target.Name, Text: string(content)}
	}
	childCtx := *ctx
	childCtx.source = includedSource
	childCtx.baseDir = filepath.Dir(target.Name)
	childCtx.includeStack = append(append([]string{}, ctx.includeStack...), target.Canonical)
	// Shares sink/variables/functions by reference and propagates
	// `return` through an include reached from a Scorium function.
	return evalItems(includedDoc.Items, &childCtx)
}

// checkLoopBudget enforces the total for/while iterations allowed across
// one whole evaluation (scorium-spec §3), not per-loop. Each iteration is
// also one evaluation step.
func checkLoopBudget(ctx *evalCtx) error {
	ctx.budget.loopIterationsUsed++
	if ctx.budget.loopIterationsUsed > ctx.maxLoopIterations {
		return newBareError("scorium::eval::loop_budget_exceeded",
			fmt.Sprintf("loop budget exceeded (%d iterations); this program may not terminate", ctx.maxLoopIterations))
	}
	return countStep(ctx)
}

// countStep counts one evaluation step (a loop iteration or a Scorium or
// host function call, scorium-spec §3). The step past the limit fails,
// which stops exponential work that stays inside the loop budget and the
// call depth, such as a doubly recursive fn.
func countStep(ctx *evalCtx) error {
	ctx.budget.stepsUsed++
	if ctx.budget.stepsUsed > ctx.maxEvalSteps {
		return newBareError("scorium::eval::step_budget_exceeded",
			fmt.Sprintf("evaluation step budget exceeded (%d loop iterations and function calls)", ctx.maxEvalSteps))
	}
	return nil
}

func stringSizeError(ctx *evalCtx) error {
	return newBareError("scorium::eval::string_size_exceeded",
		fmt.Sprintf("a string is longer than the limit of %d bytes", ctx.maxStringBytes))
}

// checkString enforces MaxStringBytes on a string produced by evaluation.
func checkString(ctx *evalCtx, s string) (Value, error) {
	if len(s) > ctx.maxStringBytes {
		return Value{}, stringSizeError(ctx)
	}
	return StringValue(s), nil
}

func checkListLen(ctx *evalCtx, n int) error {
	if n > ctx.maxListItems {
		return newBareError("scorium::eval::list_size_exceeded",
			fmt.Sprintf("a list has %d items, more than the limit of %d", n, ctx.maxListItems))
	}
	return nil
}

// checkHostValue applies the string and list size limits to a value that
// came from the host, including every list nested inside it.
func checkHostValue(ctx *evalCtx, v Value) error {
	switch v.Kind {
	case VString:
		if len(v.Str) > ctx.maxStringBytes {
			return stringSizeError(ctx)
		}
	case VList:
		if err := checkListLen(ctx, len(v.List)); err != nil {
			return err
		}
		for _, item := range v.List {
			if err := checkHostValue(ctx, item); err != nil {
				return err
			}
		}
	}
	return nil
}

func requireNumber(v Value) (float64, error) {
	if v.Kind == VInt {
		return float64(v.Int), nil
	}
	if v.Kind == VFloat {
		return v.Float, nil
	}
	return 0, newBareError("scorium::eval::type_error", "expected a number, found "+v.TypeName())
}

func evalExpr(expr Expr, ctx *evalCtx) (Value, error) {
	if err := enterNesting(ctx); err != nil {
		return Value{}, err
	}
	v, err := evalExprInner(expr, ctx)
	ctx.budget.nesting--
	return v, err
}

func evalExprInner(expr Expr, ctx *evalCtx) (Value, error) {
	switch e := expr.(type) {
	case IntExpr:
		return IntValue(e.Value), nil
	case FloatExpr:
		return FloatValue(e.Value), nil
	case BoolExpr:
		return BoolValue(e.Value), nil
	case NilExpr:
		return NilValue(), nil
	case StrExpr:
		if e.Lit.Kind == StrLitQuoted {
			return checkString(ctx, e.Lit.Text)
		}
		s, err := evalBareParts(e.Lit.Parts, ctx)
		if err != nil {
			return Value{}, err
		}
		return checkString(ctx, s)
	case ColorExpr:
		return parseColor(e.Hex), nil
	case DurationExpr:
		if e.Unit != "ms" && e.Unit != "s" && e.Unit != "m" {
			return Value{}, newBareError("scorium::eval::type_error", "unknown duration unit "+e.Unit)
		}
		return DurationValue(e.Amount, e.Unit), nil
	case ListExpr:
		if err := checkListLen(ctx, len(e.Items)); err != nil {
			return Value{}, err
		}
		items := make([]Value, len(e.Items))
		for i, it := range e.Items {
			v, err := evalExpr(it, ctx)
			if err != nil {
				return Value{}, err
			}
			items[i] = v
		}
		return ListValue(items), nil
	case IdentExpr:
		// §1 resolution, all five steps: local/param/loop-var,
		// @-variable, sibling leaf, host value, fallback to a literal
		// string.
		if v, ok := resolveLocal(ctx, e.Name); ok {
			return v, nil
		}
		if v, ok := ctx.atVars[e.Name]; ok {
			return v, nil
		}
		if v, ok := resolveSiblingLeaf(ctx, e.Name); ok {
			return v, nil
		}
		if v, ok := ctx.hostValues[e.Name]; ok {
			return v, nil
		}
		return checkString(ctx, e.Name)
	case UnaryExpr:
		v, err := evalExpr(e.Operand, ctx)
		if err != nil {
			return Value{}, err
		}
		return evalUnary(e.Op, v)
	case BinaryExpr:
		return evalBinary(e.Op, e.Left, e.Right, ctx)
	case MemberExpr:
		return evalMember(e.Base, e.Field, ctx)
	case CallExpr:
		return evalCall(e.Callee, e.Args, ctx)
	}
	return Value{}, newBareError("scorium::eval::type_error", "unrecognized expression")
}

// evalMember handles `base.field`, uncalled. §1: if base isn't a real
// binding, the whole base.field was always just a literal string (this
// is how dotted bare strings like cert.pem work). If base *is* a real
// binding, bare field access still isn't supported -- only a call
// (.field(...)) is; see evalCall's member-callee branch.
func evalMember(base Expr, field string, ctx *evalCtx) (Value, error) {
	if dotted, ok := unboundDottedName(base, ctx); ok {
		return checkString(ctx, dotted+"."+field)
	}
	baseVal, err := evalExpr(base, ctx)
	if err != nil {
		return Value{}, err
	}
	return Value{}, newBareError("scorium::eval::type_error",
		fmt.Sprintf("%s has no field `%s` (only method calls like `.%s(...)` are supported)", baseVal.TypeName(), field, field))
}

// unboundDottedName returns the source text of a member chain such as
// `a.b` whose root identifier is not bound, so `a.b.c` falls back to the
// string "a.b.c" as a whole, like `cert.pem` does.
func unboundDottedName(expr Expr, ctx *evalCtx) (string, bool) {
	switch e := expr.(type) {
	case IdentExpr:
		return e.Name, !isBound(ctx, e.Name)
	case MemberExpr:
		base, ok := unboundDottedName(e.Base, ctx)
		return base + "." + e.Field, ok
	}
	return "", false
}

func evalCall(callee Expr, argExprs []Expr, ctx *evalCtx) (Value, error) {
	if member, ok := callee.(MemberExpr); ok {
		baseVal, err := evalExpr(member.Base, ctx)
		if err != nil {
			return Value{}, err
		}
		argValues, err := evalExprs(argExprs, ctx)
		if err != nil {
			return Value{}, err
		}
		return callMethod(baseVal, member.Field, argValues)
	}
	ident, ok := callee.(IdentExpr)
	if !ok {
		return Value{}, newBareError("scorium::eval::type_error", "this expression is not callable")
	}
	fn, isFn := ctx.functions[ident.Name]
	if !isFn {
		// A Scorium fn of the same name takes priority over a host
		// function -- matches scorium-rust checking its own functions
		// map first, falling back to the host registry.
		if hostFn, ok := ctx.hostFunctions[ident.Name]; ok {
			argValues, err := evalExprs(argExprs, ctx)
			if err != nil {
				return Value{}, err
			}
			return callHost(ctx, ident.Name, hostFn, argValues)
		}
		return Value{}, newBareError("scorium::eval::unknown_function", "unknown function `"+ident.Name+"`")
	}
	argValues, err := evalExprs(argExprs, ctx)
	if err != nil {
		return Value{}, err
	}
	newFrame := frame{}
	for i, paramName := range fn.Params {
		v := NilValue()
		if i < len(argValues) {
			v = argValues[i]
		}
		newFrame[paramName] = &binding{value: v, reassignable: false}
	}

	if err := countStep(ctx); err != nil {
		return Value{}, err
	}
	ctx.budget.callDepth++
	if ctx.budget.callDepth > ctx.maxFunctionCallDepth {
		ctx.budget.callDepth--
		return Value{}, newBareError("scorium::eval::call_depth_exceeded",
			fmt.Sprintf("function call depth exceeded (%d); this function may recurse forever", ctx.maxFunctionCallDepth))
	}
	*ctx.locals = append(*ctx.locals, newFrame)
	// entries the body produces land in the caller's current ctx.sink, same as a for/while body would
	f, err := evalItems(fn.Body, ctx)
	*ctx.locals = (*ctx.locals)[:len(*ctx.locals)-1]
	ctx.budget.callDepth--
	if err != nil {
		return Value{}, err
	}
	if f.kind == flowReturn {
		return f.value, nil
	}
	return NilValue(), nil
}

// callHost runs a host function as one evaluation step and applies the
// size limits to its result. A host error is a type_error.
func callHost(ctx *evalCtx, name string, hostFn HostFunction, args []Value) (Value, error) {
	if err := countStep(ctx); err != nil {
		return Value{}, err
	}
	result, err := hostFn(args)
	if err != nil {
		return Value{}, newBareError("scorium::eval::type_error", err.Error())
	}
	if !result.IsValid() {
		// Go's absent value (the zero Value) is the host's null: a type
		// error, not Nil and not Int 0 (scorium-spec §6).
		return Value{}, newBareError("scorium::eval::type_error",
			"host function `"+name+"` returned no Scorium value; return scorium.NilValue() for nil")
	}
	if err := checkHostValue(ctx, result); err != nil {
		return Value{}, err
	}
	return result, nil
}

func evalExprs(exprs []Expr, ctx *evalCtx) ([]Value, error) {
	values := make([]Value, len(exprs))
	for i, e := range exprs {
		v, err := evalExpr(e, ctx)
		if err != nil {
			return nil, err
		}
		values[i] = v
	}
	return values, nil
}

var colorMethods = map[string]bool{"darken": true, "lighten": true, "alpha": true}

// callMethod implements color's three methods (scorium-spec §2) -- the
// only value type with methods.
func callMethod(base Value, field string, args []Value) (Value, error) {
	if base.Kind != VColor {
		return Value{}, newBareError("scorium::eval::type_error", base.TypeName()+" has no method `"+field+"`")
	}
	if !colorMethods[field] {
		return Value{}, newBareError("scorium::eval::type_error", "color has no method `"+field+"`")
	}
	if len(args) != 1 {
		return Value{}, newBareError("scorium::eval::type_error", "color."+field+"() expects exactly one numeric argument")
	}
	amount, ok := numberOf(args[0])
	if !ok {
		return Value{}, newBareError("scorium::eval::type_error", "color."+field+"() expects a number, found "+args[0].TypeName())
	}
	clamped := math.Min(1, math.Max(0, amount))
	round := func(n float64) uint8 { return uint8(math.Round(n)) }
	switch field {
	case "darken":
		scale := 1 - clamped
		return ColorValue(round(float64(base.R)*scale), round(float64(base.G)*scale), round(float64(base.B)*scale), base.A), nil
	case "lighten":
		mix := func(c uint8) uint8 { return round(float64(c) + (255-float64(c))*clamped) }
		return ColorValue(mix(base.R), mix(base.G), mix(base.B), base.A), nil
	default: // alpha
		return ColorValue(base.R, base.G, base.B, round(clamped*255)), nil
	}
}

func evalBareParts(parts []BarePart, ctx *evalCtx) (string, error) {
	out := &limitedBuilder{limit: ctx.maxStringBytes}
	for _, part := range parts {
		if part.Kind == BarePartLit {
			out.WriteString(part.Text)
		} else {
			bound, ok := resolveLocal(ctx, part.Name)
			if !ok {
				bound, ok = ctx.atVars[part.Name]
			}
			if !ok {
				return "", newBareError("scorium::eval::undefined_interpolation",
					fmt.Sprintf("`$%s` is not defined; define it first with `@%s = value`", part.Name, part.Name))
			}
			writeDisplay(out, bound)
		}
		if out.over {
			return "", stringSizeError(ctx)
		}
	}
	return out.b.String(), nil
}

// limitedBuilder stops growing once it passes its limit, so
// interpolating a large (or deeply shared, nested) list cannot build a
// huge string before the size check runs.
type limitedBuilder struct {
	b     strings.Builder
	limit int
	over  bool
}

func (l *limitedBuilder) WriteString(s string) {
	if l.over {
		return
	}
	if l.b.Len()+len(s) > l.limit {
		l.over = true
		return
	}
	l.b.WriteString(s)
}

func writeDisplay(out *limitedBuilder, v Value) {
	if v.Kind != VList {
		out.WriteString(displayValue(v))
		return
	}
	out.WriteString("[")
	for i, item := range v.List {
		if out.over {
			return
		}
		if i > 0 {
			out.WriteString(", ")
		}
		writeDisplay(out, item)
	}
	out.WriteString("]")
}

// displayValue renders a value for $-interpolation into a bare string --
// distinct from Value.String() (the CLI's human-readable form, which
// always quotes strings) and from ColorToHex8 (the conformance
// tagged-value encoding, which always includes alpha): interpolated
// strings are unquoted, and a fully opaque color omits its alpha digits.
func displayValue(v Value) string {
	switch v.Kind {
	case VInt:
		return strconv.FormatInt(v.Int, 10)
	case VFloat:
		return formatFloatPlain(v.Float)
	case VBool:
		return strconv.FormatBool(v.Bool)
	case VNil:
		return "nil"
	case VString:
		return v.Str
	case VColor:
		if v.A != 255 {
			return fmt.Sprintf("#%02X%02X%02X%02X", v.R, v.G, v.B, v.A)
		}
		return fmt.Sprintf("#%02X%02X%02X", v.R, v.G, v.B)
	case VDuration:
		return DurationToString(v)
	case VList:
		parts := make([]string, len(v.List))
		for i, item := range v.List {
			parts[i] = displayValue(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return ""
}

func parseColor(hexDigits string) Value {
	byteAt := func(s string) uint8 {
		n, _ := strconv.ParseUint(s, 16, 8)
		return uint8(n)
	}
	r := byteAt(hexDigits[0:2])
	g := byteAt(hexDigits[2:4])
	b := byteAt(hexDigits[4:6])
	a := uint8(255)
	if len(hexDigits) == 8 {
		a = byteAt(hexDigits[6:8])
	}
	return ColorValue(r, g, b, a)
}

func evalUnary(op UnOp, v Value) (Value, error) {
	if op == UnNot {
		return BoolValue(!v.IsTruthy()), nil
	}
	if v.Kind == VInt {
		neg, ok := checkedSubInt64(0, v.Int)
		if !ok {
			return Value{}, arithmeticOverflowError()
		}
		return IntValue(neg), nil
	}
	if v.Kind == VFloat {
		return FloatValue(-v.Float), nil
	}
	return Value{}, newBareError("scorium::eval::type_error", "cannot negate a "+v.TypeName())
}

func evalBinary(op BinOp, leftExpr, rightExpr Expr, ctx *evalCtx) (Value, error) {
	if op == BinAnd {
		l, err := evalExpr(leftExpr, ctx)
		if err != nil {
			return Value{}, err
		}
		if l.IsTruthy() {
			return evalExpr(rightExpr, ctx)
		}
		return l, nil
	}
	if op == BinOr {
		l, err := evalExpr(leftExpr, ctx)
		if err != nil {
			return Value{}, err
		}
		if l.IsTruthy() {
			return l, nil
		}
		return evalExpr(rightExpr, ctx)
	}
	l, err := evalExpr(leftExpr, ctx)
	if err != nil {
		return Value{}, err
	}
	r, err := evalExpr(rightExpr, ctx)
	if err != nil {
		return Value{}, err
	}
	if op == BinEq || op == BinNotEq {
		eq := valuesEqual(l, r)
		if op == BinNotEq {
			eq = !eq
		}
		return BoolValue(eq), nil
	}
	if op == BinLt || op == BinGt || op == BinLte || op == BinGte {
		result, err := compare(op, l, r)
		if err != nil {
			return Value{}, err
		}
		return BoolValue(result), nil
	}
	return arith(op, l, r)
}

func numberOf(v Value) (float64, bool) {
	if v.Kind == VInt {
		return float64(v.Int), true
	}
	if v.Kind == VFloat {
		return v.Float, true
	}
	return 0, false
}

const i64MinAsF64 = -9223372036854775808.0
const i64MaxPlusOneAsF64 = 9223372036854775808.0

// compareIntFloat is exact Int/Float ordering (scorium-spec §2): never
// casts the integer to float64 first. ok is false for an incomparable
// pair (NaN).
func compareIntFloat(i int64, f float64) (result int, ok bool) {
	if math.IsNaN(f) {
		return 0, false
	}
	if f < i64MinAsF64 {
		return 1, true
	}
	if f >= i64MaxPlusOneAsF64 {
		return -1, true
	}
	truncated := int64(math.Trunc(f))
	if i == truncated {
		fract := f - math.Trunc(f)
		if fract > 0 {
			return -1, true
		}
		if fract < 0 {
			return 1, true
		}
		return 0, true
	}
	if i < truncated {
		return -1, true
	}
	return 1, true
}

type orderResult uint8

const (
	orderIncomparable orderResult = iota
	orderUnordered
	orderLess
	orderEqual
	orderGreater
)

func orderFromInt(n int) orderResult {
	if n < 0 {
		return orderLess
	}
	if n > 0 {
		return orderGreater
	}
	return orderEqual
}

func ordering(l, r Value) orderResult {
	if l.Kind == VInt && r.Kind == VInt {
		if l.Int < r.Int {
			return orderLess
		}
		if l.Int > r.Int {
			return orderGreater
		}
		return orderEqual
	}
	if l.Kind == VFloat && r.Kind == VFloat {
		if math.IsNaN(l.Float) || math.IsNaN(r.Float) {
			return orderUnordered
		}
		if l.Float < r.Float {
			return orderLess
		}
		if l.Float > r.Float {
			return orderGreater
		}
		return orderEqual
	}
	if l.Kind == VInt && r.Kind == VFloat {
		res, ok := compareIntFloat(l.Int, r.Float)
		if !ok {
			return orderUnordered
		}
		return orderFromInt(res)
	}
	if l.Kind == VFloat && r.Kind == VInt {
		res, ok := compareIntFloat(r.Int, l.Float)
		if !ok {
			return orderUnordered
		}
		return orderFromInt(-res)
	}
	if l.Kind == VString && r.Kind == VString {
		if l.Str < r.Str {
			return orderLess
		}
		if l.Str > r.Str {
			return orderGreater
		}
		return orderEqual
	}
	return orderIncomparable
}

func compare(op BinOp, l, r Value) (bool, error) {
	o := ordering(l, r)
	if o == orderIncomparable {
		return false, newBareError("scorium::eval::type_error", "cannot compare "+l.TypeName()+" and "+r.TypeName())
	}
	if o == orderUnordered {
		return false, nil // NaN: every ordered comparison is false
	}
	switch op {
	case BinLt:
		return o == orderLess, nil
	case BinGt:
		return o == orderGreater, nil
	case BinLte:
		return o == orderLess || o == orderEqual, nil
	default: // BinGte
		return o == orderGreater || o == orderEqual, nil
	}
}

// valuesEqual is runtime equality per scorium-spec §2: exact for
// Int/Float pairs, false for other mismatched-type pairs (not an
// error), NaN unequal to itself.
func valuesEqual(l, r Value) bool {
	if l.Kind == VInt && r.Kind == VFloat {
		res, ok := compareIntFloat(l.Int, r.Float)
		return ok && res == 0
	}
	if l.Kind == VFloat && r.Kind == VInt {
		res, ok := compareIntFloat(r.Int, l.Float)
		return ok && res == 0
	}
	if l.Kind != r.Kind {
		return false
	}
	switch l.Kind {
	case VInt:
		return l.Int == r.Int
	case VFloat:
		return l.Float == r.Float
	case VBool:
		return l.Bool == r.Bool
	case VNil:
		return true
	case VString:
		return l.Str == r.Str
	case VColor:
		return l.R == r.R && l.G == r.G && l.B == r.B && l.A == r.A
	case VDuration:
		return l.DurationAmount == r.DurationAmount && l.DurationUnit == r.DurationUnit
	case VList:
		if len(l.List) != len(r.List) {
			return false
		}
		for i := range l.List {
			if !valuesEqual(l.List[i], r.List[i]) {
				return false
			}
		}
		return true
	}
	return false
}

func int64EuclidMod(a, b int64) int64 {
	r := a % b
	if r < 0 {
		if b < 0 {
			r -= b
		} else {
			r += b
		}
	}
	return r
}

func float64EuclidMod(a, b float64) float64 {
	r := math.Mod(a, b)
	if r < 0 {
		r += math.Abs(b)
	}
	return r
}

func arithmeticOverflowError() error {
	return newBareError("scorium::eval::arithmetic_overflow", "integer arithmetic overflowed the 64-bit signed range")
}

func divisionByZeroError() error {
	return newBareError("scorium::eval::division_by_zero", "division by zero")
}

func arith(op BinOp, l, r Value) (Value, error) {
	if l.Kind == VInt && r.Kind == VInt {
		switch op {
		case BinAdd:
			v, ok := checkedAddInt64(l.Int, r.Int)
			if !ok {
				return Value{}, arithmeticOverflowError()
			}
			return IntValue(v), nil
		case BinSub:
			v, ok := checkedSubInt64(l.Int, r.Int)
			if !ok {
				return Value{}, arithmeticOverflowError()
			}
			return IntValue(v), nil
		case BinMul:
			v, ok := checkedMulInt64(l.Int, r.Int)
			if !ok {
				return Value{}, arithmeticOverflowError()
			}
			return IntValue(v), nil
		case BinMod:
			if r.Int == 0 {
				return Value{}, divisionByZeroError()
			}
			if r.Int == -1 {
				// mirrors scorium-rust: avoids the i64::MIN / -1 overflow case
				return IntValue(0), nil
			}
			return IntValue(int64EuclidMod(l.Int, r.Int)), nil
		case BinDiv:
			if r.Int == 0 {
				return Value{}, divisionByZeroError()
			}
			return FloatValue(float64(l.Int) / float64(r.Int)), nil
		}
	}
	ln, lok := numberOf(l)
	rn, rok := numberOf(r)
	if lok && rok {
		switch op {
		case BinAdd:
			return FloatValue(ln + rn), nil
		case BinSub:
			return FloatValue(ln - rn), nil
		case BinMul:
			return FloatValue(ln * rn), nil
		case BinDiv:
			if rn == 0 {
				return Value{}, divisionByZeroError()
			}
			return FloatValue(ln / rn), nil
		case BinMod:
			if rn == 0 {
				return Value{}, divisionByZeroError()
			}
			return FloatValue(float64EuclidMod(ln, rn)), nil
		}
	}
	return Value{}, newBareError("scorium::eval::type_error", "cannot apply arithmetic to "+l.TypeName()+" and "+r.TypeName())
}
