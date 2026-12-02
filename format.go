package scorium

import (
	"math"
	"strconv"
	"strings"
)

// FormatOptions configures Format.
type FormatOptions struct {
	IndentWidth int
}

var defaultFormatOptions = FormatOptions{IndentWidth: 4}

var emptyTrivia = &Trivia{}

const (
	precOr = 1 + iota*2
	precAnd
	precCompare
	precAdd
	precMul
	precUnary
	precPostfix
	precPrimary
)

var binOpPrecedence = map[BinOp]int{
	BinOr: precOr, BinAnd: precAnd,
	BinEq: precCompare, BinNotEq: precCompare, BinLt: precCompare, BinGt: precCompare, BinLte: precCompare, BinGte: precCompare,
	BinAdd: precAdd, BinSub: precAdd,
	BinMul: precMul, BinDiv: precMul, BinMod: precMul,
}

var binOpSymbol = map[BinOp]string{
	BinAdd: "+", BinSub: "-", BinMul: "*", BinDiv: "/", BinMod: "%",
	BinEq: "==", BinNotEq: "~=", BinLt: "<", BinGt: ">", BinLte: "<=", BinGte: ">=",
	BinAnd: "and", BinOr: "or",
}

// Format renders doc as canonical source (scorium-spec §4). Output is
// declared byte-identical across every conforming implementation for
// the same input and options -- not merely idempotent within one -- so
// this mirrors scorium-rust's own printer exactly, not "a" tidy
// rendering.
func Format(doc *Document, options FormatOptions) string {
	if options.IndentWidth == 0 {
		options = defaultFormatOptions
	}
	p := &printer{opts: options}
	p.printItems(doc.Items, 0)
	p.printComments(doc.Trailing, 0)
	return p.finish()
}

type printer struct {
	opts FormatOptions
	out  strings.Builder
}

func (p *printer) finish() string {
	s := p.out.String()
	for strings.HasSuffix(s, "\n\n") {
		s = s[:len(s)-1]
	}
	if len(s) > 0 && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return s
}

func (p *printer) indent(depth int) {
	p.out.WriteString(strings.Repeat(" ", depth*p.opts.IndentWidth))
}

func (p *printer) printItems(items []Item, depth int) {
	for i, item := range items {
		trivia := item.ItemTrivia()
		if trivia == nil {
			trivia = emptyTrivia
		}
		// A blank line is kept between items, never before the first one
		// of a block or document (scorium-spec §4): `n {\n\n x = 1` loses
		// it, and "\n\nx = 1" formats the same on every run.
		if trivia.BlankLineBefore && i > 0 {
			p.out.WriteString("\n")
		}
		p.printComments(trivia.Leading, depth)
		p.indent(depth)
		p.printItemKind(item, depth)
		if trivia.Trailing != nil {
			p.out.WriteString(" " + renderComment(*trivia.Trailing))
		}
		p.out.WriteString("\n")
	}
}

// printBody prints a block's items and then the comments that sat right
// before its closing `}`/`end`/next branch.
func (p *printer) printBody(items []Item, trailing []Comment, depth int) {
	p.printItems(items, depth)
	p.printComments(trailing, depth)
}

func (p *printer) printComments(comments []Comment, depth int) {
	for _, c := range comments {
		p.indent(depth)
		p.out.WriteString(renderComment(c))
		p.out.WriteString("\n")
	}
}

