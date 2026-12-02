package scorium

import "strconv"

// ParseOptions configures Parse.
type ParseOptions struct {
	SourceName string
	// MaxNestingDepth caps how deeply parentheses, lists, call arguments,
	// node and control-flow bodies, and unary operator chains may nest,
	// combined (scorium-spec §1). Exceeding it raises
	// scorium::parse::nesting_too_deep instead of overflowing the host
	// stack. 0 means DefaultMaxNestingDepth.
	MaxNestingDepth int
}

// DefaultMaxNestingDepth is the nesting limit Parse applies when
// ParseOptions.MaxNestingDepth is 0.
const DefaultMaxNestingDepth = 256

// Parse lexes and parses src into a Document, or returns the first
// lex/parse error encountered.
func Parse(src string, options ParseOptions) (*Document, error) {
	name := options.SourceName
	if name == "" {
		name = "<input>"
	}
	source := &SourceFile{Name: name, Text: src}
	tokens, err := NewLexer(src, name).Tokenize()
	if err != nil {
		return nil, err
	}
	p := newParser(tokens, source)
	p.maxDepth = options.MaxNestingDepth
	if p.maxDepth <= 0 {
		p.maxDepth = DefaultMaxNestingDepth
	}
	return p.parseDocument()
}

var cmpOps = map[TokenKind]BinOp{
	TokEqEq: BinEq, TokNotEq: BinNotEq, TokLt: BinLt, TokGt: BinGt, TokLte: BinLte, TokGte: BinGte,
}
var addOps = map[TokenKind]BinOp{TokPlus: BinAdd, TokMinus: BinSub}
var mulOps = map[TokenKind]BinOp{TokStar: BinMul, TokSlash: BinDiv, TokPercent: BinMod}

type parser struct {
	tokens   []Token
	source   *SourceFile
	i        int
	depth    int
	maxDepth int
	// exprDepth > 0 while parsing an expression: comments there are
	// skipped (and dropped by the formatter, scorium-spec §4).
	exprDepth int
}

func newParser(tokens []Token, source *SourceFile) *parser {
	return &parser{tokens: tokens, source: source, maxDepth: DefaultMaxNestingDepth}
}

// enter records one more level of nesting at tok, failing once the
// combined depth passes maxDepth. Every successful enter is paired with a
// leave; on error the parse is abandoned, so the counter no longer matters.
func (p *parser) enter(tok Token) error {
	p.depth++
	if p.depth > p.maxDepth {
		return p.fail("scorium::parse::nesting_too_deep",
			"nesting is deeper than the limit of "+strconv.Itoa(p.maxDepth)+" levels", tok)
	}
	return nil
}

func (p *parser) leave() { p.depth-- }

func (p *parser) fail(code, message string, tok Token) error {
	end := tok.Pos + 1
	if tok.Pos+len(tok.Text) > end {
		end = tok.Pos + len(tok.Text)
	}
	return parseError(code, message, p.source, Span{Start: tok.Pos, End: end})
}

// rejectDollarBare fails when a $-interpolated bare string is used as an
// expression operand.
func (p *parser) rejectDollarBare(expr Expr, at Token) error {
	str, ok := expr.(StrExpr)
	if !ok || str.Lit.Kind != StrLitBare {
		return nil
	}
	for _, part := range str.Lit.Parts {
		if part.Kind == BarePartInterp {
			return p.fail("scorium::parse::dollar_in_expression", "`$name` cannot be used in an expression; use `name` for an expression value", at)
		}
	}
	return nil
}

// nextIndex is the index of the next significant token: inside an
// expression, comment tokens are skipped. It never moves p.i, so a
// comment after a finished expression stays for the item's trailing
// trivia.
func (p *parser) nextIndex() int {
	i := p.i
	if p.exprDepth > 0 {
		for p.tokens[i].Kind == TokComment {
			i++
		}
	}
	return i
}

func (p *parser) peek() Token { return p.tokens[p.nextIndex()] }

func (p *parser) advance() Token {
	p.i = p.nextIndex()
	t := p.tokens[p.i]
	p.i++
	return t
}

