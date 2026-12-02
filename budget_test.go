package scorium_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	scorium "github.com/Scorium-lang/scorium-go"
)

func evalWithSandbox(t *testing.T, src string, sandbox scorium.SandboxOptions, hosts map[string]scorium.HostFunction) string {
	t.Helper()
	if sandbox.MaxLoopIterations == 0 {
		sandbox.MaxLoopIterations = scorium.DefaultMaxLoopIterations
	}
	if sandbox.MaxFunctionCallDepth == 0 {
		sandbox.MaxFunctionCallDepth = scorium.DefaultMaxFunctionCallDepth
	}
	_, code := evalCode(t, src, scorium.EvalOptions{Sandbox: &sandbox, HostFunctions: hosts})
	return code
}

const fib = "fn fib(n) {\n    if n < 2 then\n        return n\n    end\n    return fib(n - 1) + fib(n - 2)\n}\n"

// A doubly recursive fn stays inside the loop budget and the call depth
// but does exponential work; nothing stopped it before the step budget.
func TestStepBudget(t *testing.T) {
	cases := []struct {
		src   string
		steps int
		want  string
	}{
		{"for i = 1, 3 do\n    x = i\nend\n", 3, ""},
		{"for i = 1, 4 do\n    x = i\nend\n", 3, "scorium::eval::step_budget_exceeded"},
		{"fn f() {\n}\nfor i = 1, 2 do\n    f()\nend\n", 4, ""},
		{"fn f() {\n}\nfor i = 1, 2 do\n    f()\nend\n", 3, "scorium::eval::step_budget_exceeded"},
		{"x = h()\ny = h()\n", 1, "scorium::eval::step_budget_exceeded"},
		{"h()\nh()\n", 2, ""},
		{"@c = #808080\nx = c.darken(0.5).lighten(0.5)\n", 1, ""},
		{fib + "x = fib(10)\n", 1000, ""},
		{fib + "x = fib(30)\n", 1000, "scorium::eval::step_budget_exceeded"},
	}
	hosts := map[string]scorium.HostFunction{"h": func([]scorium.Value) (scorium.Value, error) { return scorium.NilValue(), nil }}
	for _, tc := range cases {
		if got := evalWithSandbox(t, tc.src, scorium.SandboxOptions{MaxEvalSteps: tc.steps}, hosts); got != tc.want {
			t.Errorf("%q with %d steps: got %q, want %q", tc.src, tc.steps, got, tc.want)
		}
	}
}

// Interpolation doubling a string each line grew it exponentially with
// no limit.
func TestStringSizeLimit(t *testing.T) {
	doubling := "@a = abcdefghij\n@b = $a$a\nx = $b\n"
	if got := evalWithSandbox(t, doubling, scorium.SandboxOptions{MaxStringBytes: 20}, nil); got != "" {
		t.Errorf("20 bytes at a limit of 20: got %q", got)
	}
	if got := evalWithSandbox(t, doubling, scorium.SandboxOptions{MaxStringBytes: 19}, nil); got != "scorium::eval::string_size_exceeded" {
		t.Errorf("20 bytes at a limit of 19: got %q", got)
	}
	if got := evalWithSandbox(t, "x = \"éé\"\n", scorium.SandboxOptions{MaxStringBytes: 3}, nil); got != "scorium::eval::string_size_exceeded" {
		t.Errorf("UTF-8 bytes: got %q", got)
	}
	if got := evalWithSandbox(t, "x = abcd\n", scorium.SandboxOptions{MaxStringBytes: 3}, nil); got != "scorium::eval::string_size_exceeded" {
		t.Errorf("identifier fallback: got %q", got)
	}
	var src strings.Builder
	src.WriteString("@s0 = x\n")
	for i := 1; i <= 64; i++ {
		src.WriteString("@s" + itoa(i) + " = $s" + itoa(i-1) + "$s" + itoa(i-1) + "\n")
	}
	if got := evalWithSandbox(t, src.String(), scorium.SandboxOptions{}, nil); got != "scorium::eval::string_size_exceeded" {
		t.Errorf("2^64-byte string: got %q", got)
	}
	// A list shared at every level would render exponentially.
	src.Reset()
	src.WriteString("@l0 = [1, 2]\n")
	for i := 1; i <= 60; i++ {
		src.WriteString("@l" + itoa(i) + " = [l" + itoa(i-1) + ", l" + itoa(i-1) + "]\n")
	}
	src.WriteString("x = v$l60\n")
	if got := evalWithSandbox(t, src.String(), scorium.SandboxOptions{}, nil); got != "scorium::eval::string_size_exceeded" {
		t.Errorf("rendering a 2^60-item nested list: got %q", got)
	}
	big := func([]scorium.Value) (scorium.Value, error) { return scorium.StringValue("abcd"), nil }
	if got := evalWithSandbox(t, "x = big()\n", scorium.SandboxOptions{MaxStringBytes: 3}, map[string]scorium.HostFunction{"big": big}); got != "scorium::eval::string_size_exceeded" {
		t.Errorf("host result: got %q", got)
	}
}

func TestListSizeLimit(t *testing.T) {
	if got := evalWithSandbox(t, "x = [1, 2, 3]\n", scorium.SandboxOptions{MaxListItems: 3}, nil); got != "" {
		t.Errorf("3 items at a limit of 3: got %q", got)
	}
	if got := evalWithSandbox(t, "x = [1, 2, 3, 4]\n", scorium.SandboxOptions{MaxListItems: 3}, nil); got != "scorium::eval::list_size_exceeded" {
		t.Errorf("4 items at a limit of 3: got %q", got)
	}
	if got := evalWithSandbox(t, "x = [[1, 2, 3], [4, 5, 6]]\n", scorium.SandboxOptions{MaxListItems: 3}, nil); got != "" {
		t.Errorf("nested lists count separately: got %q", got)
	}
	long := func([]scorium.Value) (scorium.Value, error) {
		one := scorium.IntValue(1)
		return scorium.ListValue([]scorium.Value{scorium.ListValue([]scorium.Value{one, one, one, one})}), nil
	}
	if got := evalWithSandbox(t, "x = long()\n", scorium.SandboxOptions{MaxListItems: 3}, map[string]scorium.HostFunction{"long": long}); got != "scorium::eval::list_size_exceeded" {
		t.Errorf("nested host list: got %q", got)
	}
}

// A SandboxOptions literal written before the new limits existed leaves
// them at zero, which means their defaults.
func TestZeroNewLimitsMeanDefaults(t *testing.T) {
	_, err := scorium.Evaluate(mustParse(t, "x = [1, 2]\ny = abc\nfor i = 1, 3 do\nend\n"), scorium.EvalOptions{
		Sandbox: &scorium.SandboxOptions{MaxLoopIterations: 10, MaxFunctionCallDepth: 8},
	})
	var se *scorium.ScoriumError
	if errors.As(err, &se) || err != nil {
		t.Fatalf("unexpected %v", err)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }
