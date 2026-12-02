package scorium

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// Lexer for scorium-spec §1. Two context-sensitive rules, both tracked
// as internal state derived from the previously emitted token (no
// external parser feedback needed for this grammar):
//
//   - `#` is a color-literal prefix only where a value is expected
//     (right after `=`, `[`, or `,`); everywhere else it starts a line
//     comment.
//   - `+`/`-` are embeddable unspaced inside a bare word (`SUPER+Return`,
//     `node-1`) and never trigger a lex error; every other binary
//     operator (`* / % == ~= < > <= >=`) is a squeezed_operator lex
//     error when it has no whitespace on either side (`base*2`).
var durationUnits = []string{"ms", "s", "m"}

func isIdentStartByte(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || b == '_'
}

func isIdentContinueByte(b byte) bool {
	return isIdentStartByte(b) || (b >= '0' && b <= '9') || b == '-'
}

func isDigitByte(b byte) bool {
	return b >= '0' && b <= '9'
}

func isHexByte(b byte) bool {
	return isDigitByte(b) || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func isSqueezeBoundary(b byte, present bool) bool {
	if !present {
		return false
	}
	if b == ' ' || b == '\t' || b == '\r' || b == '\n' {
		return false
	}
	switch b {
	case ',', '{', '}', '[', ']':
		return false
	}
	return true
}

// valueFollows is the set of token kinds after which a value/expression
// follows next, so `#` means color and a value-position bare run is
// used.
var valueFollows = map[TokenKind]bool{
	TokEq: true, TokLBracket: true, TokComma: true, TokLParen: true,
	TokPlus: true, TokMinus: true, TokStar: true, TokSlash: true, TokPercent: true,
	TokEqEq: true, TokNotEq: true, TokLt: true, TokGt: true, TokLte: true, TokGte: true,
	TokAnd: true, TokOr: true, TokNot: true,
	TokIf: true, TokElseif: true, TokWhile: true, TokReturn: true, TokInclude: true,
}

// valueEnds is the set of token kinds after which a key/node/param name
// or a new statement follows, so `#` means comment and a plain-ident
// scan is used.
var valueEnds = map[TokenKind]bool{
	TokIdent: true, TokBareStr: true, TokInt: true, TokFloat: true, TokBool: true,
	TokNil: true, TokColor: true, TokDuration: true, TokString: true,
	TokRBracket: true, TokRParen: true, TokNewline: true,
	TokThen: true, TokDo: true, TokEnd: true, TokElse: true, TokFor: true,
	TokLocal: true, TokFn: true, TokDot: true, TokRawScript: true,
}

type Lexer struct {
	src          string
	sourceName   string
	pos          int
	expectValue  bool
	bracketDepth int
	// Set right after emitting a `script` token; the next next() call
	// raw-captures the `{ ... }` body instead of tokenizing normally.
	pendingScriptBody bool
}

func NewLexer(src, sourceName string) *Lexer {
	if sourceName == "" {
		sourceName = "<input>"
	}
	return &Lexer{src: src, sourceName: sourceName}
}

func (l *Lexer) at(i int) byte {
	if i < 0 || i >= len(l.src) {
		return 0
	}
	return l.src[i]
}

func (l *Lexer) fail(code, message string, start, end int) error {
	if end < start+1 {
		end = start + 1
	}
	return lexError(code, message, &SourceFile{Name: l.sourceName, Text: l.src}, Span{Start: start, End: end})
}

// Tokenize runs the lexer to completion, returning every token
// including a final TokEOF, or the first lex error encountered.
func (l *Lexer) Tokenize() ([]Token, error) {
	tokens := make([]Token, 0, len(l.src)/4)
	for {
		tok, err := l.next()
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, tok)
		if tok.Kind == TokEOF {
			break
		}
	}
	return tokens, nil
}

func (l *Lexer) push(kind TokenKind, start int, extra Token) Token {
	if valueFollows[kind] {
		l.expectValue = true
	} else if valueEnds[kind] {
		l.expectValue = false
	}
	if kind == TokLBracket {
		l.bracketDepth++
	}
	if kind == TokRBracket && l.bracketDepth > 0 {
		l.bracketDepth--
	}
	extra.Kind = kind
	extra.Text = l.src[start:l.pos]
	extra.Pos = start
	return extra
}

