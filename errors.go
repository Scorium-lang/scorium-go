package scorium

import (
	"fmt"
	"strings"
)

// ScoriumError is the shared diagnostic type raised at every stage
// (lex/parse/eval). Code is the stable, matchable contract
// (scorium-spec §5); Message is informative only and may change between
// releases. Unlike scorium-js (which extracts Code from a
// "scorium::stage::name: message" convention via regex, a workaround for
// its message-string constructor convention), Code is set directly at
// each raise site here -- Go has no such constraint.
type ScoriumError struct {
	Code        string
	Message     string
	SourceName  string
	SourceText  string
	Span        Span
	HasSpan     bool
	Location    SourceLocation
	EndLocation SourceLocation
}

func (e *ScoriumError) Error() string {
	return e.Format()
}

// newError builds a ScoriumError, attaching source context (a clamped
// span and computed line/column locations) when a SourceFile is given.
// source may be nil for a context-free error.
func newError(code, message string, source *SourceFile, span Span) *ScoriumError {
	e := &ScoriumError{Code: code, Message: message}
	if source == nil {
		return e
	}
	textLen := len(source.Text)
	start := clamp(span.Start, 0, textLen)
	end := clamp(span.End, start, textLen)
	e.SourceName = source.Name
	e.SourceText = source.Text
	e.Span = Span{Start: start, End: end}
	e.HasSpan = true
	e.Location = LocationAt(source.Text, start)
	e.EndLocation = LocationAt(source.Text, end)
	return e
}

// Format renders a path:line:column diagnostic with a source excerpt and
// an underline, the same shape the CLI prints and scorium-js's
// ScoriumError.format() produces.
func (e *ScoriumError) Format() string {
	if e.SourceText == "" || !e.HasSpan {
		return e.Message
	}
	lines := strings.Split(strings.ReplaceAll(e.SourceText, "\r\n", "\n"), "\n")
	lineIdx := e.Location.Line - 1
	var lineText string
	if lineIdx >= 0 && lineIdx < len(lines) {
		lineText = lines[lineIdx]
	}
	width := e.Span.End - e.Span.Start
	if width < 1 {
		width = 1
	}
	maxWidth := len(lineText) - e.Location.Column + 1
	if maxWidth < 1 {
		maxWidth = 1
	}
	if width > maxWidth {
		width = maxWidth
	}
	pad := e.Location.Column - 1
	if pad < 0 {
		pad = 0
	}
	marker := strings.Repeat(" ", pad) + strings.Repeat("^", width)
	sourceName := e.SourceName
	if sourceName == "" {
		sourceName = "<input>"
	}
	return fmt.Sprintf("%s:%d:%d\n%s\n%s\n%s", sourceName, e.Location.Line, e.Location.Column, e.Message, lineText, marker)
}

// newBareError builds a context-free ScoriumError. Most of eval.go's raise
// sites use this (matching scorium-js's eval.ts, where almost every
// `throw new EvalError(...)` passes no context either) -- expressions
// carry no span of their own, so the nearest enclosing Item's span is
// attached once the error bubbles up to evalItem's wrapper, via
// AttachSpan below.
func newBareError(code, message string) *ScoriumError {
	return &ScoriumError{Code: code, Message: message}
}

// AttachSpan fills in source/span/location on a bare error, but only if
// it doesn't already have one -- an error raised deeper with its own
// explicit context is never overwritten by an outer wrapper's item span.
func (e *ScoriumError) AttachSpan(source *SourceFile, span Span) {
	if e.HasSpan {
		return
	}
	if source == nil {
		e.Span = span
		e.HasSpan = true
		return
	}
	textLen := len(source.Text)
	start := clamp(span.Start, 0, textLen)
	end := clamp(span.End, start, textLen)
	e.SourceName = source.Name
	e.SourceText = source.Text
	e.Span = Span{Start: start, End: end}
	e.HasSpan = true
	e.Location = LocationAt(source.Text, start)
	e.EndLocation = LocationAt(source.Text, end)
}

// lexError and parseError are stage-specific constructors so call sites
// read like the message they raise, matching scorium-js's
// LexError/ParseError subclasses without needing Go inheritance. eval.go
// uses newBareError instead -- see its comment for why.
func lexError(code, message string, source *SourceFile, span Span) *ScoriumError {
	return newError(code, message, source, span)
}

func parseError(code, message string, source *SourceFile, span Span) *ScoriumError {
	return newError(code, message, source, span)
}
