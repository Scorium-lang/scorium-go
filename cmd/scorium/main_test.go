package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	scorium "github.com/Scorium-lang/scorium-go"
)

func TestUTF16Position(t *testing.T) {
	got := utf16Position("name = \"😀\" ?\n", len("name = \"😀\" "))
	if got.Line != 0 || got.Character != 12 {
		t.Fatalf("position = %#v", got)
	}
}

func TestInvalidOptionIsUsageError(t *testing.T) {
	if got := run([]string{"check", "config.scor", "--wat"}); got != 2 {
		t.Fatalf("exit = %d, want 2", got)
	}
}

// --version must report this module's own release version
// (scorium.PackageVersion), not the Scorium language version it
// implements -- matches scorium-rs (Cargo.toml's version, via clap) and
// scorium-js (package.json's version).
func TestVersionReportsPackageVersionNotLanguageVersion(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	stdout := os.Stdout
	os.Stdout = w
	exit := run([]string{"--version"})
	w.Close()
	os.Stdout = stdout

	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if exit != 0 {
		t.Fatalf("exit = %d, want 0", exit)
	}
	got := strings.TrimSpace(string(out))
	if got != scorium.PackageVersion {
		t.Fatalf("--version printed %q, want %q", got, scorium.PackageVersion)
	}
	if got == scorium.SCORIUM_LANGUAGE_VERSION {
		t.Fatalf("--version printed the language version %q, not the package version", got)
	}
}

func TestNonASCIIUnexpectedCharRangeIsNotZeroWidth(t *testing.T) {
	text := "x = 1\ny = 😀\n"
	_, err := scorium.Parse(text, scorium.ParseOptions{SourceName: "c.scor"})
	d := errorDiagnostic(err, text, "c.scor")
	if d.Range.Start != (checkPosition{Line: 1, Character: 4}) || d.Range.End != (checkPosition{Line: 1, Character: 6}) {
		t.Fatalf("range = %+v, want 1:4..1:6", d.Range)
	}
}

func captureStdout(t *testing.T, f func() int) (string, int) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	stdout := os.Stdout
	os.Stdout = w
	done := make(chan []byte)
	go func() {
		data, _ := io.ReadAll(r)
		done <- data
	}()
	exit := f()
	w.Close()
	os.Stdout = stdout
	return string(<-done), exit
}

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// decodeOne requires out to hold exactly one JSON value.
func decodeOne(t *testing.T, out string) map[string]any {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(out))
	var value map[string]any
	if err := decoder.Decode(&value); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if decoder.More() {
		t.Fatalf("stdout holds more than one JSON value:\n%s", out)
	}
	return value
}

// eval --json and parse --json used to print human diagnostics (on
// stderr) and nothing on stdout when they failed.
func TestJSONModesPrintOneEnvelopeOnFailure(t *testing.T) {
	cases := []struct {
		command, source, code string
	}{
		{"eval", "x = 1 / 0\n", "scorium::eval::division_by_zero"},
		{"eval", "x = (1\n", "scorium::parse::unexpected_token"},
		{"parse", "x = (1\n", "scorium::parse::unexpected_token"},
		{"check", "x = 1 / 0\n", "scorium::eval::division_by_zero"},
	}
	for _, tc := range cases {
		path := writeTemp(t, "main.scor", tc.source)
		out, exit := captureStdout(t, func() int { return run([]string{tc.command, path, "--json"}) })
		if exit != 1 {
			t.Errorf("%s %q: exit %d, want 1", tc.command, tc.source, exit)
		}
		value := decodeOne(t, out)
		diagnostics, _ := value["diagnostics"].([]any)
		if value["ok"] != false || len(diagnostics) != 1 || diagnostics[0].(map[string]any)["code"] != tc.code {
			t.Errorf("%s %q: envelope = %v", tc.command, tc.source, value)
		}
	}
	for _, command := range []string{"eval", "parse"} {
		out, exit := captureStdout(t, func() int {
			return run([]string{command, filepath.Join(t.TempDir(), "missing.scor"), "--json"})
		})
		value := decodeOne(t, out)
		diagnostics, _ := value["diagnostics"].([]any)
		if exit != 1 || len(diagnostics) != 1 || diagnostics[0].(map[string]any)["code"] != "scorium::cli::io" {
			t.Errorf("%s missing file: exit %d, envelope %v", command, exit, value)
		}
	}
}

// encoding/json escapes <, > and & as < etc. by default.
func TestJSONOutputDoesNotEscapeHTML(t *testing.T) {
	path := writeTemp(t, "main.scor", "x = \"<a&b>\"\n")
	for _, command := range []string{"eval", "parse"} {
		out, exit := captureStdout(t, func() int { return run([]string{command, path, "--json"}) })
		if exit != 0 || !strings.Contains(out, "<a&b>") {
			t.Errorf("%s --json: exit %d, output:\n%s", command, exit, out)
		}
	}
}
