package scorium_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// includeTree builds root/{sub/,ok.scor,sub/inner.scor} plus an outside
// directory with secret.scor, and symlinks that escape the root.
func includeTree(t *testing.T) (root, outside string) {
	t.Helper()
	top := t.TempDir()
	root = filepath.Join(top, "root")
	outside = filepath.Join(top, "outside")
	for _, dir := range []string{root, filepath.Join(root, "sub"), outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(root, "ok.scor"), "ok = 1\n")
	writeFile(t, filepath.Join(root, "sub", "inner.scor"), "inner = 2\n")
	writeFile(t, filepath.Join(outside, "secret.scor"), "secret = 3\n")
	symlink(t, filepath.Join(outside, "secret.scor"), filepath.Join(root, "escape.scor"))
	symlink(t, outside, filepath.Join(root, "outdir"))
	far := t.TempDir()
	writeFile(t, filepath.Join(far, "far.scor"), "far = 4\n")
	symlink(t, filepath.Join(far, "far.scor"), filepath.Join(top, "up-escape.scor"))
	symlink(t, filepath.Join(root, "nowhere.scor"), filepath.Join(root, "dangling.scor"))
	return root, outside
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func TestIncludeContainment(t *testing.T) {
	root, outside := includeTree(t)
	sub := filepath.Join(root, "sub")
	deny := &scorium.IncludePolicy{Enabled: true, AllowParentTraversal: false}
	allow := &scorium.IncludePolicy{Enabled: true, AllowParentTraversal: true}
	abs := filepath.Join(outside, "secret.scor")
	cases := []struct {
		name   string
		base   string
		policy *scorium.IncludePolicy
		path   string
		want   string
	}{
		{"plain", root, deny, "ok.scor", ""},
		{"nested dir", root, deny, "sub/inner.scor", ""},
		{"parent denied by default", sub, deny, "../ok.scor", "scorium::eval::include_path_denied"},
		{"parent out of the root denied with opt-in", sub, allow, "../ok.scor", "scorium::eval::include_path_denied"},
		{"parent inside the root allowed by opt-in", root, allow, "sub/../ok.scor", ""},
		{"absolute denied by default", root, deny, abs, "scorium::eval::include_path_denied"},
		{"absolute denied with opt-in", root, allow, abs, "scorium::eval::include_path_denied"},
		{"symlink escape denied by default", root, deny, "escape.scor", "scorium::eval::include_path_denied"},
		{"symlink escape denied with opt-in", root, allow, "escape.scor", "scorium::eval::include_path_denied"},
		{"symlinked dir escape denied with opt-in", root, allow, "outdir/secret.scor", "scorium::eval::include_path_denied"},
		{"parent then symlink escape denied", sub, allow, "../escape.scor", "scorium::eval::include_path_denied"},
		{"parent-level symlink escape denied", root, allow, "../up-escape.scor", "scorium::eval::include_path_denied"},
		{"parent opt-in does not widen the root", root, allow, "../outside/secret.scor", "scorium::eval::include_path_denied"},
		{"missing file is include_io", root, deny, "missing.scor", "scorium::eval::include_io"},
		{"missing behind escaping dir denied", root, deny, "outdir/missing.scor", "scorium::eval::include_path_denied"},
		{"dangling symlink is include_io", root, deny, "dangling.scor", "scorium::eval::include_io"},
		{"missing base dir denied", filepath.Join(root, "no-such-dir"), deny, "ok.scor", "scorium::eval::include_path_denied"},
	}
	for _, tc := range cases {
		_, code := evalCode(t, "include \""+filepath.ToSlash(tc.path)+"\"\n", scorium.EvalOptions{BaseDir: tc.base, IncludePolicy: tc.policy})
		if code != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, code, tc.want)
		}
	}
}

// A root of "/" must contain everything below it.
func TestIncludeWithFilesystemRootBaseDir(t *testing.T) {
	root, _ := includeTree(t)
	canonical, err := filepath.EvalSymlinks(filepath.Join(root, "ok.scor"))
	if err != nil {
		t.Fatal(err)
	}
	// The filesystem root is "/" on Unix and the volume root (e.g. `C:\`) on Windows.
	volume := filepath.VolumeName(canonical)
	fsRoot := volume + string(filepath.Separator)
	rel := strings.TrimPrefix(filepath.ToSlash(strings.TrimPrefix(canonical, volume)), "/")
	entries, code := evalCode(t, "include \""+rel+"\"\n", scorium.EvalOptions{BaseDir: fsRoot})
	if code != "" {
		t.Fatalf("unexpected %s", code)
	}
	if leafValue(t, entries, "ok").Int != 1 {
		t.Fatal("ok != 1")
	}
}

// The allowed root is the top-level BaseDir for the whole evaluation:
// an included file resolves paths from its own directory, but with the
// traversal opt-in its `..` may only move around inside that root.
func TestIncludeRootIsFixedForNestedIncludes(t *testing.T) {
	root, _ := includeTree(t)
	writeFile(t, filepath.Join(root, "sub", "up.scor"), "include \"../ok.scor\"\n")
	writeFile(t, filepath.Join(root, "sub", "out.scor"), "include \"../../outside/secret.scor\"\n")
	writeFile(t, filepath.Join(root, "sub", "link.scor"), "include \"../escape.scor\"\n")
	allow := &scorium.IncludePolicy{Enabled: true, AllowParentTraversal: true}

	entries, code := evalCode(t, "include \"sub/up.scor\"\n", scorium.EvalOptions{BaseDir: root, IncludePolicy: allow})
	if code != "" || leafValue(t, entries, "ok").Int != 1 {
		t.Fatalf("sub/up.scor -> ../ok.scor: code %q", code)
	}
	if _, code := evalCode(t, "include \"sub/up.scor\"\n", scorium.EvalOptions{BaseDir: root}); code != "scorium::eval::include_path_denied" {
		t.Fatalf("nested .. without the opt-in: got %q", code)
	}
	for _, path := range []string{"sub/out.scor", "sub/link.scor"} {
		if _, code := evalCode(t, "include \""+path+"\"\n", scorium.EvalOptions{BaseDir: root, IncludePolicy: allow}); code != "scorium::eval::include_path_denied" {
			t.Errorf("%s: got %q, want include_path_denied", path, code)
		}
	}
	// Missing directories inside the root are an io error, not a denial.
	if _, code := evalCode(t, "include \"nope/missing.scor\"\n", scorium.EvalOptions{BaseDir: root}); code != "scorium::eval::include_io" {
		t.Errorf("nope/missing.scor: got %q", code)
	}
	// Containment compares whole components: root2 is not inside root.
	sibling := root + "2"
	if err := os.MkdirAll(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(sibling, "s.scor"), "s = 1\n")
	if _, code := evalCode(t, "include \"../root2/s.scor\"\n", scorium.EvalOptions{BaseDir: root, IncludePolicy: allow}); code != "scorium::eval::include_path_denied" {
		t.Errorf("../root2: got %q", code)
	}
}
