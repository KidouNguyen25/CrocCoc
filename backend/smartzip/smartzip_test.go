package smartzip

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCreateAndCountJunk(t *testing.T) {
	tests := []struct {
		name           string
		setup          func(t *testing.T, base string) (roots []string, wantFiles int, wantSkipped int, wantSkipBytes int64)
		wantArchiveHas []string
		wantArchiveNot []string
	}{
		{
			name: "skips all junk dirs and junk files case-insensitively",
			setup: func(t *testing.T, base string) ([]string, int, int, int64) {
				root := filepath.Join(base, "proj")
				keepEmpty := filepath.Join(root, "empty")
				mustMkdir(t, keepEmpty)
				mustWrite(t, filepath.Join(root, "src", "main.go"), "package main\n")

				junkDirNames := []string{
					".git", ".SVN", ".hg", "node_modules", "__pycache__",
					".gradle", ".idea", ".vs", ".venv", "VENV",
					".cache", ".pytest_cache", ".mypy_cache", ".next", ".dart_tool",
				}
				var skippedBytes int64
				for _, dn := range junkDirNames {
					p := filepath.Join(root, dn, "nested", "a.txt")
					mustWrite(t, p, "junkdir")
					skippedBytes += int64(len("junkdir"))
				}

				junkFileNames := []string{
					".DS_Store", "Thumbs.db", "DESKTOP.INI",
					"temp.tmp", "temp2.TMP", "notes.txt~", "mod.pyc", "mod2.PYC",
				}
				for _, fn := range junkFileNames {
					p := filepath.Join(root, fn)
					mustWrite(t, p, "junk")
					skippedBytes += int64(len("junk"))
				}

				wantSkipped := len(junkDirNames) + len(junkFileNames)
				return []string{root}, 1, wantSkipped, skippedBytes
			},
			wantArchiveHas: []string{"proj/", "proj/empty/", "proj/src/", "proj/src/main.go"},
			wantArchiveNot: []string{"proj/.git/", "proj/node_modules/", "proj/.DS_Store", "proj/temp.tmp", "proj/notes.txt~", "proj/mod.pyc"},
		},
		{
			name: "root items themselves are never treated as junk",
			setup: func(t *testing.T, base string) ([]string, int, int, int64) {
				gitRoot := filepath.Join(base, ".git")
				mustWrite(t, filepath.Join(gitRoot, "HEAD"), "ref: refs/heads/main\n")
				mustWrite(t, filepath.Join(gitRoot, "ignored.tmp"), "tmp")
				tmpFileRoot := filepath.Join(base, "keep.tmp")
				mustWrite(t, tmpFileRoot, "kept")
				return []string{gitRoot, tmpFileRoot}, 2, 1, int64(len("tmp"))
			},
			wantArchiveHas: []string{".git/", ".git/HEAD", "keep.tmp"},
			wantArchiveNot: []string{".git/ignored.tmp"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			roots, wantFiles, wantSkipped, wantSkipBytes := tc.setup(t, base)
			dest := filepath.Join(base, "out.zip")

			junkEntries, junkBytes, err := CountJunk(context.Background(), roots)
			if err != nil {
				t.Fatalf("CountJunk: %v", err)
			}
			if junkEntries != wantSkipped || junkBytes != wantSkipBytes {
				t.Fatalf("CountJunk = (%d, %d), want (%d, %d)", junkEntries, junkBytes, wantSkipped, wantSkipBytes)
			}

			res, err := Create(context.Background(), dest, roots)
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			if res.Files != wantFiles || res.SkippedEntries != wantSkipped || res.SkippedBytes != wantSkipBytes {
				t.Fatalf("Result = %+v, want Files=%d SkippedEntries=%d SkippedBytes=%d", res, wantFiles, wantSkipped, wantSkipBytes)
			}
			if res.ZipBytes <= 0 {
				t.Fatalf("ZipBytes = %d, want > 0", res.ZipBytes)
			}

			zr, err := zip.OpenReader(dest)
			if err != nil {
				t.Fatalf("OpenReader: %v", err)
			}
			defer zr.Close()

			entries := make(map[string]bool, len(zr.File))
			for _, f := range zr.File {
				if strings.HasPrefix(f.Name, "/") || strings.Contains(f.Name, `\`) {
					t.Fatalf("invalid archive path %q", f.Name)
				}
				entries[f.Name] = true
			}
			for _, want := range tc.wantArchiveHas {
				if !entries[want] {
					t.Errorf("missing expected entry %q", want)
				}
			}
			for _, notWant := range tc.wantArchiveNot {
				if entries[notWant] {
					t.Errorf("unexpected junk entry %q", notWant)
				}
			}
		})
	}
}

func TestCreateCompressionMethodsAndModTime(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "media")
	mustMkdir(t, root)

	storedExts := []string{
		"jpg", "JPEG", "png", "gif", "webp", "heic",
		"mp4", "mkv", "mov", "avi", "mp3", "m4a", "flac",
		"zip", "7z", "rar", "gz", "xz", "zst",
		"docx", "xlsx", "pptx", "pdf", "apk",
	}
	wantMethods := make(map[string]uint16, len(storedExts)+2)
	for _, ext := range storedExts {
		name := "file." + ext
		mustWrite(t, filepath.Join(root, name), "payload")
		wantMethods["media/"+name] = zip.Store
	}
	mustWrite(t, filepath.Join(root, "readme.txt"), strings.Repeat("hello ", 50))
	wantMethods["media/readme.txt"] = zip.Deflate

	modTime := time.Date(2024, 5, 6, 12, 34, 56, 0, time.UTC)
	txtPath := filepath.Join(root, "readme.txt")
	if err := os.Chtimes(txtPath, modTime, modTime); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}

	dest := filepath.Join(base, "methods.zip")
	if _, err := Create(context.Background(), dest, []string{root}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	zr, err := zip.OpenReader(dest)
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	defer zr.Close()

	for _, f := range zr.File {
		want, ok := wantMethods[f.Name]
		if !ok {
			continue
		}
		if f.Method != want {
			t.Errorf("entry %q method = %d, want %d", f.Name, f.Method, want)
		}
		if f.Name == "media/readme.txt" {
			diff := f.Modified.Sub(modTime)
			if diff < -2*time.Second || diff > 2*time.Second {
				t.Errorf("entry %q modtime = %v, want %v", f.Name, f.Modified, modTime)
			}
		}
	}
}

func TestCreateDuplicateRootNames(t *testing.T) {
	tests := []struct {
		name      string
		setup     func(t *testing.T, base string) []string
		wantNames []string
	}{
		{
			name: "duplicate directories case-insensitive",
			setup: func(t *testing.T, base string) []string {
				d1 := filepath.Join(base, "a", "Docs")
				d2 := filepath.Join(base, "b", "docs")
				d3 := filepath.Join(base, "c", "DOCS")
				mustWrite(t, filepath.Join(d1, "1.txt"), "one")
				mustWrite(t, filepath.Join(d2, "2.txt"), "two")
				mustWrite(t, filepath.Join(d3, "3.txt"), "three")
				return []string{d1, d2, d3}
			},
			wantNames: []string{"Docs/1.txt", "docs (1)/2.txt", "DOCS (2)/3.txt"},
		},
		{
			name: "duplicate files with extension and dotfiles",
			setup: func(t *testing.T, base string) []string {
				f1 := filepath.Join(base, "a", "Report.txt")
				f2 := filepath.Join(base, "b", "report.TXT")
				e1 := filepath.Join(base, "a", ".env")
				e2 := filepath.Join(base, "b", ".env")
				mustWrite(t, f1, "r1")
				mustWrite(t, f2, "r2")
				mustWrite(t, e1, "e1")
				mustWrite(t, e2, "e2")
				return []string{f1, f2, e1, e2}
			},
			wantNames: []string{"Report.txt", "report (1).TXT", ".env", ".env (1)"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			roots := tc.setup(t, base)
			dest := filepath.Join(base, "dup.zip")

			if _, err := Create(context.Background(), dest, roots); err != nil {
				t.Fatalf("Create: %v", err)
			}
			zr, err := zip.OpenReader(dest)
			if err != nil {
				t.Fatalf("OpenReader: %v", err)
			}
			defer zr.Close()

			got := make(map[string]bool, len(zr.File))
			for _, f := range zr.File {
				got[f.Name] = true
			}
			for _, want := range tc.wantNames {
				if !got[want] {
					t.Errorf("missing expected entry %q in %v", want, got)
				}
			}
		})
	}
}

func TestCreateDestInsideRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "data")
	sibling := filepath.Join(base, "data2")
	mustWrite(t, filepath.Join(root, "file.txt"), "hi")
	mustMkdir(t, sibling)

	tests := []struct {
		name    string
		dest    string
		wantErr bool
	}{
		{name: "inside root", dest: filepath.Join(root, "out.zip"), wantErr: true},
		{name: "nested inside root", dest: filepath.Join(root, "sub", "out.zip"), wantErr: true},
		{name: "same as root", dest: root, wantErr: true},
		{name: "sibling with shared prefix", dest: filepath.Join(sibling, "out.zip"), wantErr: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Create(context.Background(), tc.dest, []string{root})
			if (err != nil) != tc.wantErr {
				t.Fatalf("Create err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestCreateCancelAndChunkedCopy(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "big")
	bigData := bytes.Repeat([]byte("ABCD1234"), (2*1024*1024+512)/8)
	bigFile := filepath.Join(root, "large.bin")
	mustMkdir(t, root)
	if err := os.WriteFile(bigFile, bigData, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	dest := filepath.Join(base, "ok.zip")
	res, err := Create(context.Background(), dest, []string{root})
	if err != nil {
		t.Fatalf("Create large: %v", err)
	}
	if res.Files != 1 || res.SourceBytes != int64(len(bigData)) {
		t.Fatalf("Result = %+v, want Files=1 SourceBytes=%d", res, len(bigData))
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelDir := filepath.Join(base, "cancelled")
	mustMkdir(t, cancelDir)
	cancelDest := filepath.Join(cancelDir, "out.zip")
	if _, err := Create(ctx, cancelDest, []string{root}); err == nil {
		t.Fatal("expected error for cancelled context")
	}
	entries, err := os.ReadDir(cancelDir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no temp or output files left, got %d", len(entries))
	}
}

func TestCreateSymlinkSkipped(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "withlink")
	target := filepath.Join(base, "outside.txt")
	mustMkdir(t, root)
	mustWrite(t, filepath.Join(root, "real.txt"), "real")
	mustWrite(t, target, "secret")

	linkPath := filepath.Join(root, "link.txt")
	if err := os.Symlink(target, linkPath); err != nil {
		t.Skipf("symlinks unavailable in this environment: %v", err)
	}

	dest := filepath.Join(base, "out.zip")
	res, err := Create(context.Background(), dest, []string{root})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if res.Files != 1 || res.SkippedEntries != 1 {
		t.Fatalf("Result = %+v, want Files=1 SkippedEntries=1", res)
	}
}

func mustMkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", p, err)
	}
}

func mustWrite(t *testing.T, p, content string) {
	t.Helper()
	mustMkdir(t, filepath.Dir(p))
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%q): %v", p, err)
	}
}