func (p *parser) expect(kind TokenKind) (Token, error) {
	tok := p.peek()
	if tok.Kind != kind {
		return Token{}, p.fail("scorium::parse::unexpected_token",
			"expected "+tokenKindName(kind)+", found "+tokenKindName(tok.Kind)+" ("+strconv.Quote(tok.Text)+") at offset "+strconv.Itoa(tok.Pos), tok)
	}
	return p.advance(), nil
}

func isReservedWordToken(kind TokenKind) bool {
	return kind == TokBool || kind == TokNil || kind >= TokAnd && kind <= TokScript
}

func (p *parser) expectName(context string) (Token, error) {
	tok := p.peek()
	if tok.Kind == TokIdent {
		return p.advance(), nil
	}
	if isReservedWordToken(tok.Kind) {
		return Token{}, p.fail("scorium::parse::reserved_word", "`"+tok.Text+"` is a reserved word, not "+context, tok)
	}
	return Token{}, p.fail("scorium::parse::unexpected_token", "expected "+context+", found "+tokenKindName(tok.Kind)+" ("+strconv.Quote(tok.Text)+") at offset "+strconv.Itoa(tok.Pos), tok)
}

func (p *parser) parseDocument() (*Document, error) {
	items, trailing, err := p.parseItemsAndTrailing([]TokenKind{TokEOF})
	if err != nil {
		return nil, err
	}
	return &Document{Items: items, Trailing: trailing, Source: p.source}, nil
}

func containsKind(stops []TokenKind, k TokenKind) bool {
	for _, s := range stops {
		if s == k {
			return true
		}
	}
	return false
}

// parseBodyUntil parses items until one of stops is next, requiring a
// newline between consecutive items (matches parseDocument's own
// top-level rule). Comments right before the stop token (e.g. just
// before `end`) are returned as the body's trailing comments.
func (p *parser) parseBodyUntil(stops []TokenKind) ([]Item, []Comment, error) {
	if err := p.enter(p.peek()); err != nil {
		return nil, nil, err
	}
	items, trailing, err := p.parseItemsAndTrailing(stops)
	p.leave()
	return items, trailing, err
}

// parseItemsAndTrailing collects leading comments and a blank-line flag
// before each item, and a trailing same-line comment after it,
// attaching both as item.Trivia (scorium-spec §4) -- purely for the
// formatter; evaluation ignores it.
func (p *parser) parseItemsAndTrailing(stops []TokenKind) ([]Item, []Comment, error) {
	var items []Item
	for {
		leading, blankLineBefore := p.collectLeadingTrivia()
		kind := p.peek().Kind
		if containsKind(stops, kind) {
			return items, leading, nil
		}
		if kind == TokEOF {
			return nil, nil, p.fail("scorium::parse::unexpected_eof", "unexpected end of file inside a block", p.peek())
		}
		item, err := p.parseItem()
		if err != nil {
			return nil, nil, err
		}
		var trailing *Comment
		if p.peek().Kind == TokComment {
			t := p.advance()
			trailing = &Comment{Text: t.CommentText, Block: t.CommentBlock}
		}
		setTrivia(item, &Trivia{Leading: leading, Trailing: trailing, BlankLineBefore: blankLineBefore})
		items = append(items, item)
		// Require a separator, but don't consume it here -- the next
		// loop's collectLeadingTrivia must see and count it, or a blank
		// line right after this item would be lost (consuming exactly
		// one newline here, before that count runs, undercounts a
		// following "\n\n" down to a single newline every time).
		after := p.peek().Kind
		if !containsKind(stops, after) && after != TokEOF && after != TokNewline {
			return nil, nil, p.fail("scorium::parse::unexpected_token",
				"expected newline, found "+tokenKindName(after)+" ("+strconv.Quote(p.peek().Text)+") at offset "+strconv.Itoa(p.peek().Pos), p.peek())
		}
	}
}