// pushOperator emits a possibly-squeeze-checked operator token. +/- never
// pass checkSqueeze: true.
func (l *Lexer) pushOperator(kind TokenKind, length, start int, checkSqueeze bool) (Token, error) {
	l.pos = start + length
	if checkSqueeze {
		_, beforeOK := start-1, start-1 >= 0
		before := l.at(start - 1)
		after := l.at(l.pos)
		afterOK := l.pos < len(l.src)
		if isSqueezeBoundary(before, beforeOK) && isSqueezeBoundary(after, afterOK) {
			suggestion := string(before) + " " + l.src[start:l.pos] + " " + string(after)
			return Token{}, l.fail(
				"scorium::lex::squeezed_operator",
				"operators in expressions require spaces around them; write \""+suggestion+"\"",
				start, l.pos,
			)
		}
	}
	return l.push(kind, start, Token{}), nil
}

func (l *Lexer) next() (Token, error) {
	if l.pendingScriptBody {
		l.pendingScriptBody = false
		return l.lexScriptBody()
	}
	// Newlines inside brackets are insignificant; skip them in a loop (a
	// recursive call per newline would grow the stack with the input).
	l.skipTrivia()
	for l.bracketDepth > 0 && l.at(l.pos) == '\n' {
		l.pos++
		l.skipTrivia()
	}
	start := l.pos
	if l.pos >= len(l.src) {
		return l.push(TokEOF, start, Token{}), nil
	}

	ch := l.src[start]

	if ch == '\n' {
		l.pos++
		return l.push(TokNewline, start, Token{}), nil
	}
	// Comments must be checked before `#` (color) and `-` (minus) so a
	// real `--comment` or a `#`-as-comment isn't split into
	// operator/color tokens. Emitted as real tokens (not skipped) so the
	// parser can attach them as formatter trivia.
	if ch == '#' && !l.expectValue {
		return l.lexLineComment(start, 1), nil
	}
	if ch == '-' && l.at(start+1) == '-' {
		if l.at(start+2) == '[' && l.at(start+3) == '[' {
			return l.lexBlockComment(start)
		}
		return l.lexLineComment(start, 2), nil
	}
	if ch == '=' && l.at(start+1) == '=' {
		return l.pushOperator(TokEqEq, 2, start, true)
	}
	if ch == '=' {
		l.pos++
		return l.push(TokEq, start, Token{}), nil
	}
	if ch == '~' && l.at(start+1) == '=' {
		return l.pushOperator(TokNotEq, 2, start, true)
	}
	if ch == '<' && l.at(start+1) == '=' {
		return l.pushOperator(TokLte, 2, start, true)
	}
	if ch == '<' {
		return l.pushOperator(TokLt, 1, start, true)
	}
	if ch == '>' && l.at(start+1) == '=' {
		return l.pushOperator(TokGte, 2, start, true)
	}
	if ch == '>' {
		return l.pushOperator(TokGt, 1, start, true)
	}
	if ch == '*' {
		return l.pushOperator(TokStar, 1, start, true)
	}
	if ch == '/' {
		return l.pushOperator(TokSlash, 1, start, true)
	}
	if ch == '%' {
		return l.pushOperator(TokPercent, 1, start, true)
	}
	if ch == '+' {
		return l.pushOperator(TokPlus, 1, start, false)
	}
	if ch == '-' {
		return l.pushOperator(TokMinus, 1, start, false)
	}
	if ch == '{' {
		l.pos++
		return l.push(TokLBrace, start, Token{}), nil
	}
	if ch == '}' {
		l.pos++
		return l.push(TokRBrace, start, Token{}), nil
	}
	if ch == '[' {
		l.pos++
		return l.push(TokLBracket, start, Token{}), nil
	}
	if ch == ']' {
		l.pos++
		return l.push(TokRBracket, start, Token{}), nil
	}
	if ch == '(' {
		l.pos++
		return l.push(TokLParen, start, Token{}), nil
	}
	if ch == ')' {
		l.pos++
		return l.push(TokRParen, start, Token{}), nil
	}
	if ch == ',' {
		l.pos++
		return l.push(TokComma, start, Token{}), nil
	}
	if ch == '.' && isDigitByte(l.at(start+1)) {
		return l.lexNumber(start) // `.5` is Float(0.5), `.5s` a duration
	}
	if ch == '.' {
		l.pos++
		return l.push(TokDot, start, Token{}), nil
	}
	if ch == '@' {
		l.pos++
		return l.push(TokAt, start, Token{}), nil
	}
	if ch == '"' {
		return l.lexQuotedString(start)
	}
	if ch == '#' && l.expectValue {
		return l.lexColor(start)
	}
	if isDigitByte(ch) {
		return l.lexNumber(start)
	}
	if l.expectValue && (isIdentStartByte(ch) || (ch == '$' && isIdentStartByte(l.at(start+1)))) {
		return l.lexValueBareRun(start), nil
	}
	if isIdentStartByte(ch) {
		return l.lexPlainIdent(start), nil
	}

	// Cover the whole UTF-8 sequence: a one-byte span inside a multi-byte
	// character collapses to a zero-width range in UTF-16 positions.
	r, size := utf8.DecodeRuneInString(l.src[start:])
	return Token{}, l.fail("scorium::lex::unexpected_char", "unexpected character "+strconv.QuoteRune(r)+" at offset "+strconv.Itoa(start), start, start+size)
}

