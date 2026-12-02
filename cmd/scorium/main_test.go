package main

import (
	"io"
	"os"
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
