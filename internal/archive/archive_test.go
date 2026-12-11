package archive

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

// entry is one archive member as the server sees it.
type entry struct {
	typeflag byte
	mode     int64
	body     string
	linkname string
}

func writeFile(t *testing.T, root string, rel string, body string) {
	t.Helper()
	// filepath.Join turns the "/" of rel into "\" on Windows, so the
	// tree is built with the OS's own separators.
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readArchive(t *testing.T, dir string) map[string]entry {
	t.Helper()
	f, _, err := Create(dir)
	if err != nil {
		t.Fatalf("Create(%q): %v", dir, err)
	}
	t.Cleanup(func() {
		f.Close()
		os.Remove(f.Name())
	})
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]entry{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		out[h.Name] = entry{typeflag: h.Typeflag, mode: h.Mode, body: string(body), linkname: h.Linkname}
	}
	return out
}

func names(m map[string]entry) []string {
	var n []string
	for k := range m {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

// sampleTree is a small app with a nested folder, the always-excluded
// directories and a .gitignore saved with Windows line endings.
func sampleTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "package.json", `{"name":"x"}`)
	writeFile(t, dir, "src/lib/util.js", "module.exports = 1\n")
	writeFile(t, dir, "src/index.js", "require('./lib/util')\n")
	writeFile(t, dir, "public/img/logo.svg", "<svg/>")
	writeFile(t, dir, "node_modules/dep/index.js", "")
	writeFile(t, dir, "packages/web/node_modules/dep/index.js", "")
	writeFile(t, dir, ".git/config", "")
	writeFile(t, dir, ".env", "SECRET=1")
	writeFile(t, dir, "logs/app.log", "x")
	writeFile(t, dir, "dist/out.js", "x")
	writeFile(t, dir, "src/dist/keep.js", "x")
	writeFile(t, dir, "coverage/lcov.info", "x")
	writeFile(t, dir, ".gitignore", "# build output\r\n/dist\r\ncoverage/\r\n")
	return dir
}

var wantSample = []string{
	".gitignore",
	"logs/",
	"package.json",
	"packages/",
	"packages/web/",
	"public/",
	"public/img/",
	"public/img/logo.svg",
	"src/",
	"src/dist/",
	"src/dist/keep.js",
	"src/index.js",
	"src/lib/",
	"src/lib/util.js",
}

