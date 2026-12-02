// Package updater verifies stable release metadata and stages authenticated
// update bundles. The native host owns update execution and restart.
package updater

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	releaseBase = "https://github.com/KidouNguyen25/CrocCoc/releases/download/"
	maxMetadata = 16 << 10
	maxInstaller = 512 << 20
)

var (
	ErrTrustNotConfigured = errors.New("UPDATE_TRUST_NOT_CONFIGURED")
	ErrInvalidRelease = errors.New("UPDATE_INVALID_RELEASE")
	ErrIntegrity = errors.New("UPDATE_INTEGRITY_FAILED")
	ErrDownload = errors.New("UPDATE_DOWNLOAD_FAILED")
	stableVersion = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
)

// Descriptor is signed as the exact UTF-8 JSON bytes, not a reserialization.
type Descriptor struct {
	Version string `json:"version"`
	Platform string `json:"platform"`
	Filename string `json:"filename"`
	Size int64 `json:"size"`
	SHA256 string `json:"sha256"`
}

func PackageName(version string) string {
	return "CrocCoc-" + version + "-win64.zip"
}

func IsNewer(version, current string) bool {
	if !stableVersion.MatchString(version) || !stableVersion.MatchString(current) {
		return false
	}
	left, right := strings.Split(version, "."), strings.Split(current, ".")
	for i := range left {
		a, _ := strconv.Atoi(left[i])
		b, _ := strconv.Atoi(right[i])
		if a != b {
			return a > b
		}
	}
	return false
}

func VerifyDescriptor(raw, signature []byte, key ed25519.PublicKey, version, current string) (Descriptor, error) {
	var d Descriptor
	if len(key) != ed25519.PublicKeySize {
		return d, ErrTrustNotConfigured
	}
	if !IsNewer(version, current) || len(raw) == 0 || len(raw) > maxMetadata {
		return d, ErrInvalidRelease
	}
	sig, err := hex.DecodeString(strings.TrimSpace(string(signature)))
	if err != nil || !ed25519.Verify(key, raw, sig) {
		return d, ErrIntegrity
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&d); err != nil || decoder.Decode(new(any)) != io.EOF {
		return Descriptor{}, ErrInvalidRelease
	}
	digest, err := hex.DecodeString(d.SHA256)
	if d.Version != version || d.Platform != "windows-amd64" ||
		d.Filename != PackageName(version) || d.Size <= 0 || d.Size > maxInstaller ||
		err != nil || len(digest) != sha256.Size {
		return Descriptor{}, ErrInvalidRelease
	}
	return d, nil
}

func NewHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 15 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			host := req.URL.Host
			if len(via) >= 4 || req.URL.Scheme != "https" || req.URL.User != nil ||
				(host != "release-assets.githubusercontent.com" && host != "objects.githubusercontent.com") {
				return ErrDownload
			}
			req.Header.Del("Authorization")
			req.Header.Del("Cookie")
			req.Header.Del("Referer")
			return nil
		},
	}
}

func fetch(ctx context.Context, client *http.Client, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, ErrDownload
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, ErrDownload
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength > limit {
		return nil, ErrDownload
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, ErrDownload
	}
	return b, nil
}

// Stage downloads only fixed assets for an exact newer stable version.
// Trust is anchored in the shipped public key, never in GitHub metadata.
func Stage(ctx context.Context, client *http.Client, key ed25519.PublicKey, version, current string) (string, error) {
	if len(key) != ed25519.PublicKeySize {
		return "", ErrTrustNotConfigured
	}
	if !IsNewer(version, current) {
		return "", ErrInvalidRelease
	}
	if client == nil {
		client = NewHTTPClient()
	}
	base := releaseBase + "v" + version + "/"
	metaCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, err := fetch(metaCtx, client, base+"update-windows-amd64.json", maxMetadata)
	if err != nil {
		return "", err
	}
	sig, err := fetch(metaCtx, client, base+"update-windows-amd64.sig", 256)
	if err != nil {
		return "", err
	}
	d, err := VerifyDescriptor(raw, sig, key, version, current)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "croccoc-update-")
	if err != nil {
		return "", ErrDownload
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(dir)
		}
	}()
	path := filepath.Join(dir, d.Filename)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+d.Filename, nil)
	if err != nil {
		return "", ErrDownload
	}
	res, err := client.Do(req)
	if err != nil {
		return "", ErrDownload
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || (res.ContentLength >= 0 && res.ContentLength != d.Size) {
		return "", ErrDownload
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", ErrDownload
	}
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, hash), io.LimitReader(res.Body, d.Size+1))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil || n != d.Size ||
		!strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), d.SHA256) {
		return "", ErrIntegrity
	}
	if err := os.WriteFile(filepath.Join(dir, "update-windows-amd64.json"), raw, 0600); err != nil {
		return "", ErrDownload
	}
	if err := os.WriteFile(filepath.Join(dir, "update-windows-amd64.sig"), sig, 0600); err != nil {
		return "", ErrDownload
	}
	keep = true
	return path, nil
}

// Cleanup removes only a staging directory created by Stage. The application
// stores the returned path privately, never accepts paths from the WebView.
func Cleanup(path string) error {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if !strings.HasPrefix(filepath.Base(dir), "croccoc-update-") {
		return fmt.Errorf("invalid update staging directory")
	}
	return os.RemoveAll(dir)
}