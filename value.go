package scorium

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Value is the result of evaluating a Scorium literal or expression.
// Distinct from Expr, which is the syntax -- Value is what you get
// after evaluation, and it's what the schema package validates and what
// host applications inspect. Go's native int64 covers the full signed
// 64-bit range directly (unlike scorium-js, which needs bigint instead
// of number specifically to reach that range) -- see checkedAdd/Sub/Mul
// below for how overflow is still caught, since int64 arithmetic wraps
// silently in Go rather than growing arbitrarily like a bigint would.
type ValueKind uint8

// The kinds start at 1, so the zero Value (Kind 0) is not a valid
// Scorium value: it is Go's absent value, and a host function returning
// it is a type_error (scorium-spec §6), never a silent Int 0.
const (
	VInt ValueKind = iota + 1
	VFloat
	VBool
	VNil
	VString
	VColor
	VDuration
	VList
)

type Value struct {
	Kind  ValueKind
	Int   int64
	Float float64
	Bool  bool
	Str   string
	// Color channels (set when Kind == VColor).
	R, G, B, A uint8
	// Duration (set when Kind == VDuration). Unit is "ms", "s", or "m".
	DurationAmount float64
	DurationUnit   string
	// List elements (set when Kind == VList).
	List []Value
}

func IntValue(n int64) Value     { return Value{Kind: VInt, Int: n} }
func FloatValue(f float64) Value { return Value{Kind: VFloat, Float: f} }
func BoolValue(b bool) Value     { return Value{Kind: VBool, Bool: b} }
func NilValue() Value            { return Value{Kind: VNil} }
func StringValue(s string) Value { return Value{Kind: VString, Str: s} }
func ColorValue(r, g, b, a uint8) Value {
	return Value{Kind: VColor, R: r, G: g, B: b, A: a}
}
func DurationValue(amount float64, unit string) Value {
	return Value{Kind: VDuration, DurationAmount: amount, DurationUnit: unit}
}
func ListValue(items []Value) Value { return Value{Kind: VList, List: items} }

// IsValid reports whether v is a real Scorium value, recursively: the
// zero Value, or a list holding one, is not.
func (v Value) IsValid() bool {
	switch v.Kind {
	case VInt, VFloat, VBool, VNil, VString, VColor, VDuration:
		return true
	case VList:
		for _, item := range v.List {
			if !item.IsValid() {
				return false
			}
		}
		return true
	}
	return false
}

// TypeName is the human-readable type name used in diagnostic messages
// ("expected an integer, found string"), matching scorium-rust's
// Value::type_name and scorium-js's Value["kind"] usage in messages.
func (v Value) TypeName() string {
	switch v.Kind {
	case VInt:
		return "int"
	case VFloat:
		return "float"
	case VBool:
		return "bool"
	case VNil:
		return "nil"
	case VString:
		return "string"
	case VColor:
		return "color"
	case VDuration:
		return "duration"
	case VList:
		return "list"
	default:
		return "unknown"
	}
}

// IsTruthy is Lua-style truthiness: everything is truthy except nil and
// false.
func (v Value) IsTruthy() bool {
	if v.Kind == VNil {
		return false
	}
	if v.Kind == VBool {
		return v.Bool
	}
	return true
}

// ColorToHex8 renders a color as "#RRGGBBAA", alpha always explicit --
// matches scorium-spec's conformance tagged-value encoding.
func ColorToHex8(v Value) string {
	return fmt.Sprintf("#%02X%02X%02X%02X", v.R, v.G, v.B, v.A)
}

// DurationToString renders a duration in source style ("600ms", "1.5s",
// "2m"), matching scorium-spec's conformance tagged-value encoding.
func DurationToString(v Value) string {
	return formatFloatPlain(v.DurationAmount) + v.DurationUnit
}

// formatFloatPlain renders a float the way Go's strconv would for a
// plain (non-scientific, no fixed-token) number -- used for duration
// amounts, which are never nan/inf per the grammar.
func formatFloatPlain(f float64) string {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	return s
}

// FormatFloatTagged renders a float using scorium-spec's conformance
// tagged-value encoding: the fixed tokens "nan"/"inf"/"-inf" for the
// three non-finite cases, otherwise a decimal string.
func FormatFloatTagged(f float64) string {
	if math.IsNaN(f) {
		return "nan"
	}
	if math.IsInf(f, 1) {
		return "inf"
	}
	if math.IsInf(f, -1) {
		return "-inf"
	}
	return formatFloatPlain(f)
}

// String renders a value the way the CLI's human-readable outline does
// (strings quoted, everything else in its natural form) -- matches
// scorium-js's cli.ts formatValue.
func (v Value) String() string {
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
		return strconv.Quote(v.Str)
	case VColor:
		return ColorToHex8(v)
	case VDuration:
		return DurationToString(v)
	case VList:
		parts := make([]string, len(v.List))
		for i, item := range v.List {
			parts[i] = item.String()
		}
		return "[" + strings.Join(parts, ", ") + "]"
	default:
		return ""
	}
}

// checkedAddInt64, checkedSubInt64, and checkedMulInt64 detect signed
// 64-bit overflow directly on int64 operands (the standard XOR-sign-check
// idiom), since Go int64 arithmetic wraps silently rather than growing
// arbitrarily the way scorium-js's bigint-backed Int does. The caller
// raises scorium::eval::arithmetic_overflow when ok is false.
func checkedAddInt64(a, b int64) (result int64, ok bool) {
	r := a + b
	if ((a ^ r) & (b ^ r)) < 0 {
		return 0, false
	}
	return r, true
}

func checkedSubInt64(a, b int64) (result int64, ok bool) {
	r := a - b
	if ((a ^ b) & (a ^ r)) < 0 {
		return 0, false
	}
	return r, true
}

func checkedMulInt64(a, b int64) (result int64, ok bool) {
	if a == 0 || b == 0 {
		return 0, true
	}
	if a == -1 && b == math.MinInt64 {
		return 0, false
	}
	if b == -1 && a == math.MinInt64 {
		return 0, false
	}
	r := a * b
	if r/b != a {
		return 0, false
	}
	return r, true
}
