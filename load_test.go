package scorium

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadFileResolvesIncludesRelativeToFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "child.scor"), []byte("child = 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(dir, "main.scor")
	if err := os.WriteFile(main, []byte("root = 1\ninclude \"child.scor\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadFile(main, EvalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Document.Source.Name != main {
		t.Fatalf("source name = %q", loaded.Document.Source.Name)
	}
	if len(loaded.Entries) != 3 {
		t.Fatalf("entries = %d, want root + include marker + child", len(loaded.Entries))
	}
}

func TestLoadSourceKeepsDiagnosticName(t *testing.T) {
	_, err := LoadSource("bad = 1s + 1s\n", LoadSourceOptions{SourceName: "settings.scor"})
	if err == nil {
		t.Fatal("expected error")
	}
	scoriumErr, ok := err.(*ScoriumError)
	if !ok || scoriumErr.SourceName != "settings.scor" {
		t.Fatalf("error = %#v", err)
	}
}
