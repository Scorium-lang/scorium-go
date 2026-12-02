package scorium

// The Scorium syntax tree. Covers the declarative subset, variables,
// full expressions, control flow, functions, includes, and raw script
// preservation (scorium-spec §1-3) -- everything except script {}
// *execution*, which this Core-scope implementation deliberately omits
// (scorium-spec §7).
//
// Go has no tagged unions, so Item and Expr are interfaces implemented
// by one concrete struct per variant, mirroring scorium-js's Item/Expr
// unions one-for-one.

// Comment is a `#`/`--` line comment or a `--[[ ]]` block comment
// (scorium-spec §4).
type Comment struct {
	Text  string
	Block bool
}

// Trivia is comment/blank-line info attached to an item, for the
// formatter only -- evaluation never reads it. Preservation is
// item-granularity only: a comment leading an item (its own line above)
// or trailing one (same line, after it). A comment between `=` and its
// value, or inside a list/call's parens, isn't tracked and is dropped on
// format -- matches scorium-rust's own documented limitation.
type Trivia struct {
	Leading         []Comment
	Trailing        *Comment
	BlankLineBefore bool
}

// Document is a parsed source file: its items, any trailing end-of-file
// comments, and the original source (for diagnostics/tooling).
type Document struct {
	Items    []Item
	Trailing []Comment
	Source   *SourceFile
}

// Item is one of: *LeafDecl, *NodeDecl, *VarDef, *IfStmt, *ForStmt,
// *WhileStmt, *LocalStmt, *ReturnStmt, *FnDef, *ExprStmt, *IncludeStmt,
// *ScriptBlock.
type Item interface {
	itemNode()
	ItemSpan() Span
	SetItemSpan(Span)
	ItemTrivia() *Trivia
}

// ScriptBlock is `script { ... }`: raw Lua text, captured verbatim and
// never parsed as Scorium or reformatted (scorium-spec §1). This build
// can parse and format a document containing one, but not execute it --
// see README.md and scorium-spec §7.
type ScriptBlock struct {
	Span   Span
	Raw    string
	Trivia *Trivia
}

func (*ScriptBlock) itemNode()             {}
func (n *ScriptBlock) ItemSpan() Span      { return n.Span }
func (n *ScriptBlock) SetItemSpan(s Span)  { n.Span = s }
func (n *ScriptBlock) ItemTrivia() *Trivia { return n.Trivia }

type IncludeStmt struct {
	Span   Span
	Path   Expr
	Trivia *Trivia
}

func (*IncludeStmt) itemNode()             {}
func (n *IncludeStmt) ItemSpan() Span      { return n.Span }
func (n *IncludeStmt) SetItemSpan(s Span)  { n.Span = s }
func (n *IncludeStmt) ItemTrivia() *Trivia { return n.Trivia }

type LeafDecl struct {
	Span   Span
	Key    string
	Value  Expr
	Trivia *Trivia
}

func (*LeafDecl) itemNode()             {}
func (n *LeafDecl) ItemSpan() Span      { return n.Span }
func (n *LeafDecl) SetItemSpan(s Span)  { n.Span = s }
func (n *LeafDecl) ItemTrivia() *Trivia { return n.Trivia }

// VarDef is `@name = value`.
type VarDef struct {
	Span   Span
	Name   string
	Value  Expr
	Trivia *Trivia
}

func (*VarDef) itemNode()             {}
func (n *VarDef) ItemSpan() Span      { return n.Span }
func (n *VarDef) SetItemSpan(s Span)  { n.Span = s }
func (n *VarDef) ItemTrivia() *Trivia { return n.Trivia }

// HeaderValue is a node's optional header (`server "primary" { ... }`),
// tracking whether it was written bare or quoted.
type HeaderValue struct {
	Quoted bool
	Text   string
}

type NodeDecl struct {
	Span   Span
	Name   string
	Header *HeaderValue // nil when the node has no header
	Body   []Item
	// BodyTrailing holds comments between the last body item and the
	// closing `}`/`end`, kept for the formatter (scorium-spec §4).
	BodyTrailing []Comment
	Trivia       *Trivia
}

