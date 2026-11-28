package updater

import (
	"archive/zip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var managedFiles = []string{
	"CrocCoc.exe", "bin/croccoc-engine.exe", "LICENSE", "THIRD_PARTY_LICENSES.txt",
	"README.txt", "sbom-go.cdx.json", "sbom-frontend.cdx.json", "SHA256SUMS.txt",
	"release-manifest.json",
}
var uninstallName = regexp.MustCompile(`^unins[0-9]{3}\.(exe|dat|msg)$`)
var ErrUnsupportedInstall = errors.New("UPDATE_UNSUPPORTED_INSTALL")
var ErrRollback = errors.New("UPDATE_ROLLBACK_FAILED")

// PlainDir rejects directory junctions/symlinks and redirected ancestors.
func PlainDir(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return ErrUnsupportedInstall
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil || !strings.EqualFold(abs, resolved) {
		return ErrUnsupportedInstall
	}
	info, err := os.Lstat(abs)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ErrUnsupportedInstall
	}
	return nil
}

func copyRegular(src, dest string, limit int64) error {
	info, err := os.Lstat(src)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return ErrUnsupportedInstall
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(out, io.LimitReader(in, limit+1))
	syncErr := out.Sync()
	closeErr := out.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil || n != info.Size() {
		return ErrIntegrity
	}
	return nil
}

// VerifyBundle rechecks the saved descriptor and signature immediately before
// extraction. The archive is hashed and read via the same open handle.
func VerifyBundle(stage, version, current string, key ed25519.PublicKey, candidate string) error {
	raw, err := os.ReadFile(filepath.Join(stage, "update-windows-amd64.json"))
	if err != nil {
		return ErrIntegrity
	}
	sig, err := os.ReadFile(filepath.Join(stage, "update-windows-amd64.sig"))
	if err != nil {
		return ErrIntegrity
	}
	d, err := VerifyDescriptor(raw, sig, key, version, current)
	if err != nil {
		return err
	}
	path := filepath.Join(stage, d.Filename)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != d.Size {
		return ErrIntegrity
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, d.Size+1))
	if err != nil || n != d.Size || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), d.SHA256) {
		return ErrIntegrity
	}
	z, err := zip.NewReader(f, d.Size)
	if err != nil {
		return ErrIntegrity
	}
	return extractBundle(z, candidate)
}

func extractBundle(z *zip.Reader, dest string) error {
	allowed := make(map[string]bool, len(managedFiles))
	for _, name := range managedFiles {
		allowed[name] = true
	}
	seen := make(map[string]bool, len(allowed))
	if len(z.File) > len(allowed)+1 {
		return ErrIntegrity
	}
	if err := os.Mkdir(dest, 0700); err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(dest, "bin"), 0700); err != nil {
		return err
	}
	var total uint64
	for _, f := range z.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if name == "bin/" && f.UncompressedSize64 == 0 && f.Mode()&os.ModeSymlink == 0 {
			if seen[name] {
				return ErrIntegrity
			}
			seen[name] = true
			continue
		}
		if !allowed[name] || seen[name] || !f.Mode().IsRegular() ||
			f.UncompressedSize64 > maxInstaller || total > maxInstaller-f.UncompressedSize64 {
			return ErrIntegrity
		}
		seen[name] = true
		total += f.UncompressedSize64
		in, err := f.Open()
		if err != nil {
			return ErrIntegrity
		}
		out, err := os.OpenFile(filepath.Join(dest, filepath.FromSlash(name)), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
		if err != nil {
			in.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(in, int64(f.UncompressedSize64)+1))
		in.Close()
		syncErr := out.Sync()
		closeErr := out.Close()
		if copyErr != nil || syncErr != nil || closeErr != nil || uint64(n) != f.UncompressedSize64 {
			return ErrIntegrity
		}
	}
	for _, name := range managedFiles {
		if !seen[name] {
			return ErrIntegrity
		}
	}
	return nil
}

// PreserveInstaller copies only recognized Inno uninstall metadata. Refuse
// unexpected installed files instead of silently deleting user content.
func PreserveInstaller(root, candidate string) error {
	if err := PlainDir(root); err != nil {
		return err
	}
	allowed := map[string]bool{"bin": true}
	for _, name := range managedFiles {
		if !strings.Contains(name, "/") {
			allowed[name] = true
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if allowed[name] {
			if name == "bin" {
				if err := PlainDir(filepath.Join(root, name)); err != nil {
					return err
				}
				bin, err := os.ReadDir(filepath.Join(root, name))
				if err != nil || len(bin) != 1 || bin[0].Name() != "croccoc-engine.exe" || !bin[0].Type().IsRegular() {
					return ErrUnsupportedInstall
				}
			} else if !e.Type().IsRegular() {
				return ErrUnsupportedInstall
			}
			continue
		}
		if !uninstallName.MatchString(name) || !e.Type().IsRegular() {
			return ErrUnsupportedInstall
		}
		if err := copyRegular(filepath.Join(root, name), filepath.Join(candidate, name), 64<<20); err != nil {
			return err
		}
	}
	for _, name := range []string{"CrocCoc.exe", "bin/croccoc-engine.exe", "unins000.exe", "unins000.dat"} {
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil || !info.Mode().IsRegular() {
			return ErrUnsupportedInstall
		}
	}
	return nil
}

// Swap keeps the original directory intact until the new app acknowledges
// health. A failed rename or failed health check restores the original root.
func Swap(root, candidate, backup, failed string, health func() error) error {
	if err := os.Rename(root, backup); err != nil {
		return err
	}
	if err := os.Rename(candidate, root); err != nil {
		if restoreErr := os.Rename(backup, root); restoreErr != nil {
			return ErrRollback
		}
		return err
	}
	if err := health(); err != nil {
		if moveErr := os.Rename(root, failed); moveErr != nil {
			return ErrRollback
		}
		if restoreErr := os.Rename(backup, root); restoreErr != nil {
			return ErrRollback
		}
		return err
	}
	return nil
}

// CopyRegular is used to copy the known running host to the private helper
// directory, never to copy paths supplied by WebView.
func CopyRegular(src, dest string) error {
	return copyRegular(src, dest, maxInstaller)
}