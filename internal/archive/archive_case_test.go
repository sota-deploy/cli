package archive

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// The local owner name never lands in the archive.
func TestCreateStoresNoOwnerNames(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "x")
	f, _, err := Create(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { f.Close(); os.Remove(f.Name()) }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Uname != "" || h.Gname != "" {
			t.Errorf("%s: uname %q gname %q, want empty", h.Name, h.Uname, h.Gname)
		}
	}
}

// Windows file names ignore case: ".ENV" is the same file as ".env" there,
// so the defaults (and ignore-file patterns) must match in any case.
func TestShouldIgnoreFoldsCaseOnWindows(t *testing.T) {
	old := foldCase
	t.Cleanup(func() { foldCase = old })
	patterns := append(append([]string{}, defaultIgnores...), "/Dist", "Coverage/")
	cases := []struct {
		rel   string
		isDir bool
	}{
		{".ENV", false},
		{".Env.Local", false},
		{".env.PRODUCTION", false},
		{filepath.Join("api", ".Env"), false},
		{"Node_Modules", true},
		{".GIT", true},
		{filepath.Join("logs", "App.LOG"), false},
		{"dist", true},
		{"COVERAGE", true},
	}
	foldCase = true
	for _, c := range cases {
		if !shouldIgnore(c.rel, c.isDir, patterns) {
			t.Errorf("foldCase: shouldIgnore(%q) = false, want true", c.rel)
		}
	}
	if shouldIgnore(filepath.Join("src", "Index.js"), false, patterns) {
		t.Error("foldCase: src/Index.js ignored")
	}
	// Linux and macOS (case-sensitive by default) keep exact matching.
	foldCase = false
	if shouldIgnore(".ENV", false, patterns) || shouldIgnore("Node_Modules", true, patterns) {
		t.Error("without foldCase the match must stay case-sensitive")
	}
	if !shouldIgnore(".env.local", false, patterns) {
		t.Error("without foldCase .env.local must still be ignored")
	}
}

func TestCreateLeavesOutUpperCaseEnvOnWindows(t *testing.T) {
	old := foldCase
	t.Cleanup(func() { foldCase = old })
	foldCase = true
	dir := t.TempDir()
	writeFile(t, dir, "index.js", "x")
	writeFile(t, dir, ".ENV.LOCAL", "SECRET=1")
	got := readArchive(t, dir)
	if _, ok := got[".ENV.LOCAL"]; ok {
		t.Errorf("uploaded .ENV.LOCAL: %v", names(got))
	}
	if _, ok := got["index.js"]; !ok {
		t.Errorf("missing index.js: %v", names(got))
	}
}

// On Windows itself (no fake): foldCase is on by default.
func TestFoldCaseDefaultPerOS(t *testing.T) {
	if want := filepath.Separator == '\\'; foldCase != want {
		t.Errorf("foldCase = %v on this OS, want %v", foldCase, want)
	}
}