func (*NodeDecl) itemNode()             {}
func (n *NodeDecl) ItemSpan() Span      { return n.Span }
func (n *NodeDecl) SetItemSpan(s Span)  { n.Span = s }
func (n *NodeDecl) ItemTrivia() *Trivia { return n.Trivia }

// IfBranch is one `if`/`elseif` condition-and-body pair.
type IfBranch struct {
	Cond         Expr
	Body         []Item
	BodyTrailing []Comment // comments before the next branch or `end`
}

type IfStmt struct {
	Span     Span
	Cond     Expr
	ThenBody []Item
	// ThenTrailing and ElseTrailing hold comments before the branch's
	// closing keyword, kept for the formatter (scorium-spec §4).
	ThenTrailing []Comment
	Elifs        []IfBranch
	ElseBody     []Item // nil when there is no `else` branch
	ElseTrailing []Comment
	HasElse      bool
	Trivia       *Trivia
}

func (*IfStmt) itemNode()             {}
func (n *IfStmt) ItemSpan() Span      { return n.Span }
func (n *IfStmt) SetItemSpan(s Span)  { n.Span = s }
func (n *IfStmt) ItemTrivia() *Trivia { return n.Trivia }

// ForStmt is a numeric `for varName = start, stop[, step] do ... end`.
type ForStmt struct {
	Span    Span
	VarName string
	Start   Expr
	Stop    Expr
	Step    Expr // nil when no step expression was written
	Body    []Item
	// BodyTrailing holds comments between the last body item and the
	// closing `}`/`end`, kept for the formatter (scorium-spec §4).
	BodyTrailing []Comment
	Trivia       *Trivia
}

func (*ForStmt) itemNode()             {}
func (n *ForStmt) ItemSpan() Span      { return n.Span }
func (n *ForStmt) SetItemSpan(s Span)  { n.Span = s }
func (n *ForStmt) ItemTrivia() *Trivia { return n.Trivia }

type WhileStmt struct {
	Span Span
	Cond Expr
	Body []Item
	// BodyTrailing holds comments between the last body item and the
	// closing `}`/`end`, kept for the formatter (scorium-spec §4).
	BodyTrailing []Comment
	Trivia       *Trivia
}

func (*WhileStmt) itemNode()             {}
func (n *WhileStmt) ItemSpan() Span      { return n.Span }
func (n *WhileStmt) SetItemSpan(s Span)  { n.Span = s }
func (n *WhileStmt) ItemTrivia() *Trivia { return n.Trivia }

// LocalStmt is `local name = expr`. Unlike `@name = expr`, this binding
// is reassignable via a later `name = expr` leaf (scorium-spec §1
// "Reassignment").
type LocalStmt struct {
	Span   Span
	Name   string
	Value  Expr
	Trivia *Trivia
}

func (*LocalStmt) itemNode()             {}
func (n *LocalStmt) ItemSpan() Span      { return n.Span }
func (n *LocalStmt) SetItemSpan(s Span)  { n.Span = s }
func (n *LocalStmt) ItemTrivia() *Trivia { return n.Trivia }

type ReturnStmt struct {
	Span   Span
	Value  Expr // nil for a bare `return` with no value
	Trivia *Trivia
}

func (*ReturnStmt) itemNode()             {}
func (n *ReturnStmt) ItemSpan() Span      { return n.Span }
func (n *ReturnStmt) SetItemSpan(s Span)  { n.Span = s }
func (n *ReturnStmt) ItemTrivia() *Trivia { return n.Trivia }

type FnDef struct {
	Span   Span
	Name   string
	Params []string
	Body   []Item
	// BodyTrailing holds comments between the last body item and the
	// closing `}`/`end`, kept for the formatter (scorium-spec §4).
	BodyTrailing []Comment
	Trivia       *Trivia
}

func (*FnDef) itemNode()             {}
func (n *FnDef) ItemSpan() Span      { return n.Span }
func (n *FnDef) SetItemSpan(s Span)  { n.Span = s }
func (n *FnDef) ItemTrivia() *Trivia { return n.Trivia }