func TestCreateUsesSlashEntryNames(t *testing.T) {
	dir := sampleTree(t)
	got := readArchive(t, dir)

	if g := names(got); strings.Join(g, ",") != strings.Join(wantSample, ",") {
		t.Fatalf("entries:\n got  %v\n want %v", g, wantSample)
	}
	for name := range got {
		if strings.Contains(name, `\`) {
			t.Errorf("entry %q contains a backslash", name)
		}
	}
	if e := got["src/lib/util.js"]; e.typeflag != tar.TypeReg || e.body != "module.exports = 1\n" {
		t.Errorf("src/lib/util.js = %+v", e)
	}
	if e := got["src/lib/"]; e.typeflag != tar.TypeDir {
		t.Errorf("src/lib/ typeflag = %q, want dir", e.typeflag)
	}
}

// The directory argument itself may come with either separator on Windows
// (a user types C:\Users\me\app, a tool passes C:/Users/me/app).
func TestCreateDirectoryArgumentWithEitherSeparator(t *testing.T) {
	dir := sampleTree(t)
	variants := []string{dir, filepath.Join(dir, "src", "..")}
	if runtime.GOOS == "windows" {
		variants = append(variants,
			strings.ReplaceAll(dir, `/`, `\`),
			strings.ReplaceAll(dir, `\`, `/`),
		)
	}
	for _, v := range variants {
		if g := names(readArchive(t, v)); strings.Join(g, ",") != strings.Join(wantSample, ",") {
			t.Errorf("Create(%q) entries:\n got  %v\n want %v", v, g, wantSample)
		}
	}
}

func TestCreateFileModes(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "app/server.js", "x")
	writeFile(t, dir, "start.sh", "#!/bin/sh\n")
	if runtime.GOOS != "windows" {
		if err := os.Chmod(filepath.Join(dir, "start.sh"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got := readArchive(t, dir)
	want := map[string]int64{"app/": 0o755, "app/server.js": 0o644, "start.sh": 0o755}
	for name, mode := range want {
		if got[name].mode != mode {
			t.Errorf("%s mode = %o, want %o", name, got[name].mode, mode)
		}
	}
}

func TestCreateStoresSymlinkWithoutFollowing(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	writeFile(t, outside, "secret.txt", "do not upload")
	writeFile(t, dir, "index.js", "x")
	writeFile(t, dir, "real.txt", "r")
	if err := os.Symlink(outside, filepath.Join(dir, "linkdir")); err != nil {
		// Windows without developer mode or admin rights cannot create links.
		t.Skipf("symlinks not available: %v", err)
	}
	if err := os.Symlink("real.txt", filepath.Join(dir, "link.txt")); err != nil {
		t.Skipf("symlinks not available: %v", err)
	}
	var warn strings.Builder
	old := warnOut
	warnOut = &warn
	t.Cleanup(func() { warnOut = old })
	got := readArchive(t, dir)
	for _, name := range []string{"linkdir", "link.txt"} {
		e, ok := got[name]
		if !ok {
			t.Fatalf("missing %s in %v", name, names(got))
		}
		if e.typeflag != tar.TypeSymlink || e.body != "" {
			t.Errorf("%s = %+v, want an empty symlink entry", name, e)
		}
	}
	// No target in the archive: a link outside the folder would leak a local
	// path (and with it the user name) to the server.
	for _, name := range []string{"linkdir", "link.txt"} {
		if l := got[name].linkname; l != "" {
			t.Errorf("%s linkname = %q, want empty", name, l)
		}
	}
	for _, name := range []string{"linkdir", "link.txt"} {
		line := "Warning: skipped symlink " + name + ": links are not deployed\n"
		if strings.Count(warn.String(), line) != 1 {
			t.Errorf("want one warning %q, stderr was:\n%s", line, warn.String())
		}
	}
	for name := range got {
		if strings.Contains(name, "secret") {
			t.Errorf("followed the link: %s", name)
		}
	}
}

type fakeInfo struct {
	name string
	mode fs.FileMode
}

func (f fakeInfo) Name() string       { return f.name }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return nil }

func TestEntryMode(t *testing.T) {
	cases := []struct {
		info fakeInfo
		goos string
		want int64
	}{
		{fakeInfo{"a.js", 0o666}, "windows", 0o644},
		{fakeInfo{"src", fs.ModeDir | 0o777}, "windows", 0o755},
		{fakeInfo{"run.SH", 0o666}, "windows", 0o755},
		{fakeInfo{"a.js", 0o600}, "linux", 0o600},
		{fakeInfo{"run", 0o755}, "darwin", 0o755},
	}
	for _, c := range cases {
		if got := entryMode(c.info, c.goos); got != c.want {
			t.Errorf("entryMode(%s, %s) = %o, want %o", c.info.name, c.goos, got, c.want)
		}
	}
}

func TestEntryName(t *testing.T) {
	if got := entryName(filepath.Join("src", "lib", "a.js"), false); got != "src/lib/a.js" {
		t.Errorf("file: %q", got)
	}
	if got := entryName(filepath.Join("src", "lib"), true); got != "src/lib/" {
		t.Errorf("dir: %q", got)
	}
}

func TestShouldIgnore(t *testing.T) {
	patterns := append(append([]string{}, defaultIgnores...), "/dist", "coverage/", "*.tmp", "secrets")
	cases := []struct {
		rel   string
		isDir bool
		want  bool
	}{
		{"node_modules", true, true},
		{filepath.Join("packages", "web", "node_modules"), true, true},
		{filepath.Join("node_modules", "dep", "index.js"), false, true},
		{".git", true, true},
		{".env", false, true},
		{".env.local", false, true},
		{filepath.Join("logs", "app.log"), false, true},
		{"dist", true, true},
		{filepath.Join("dist", "out.js"), false, true},
		{filepath.Join("src", "dist"), true, false},
		{"coverage", true, true},
		{filepath.Join("coverage", "lcov.info"), false, true},
		{filepath.Join("a", "b.tmp"), false, true},
		{filepath.Join("config", "secrets"), true, true},
		{filepath.Join("src", "index.js"), false, false},
		{"package.json", false, false},
	}
	for _, c := range cases {
		if got := shouldIgnore(c.rel, c.isDir, patterns); got != c.want {
			t.Errorf("shouldIgnore(%q, dir=%v) = %v, want %v", c.rel, c.isDir, got, c.want)
		}
	}
}
