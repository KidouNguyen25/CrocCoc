// Package smartzip creates ZIP archives while skipping common junk files and directories.
package smartzip

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

const copyChunkSize = 1 << 20

// Result summarizes the entries and byte counts processed by Create.
type Result struct {
	Files          int
	SkippedEntries int
	SourceBytes    int64
	SkippedBytes   int64
	ZipBytes       int64
}

var junkDirs = map[string]struct{}{
	".git":          {},
	".svn":          {},
	".hg":           {},
	"node_modules":  {},
	"__pycache__":   {},
	".gradle":       {},
	".idea":         {},
	".vs":           {},
	".venv":         {},
	"venv":          {},
	".cache":        {},
	".pytest_cache": {},
	".mypy_cache":   {},
	".next":         {},
	".dart_tool":    {},
}

var junkFiles = map[string]struct{}{
	".ds_store":   {},
	"thumbs.db":   {},
	"desktop.ini": {},
}

var storeExts = map[string]struct{}{
	".jpg":  {},
	".jpeg": {},
	".png":  {},
	".gif":  {},
	".webp": {},
	".heic": {},
	".mp4":  {},
	".mkv":  {},
	".mov":  {},
	".avi":  {},
	".mp3":  {},
	".m4a":  {},
	".flac": {},
	".zip":  {},
	".7z":   {},
	".rar":  {},
	".gz":   {},
	".xz":   {},
	".zst":  {},
	".docx": {},
	".xlsx": {},
	".pptx": {},
	".pdf":  {},
	".apk":  {},
}

type rootTarget struct {
	absPath string
	info    fs.FileInfo
}

// Create writes a ZIP archive at dest containing all non-junk files and directories under roots.
func Create(ctx context.Context, dest string, roots []string) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if dest == "" {
		return Result{}, errors.New("smartzip: empty destination path")
	}

	destAbs, err := filepath.Abs(dest)
	if err != nil {
		return Result{}, err
	}

	targets, err := inspectRoots(roots)
	if err != nil {
		return Result{}, err
	}
	for _, rt := range targets {
		if isInsideOrSame(destAbs, rt.absPath) {
			return Result{}, fmt.Errorf("smartzip: destination %q is inside root %q", dest, rt.absPath)
		}
	}

	destDir := filepath.Dir(destAbs)
	tmp, err := os.CreateTemp(destDir, ".smartzip-*.tmp")
	if err != nil {
		return Result{}, err
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	zw := zip.NewWriter(tmp)
	usedNames := make(map[string]struct{}, len(targets))
	buf := make([]byte, copyChunkSize)
	var res Result

	for _, rt := range targets {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if !rt.info.IsDir() && !rt.info.Mode().IsRegular() {
			res.SkippedEntries++
			continue
		}

		archiveRoot := uniqueRootName(usedNames, rootBaseName(rt.absPath), rt.info.IsDir())
		if rt.info.Mode().IsRegular() {
			written, err := writeZipFile(ctx, zw, rt.absPath, archiveRoot, rt.info, buf)
			if err != nil {
				return Result{}, err
			}
			res.Files++
			res.SourceBytes += written
			continue
		}

		err := filepath.WalkDir(rt.absPath, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}

			isRoot := p == rt.absPath
			if !isRoot && !d.IsDir() && !d.Type().IsRegular() {
				res.SkippedEntries++
				return nil
			}

			if d.IsDir() {
				if !isRoot && isJunkDir(d.Name()) {
					dirBytes, err := sumDirBytes(ctx, p)
					if err != nil {
						return err
					}
					res.SkippedEntries++
					res.SkippedBytes += dirBytes
					return filepath.SkipDir
				}
				info, err := d.Info()
				if err != nil {
					return err
				}
				zipDirPath := archiveRoot
				if !isRoot {
					rel, err := filepath.Rel(rt.absPath, p)
					if err != nil {
						return err
					}
					zipDirPath = path.Join(archiveRoot, filepath.ToSlash(rel))
				}
				return writeZipDir(zw, zipDirPath, info)
			}

			info, err := d.Info()
			if err != nil {
				return err
			}
			if isJunkFile(d.Name()) {
				res.SkippedEntries++
				res.SkippedBytes += info.Size()
				return nil
			}

			rel, err := filepath.Rel(rt.absPath, p)
			if err != nil {
				return err
			}
			zipFilePath := path.Join(archiveRoot, filepath.ToSlash(rel))
			written, err := writeZipFile(ctx, zw, p, zipFilePath, info, buf)
			if err != nil {
				return err
			}
			res.Files++
			res.SourceBytes += written
			return nil
		})
		if err != nil {
			return Result{}, err
		}
	}

	if err := zw.Close(); err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := tmp.Close(); err != nil {
		return Result{}, err
	}
	if err := os.Rename(tmpPath, destAbs); err != nil {
		return Result{}, err
	}
	committed = true

	fi, err := os.Stat(destAbs)
	if err != nil {
		return Result{}, err
	}
	res.ZipBytes = fi.Size()
	return res, nil
}