// collectLeadingTrivia consumes any run of newlines/comments before the
// next item, returning the comments as leading trivia and whether at
// least one blank line (2+ consecutive newlines) appeared anywhere in
// that run.
func (p *parser) collectLeadingTrivia() ([]Comment, bool) {
	var leading []Comment
	blankLineBefore := false
	run := 0
	for {
		kind := p.peek().Kind
		if kind == TokNewline {
			run++
			if run >= 2 {
				blankLineBefore = true
			}
			p.advance()
			continue
		}
		if kind == TokComment {
			t := p.advance()
			leading = append(leading, Comment{Text: t.CommentText, Block: t.CommentBlock})
			run = 0
			continue
		}
		break
	}
	return leading, blankLineBefore
}

func (p *parser) parseItem() (Item, error) {
	start := p.peek().Pos
	item, err := p.parseItemInner()
	if err != nil {
		return nil, err
	}
	previous := p.tokens[maxInt(0, p.i-1)]
	item.SetItemSpan(Span{Start: start, End: previous.Pos + len(previous.Text)})
	return item, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func setTrivia(item Item, t *Trivia) {
	switch v := item.(type) {
	case *LeafDecl:
		v.Trivia = t
	case *NodeDecl:
		v.Trivia = t
	case *VarDef:
		v.Trivia = t
	case *IfStmt:
		v.Trivia = t
	case *ForStmt:
		v.Trivia = t
	case *WhileStmt:
		v.Trivia = t
	case *LocalStmt:
		v.Trivia = t
	case *ReturnStmt:
		v.Trivia = t
	case *FnDef:
		v.Trivia = t
	case *ExprStmt:
		v.Trivia = t
	case *IncludeStmt:
		v.Trivia = t
	case *ScriptBlock:
		v.Trivia = t
	}
}

func (p *parser) parseItemInner() (Item, error) {
	switch p.peek().Kind {
	case TokAt:
		p.advance()
		nameTok, err := p.expectName("a variable name")
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokEq); err != nil {
			return nil, err
		}
		value, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		return &VarDef{Name: nameTok.Text, Value: value}, nil
	case TokIf:
		return p.parseIf()
	case TokFor:
		return p.parseFor()
	case TokWhile:
		return p.parseWhile()
	case TokLocal:
		p.advance()
		nameTok, err := p.expectName("a local name")
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokEq); err != nil {
			return nil, err
		}
		value, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		return &LocalStmt{Name: nameTok.Text, Value: value}, nil
	case TokReturn:
		p.advance()
		k := p.peek().Kind
		if k == TokNewline || k == TokEOF || k == TokEnd || k == TokRBrace || k == TokComment {
			return &ReturnStmt{Value: nil}, nil
		}
		value, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		return &ReturnStmt{Value: value}, nil
	case TokFn:
		return p.parseFnDef()
	case TokInclude:
		p.advance()
		path, err := p.parsePrimary()
		if err != nil {
			return nil, err
		}
		return &IncludeStmt{Path: path}, nil
	case TokScript:
		p.advance()
		bodyTok, err := p.expect(TokRawScript)
		if err != nil {
			return nil, err
		}
		return &ScriptBlock{Raw: bodyTok.ScriptRaw}, nil
	}

	nameTok, err := p.expectName("a key or node name")
	if err != nil {
		return nil, err
	}
	next := p.peek()

	if next.Kind == TokEq {
		p.advance()
		value, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		return &LeafDecl{Key: nameTok.Text, Value: value}, nil
	}
	if next.Kind == TokLParen {
		call, err := p.parseCallArgs(IdentExpr{Name: nameTok.Text})
		if err != nil {
			return nil, err
		}
		return &ExprStmt{Expr: call}, nil
	}

	var header *HeaderValue
	if next.Kind != TokLBrace && next.Kind != TokNewline && next.Kind != TokEOF {
		h, err := p.parseHeader()
		if err != nil {
			return nil, err
		}
		header = &h
	}
	if _, err := p.expect(TokLBrace); err != nil {
		return nil, err
	}
	body, trailing, err := p.parseBodyUntil([]TokenKind{TokRBrace})
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokRBrace); err != nil {
		return nil, err
	}
	return &NodeDecl{Name: nameTok.Text, Header: header, Body: body, BodyTrailing: trailing}, nil
}

