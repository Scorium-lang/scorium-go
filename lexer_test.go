package scorium_test

import (
	"testing"

	scorium "github.com/Scorium-lang/scorium-go"
)

func evalLeaf(t *testing.T, src, key string) scorium.Value {
	t.Helper()
	entries, code := evalCode(t, src, scorium.EvalOptions{})
	if code != "" {
		t.Fatalf("%q: unexpected %s", src, code)
	}
	return leafValue(t, entries, key)
}

// Integer literals outside i64 used to clamp silently to the maximum.
func TestIntegerLiteralOutOfRange(t *testing.T) {
	for _, src := range []string{
		"x = 9223372036854775808\n",
		"x = 99999999999999999999\n",
		"x = -9223372036854775808\n",
		"x = [1, 18446744073709551616]\n",
	} {
		if code := parseCode(t, src, scorium.ParseOptions{}); code != "scorium::lex::integer_out_of_range" {
			t.Errorf("%q: got %q, want scorium::lex::integer_out_of_range", src, code)
		}
	}
	if v := evalLeaf(t, "x = 9223372036854775807\n", "x"); v.Int != 9223372036854775807 {
		t.Fatalf("i64 max = %d", v.Int)
	}
	if v := evalLeaf(t, "x = -9223372036854775807 - 1\n", "x"); v.Int != -9223372036854775808 {
		t.Fatalf("i64 min = %d", v.Int)
	}
	// Durations are floats and never clamp or fail.
	if v := evalLeaf(t, "x = 10000000000000000000ms\n", "x"); v.Kind != scorium.VDuration || v.DurationAmount != 1e19 {
		t.Fatalf("huge duration = %+v", v)
	}
}

func scriptRaw(t *testing.T, src string) string {
	t.Helper()
	doc, err := scorium.Parse(src, scorium.ParseOptions{})
	if err != nil {
		t.Fatalf("%q: %v", src, err)
	}
	for _, item := range doc.Items {
		if block, ok := item.(*scorium.ScriptBlock); ok {
			return block.Raw
		}
	}
	t.Fatalf("%q: no script block", src)
	return ""
}

// The script body scanner used to count every brace, so a `}` inside a
// Lua string or comment ended the body early.
func TestScriptBodySkipsLuaStringsAndComments(t *testing.T) {
	bodies := []string{
		` print("}") `,
		` print('}') `,
		` print("\"}") `,
		"\n  local close = \"}\"   -- a lone } in a comment\n  local long = [[ { ]]\n",
		" local s = [==[ ]] } ]=] ]==] ",
		" --[[ } ]] x = 1 ",
		" --[=[ ]] } ]=] x = 1 ",
		" t = { a = { 1 } } ",
		" x = a[b[1]] ",
		" x = 1 - -1 ",
	}
	for _, body := range bodies {
		src := "script {" + body + "}\nafter = 1\n"
		if got := scriptRaw(t, src); got != body {
			t.Errorf("body %q captured as %q", body, got)
		}
		_, code := evalCode(t, src, scorium.EvalOptions{})
		if code != "scorium::eval::script_error" {
			t.Errorf("body %q: eval got %q, want scorium::eval::script_error", body, code)
		}
	}
}

func TestUnterminatedScriptBodyIsUnexpectedEOF(t *testing.T) {
	for _, src := range []string{
		"script { x = 1\n",
		"script { s = [[ }\n",
		"script { --[==[ } ]] }\n",
		"script { s = \"}\n",
	} {
		if code := parseCode(t, src, scorium.ParseOptions{}); code != "scorium::parse::unexpected_eof" {
			t.Errorf("%q: got %q, want scorium::parse::unexpected_eof", src, code)
		}
	}
}

// `.5` used to be rejected as a stray `.`.
func TestLeadingDotFloat(t *testing.T) {
	if v := evalLeaf(t, "x = .5\n", "x"); v.Kind != scorium.VFloat || v.Float != 0.5 {
		t.Fatalf(".5 = %+v", v)
	}
	if v := evalLeaf(t, "x = .5s\n", "x"); v.Kind != scorium.VDuration || v.DurationAmount != 0.5 || v.DurationUnit != "s" {
		t.Fatalf(".5s = %+v", v)
	}
	if v := evalLeaf(t, "x = [.25, -.5]\n", "x"); v.List[0].Float != 0.25 || v.List[1].Float != -0.5 {
		t.Fatalf("list = %+v", v)
	}
	if v := evalLeaf(t, "@c = #808080\nx = c.darken(.5)\n", "x"); v.R != 64 {
		t.Fatalf("darken(.5) = %+v", v)
	}
}