// CountJunk counts the entries and regular-file bytes under roots that Create would skip due to the junk filter.
func CountJunk(ctx context.Context, roots []string) (entries int, bytes int64, err error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	targets, err := inspectRoots(roots)
	if err != nil {
		return 0, 0, err
	}

	for _, rt := range targets {
		if err := ctx.Err(); err != nil {
			return 0, 0, err
		}
		if !rt.info.IsDir() {
			continue
		}

		err := filepath.WalkDir(rt.absPath, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}

			isRoot := p == rt.absPath
			if !isRoot && !d.IsDir() && !d.Type().IsRegular() {
				return nil
			}
			if d.IsDir() {
				if !isRoot && isJunkDir(d.Name()) {
					dirBytes, err := sumDirBytes(ctx, p)
					if err != nil {
						return err
					}
					entries++
					bytes += dirBytes
					return filepath.SkipDir
				}
				return nil
			}
			if isJunkFile(d.Name()) {
				info, err := d.Info()
				if err != nil {
					return err
				}
				entries++
				bytes += info.Size()
			}
			return nil
		})
		if err != nil {
			return 0, 0, err
		}
	}
	return entries, bytes, nil
}

func inspectRoots(roots []string) ([]rootTarget, error) {
	targets := make([]rootTarget, 0, len(roots))
	for _, r := range roots {
		abs, err := filepath.Abs(r)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(abs)
		if err != nil {
			return nil, err
		}
		targets = append(targets, rootTarget{absPath: abs, info: info})
	}
	return targets, nil
}

func isInsideOrSame(targetAbs, rootAbs string) bool {
	if runtime.GOOS == "windows" {
		targetAbs = strings.ToLower(targetAbs)
		rootAbs = strings.ToLower(rootAbs)
	}
	rel, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func rootBaseName(absPath string) string {
	base := filepath.Base(absPath)
	if base == "" || base == "." || base == ".." || base == "/" || base == `\` {
		return "root"
	}
	return base
}

func uniqueRootName(used map[string]struct{}, base string, isDir bool) string {
	key := strings.ToLower(base)
	if _, exists := used[key]; !exists {
		used[key] = struct{}{}
		return base
	}

	stem, ext := base, ""
	if !isDir {
		e := filepath.Ext(base)
		// Treat leading-dot filenames like ".env" as having no extension.
		if e != "" && len(e) < len(base) {
			stem = strings.TrimSuffix(base, e)
			ext = e
		}
	}

	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		ck := strings.ToLower(candidate)
		if _, exists := used[ck]; !exists {
			used[ck] = struct{}{}
			return candidate
		}
	}
}

func isJunkDir(name string) bool {
	_, ok := junkDirs[strings.ToLower(name)]
	return ok
}

func isJunkFile(name string) bool {
	lower := strings.ToLower(name)
	if _, ok := junkFiles[lower]; ok {
		return true
	}
	return strings.HasSuffix(lower, ".tmp") ||
		strings.HasSuffix(lower, "~") ||
		strings.HasSuffix(lower, ".pyc")
}

func sumDirBytes(ctx context.Context, root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(_ string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		// The folder is left out anyway, so an unreadable part only makes the
		// total smaller.
		if walkErr != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total, err
}

func writeZipDir(zw *zip.Writer, zipPath string, info fs.FileInfo) error {
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = strings.TrimSuffix(zipPath, "/") + "/"
	hdr.Method = zip.Store
	_, err = zw.CreateHeader(hdr)
	return err
}

func writeZipFile(ctx context.Context, zw *zip.Writer, srcPath, zipPath string, info fs.FileInfo, buf []byte) (int64, error) {
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return 0, err
	}
	hdr.Name = zipPath
	if _, stored := storeExts[strings.ToLower(filepath.Ext(info.Name()))]; stored {
		hdr.Method = zip.Store
	} else {
		hdr.Method = zip.Deflate
	}

	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return 0, err
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return 0, err
	}
	written, copyErr := copyWithContext(ctx, w, f, buf)
	closeErr := f.Close()
	if copyErr != nil {
		return 0, copyErr
	}
	if closeErr != nil {
		return 0, closeErr
	}
	return written, nil
}

func copyWithContext(ctx context.Context, dst io.Writer, src io.Reader, buf []byte) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, readErr := src.Read(buf)
		if n > 0 {
			wn, writeErr := dst.Write(buf[:n])
			total += int64(wn)
			if writeErr != nil {
				return total, writeErr
			}
			if wn != n {
				return total, io.ErrShortWrite
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				return total, nil
			}
			return total, readErr
		}
	}
}
