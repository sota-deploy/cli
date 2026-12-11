package archive

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// defaultIgnores are always excluded from archives.
var defaultIgnores = []string{
	".git/",
	".git",
	"node_modules/",
	"node_modules",
	".env",
	".env.*",
	"*.log",
	".DS_Store",
	".sota.json",
	"__pycache__/",
	"__pycache__",
	".venv/",
	".venv",
	"vendor/",
}

// warnOut receives one line per skipped entry (symlinks); tests replace it.
var warnOut io.Writer = os.Stderr

// foldCase makes ignore matching case-insensitive. Windows file names are
// case-insensitive, so ".ENV", ".Env.Local" or "Node_Modules" name the same
// files as the lower-case defaults and patterns; tests switch it on elsewhere.
var foldCase = runtime.GOOS == "windows"

// Create creates a tar.gz archive of the given directory, respecting ignore patterns.
// Returns the archive as a temporary file (caller must close and remove).
//
// Entry names always use "/" as separator, on every OS: on Windows
// filepath.Rel returns "src\index.js", and written as is the server (Linux)
// would create one file literally named "src\index.js" in the root instead
// of index.js in src/.
func Create(dir string) (*os.File, int64, error) {
	// Load ignore patterns
	patterns := loadIgnorePatterns(dir)

	// Create temp file for the archive
	tmpFile, err := os.CreateTemp("", "sota-archive-*.tar.gz")
	if err != nil {
		return nil, 0, fmt.Errorf("creating temp file: %w", err)
	}

	gzWriter := gzip.NewWriter(tmpFile)
	tarWriter := tar.NewWriter(gzWriter)

	err = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Get relative path
		relPath, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}

		if relPath == "." {
			return nil
		}

		rel := filepath.ToSlash(relPath)

		// Check if path should be ignored
		if shouldIgnore(rel, info.IsDir(), patterns) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		return addEntry(tarWriter, p, rel, info)
	})

	if err != nil {
		tmpFile.Close()
		os.Remove(tmpFile.Name())
		return nil, 0, fmt.Errorf("creating archive: %w", err)
	}

	if err := tarWriter.Close(); err != nil {
		tmpFile.Close()
		os.Remove(tmpFile.Name())
		return nil, 0, err
	}
	if err := gzWriter.Close(); err != nil {
		tmpFile.Close()
		os.Remove(tmpFile.Name())
		return nil, 0, err
	}

	// Get file size
	info, err := tmpFile.Stat()
	if err != nil {
		tmpFile.Close()
		os.Remove(tmpFile.Name())
		return nil, 0, err
	}

	// Seek to beginning for reading
	if _, err := tmpFile.Seek(0, 0); err != nil {
		tmpFile.Close()
		os.Remove(tmpFile.Name())
		return nil, 0, err
	}

	return tmpFile, info.Size(), nil
}

// addEntry writes one walked file system entry to the archive under the
// slash-separated name rel. Directories and regular files are archived. A
// symlink is never followed: it is stored as an empty link entry (no
// content, no target, so no local path or user name lands in the archive),
// which the server skips, as the MCP server's directory mode does; one
// warning per link goes to stderr. Before, the CLI tried to copy the
// target's bytes into a zero-size link entry and the deploy failed with
// "write too long". Other types (sockets, devices, pipes) are left out.
func addEntry(tw *tar.Writer, absPath, rel string, info os.FileInfo) error {
	mode := info.Mode()
	switch {
	case mode.IsDir(), mode.IsRegular():
	case mode&os.ModeSymlink != 0:
		fmt.Fprintf(warnOut, "Warning: skipped symlink %s: links are not deployed\n", rel)
	default:
		return nil
	}

	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return fmt.Errorf("creating header for %s: %w", rel, err)
	}
	header.Linkname = ""
	// No local owner names in the archive either.
	header.Uname, header.Gname = "", ""
	header.Name = entryName(rel, info.IsDir())
	header.Mode = entryMode(info, runtime.GOOS)

	if err := tw.WriteHeader(header); err != nil {
		return fmt.Errorf("writing header for %s: %w", rel, err)
	}
	if !mode.IsRegular() {
		return nil
	}

	f, err := os.Open(absPath)
	if err != nil {
		return fmt.Errorf("opening %s: %w", rel, err)
	}
	defer f.Close()
	if _, err := io.Copy(tw, f); err != nil {
		return fmt.Errorf("copying %s: %w", rel, err)
	}
	return nil
}

