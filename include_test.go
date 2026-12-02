package scorium_test

import (
	"errors"
	"path/filepath"
	"testing"

	scorium "github.com/Scorium-lang/scorium-go"
)

func evalCode(t *testing.T, src string, options scorium.EvalOptions) ([]scorium.Entry, string) {
	t.Helper()
	doc := mustParse(t, src)
	entries, err := scorium.Evaluate(doc, options)
	if err == nil {
		return entries, ""
	}
	var se *scorium.ScoriumError
	if !errors.As(err, &se) {
		t.Fatalf("non-ScoriumError: %v", err)
	}
	return nil, se.Code
}

func leafValue(t *testing.T, entries []scorium.Entry, key string) scorium.Value {
	t.Helper()
	for _, e := range entries {
		if leaf, ok := e.(*scorium.LeafEntry); ok && leaf.Key == key {
			return leaf.Value
		}
	}
	t.Fatalf("no leaf %q in %d entries", key, len(entries))
	return scorium.Value{}
}

// `scorium eval plain.scor` and LoadFile("x.scor") pass a relative base
// dir ("." or ""); it must resolve against the working directory instead
// of denying every include.
func TestIncludeWithRelativeBaseDir(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "child.scor"), "child = 2\n")
	writeFile(t, filepath.Join(dir, "main.scor"), "include \"child.scor\"\n")
	t.Chdir(dir)

	for _, base := range []string{".", ""} {
		entries, code := evalCode(t, "include \"child.scor\"\n", scorium.EvalOptions{BaseDir: base})
		if code != "" {
			t.Fatalf("base %q: unexpected error %s", base, code)
		}
		if leafValue(t, entries, "child").Int != 2 {
			t.Fatalf("base %q: child != 2", base)
		}
	}

	loaded, err := scorium.LoadFile("main.scor", scorium.EvalOptions{})
	if err != nil {
		t.Fatalf("LoadFile with a relative path: %v", err)
	}
	if leafValue(t, loaded.Entries, "child").Int != 2 {
		t.Fatal("LoadFile: child != 2")
	}
}