// ExprStmt is a call expression used as a full statement (matches
// scorium-rust's `ItemKind::Call`). The parser only ever produces this
// for a bare `ident(args)` shape -- see parser.go.
type ExprStmt struct {
	Span   Span
	Expr   Expr
	Trivia *Trivia
}

func (*ExprStmt) itemNode()             {}
func (n *ExprStmt) ItemSpan() Span      { return n.Span }
func (n *ExprStmt) SetItemSpan(s Span)  { n.Span = s }
func (n *ExprStmt) ItemTrivia() *Trivia { return n.Trivia }

// BarePart is one piece of a bare string: literal text interleaved with
// `$name` interpolation (scorium-spec §1).
type BarePartKind uint8

const (
	BarePartLit BarePartKind = iota
	BarePartInterp
)

type BarePart struct {
	Kind BarePartKind
	Text string // set when Kind == BarePartLit
	Name string // set when Kind == BarePartInterp
}

type StrLitKind uint8

const (
	StrLitQuoted StrLitKind = iota
	StrLitBare
)

// StrLit is a quoted string (never interpolated) or a bare string
// (interpolated via $name parts).
type StrLit struct {
	Kind  StrLitKind
	Text  string     // set when Kind == StrLitQuoted
	Parts []BarePart // set when Kind == StrLitBare
}

type UnOp string

const (
	UnNeg UnOp = "neg"
	UnNot UnOp = "not"
)

type BinOp string

const (
	BinAdd   BinOp = "add"
	BinSub   BinOp = "sub"
	BinMul   BinOp = "mul"
	BinDiv   BinOp = "div"
	BinMod   BinOp = "mod"
	BinEq    BinOp = "eq"
	BinNotEq BinOp = "noteq"
	BinLt    BinOp = "lt"
	BinGt    BinOp = "gt"
	BinLte   BinOp = "lte"
	BinGte   BinOp = "gte"
	BinAnd   BinOp = "and"
	BinOr    BinOp = "or"
)

// Expr is one of: IntExpr, FloatExpr, BoolExpr, NilExpr, ColorExpr,
// DurationExpr, StrExpr, ListExpr, IdentExpr, UnaryExpr, BinaryExpr,
// MemberExpr, CallExpr. Unlike Item, expressions carry no span --
// matches scorium-js exactly (Expr doesn't extend Spanned there either).
type Expr interface {
	exprNode()
}

type IntExpr struct{ Value int64 }

func (IntExpr) exprNode() {}

type FloatExpr struct{ Value float64 }

func (FloatExpr) exprNode() {}

type BoolExpr struct{ Value bool }

func (BoolExpr) exprNode() {}

type NilExpr struct{}

func (NilExpr) exprNode() {}

type ColorExpr struct{ Hex string }

func (ColorExpr) exprNode() {}

type DurationExpr struct {
	Amount float64
	Unit   string
}

func (DurationExpr) exprNode() {}

type StrExpr struct{ Lit StrLit }

func (StrExpr) exprNode() {}

type ListExpr struct{ Items []Expr }

func (ListExpr) exprNode() {}

// IdentExpr is a bare identifier used where an expression is expected.
// Per §1's identifier resolution: (1) local/param/loop-var, (2)
// @-variable, (3) sibling leaf, (4) host value, (5) fallback to a
// literal string. See eval.go's resolveIdent.
type IdentExpr struct{ Name string }

func (IdentExpr) exprNode() {}

type UnaryExpr struct {
	Op      UnOp
	Operand Expr
}

func (UnaryExpr) exprNode() {}

type BinaryExpr struct {
	Op    BinOp
	Left  Expr
	Right Expr
}

func (BinaryExpr) exprNode() {}

// MemberExpr is `base.field`, uncalled. Per §1: if `base` isn't a real
// binding this is just a literal string (`cert.pem`); only a real value
// throws (no field access without a call -- only `.field(...)` is
// supported). This is a call's callee shape.
type MemberExpr struct {
	Base  Expr
	Field string
}

func (MemberExpr) exprNode() {}

// CallExpr is `callee(args)`. callee is an IdentExpr (plain function
// call) or a MemberExpr (method call, colors only); anything else is
// not callable.
type CallExpr struct {
	Callee Expr
	Args   []Expr
}

func (CallExpr) exprNode() {}