// skipTrivia skips whitespace only (not newlines, not comments --
// comments are real tokens, see next()).
func (l *Lexer) skipTrivia() {
	for l.pos < len(l.src) {
		b := l.src[l.pos]
		if b != ' ' && b != '\t' && b != '\r' {
			break
		}
		l.pos++
	}
}

// lexLineComment handles `#...` or `--...` to end of line. prefixLen is
// 1 for `#`, 2 for `--`. Canonical rendering always normalizes to `#`
// (scorium-spec §4) -- that's the formatter's job, not the lexer's; this
// token just carries the raw text after the prefix.
func (l *Lexer) lexLineComment(start, prefixLen int) Token {
	l.pos = start + prefixLen
	for l.pos < len(l.src) && l.src[l.pos] != '\n' {
		l.pos++
	}
	return l.push(TokComment, start, Token{CommentText: l.src[start+prefixLen : l.pos], CommentBlock: false})
}

// lexScriptBody captures `script { raw_lua_text }` verbatim from raw
// source (never tokenized as Scorium, never reformatted; scorium-spec
// §1). The matching `}` is found with the spec's script body scanning
// rules: Lua short strings, long strings, line comments and long
// comments are skipped, so braces inside them are not counted.
func (l *Lexer) lexScriptBody() (Token, error) {
	for l.pos < len(l.src) {
		b := l.src[l.pos]
		if b != ' ' && b != '\t' && b != '\r' && b != '\n' {
			break
		}
		l.pos++
	}
	start := l.pos
	if l.at(l.pos) != '{' {
		found := "eof"
		if l.pos < len(l.src) {
			found = strconv.QuoteRune(rune(l.src[l.pos]))
		}
		return Token{}, l.fail("scorium::parse::unexpected_token", "expected '{' after 'script', found "+found+" at offset "+strconv.Itoa(l.pos), l.pos, l.pos+1)
	}
	l.pos++
	bodyStart := l.pos
	depth := 1
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		switch {
		case ch == '"' || ch == '\'':
			l.skipLuaShortString(ch)
		case ch == '-' && l.at(l.pos+1) == '-':
			commentStart := l.pos
			l.pos += 2
			if equals, openerLen, ok := l.luaLongBracketAt(l.pos); ok {
				if err := l.skipLuaLongBracket(equals, openerLen, commentStart); err != nil {
					return Token{}, err
				}
				continue
			}
			for l.pos < len(l.src) && l.src[l.pos] != '\n' {
				l.pos++
			}
		case ch == '[':
			if equals, openerLen, ok := l.luaLongBracketAt(l.pos); ok {
				if err := l.skipLuaLongBracket(equals, openerLen, l.pos); err != nil {
					return Token{}, err
				}
				continue
			}
			l.pos++
		case ch == '{':
			depth++
			l.pos++
		case ch == '}':
			depth--
			if depth == 0 {
				raw := l.src[bodyStart:l.pos]
				l.pos++ // consume the closing '}'
				return l.push(TokRawScript, start, Token{ScriptRaw: raw}), nil
			}
			l.pos++
		default:
			l.pos++
		}
	}
	return Token{}, l.fail("scorium::parse::unexpected_eof", "unterminated script block", start, l.pos)
}

