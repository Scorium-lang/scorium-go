// Command scorium is the command-line front end for the Scorium
// configuration language, Go side. Mirrors scorium-cli's and scorium-js's
// cli.ts's subcommands, framing, and --json/diff behavior exactly.
//
//	scorium check <file>          parse + evaluate; report diagnostics
//	scorium parse <file>          print the parsed syntax tree
//	scorium fmt <file>            format a file in place
//	scorium fmt --check <file>    exit non-zero if a file isn't formatted,
//	                               printing a line diff of what would change
//	scorium eval <file>           print the evaluated configuration tree
//	scorium eval <file> --json    print it as tagged-value JSON instead,
//	                               using the same encoding as scorium-spec's
//	                               conformance fixtures (conformance/README.md)
//
// check and eval run against a *generic* runtime: no host functions or
// schema are attached, because those are application-specific and a
// real embedding application supplies its own.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"

	scorium "github.com/Scorium-lang/scorium-go"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(argv []string) int {
	if len(argv) == 0 {
		fmt.Println(usage())
		return 2
	}
	command := argv[0]
	rest := argv[1:]

	if command == "--help" || command == "-h" {
		fmt.Println(usage())
		return 0
	}
	if command == "--version" {
		fmt.Println(scorium.PackageVersion)
		return 0
	}

	check := false
	jsonOut := false
	var positionals []string
	for _, arg := range rest {
		switch arg {
		case "--check":
			check = true
		case "--json":
			jsonOut = true
		default:
			positionals = append(positionals, arg)
		}
	}
	if len(positionals) != 1 || (check && command != "fmt") || (jsonOut && command != "check" && command != "parse" && command != "eval") {
		fmt.Fprintf(os.Stderr, "error: invalid usage for %s; expected exactly one <file> and only supported options\n", command)
		return 2
	}
	path := positionals[0]

	switch command {
	case "check":
		return runCheck(path, jsonOut)
	case "parse":
		return runParse(path, jsonOut)
	case "fmt":
		return runFmt(path, check)
	case "eval":
		return runEval(path, jsonOut)
	default:
		fmt.Fprintf(os.Stderr, "error: unknown command `%s`\n\n", command)
		fmt.Fprintln(os.Stderr, usage())
		return 2
	}
}

func usage() string {
	return strings.Join([]string{
		"scorium: check, format, parse, and evaluate .scor configuration files",
		"",
		"Usage:",
		"  scorium check <file>          parse + evaluate; report diagnostics",
		"  scorium check <file> --json   report a stable machine-readable result",
		"  scorium parse <file>          print the parsed syntax tree",
		"  scorium parse <file> --json   print the portable syntax tree contract",
		"  scorium fmt <file>            format a file in place",
		"  scorium fmt --check <file>    exit non-zero if a file isn't formatted",
		"  scorium eval <file>           print the evaluated configuration tree",
		"  scorium eval <file> --json    print it as tagged-value JSON instead",
	}, "\n")
}

func readSource(path string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: cannot read %s: %v\n", path, err)
		return "", false
	}
	return string(data), true
}

func reportError(err error, path string) {
	if se, ok := err.(*scorium.ScoriumError); ok {
		fmt.Fprintln(os.Stderr, se.Format())
		return
	}
	fmt.Fprintf(os.Stderr, "error: %s: %v\n", path, err)
}

type checkPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type checkRange struct {
	Start checkPosition `json:"start"`
	End   checkPosition `json:"end"`
}

type checkDiagnostic struct {
	Code     string     `json:"code"`
	Stage    string     `json:"stage"`
	Severity string     `json:"severity"`
	Message  string     `json:"message"`
	Source   string     `json:"source"`
	Range    checkRange `json:"range"`
	Related  []any      `json:"related"`
}

// printJSON writes v as the one JSON value of a --json command. HTML
// escaping is off so `<`, `>` and `&` in messages and strings stay
// literal instead of becoming \u003c and friends.
func printJSON(v any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(v)
}