func (p *parser) parseIf() (Item, error) {
	if _, err := p.expect(TokIf); err != nil {
		return nil, err
	}
	cond, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokThen); err != nil {
		return nil, err
	}
	thenBody, thenTrailing, err := p.parseBodyUntil([]TokenKind{TokElseif, TokElse, TokEnd})
	if err != nil {
		return nil, err
	}
	var elifs []IfBranch
	for p.peek().Kind == TokElseif {
		p.advance()
		c, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokThen); err != nil {
			return nil, err
		}
		body, trailing, err := p.parseBodyUntil([]TokenKind{TokElseif, TokElse, TokEnd})
		if err != nil {
			return nil, err
		}
		elifs = append(elifs, IfBranch{Cond: c, Body: body, BodyTrailing: trailing})
	}
	var elseBody []Item
	var elseTrailing []Comment
	hasElse := false
	if p.peek().Kind == TokElse {
		p.advance()
		hasElse = true
		elseBody, elseTrailing, err = p.parseBodyUntil([]TokenKind{TokEnd})
		if err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(TokEnd); err != nil {
		return nil, err
	}
	return &IfStmt{Cond: cond, ThenBody: thenBody, ThenTrailing: thenTrailing, Elifs: elifs, ElseBody: elseBody, ElseTrailing: elseTrailing, HasElse: hasElse}, nil
}

func (p *parser) parseFor() (Item, error) {
	if _, err := p.expect(TokFor); err != nil {
		return nil, err
	}
	varTok, err := p.expectName("a loop variable")
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokEq); err != nil {
		return nil, err
	}
	start, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokComma); err != nil {
		return nil, err
	}
	stop, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	var step Expr
	if p.peek().Kind == TokComma {
		p.advance()
		step, err = p.parseExpr()
		if err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(TokDo); err != nil {
		return nil, err
	}
	body, trailing, err := p.parseBodyUntil([]TokenKind{TokEnd})
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokEnd); err != nil {
		return nil, err
	}
	return &ForStmt{VarName: varTok.Text, Start: start, Stop: stop, Step: step, Body: body, BodyTrailing: trailing}, nil
}

func (p *parser) parseWhile() (Item, error) {
	if _, err := p.expect(TokWhile); err != nil {
		return nil, err
	}
	cond, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokDo); err != nil {
		return nil, err
	}
	body, trailing, err := p.parseBodyUntil([]TokenKind{TokEnd})
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokEnd); err != nil {
		return nil, err
	}
	return &WhileStmt{Cond: cond, Body: body, BodyTrailing: trailing}, nil
}

func (p *parser) parseFnDef() (Item, error) {
	if _, err := p.expect(TokFn); err != nil {
		return nil, err
	}
	nameTok, err := p.expectName("a function name")
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokLParen); err != nil {
		return nil, err
	}
	var params []string
	if p.peek().Kind != TokRParen {
		first, err := p.expectName("a function parameter")
		if err != nil {
			return nil, err
		}
		params = append(params, first.Text)
		for p.peek().Kind == TokComma {
			p.advance()
			next, err := p.expectName("a function parameter")
			if err != nil {
				return nil, err
			}
			params = append(params, next.Text)
		}
	}
	if _, err := p.expect(TokRParen); err != nil {
		return nil, err
	}
	if _, err := p.expect(TokLBrace); err != nil {
		return nil, err
	}
	body, trailing, err := p.parseBodyUntil([]TokenKind{TokRBrace})
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokRBrace); err != nil {
		return nil, err
	}
	return &FnDef{Name: nameTok.Text, Params: params, Body: body, BodyTrailing: trailing}, nil
}

// parseCallArgs assumes lparen is the next token (the callee has already
// been parsed).
func (p *parser) parseCallArgs(callee Expr) (Expr, error) {
	p.exprDepth++
	defer func() { p.exprDepth-- }()
	open, err := p.expect(TokLParen)
	if err != nil {
		return nil, err
	}
	if err := p.enter(open); err != nil {
		return nil, err
	}
	defer p.leave()
	var args []Expr
	if p.peek().Kind != TokRParen {
		a, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		args = append(args, a)
		for p.peek().Kind == TokComma {
			p.advance()
			a, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			args = append(args, a)
		}
	}
	if _, err := p.expect(TokRParen); err != nil {
		return nil, err
	}
	return CallExpr{Callee: callee, Args: args}, nil
}

