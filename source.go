package scorium

// Span is a half-open byte range into a SourceFile's Text. Go strings are
// native UTF-8 byte sequences, so byte offsets (matching scorium-rs's own
// Span) are used throughout scorium-go -- not the UTF-16 offsets
// scorium-js uses, which are a JS-ism this port deliberately does not
// carry over.
type Span struct {
	Start int
	End   int
}

// SourceFile is source text retained by a parsed document for diagnostics
// and tooling.
type SourceFile struct {
	Name string
	Text string
}

// SourceLocation is a 1-based line/column location, plus the byte offset
// it was computed from.
type SourceLocation struct {
	Offset int
	Line   int
	Column int
}

// LocationAt converts a byte offset into source into a 1-based
// line/column location.
func LocationAt(source string, offset int) SourceLocation {
	bounded := clamp(offset, 0, len(source))
	line := 1
	lineStart := 0
	for i := 0; i < bounded; i++ {
		if source[i] == '\n' {
			line++
			lineStart = i + 1
		}
	}
	return SourceLocation{Offset: bounded, Line: line, Column: bounded - lineStart + 1}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