func (p *printer) printItemKind(item Item, depth int) {
	switch it := item.(type) {
	case *LeafDecl:
		p.out.WriteString(it.Key + " = ")
		p.printExprPrec(it.Value, 0)
	case *NodeDecl:
		p.out.WriteString(it.Name)
		if it.Header != nil {
			p.out.WriteString(" ")
			p.printHeader(*it.Header)
		}
		p.out.WriteString(" {\n")
		p.printBody(it.Body, it.BodyTrailing, depth+1)
		p.indent(depth)
		p.out.WriteString("}")
	case *VarDef:
		p.out.WriteString("@" + it.Name + " = ")
		p.printExprPrec(it.Value, 0)
	case *IncludeStmt:
		p.out.WriteString("include ")
		p.printExprPrec(it.Path, 0)
	case *IfStmt:
		p.out.WriteString("if ")
		p.printExprPrec(it.Cond, 0)
		p.out.WriteString(" then\n")
		p.printBody(it.ThenBody, it.ThenTrailing, depth+1)
		for _, elif := range it.Elifs {
			p.indent(depth)
			p.out.WriteString("elseif ")
			p.printExprPrec(elif.Cond, 0)
			p.out.WriteString(" then\n")
			p.printBody(elif.Body, elif.BodyTrailing, depth+1)
		}
		if it.HasElse {
			p.indent(depth)
			p.out.WriteString("else\n")
			p.printBody(it.ElseBody, it.ElseTrailing, depth+1)
		}
		p.indent(depth)
		p.out.WriteString("end")
	case *ForStmt:
		p.out.WriteString("for " + it.VarName + " = ")
		p.printExprPrec(it.Start, 0)
		p.out.WriteString(", ")
		p.printExprPrec(it.Stop, 0)
		if it.Step != nil {
			p.out.WriteString(", ")
			p.printExprPrec(it.Step, 0)
		}
		p.out.WriteString(" do\n")
		p.printBody(it.Body, it.BodyTrailing, depth+1)
		p.indent(depth)
		p.out.WriteString("end")
	case *WhileStmt:
		p.out.WriteString("while ")
		p.printExprPrec(it.Cond, 0)
		p.out.WriteString(" do\n")
		p.printBody(it.Body, it.BodyTrailing, depth+1)
		p.indent(depth)
		p.out.WriteString("end")
	case *LocalStmt:
		p.out.WriteString("local " + it.Name + " = ")
		p.printExprPrec(it.Value, 0)
	case *ReturnStmt:
		p.out.WriteString("return")
		if it.Value != nil {
			p.out.WriteString(" ")
			p.printExprPrec(it.Value, 0)
		}
	case *FnDef:
		p.out.WriteString("fn " + it.Name + "(" + strings.Join(it.Params, ", ") + ") {\n")
		p.printBody(it.Body, it.BodyTrailing, depth+1)
		p.indent(depth)
		p.out.WriteString("}")
	case *ExprStmt:
		p.printExprPrec(it.Expr, 0)
	case *ScriptBlock:
		// Never reformatted -- printed byte-for-byte (scorium-spec §1/§4).
		p.out.WriteString("script {" + it.Raw + "}")
	}
}

func (p *printer) printHeader(h HeaderValue) {
	if !h.Quoted {
		p.out.WriteString(h.Text)
		return
	}
	p.out.WriteString("\"" + escapeStr(h.Text) + "\"")
}

func (p *printer) printStrLit(lit StrLit) {
	if lit.Kind == StrLitQuoted {
		p.out.WriteString("\"" + escapeStr(lit.Text) + "\"")
		return
	}
	for _, part := range lit.Parts {
		if part.Kind == BarePartLit {
			p.out.WriteString(part.Text)
		} else {
			p.out.WriteString("$" + part.Name)
		}
	}
}

func exprPrecedence(expr Expr) int {
	switch e := expr.(type) {
	case BinaryExpr:
		return binOpPrecedence[e.Op]
	case UnaryExpr:
		return precUnary
	case CallExpr, MemberExpr:
		return precPostfix
	default:
		return precPrimary
	}
}