// skipLuaShortString skips a Lua '...' or "..." string starting at the
// quote; a backslash skips the byte after it. An unclosed string runs to
// the end of input (Lua syntax errors surface when the script runs).
func (l *Lexer) skipLuaShortString(quote byte) {
	l.pos++
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		l.pos++
		if ch == '\\' {
			l.pos++
		} else if ch == quote {
			return
		}
	}
	if l.pos > len(l.src) {
		l.pos = len(l.src)
	}
}

// luaLongBracketAt reports a Lua long bracket opener (`[[`, `[=[`, ...)
// at pos: its number of `=` and its byte length.
func (l *Lexer) luaLongBracketAt(pos int) (equals, openerLen int, ok bool) {
	if l.at(pos) != '[' || pos >= len(l.src) {
		return 0, 0, false
	}
	cursor := pos + 1
	for cursor < len(l.src) && l.src[cursor] == '=' {
		cursor++
	}
	if cursor >= len(l.src) || l.src[cursor] != '[' {
		return 0, 0, false
	}
	return cursor - pos - 1, cursor + 1 - pos, true
}

// skipLuaLongBracket skips from an opener at l.pos to its matching
// closer (`]`, the same number of `=`, `]`).
func (l *Lexer) skipLuaLongBracket(equals, openerLen, start int) error {
	closer := "]" + strings.Repeat("=", equals) + "]"
	rel := strings.Index(l.src[l.pos+openerLen:], closer)
	if rel < 0 {
		l.pos = len(l.src)
		return l.fail("scorium::parse::unexpected_eof", "unterminated Lua long bracket in the script body", start, l.pos)
	}
	l.pos += openerLen + rel + len(closer)
	return nil
}

func (l *Lexer) lexBlockComment(start int) (Token, error) {
	closeAt := -1
	for i := start + 4; i+1 < len(l.src); i++ {
		if l.src[i] == ']' && l.src[i+1] == ']' {
			closeAt = i
			break
		}
	}
	if closeAt == -1 {
		return Token{}, l.fail("scorium::lex::unterminated_comment", "unterminated block comment", start, len(l.src))
	}
	text := l.src[start+4 : closeAt]
	l.pos = closeAt + 2
	return l.push(TokComment, start, Token{CommentText: text, CommentBlock: true}), nil
}

func (l *Lexer) lexQuotedString(start int) (Token, error) {
	l.pos++ // opening quote
	var out []byte
	for {
		if l.pos >= len(l.src) || l.src[l.pos] == '\n' {
			return Token{}, l.fail("scorium::lex::unterminated_string", "unterminated string literal", start, l.pos)
		}
		ch := l.src[l.pos]
		if ch == '"' {
			l.pos++
			break
		}
		if ch == '\\' {
			esc := l.at(l.pos + 1)
			escPresent := l.pos+1 < len(l.src)
			var mapped byte
			ok := escPresent
			switch esc {
			case '"':
				mapped = '"'
			case '\\':
				mapped = '\\'
			case 'n':
				mapped = '\n'
			case 't':
				mapped = '\t'
			case 'r':
				mapped = '\r'
			default:
				ok = false
			}
			if !ok {
				escText := ""
				if escPresent {
					escText = string(esc)
				}
				return Token{}, l.fail("scorium::lex::unexpected_char", "invalid escape \\"+escText, l.pos, l.pos+2)
			}
			out = append(out, mapped)
			l.pos += 2
			continue
		}
		out = append(out, ch)
		l.pos++
	}
	return l.push(TokString, start, Token{StringValue: string(out)}), nil
}

func (l *Lexer) lexColor(start int) (Token, error) {
	l.pos++ // '#'
	hexStart := l.pos
	for l.pos < len(l.src) && isHexByte(l.src[l.pos]) {
		l.pos++
	}
	hex := l.src[hexStart:l.pos]
	if len(hex) != 6 && len(hex) != 8 {
		return Token{}, l.fail("scorium::lex::unexpected_char", "color literal must have 6 or 8 hex digits, got "+strconv.Itoa(len(hex)), start, l.pos)
	}
	return l.push(TokColor, start, Token{ColorHex: upperHex(hex)}), nil
}