// parseHeader parses a node header: one bare word or quoted string
// (scorium-spec §1). A bare header may be dotted (`cert.pem`) as long as
// its parts touch. Anything else (`n ) {`, `m 42 {`, `k if {`) is an error.
func (p *parser) parseHeader() (HeaderValue, error) {
	tok := p.peek()
	switch tok.Kind {
	case TokString:
		p.advance()
		return HeaderValue{Quoted: true, Text: tok.StringValue}, nil
	case TokBareStr:
		p.advance()
		return HeaderValue{Quoted: false, Text: tok.Text}, nil
	case TokIdent:
		p.advance()
		end := tok.Pos + len(tok.Text)
		for p.peek().Kind == TokDot && p.peek().Pos == end && p.i+1 < len(p.tokens) {
			next := p.tokens[p.i+1]
			if next.Kind != TokIdent || next.Pos != end+1 {
				break
			}
			p.advance()
			p.advance()
			end = next.Pos + len(next.Text)
		}
		return HeaderValue{Quoted: false, Text: p.source.Text[tok.Pos:end]}, nil
	}
	return HeaderValue{}, p.fail("scorium::parse::unexpected_token",
		"expected a node header (a bare word or a quoted string) or `{`, found "+tokenKindName(tok.Kind)+" ("+strconv.Quote(tok.Text)+") at offset "+strconv.Itoa(tok.Pos), tok)
}

func (p *parser) parseExpr() (Expr, error) {
	p.exprDepth++
	defer func() { p.exprDepth-- }()
	return p.parseOr()
}