func (p *printer) printExprPrec(expr Expr, minPrec int) {
	prec := exprPrecedence(expr)
	parenthesize := prec < minPrec
	if parenthesize {
		p.out.WriteString("(")
	}
	switch e := expr.(type) {
	case IntExpr:
		p.out.WriteString(strconv.FormatInt(e.Value, 10))
	case FloatExpr:
		p.out.WriteString(formatFloat(e.Value))
	case BoolExpr:
		if e.Value {
			p.out.WriteString("true")
		} else {
			p.out.WriteString("false")
		}
	case NilExpr:
		p.out.WriteString("nil")
	case ColorExpr:
		p.out.WriteString("#" + e.Hex)
	case DurationExpr:
		p.out.WriteString(formatDurationAmount(e.Amount) + e.Unit)
	case StrExpr:
		p.printStrLit(e.Lit)
	case ListExpr:
		p.out.WriteString("[")
		for i, item := range e.Items {
			if i > 0 {
				p.out.WriteString(", ")
			}
			p.printExprPrec(item, 0)
		}
		p.out.WriteString("]")
	case IdentExpr:
		p.out.WriteString(e.Name)
	case UnaryExpr:
		if e.Op == UnNeg {
			p.out.WriteString("-")
		} else {
			p.out.WriteString("not ")
		}
		// A unary operand that is itself unary is parenthesized: `- -1`
		// printed as `--1` would start a comment, and `not (not x)` reads
		// better than `not not x`.
		p.printExprPrec(e.Operand, precUnary+1)
	case BinaryExpr:
		opPrec := binOpPrecedence[e.Op]
		leftPrec := opPrec
		if opPrec == precCompare {
			// Comparisons are non-associative (`1 < 2 < 3` does not
			// parse), so a comparison operand on either side keeps its
			// parentheses: `(1 == 1) == true`.
			leftPrec = opPrec + 1
		}
		p.printExprPrec(e.Left, leftPrec)
		p.out.WriteString(" " + binOpSymbol[e.Op] + " ")
		// Left-associative: the right operand needs strictly higher
		// precedence to preserve an explicitly grouped right-associated
		// expression like `a - (b - c)`, which is not `a - b - c`.
		p.printExprPrec(e.Right, opPrec+1)
	case MemberExpr:
		p.printExprPrec(e.Base, precPostfix)
		p.out.WriteString("." + e.Field)
	case CallExpr:
		p.printExprPrec(e.Callee, precPostfix)
		p.out.WriteString("(")
		for i, arg := range e.Args {
			if i > 0 {
				p.out.WriteString(", ")
			}
			p.printExprPrec(arg, 0)
		}
		p.out.WriteString(")")
	}
	if parenthesize {
		p.out.WriteString(")")
	}
}

func renderComment(c Comment) string {
	if c.Block {
		return "--[[" + c.Text + "]]"
	}
	return "# " + strings.TrimSpace(c.Text)
}

func escapeStr(s string) string {
	var out strings.Builder
	for _, c := range s {
		switch c {
		case '"':
			out.WriteString("\\\"")
		case '\\':
			out.WriteString("\\\\")
		case '\n':
			out.WriteString("\\n")
		case '\t':
			out.WriteString("\\t")
		case '\r':
			out.WriteString("\\r")
		default:
			out.WriteRune(c)
		}
	}
	return out.String()
}

func isWholeFloat(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0) && f == math.Trunc(f)
}

// formatFloat renders a float for source output: the shortest decimal
// that round-trips, never exponent notation (scorium-spec §4). Whole
// floats keep an explicit `.0` (1.0, never 1) so re-lexing produces a
// Float again, not an Int. strconv's 'f' with a fixed precision would
// print the exact binary expansion instead (1e23 as
// 99999999999999991611392.0).
func formatFloat(f float64) string {
	s := formatFloatPlain(f)
	if isWholeFloat(f) && !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// formatDurationAmount renders a duration's amount for source output.
// Durations don't have the Int/Float ambiguity: 600 and 600.0 both
// re-lex as the same duration literal, so the shorter form is used for
// a whole-number amount. Never clamped, never in exponent notation.
func formatDurationAmount(f float64) string {
	return formatFloatPlain(f)
}