func printCheckJSON(path string, ok bool, entries *int, diagnostics []checkDiagnostic) {
	result := map[string]any{
		"ok":               ok,
		"language_version": scorium.SCORIUM_LANGUAGE_VERSION,
		"source":           path,
		"diagnostics":      diagnostics,
	}
	if entries != nil {
		result["entries"] = *entries
	}
	_ = printJSON(result)
}

// printFailureJSON is the diagnostic envelope parse --json and eval --json
// print when they fail, so JSON mode always writes exactly one JSON value
// (tooling contract v1). It is check --json's result shape with ok false.
func printFailureJSON(path string, diagnostic checkDiagnostic) {
	printCheckJSON(path, false, nil, []checkDiagnostic{diagnostic})
}

func ioDiagnostic(path string, err error) checkDiagnostic {
	return checkDiagnostic{
		Code: "scorium::cli::io", Stage: "cli", Severity: "error", Message: err.Error(), Source: path,
		Range: checkRange{Start: checkPosition{}, End: checkPosition{}}, Related: []any{},
	}
}

func diagnosticStage(code string) string {
	parts := strings.Split(code, "::")
	if len(parts) >= 3 {
		return parts[1]
	}
	return "cli"
}

func utf16Position(text string, byteOffset int) checkPosition {
	byteOffset = clampInt(byteOffset, 0, len(text))
	for byteOffset > 0 && !utf8Boundary(text, byteOffset) {
		byteOffset--
	}
	prefix := strings.ReplaceAll(text[:byteOffset], "\r\n", "\n")
	line := strings.Count(prefix, "\n")
	lineStart := strings.LastIndex(prefix, "\n") + 1
	character := len(utf16.Encode([]rune(prefix[lineStart:])))
	return checkPosition{Line: line, Character: character}
}

func utf8Boundary(text string, offset int) bool {
	return offset == len(text) || offset == 0 || text[offset]&0xc0 != 0x80
}

func clampInt(value, min, max int) int {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

func errorDiagnostic(err error, text, path string) checkDiagnostic {
	if se, ok := err.(*scorium.ScoriumError); ok {
		diagnosticText := text
		diagnosticSource := path
		if se.SourceText != "" {
			diagnosticText = se.SourceText
		}
		if se.SourceName != "" {
			diagnosticSource = se.SourceName
		}
		start, end := 0, 0
		if se.HasSpan {
			start, end = se.Span.Start, se.Span.End
		}
		return checkDiagnostic{
			Code: se.Code, Stage: diagnosticStage(se.Code), Severity: "error", Message: se.Message, Source: diagnosticSource,
			Range: checkRange{Start: utf16Position(diagnosticText, start), End: utf16Position(diagnosticText, end)}, Related: []any{},
		}
	}
	return checkDiagnostic{
		Code: "scorium::cli::runtime", Stage: "cli", Severity: "error", Message: err.Error(), Source: path,
		Range: checkRange{Start: checkPosition{}, End: checkPosition{}}, Related: []any{},
	}
}

func runCheck(path string, jsonOut bool) int {
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		if jsonOut {
			printCheckJSON(path, false, nil, []checkDiagnostic{ioDiagnostic(path, readErr)})
		} else {
			fmt.Fprintf(os.Stderr, "error: cannot read %s: %v\n", path, readErr)
		}
		return 1
	}
	text := string(data)
	doc, err := scorium.Parse(text, scorium.ParseOptions{SourceName: path})
	if err != nil {
		if jsonOut {
			printCheckJSON(path, false, nil, []checkDiagnostic{errorDiagnostic(err, text, path)})
		} else {
			reportError(err, path)
		}
		return 1
	}
	entries, err := scorium.Evaluate(doc, scorium.EvalOptions{BaseDir: filepath.Dir(path)})
	if err != nil {
		if jsonOut {
			printCheckJSON(path, false, nil, []checkDiagnostic{errorDiagnostic(err, text, path)})
		} else {
			reportError(err, path)
		}
		return 1
	}
	if jsonOut {
		count := len(entries)
		printCheckJSON(path, true, &count, []checkDiagnostic{})
		return 0
	}
	fmt.Printf("%s: ok (%d entries, generic runtime -- no schema or host functions attached)\n", path, len(entries))
	return 0
}