func (p *parser) parseOr() (Expr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.peek().Kind == TokOr {
		opTok := p.advance()
		if err := p.rejectDollarBare(left, opTok); err != nil {
			return nil, err
		}
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		if err := p.rejectDollarBare(right, opTok); err != nil {
			return nil, err
		}
		left = BinaryExpr{Op: BinOr, Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parseAnd() (Expr, error) {
	left, err := p.parseCmp()
	if err != nil {
		return nil, err
	}
	for p.peek().Kind == TokAnd {
		opTok := p.advance()
		if err := p.rejectDollarBare(left, opTok); err != nil {
			return nil, err
		}
		right, err := p.parseCmp()
		if err != nil {
			return nil, err
		}
		if err := p.rejectDollarBare(right, opTok); err != nil {
			return nil, err
		}
		left = BinaryExpr{Op: BinAnd, Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parseCmp() (Expr, error) {
	left, err := p.parseAdd()
	if err != nil {
		return nil, err
	}
	if op, ok := cmpOps[p.peek().Kind]; ok {
		opTok := p.advance()
		if err := p.rejectDollarBare(left, opTok); err != nil {
			return nil, err
		}
		right, err := p.parseAdd()
		if err != nil {
			return nil, err
		}
		if err := p.rejectDollarBare(right, opTok); err != nil {
			return nil, err
		}
		left = BinaryExpr{Op: op, Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parseAdd() (Expr, error) {
	left, err := p.parseMul()
	if err != nil {
		return nil, err
	}
	for {
		op, ok := addOps[p.peek().Kind]
		if !ok {
			break
		}
		opTok := p.advance()
		if err := p.rejectDollarBare(left, opTok); err != nil {
			return nil, err
		}
		right, err := p.parseMul()
		if err != nil {
			return nil, err
		}
		if err := p.rejectDollarBare(right, opTok); err != nil {
			return nil, err
		}
		left = BinaryExpr{Op: op, Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parseMul() (Expr, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		op, ok := mulOps[p.peek().Kind]
		if !ok {
			break
		}
		opTok := p.advance()
		if err := p.rejectDollarBare(left, opTok); err != nil {
			return nil, err
		}
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		if err := p.rejectDollarBare(right, opTok); err != nil {
			return nil, err
		}
		left = BinaryExpr{Op: op, Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parseUnary() (Expr, error) {
	if p.peek().Kind == TokMinus {
		opTok := p.advance()
		if err := p.enter(opTok); err != nil {
			return nil, err
		}
		defer p.leave()
		operand, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		if err := p.rejectDollarBare(operand, opTok); err != nil {
			return nil, err
		}
		return UnaryExpr{Op: UnNeg, Operand: operand}, nil
	}
	if p.peek().Kind == TokNot {
		opTok := p.advance()
		if err := p.enter(opTok); err != nil {
			return nil, err
		}
		defer p.leave()
		operand, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		if err := p.rejectDollarBare(operand, opTok); err != nil {
			return nil, err
		}
		return UnaryExpr{Op: UnNot, Operand: operand}, nil
	}
	return p.parsePrimary()
}

// parsePrimary is: primary { call_suffix | member_suffix } -- a postfix
// chain on top of one atom.
func (p *parser) parsePrimary() (Expr, error) {
	expr, err := p.parseAtom()
	if err != nil {
		return nil, err
	}
	for {
		if p.peek().Kind == TokDot {
			p.advance()
			fieldTok, err := p.expectName("a member name")
			if err != nil {
				return nil, err
			}
			expr = MemberExpr{Base: expr, Field: fieldTok.Text}
			continue
		}
		if p.peek().Kind == TokLParen {
			expr, err = p.parseCallArgs(expr)
			if err != nil {
				return nil, err
			}
			continue
		}
		break
	}
	return expr, nil
}

func (p *parser) parseAtom() (Expr, error) {
	tok := p.peek()
	switch tok.Kind {
	case TokInt:
		p.advance()
		return IntExpr{Value: tok.IntValue}, nil
	case TokFloat:
		p.advance()
		return FloatExpr{Value: tok.FloatValue}, nil
	case TokBool:
		p.advance()
		return BoolExpr{Value: tok.BoolValue}, nil
	case TokNil:
		p.advance()
		return NilExpr{}, nil
	case TokColor:
		p.advance()
		return ColorExpr{Hex: tok.ColorHex}, nil
	case TokDuration:
		p.advance()
		return DurationExpr{Amount: tok.DurationAmount, Unit: tok.DurationUnit}, nil
	case TokString:
		p.advance()
		return StrExpr{Lit: StrLit{Kind: StrLitQuoted, Text: tok.StringValue}}, nil
	case TokBareStr:
		p.advance()
		return StrExpr{Lit: StrLit{Kind: StrLitBare, Parts: tok.BareParts}}, nil
	case TokIdent:
		p.advance()
		return IdentExpr{Name: tok.Text}, nil
	case TokLBracket:
		return p.parseList()
	case TokLParen:
		p.advance()
		if err := p.enter(tok); err != nil {
			return nil, err
		}
		defer p.leave()
		inner, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokRParen); err != nil {
			return nil, err
		}
		return inner, nil
	case TokAt:
		nextText := ""
		if at := p.nextIndex(); at+1 < len(p.tokens) {
			nextText = p.tokens[at+1].Text
		}
		return nil, p.fail("scorium::parse::at_in_expression",
			"`@"+nextText+"` only defines a variable on its own line; in an expression use the plain name", tok)
	default:
		return nil, p.fail("scorium::parse::unexpected_token", "expected a value, found "+tokenKindName(tok.Kind)+" at offset "+strconv.Itoa(tok.Pos), tok)
	}
}

func (p *parser) parseList() (Expr, error) {
	open, err := p.expect(TokLBracket)
	if err != nil {
		return nil, err
	}
	if err := p.enter(open); err != nil {
		return nil, err
	}
	defer p.leave()
	var items []Expr
	if p.peek().Kind != TokRBracket {
		item, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		for p.peek().Kind == TokComma {
			p.advance()
			item, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
	}
	if _, err := p.expect(TokRBracket); err != nil {
		return nil, err
	}
	return ListExpr{Items: items}, nil
}
