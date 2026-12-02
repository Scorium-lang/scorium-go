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