// entryName returns the tar entry name for a relative path: "/" as
// separator whatever the OS gave, directories with a trailing "/".
func entryName(rel string, isDir bool) string {
	name := filepath.ToSlash(rel)
	if isDir && !strings.HasSuffix(name, "/") {
		name += "/"
	}
	return name
}

// entryMode returns the permission bits to store. Linux and macOS keep the
// real bits (the executable bit of a start script matters). Windows has no
// such bits: Go reports 0666 for files and 0777 for directories, which would
// land world-writable on the server, so the archive gets the usual 0644 and
// 0755 instead, and 0755 for shell scripts.
func entryMode(info os.FileInfo, goos string) int64 {
	if goos != "windows" {
		return int64(info.Mode().Perm())
	}
	if info.IsDir() || strings.HasSuffix(strings.ToLower(info.Name()), ".sh") {
		return 0o755
	}
	return 0o644
}

// loadIgnorePatterns loads patterns from .sotaignore, falling back to .gitignore.
func loadIgnorePatterns(dir string) []string {
	patterns := make([]string, len(defaultIgnores))
	copy(patterns, defaultIgnores)

	// Try .sotaignore first, then .gitignore
	for _, name := range []string{".sotaignore", ".gitignore"} {
		file, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		defer file.Close()

		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			// TrimSpace also drops the "\r" of a file saved with Windows line endings.
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			patterns = append(patterns, line)
		}
		break // Use first file found
	}

	return patterns
}

// shouldIgnore checks if a path matches any ignore pattern. Paths and
// patterns use "/" as separator on every OS (see Create); on Windows the
// match ignores case (foldCase).
func shouldIgnore(relPath string, isDir bool, patterns []string) bool {
	relPath = filepath.ToSlash(relPath)
	if foldCase {
		relPath = strings.ToLower(relPath)
	}
	base := path.Base(relPath)
	parts := strings.Split(relPath, "/")
	for _, pattern := range patterns {
		if foldCase {
			pattern = strings.ToLower(pattern)
		}
		// Directory patterns (ending with /)
		if strings.HasSuffix(pattern, "/") {
			dirPattern := strings.TrimPrefix(strings.TrimSuffix(pattern, "/"), "/")
			if isDir && (relPath == dirPattern || strings.HasPrefix(relPath, dirPattern+"/")) {
				return true
			}
			if !isDir && strings.HasPrefix(relPath, dirPattern+"/") {
				return true
			}
			continue
		}

		// A leading "/" anchors the pattern at the root (.gitignore syntax).
		if strings.HasPrefix(pattern, "/") {
			anchored := strings.TrimPrefix(pattern, "/")
			if relPath == anchored || strings.HasPrefix(relPath, anchored+"/") {
				return true
			}
			if matched, _ := path.Match(anchored, relPath); matched {
				return true
			}
			continue
		}

		// Exact match
		if relPath == pattern {
			return true
		}

		// Base name match
		if base == pattern {
			return true
		}

		// Simple wildcard matching
		if strings.Contains(pattern, "*") {
			if matched, _ := path.Match(pattern, base); matched {
				return true
			}
			if matched, _ := path.Match(pattern, relPath); matched {
				return true
			}
		}

		// Prefix match for directory components
		for _, part := range parts {
			if part == pattern {
				return true
			}
		}
	}
	return false
}

// FormatSize formats a byte count as a human-readable string.
func FormatSize(bytes int64) string {
	const (
		KB = 1024
		MB = KB * 1024
	)
	switch {
	case bytes >= MB:
		return fmt.Sprintf("%.1f MB", float64(bytes)/float64(MB))
	case bytes >= KB:
		return fmt.Sprintf("%.1f KB", float64(bytes)/float64(KB))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}