func runParse(path string, jsonOut bool) int {
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		if jsonOut {
			printFailureJSON(path, ioDiagnostic(path, readErr))
		} else {
			fmt.Fprintf(os.Stderr, "error: cannot read %s: %v\n", path, readErr)
		}
		return 1
	}
	text := string(data)
	doc, err := scorium.Parse(text, scorium.ParseOptions{SourceName: path})
	if err != nil {
		if jsonOut {
			printFailureJSON(path, errorDiagnostic(err, text, path))
		} else {
			reportError(err, path)
		}
		return 1
	}
	if jsonOut {
		if err := printJSON(scorium.PortableAST(doc)); err != nil {
			fmt.Fprintf(os.Stderr, "error: cannot encode parse tree: %v\n", err)
			return 1
		}
		return 0
	}
	encoded, jsonErr := json.MarshalIndent(doc, "", "  ")
	if jsonErr != nil {
		fmt.Fprintf(os.Stderr, "error: cannot encode parse tree: %v\n", jsonErr)
		return 1
	}
	fmt.Println(string(encoded))
	return 0
}

func runFmt(path string, check bool) int {
	text, ok := readSource(path)
	if !ok {
		return 1
	}
	doc, err := scorium.Parse(text, scorium.ParseOptions{SourceName: path})
	if err != nil {
		reportError(err, path)
		return 1
	}
	formatted := scorium.Format(doc, scorium.FormatOptions{IndentWidth: 4})
	if check {
		if formatted == text {
			return 0
		}
		fmt.Fprintf(os.Stderr, "%s: not formatted (run `scorium fmt %s` to fix)\n", path, path)
		printFormatDiff(text, formatted)
		return 1
	}
	if err := os.WriteFile(path, []byte(formatted), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "error: cannot write %s: %v\n", path, err)
		return 1
	}
	fmt.Printf("%s: formatted\n", path)
	return 0
}

func runEval(path string, jsonOut bool) int {
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		if jsonOut {
			printFailureJSON(path, ioDiagnostic(path, readErr))
		} else {
			fmt.Fprintf(os.Stderr, "error: cannot read %s: %v\n", path, readErr)
		}
		return 1
	}
	text := string(data)
	fail := func(err error) int {
		if jsonOut {
			printFailureJSON(path, errorDiagnostic(err, text, path))
		} else {
			reportError(err, path)
		}
		return 1
	}
	doc, err := scorium.Parse(text, scorium.ParseOptions{SourceName: path})
	if err != nil {
		return fail(err)
	}
	entries, err := scorium.Evaluate(doc, scorium.EvalOptions{BaseDir: filepath.Dir(path)})
	if err != nil {
		return fail(err)
	}
	if jsonOut {
		encoded := map[string]any{"type": "entries", "value": entriesToJSON(entries)}
		if err := printJSON(encoded); err != nil {
			fmt.Fprintf(os.Stderr, "error: cannot encode entries: %v\n", err)
			return 1
		}
		return 0
	}
	printEntries(entries, 0)
	fmt.Fprintf(os.Stderr, "(evaluated against the generic runtime: %d entries; host functions and schema validation require an embedding application)\n", len(entries))
	return 0
}

// printEntries mirrors scorium-cli's print_entries and scorium-js's
// cli.ts printEntries: an indented, human-readable outline, not the raw
// AST/entry Debug shape.
func printEntries(entries []scorium.Entry, depth int) {
	indent := strings.Repeat("  ", depth)
	for _, e := range entries {
		switch v := e.(type) {
		case *scorium.LeafEntry:
			fmt.Printf("%s%s = %s\n", indent, v.Key, formatValue(v.Value))
		case *scorium.NodeEntry:
			if v.Header != nil {
				fmt.Printf("%s%s %s {\n", indent, v.Name, *v.Header)
			} else {
				fmt.Printf("%s%s {\n", indent, v.Name)
			}
			printEntries(v.Children, depth+1)
			fmt.Printf("%s}\n", indent)
		case *scorium.HostCallEntry:
			args := make([]string, len(v.Args))
			for i, a := range v.Args {
				args[i] = formatValue(a)
			}
			fmt.Printf("%s%s(%s)\n", indent, v.Name, strings.Join(args, ", "))
		case *scorium.IncludeEntry:
			fmt.Printf("%sinclude %q\n", indent, v.Path)
		}
	}
}