func upperHex(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'f' {
			b[i] = c - ('a' - 'A')
		}
	}
	return string(b)
}

// isWordDelimByte reports a byte that can never be part of a word
// (scorium-spec §1 "Words"): whitespace and ( ) [ ] { } , " ' @ = #.
func isWordDelimByte(b byte) bool {
	switch b {
	case ' ', '\t', '\r', '\n', '(', ')', '[', ']', '{', '}', ',', '"', '\'', '@', '=', '#':
		return true
	}
	return false
}

// wordOperatorAt matches a binary operator at pos inside a word, longest
// first, returning its length (0 for none).
func (l *Lexer) wordOperatorAt(pos int) int {
	switch l.at(pos) {
	case '<', '>':
		if l.at(pos+1) == '=' {
			return 2
		}
		return 1
	case '~':
		if l.at(pos+1) == '=' {
			return 2
		}
	case '+', '-', '*', '/', '%':
		return 1
	}
	return 0
}

// lexNumber lexes a word that starts with a digit (or `.digit`) using
// the spec's word rule, then classifies it: an int, a float, a duration,
// or, for anything else (`1920x1080`, `10.0.0.1`, `2024-01-15`, `1st`,
// `1.5e3`), a bare string. A squeezed `+`/`-` joins the word; any other
// squeezed operator is a squeezed_operator error.
func (l *Lexer) lexNumber(start int) (Token, error) {
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if isWordDelimByte(ch) || (ch == '-' && l.at(l.pos+1) == '-') {
			break
		}
		if opLen := l.wordOperatorAt(l.pos); opLen > 0 {
			after := l.pos + opLen
			squeezed := after < len(l.src) && !isWordDelimByte(l.src[after]) &&
				!(l.src[after] == '-' && l.at(after+1) == '-')
			if !squeezed {
				break
			}
			if ch == '+' || ch == '-' {
				l.pos++
				continue
			}
			op := l.src[l.pos:after]
			return Token{}, l.fail("scorium::lex::squeezed_operator",
				"operators in expressions require spaces around them; write \""+l.src[start:l.pos]+" "+op+" "+l.src[after:after+1]+"\"",
				l.pos, after)
		}
		l.pos++
	}
	word := l.src[start:l.pos]

	if isDigits(word) {
		n, err := strconv.ParseInt(word, 10, 64)
		if err != nil {
			// Never clamp: a silently changed number is worse than an
			// error. `-9223372036854775808` is also out of range (the
			// minus is a separate operator); write
			// `-9223372036854775807 - 1`.
			return Token{}, l.fail("scorium::lex::integer_out_of_range",
				"integer literal "+word+" is outside the 64-bit signed range", start, l.pos)
		}
		return l.push(TokInt, start, Token{IntValue: n}), nil
	}
	if isPlainFloat(word) {
		f, _ := strconv.ParseFloat(word, 64)
		return l.push(TokFloat, start, Token{FloatValue: f}), nil
	}
	for _, unit := range durationUnits {
		if num, ok := strings.CutSuffix(word, unit); ok && (isDigits(num) || isPlainFloat(num)) {
			amount, _ := strconv.ParseFloat(num, 64)
			return l.push(TokDuration, start, Token{DurationAmount: amount, DurationUnit: unit}), nil
		}
	}
	return l.push(TokBareStr, start, Token{BareParts: splitInterpolation(word)}), nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isDigitByte(s[i]) {
			return false
		}
	}
	return true
}

// isPlainFloat matches `digit+ '.' digit+` or `'.' digit+`.
func isPlainFloat(s string) bool {
	intPart, frac, ok := strings.Cut(s, ".")
	return ok && isDigits(frac) && (intPart == "" || isDigits(intPart))
}

