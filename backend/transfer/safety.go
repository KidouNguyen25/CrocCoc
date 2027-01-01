package transfer

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	MaxTextPayloadBytes = 2 << 20 // 2 MiB safety cap for inline text/URL/contact messages
	StaleStagingTTL     = 7 * 24 * time.Hour
)

var dangerousExtensions = map[string]bool{
	".exe": true, ".msi": true, ".msp": true, ".msix": true, ".appx": true,
	".bat": true, ".cmd": true, ".com": true, ".scr": true, ".pif": true,
	".ps1": true, ".psm1": true, ".vbs": true, ".vbe": true, ".js": true,
	".jse": true, ".wsf": true, ".wsh": true, ".hta": true, ".reg": true,
	".lnk": true, ".url": true, ".apk": true, ".xapk": true, ".aab": true,
	".sh": true, ".bash": true, ".command": true, ".jar": true, ".dll": true,
	".sys": true, ".docm": true, ".xlsm": true, ".pptm": true, ".iso": true,
}

// IsDangerousFileName reports whether a filename carries an executable, script,
// installer, shortcut, or macro-enabled extension requiring an explicit warning
// before opening. Received files must never be executed automatically.
func IsDangerousFileName(name string) bool {
	base := strings.TrimSpace(filepath.Base(name))
	if base == "" || base == "." || base == ".." {
		return false
	}
	trimmed := strings.TrimRight(base, ". ")
	ext := strings.ToLower(filepath.Ext(trimmed))
	if dangerousExtensions[ext] {
		return true
	}
	// Detect double-extension lures like report.pdf.exe already caught above,
	// and check trailing compound extensions.
	return false
}

// ResolveReceivePath computes a safe path inside baseDir adhering to the chosen
// collision policy ("rename" default or "reject"). Never returns a path outside
// baseDir and never silently overwrites an existing file.
func ResolveReceivePath(baseDir, relName, policy string) (string, error) {
	if policy != CollisionRename && policy != CollisionReject {
		return "", ErrPolicyInvalid
	}
	cleanBase := filepath.Clean(baseDir)
	if !filepath.IsAbs(cleanBase) {
		return "", ErrDangerousPath
	}
	slash := strings.ReplaceAll(relName, `\`, "/")
	if slash == "" || strings.HasPrefix(slash, "/") || strings.ContainsAny(slash, "\x00:") {
		return "", ErrDangerousPath
	}
	parts := strings.Split(slash, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return "", ErrDangerousPath
		}
	}
	target := filepath.Join(cleanBase, filepath.FromSlash(strings.Join(parts, "/")))
	rel, err := filepath.Rel(cleanBase, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrDangerousPath
	}
	if _, err := os.Lstat(target); os.IsNotExist(err) {
		return target, nil
	} else if err != nil {
		return "", err
	}
	if policy == CollisionReject {
		return "", ErrFileCollision
	}
	dir := filepath.Dir(target)
	name := filepath.Base(target)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i <= 10_000; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate, nil
		}
	}
	return "", ErrResourceLimit
}

// StageTextPayload writes a text, URL, or vCard contact payload into a bounded
// UTF-8 file inside stagingDir so it transfers seamlessly through the Croc engine.
func StageTextPayload(stagingDir, kind, title, body string) (string, error) {
	if len(body) == 0 || len(body) > MaxTextPayloadBytes || strings.ContainsRune(body, 0) {
		return "", ErrPolicyInvalid
	}
	var ext, defaultStem string
	switch kind {
	case QueueKindText:
		ext, defaultStem = ".txt", "message"
	case QueueKindURL:
		if !strings.HasPrefix(body, "https://") && !strings.HasPrefix(body, "http://") {
			return "", ErrPolicyInvalid
		}
		ext, defaultStem = ".txt", "link"
	case QueueKindContact:
		ext, defaultStem = ".vcf", "contact"
	default:
		return "", ErrPolicyInvalid
	}
	stem := sanitizeTitle(title, defaultStem)
	if err := os.MkdirAll(stagingDir, 0o700); err != nil {
		return "", err
	}
	target, err := ResolveReceivePath(stagingDir, stem+ext, CollisionRename)
	if err != nil {
		return "", err
	}
	if err := writeAtomicFile(target, []byte(body), 0o600); err != nil {
		return "", err
	}
	return target, nil
}

func sanitizeTitle(raw, fallback string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if r < 0x20 || strings.ContainsRune(`\/:*?"<>|`, r) {
			b.WriteByte('_')
			continue
		}
		b.WriteRune(r)
		if b.Len() >= 64 {
			break
		}
	}
	out := strings.Trim(strings.TrimSpace(b.String()), ". ")
	if out == "" || out == ".." {
		return fallback
	}
	return out
}

// SafeFolderName turns a device or file name into one valid folder name. It is
// empty when nothing usable is left.
func SafeFolderName(name string) string {
	out := sanitizeTitle(name, "")
	if out != "" && !safeWindowsComponent(out) {
		out = "_" + out
	}
	return out
}

// CleanupStaleStaging deletes owned child directories under rootDir whose last
// modification time is older than ttl, skipping activeIDs and symlinks.
func CleanupStaleStaging(rootDir string, ttl time.Duration, now time.Time, activeIDs map[string]bool) (int, error) {
	if ttl <= 0 {
		ttl = StaleStagingTTL
	}
	entries, err := os.ReadDir(rootDir)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	cutoff := now.Add(-ttl)
	removed := 0
	for _, entry := range entries {
		name := entry.Name()
		if activeIDs[name] {
			continue
		}
		full := filepath.Join(rootDir, name)
		info, err := os.Lstat(full)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			continue
		}
		if info.ModTime().Before(cutoff) {
			if err := os.RemoveAll(full); err == nil {
				removed++
			}
		}
	}
	return removed, nil
}
