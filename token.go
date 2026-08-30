package scorium

type TokenKind uint8

const (
	TokIdent TokenKind = iota
	TokBareStr
	TokInt
	TokFloat
	TokBool
	TokNil
	TokColor
	TokDuration
	TokString
	TokEq
	TokLBrace
	TokRBrace
	TokLBracket
	TokRBracket
	TokLParen
	TokRParen
	TokComma
	TokDot
	TokAt
	TokPlus
	TokMinus
	TokStar
	TokSlash
	TokPercent
	TokEqEq
	TokNotEq
	TokLt
	TokGt
	TokLte
	TokGte
	TokAnd
	TokOr
	TokNot
	TokIf
	TokThen
	TokElseif
	TokElse
	TokEnd
	TokFor
	TokDo
	TokWhile
	TokLocal
	TokReturn
	TokFn
	TokInclude
	TokScript
	TokRawScript
	TokComment
	TokNewline
	TokEOF
)

// Token is one lexed token. Payload fields are only meaningful for the
// Kind they belong to (Go has no per-variant optional fields the way
// scorium-js's Token interface does; unused fields simply hold their
// zero value).
type Token struct {
	Kind           TokenKind
	Text           string
	IntValue       int64
	FloatValue     float64
	BoolValue      bool
	ColorHex       string
	DurationAmount float64
	DurationUnit   string
	StringValue    string
	BareParts      []BarePart
	CommentText    string
	CommentBlock   bool
	ScriptRaw      string
	Pos            int
	// Squeezed is true if this operator token had no whitespace on
	// either side -- a lex error for everything except +/-.
	Squeezed bool
}

var tokenKindNames = map[TokenKind]string{
	TokIdent: "ident", TokBareStr: "barestr", TokInt: "int", TokFloat: "float",
	TokBool: "bool", TokNil: "nil", TokColor: "color", TokDuration: "duration",
	TokString: "string", TokEq: "eq", TokLBrace: "lbrace", TokRBrace: "rbrace",
	TokLBracket: "lbracket", TokRBracket: "rbracket", TokLParen: "lparen", TokRParen: "rparen",
	TokComma: "comma", TokDot: "dot", TokAt: "at", TokPlus: "plus", TokMinus: "minus",
	TokStar: "star", TokSlash: "slash", TokPercent: "percent", TokEqEq: "eqeq", TokNotEq: "noteq",
	TokLt: "lt", TokGt: "gt", TokLte: "lte", TokGte: "gte", TokAnd: "and", TokOr: "or", TokNot: "not",
	TokIf: "if", TokThen: "then", TokElseif: "elseif", TokElse: "else", TokEnd: "end",
	TokFor: "for", TokDo: "do", TokWhile: "while", TokLocal: "local", TokReturn: "return",
	TokFn: "fn", TokInclude: "include", TokScript: "script", TokRawScript: "rawscript",
	TokComment: "comment", TokNewline: "newline", TokEOF: "eof",
}

func tokenKindName(k TokenKind) string {
	if name, ok := tokenKindNames[k]; ok {
		return name
	}
	return "unknown"
}