// splitInterpolation splits a word into literal text and `$name` parts.
func splitInterpolation(word string) []BarePart {
	var parts []BarePart
	litStart := 0
	for i := 0; i < len(word); i++ {
		if word[i] != '$' || i+1 >= len(word) || !isIdentStartByte(word[i+1]) {
			continue
		}
		if i > litStart {
			parts = append(parts, BarePart{Kind: BarePartLit, Text: word[litStart:i]})
		}
		nameEnd := i + 1
		for nameEnd < len(word) && isIdentContinueByte(word[nameEnd]) {
			nameEnd++
		}
		parts = append(parts, BarePart{Kind: BarePartInterp, Name: word[i+1 : nameEnd]})
		litStart = nameEnd
		i = nameEnd - 1
	}
	if litStart < len(word) || len(parts) == 0 {
		parts = append(parts, BarePart{Kind: BarePartLit, Text: word[litStart:]})
	}
	return parts
}

// lexPlainIdent lexes a strict key/node-name identifier: letters,
// digits, `_`, `-` only -- no `+` embedding, no `$` interpolation (those
// are value-position bare_str extensions, §1).
func (l *Lexer) lexPlainIdent(start int) Token {
	for l.pos < len(l.src) && isIdentContinueByte(l.src[l.pos]) {
		l.pos++
	}
	return l.finishIdentLike(start, l.src[start:l.pos])
}

// lexValueBareRun lexes a value-position bare run: a mixed sequence of
// ident-continue characters, $name interpolations, and unspaced +/-
// chained onto a continuing run. Produces a plain ident token if there
// was no $ anywhere (matching IdentExpr, including any embedded +/-),
// otherwise a barestr token carrying literal/interpolation parts
// (matching StrLitBare).
func (l *Lexer) lexValueBareRun(start int) Token {
	var parts []BarePart
	var lit []byte
	hasDollar := false

	for {
		ch := l.at(l.pos)
		present := l.pos < len(l.src)
		if present && isIdentContinueByte(ch) {
			lit = append(lit, ch)
			l.pos++
			continue
		}
		if present && ch == '$' && isIdentStartByte(l.at(l.pos+1)) {
			hasDollar = true
			if len(lit) > 0 {
				parts = append(parts, BarePart{Kind: BarePartLit, Text: string(lit)})
				lit = nil
			}
			l.pos++ // '$'
			nameStart := l.pos
			for l.pos < len(l.src) && isIdentContinueByte(l.src[l.pos]) {
				l.pos++
			}
			parts = append(parts, BarePart{Kind: BarePartInterp, Name: l.src[nameStart:l.pos]})
			continue
		}
		if present && (ch == '+' || ch == '-') {
			next := l.at(l.pos + 1)
			nextPresent := l.pos+1 < len(l.src)
			if (nextPresent && isIdentContinueByte(next)) || (nextPresent && next == '$') {
				lit = append(lit, ch)
				l.pos++
				continue
			}
		}
		break
	}
	if len(lit) > 0 {
		parts = append(parts, BarePart{Kind: BarePartLit, Text: string(lit)})
	}

	if !hasDollar && len(parts) == 1 && parts[0].Kind == BarePartLit {
		return l.finishIdentLike(start, parts[0].Text)
	}
	return l.push(TokBareStr, start, Token{BareParts: parts})
}

func (l *Lexer) finishIdentLike(start int, text string) Token {
	switch text {
	case "true":
		return l.push(TokBool, start, Token{BoolValue: true})
	case "false":
		return l.push(TokBool, start, Token{BoolValue: false})
	case "nil":
		return l.push(TokNil, start, Token{})
	case "and":
		return l.push(TokAnd, start, Token{})
	case "or":
		return l.push(TokOr, start, Token{})
	case "not":
		return l.push(TokNot, start, Token{})
	case "if":
		return l.push(TokIf, start, Token{})
	case "then":
		return l.push(TokThen, start, Token{})
	case "elseif":
		return l.push(TokElseif, start, Token{})
	case "else":
		return l.push(TokElse, start, Token{})
	case "end":
		return l.push(TokEnd, start, Token{})
	case "for":
		return l.push(TokFor, start, Token{})
	case "do":
		return l.push(TokDo, start, Token{})
	case "while":
		return l.push(TokWhile, start, Token{})
	case "local":
		return l.push(TokLocal, start, Token{})
	case "return":
		return l.push(TokReturn, start, Token{})
	case "fn":
		return l.push(TokFn, start, Token{})
	case "include":
		return l.push(TokInclude, start, Token{})
	case "script":
		l.pendingScriptBody = true
		return l.push(TokScript, start, Token{})
	default:
		return l.push(TokIdent, start, Token{})
	}
}