func formatValue(v scorium.Value) string {
	return v.String()
}

// entriesToJSON and valueToJSON encode using the same tagged-value JSON
// scheme scorium-spec's conformance fixtures use (conformance/README.md),
// matching scorium-cli's and scorium-js's cli.ts's eval --json byte-for-byte
// in shape (modulo key order).
func entriesToJSON(entries []scorium.Entry) []any {
	out := make([]any, len(entries))
	for i, e := range entries {
		out[i] = entryToJSON(e)
	}
	return out
}

func entryToJSON(e scorium.Entry) map[string]any {
	switch v := e.(type) {
	case *scorium.LeafEntry:
		return map[string]any{"kind": "leaf", "key": v.Key, "value": valueToJSON(v.Value)}
	case *scorium.NodeEntry:
		var header any
		if v.Header != nil {
			header = *v.Header
		}
		return map[string]any{"kind": "node", "name": v.Name, "header": header, "children": entriesToJSON(v.Children)}
	case *scorium.IncludeEntry:
		return map[string]any{"kind": "include", "path": v.Path}
	case *scorium.HostCallEntry:
		args := make([]any, len(v.Args))
		for i, a := range v.Args {
			args[i] = valueToJSON(a)
		}
		return map[string]any{"kind": "hostCall", "name": v.Name, "args": args, "result": valueToJSON(v.Result)}
	}
	return nil
}

func valueToJSON(v scorium.Value) map[string]any {
	switch v.Kind {
	case scorium.VInt:
		return map[string]any{"type": "int", "value": strconv.FormatInt(v.Int, 10)}
	case scorium.VFloat:
		return map[string]any{"type": "float", "value": scorium.FormatFloatTagged(v.Float)}
	case scorium.VBool:
		return map[string]any{"type": "bool", "value": v.Bool}
	case scorium.VNil:
		return map[string]any{"type": "nil"}
	case scorium.VString:
		return map[string]any{"type": "string", "value": v.Str}
	case scorium.VColor:
		return map[string]any{"type": "color", "value": scorium.ColorToHex8(v)}
	case scorium.VDuration:
		return map[string]any{"type": "duration", "value": scorium.DurationToString(v)}
	case scorium.VList:
		items := make([]any, len(v.List))
		for i, item := range v.List {
			items[i] = valueToJSON(item)
		}
		return map[string]any{"type": "list", "value": items}
	}
	return nil
}

// printFormatDiff is a minimal LCS-based line diff, formatted like a
// compact unified diff. Good enough for a config file's typical
// formatter changes (spacing, comment normalization) without pulling in
// a diff dependency for one CLI flag. Mirrors scorium-cli's
// print_format_diff and scorium-js's cli.ts's printFormatDiff.
func printFormatDiff(original, formatted string) {
	a := strings.Split(original, "\n")
	b := strings.Split(formatted, "\n")
	n, m := len(a), len(b)
	if n*m > 4_000_000 {
		fmt.Fprintln(os.Stderr, "(diff omitted: file too large)")
		return
	}
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			i++
			j++
		} else if lcs[i+1][j] >= lcs[i][j+1] {
			fmt.Printf("- %s\n", a[i])
			i++
		} else {
			fmt.Printf("+ %s\n", b[j])
			j++
		}
	}
	for ; i < n; i++ {
		fmt.Printf("- %s\n", a[i])
	}
	for ; j < m; j++ {
		fmt.Printf("+ %s\n", b[j])
	}
}
