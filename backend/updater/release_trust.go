package updater

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"time"
)

const trustBase = "https://croccoc.vercel.app/releases/v"
const trustDomain = "CrocCoc release trust v1\x00"
const trustLimit = 32768

var trustVersion = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(?:-(?:rc|mvp|beta)\.[1-9][0-9]*)?$`)

// TrustResult describes the host executable on disk, not Windows publisher
// identity or the integrity of the running process.
type TrustResult struct {
	State     string `json:"state"`
	Version   string `json:"version"`
	ExpiresAt string `json:"expiresAt,omitempty"`
}

type trustEnvelope struct {
	Payload   []byte `json:"payload"`
	Signature string `json:"signature"`
}

type trustManifest struct {
	Schema          int       `json:"schema"`
	Version         string    `json:"version"`
	Platform        string    `json:"platform"`
	HostSHA256      string    `json:"hostSha256"`
	InstallerSHA256 string    `json:"installerSha256"`
	Revoked         bool      `json:"revoked"`
	IssuedAt        time.Time `json:"issuedAt"`
	ExpiresAt       time.Time `json:"expiresAt"`
}

func strictTrustJSON(raw []byte, target any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(target) == nil && d.Decode(new(any)) == io.EOF
}

func validTrustDigest(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == sha256.Size
}

func verifyTrustManifest(raw []byte, key ed25519.PublicKey, version string, now time.Time) (trustManifest, string) {
	var m trustManifest
	var e trustEnvelope
	if len(key) != ed25519.PublicKeySize {
		return m, "unconfigured"
	}
	if len(raw) > trustLimit || !strictTrustJSON(raw, &e) {
		return m, "invalid_manifest"
	}
	sig, err := hex.DecodeString(e.Signature)
	if err != nil || !ed25519.Verify(key, append([]byte(trustDomain), e.Payload...), sig) {
		return m, "invalid_signature"
	}
	if !strictTrustJSON(e.Payload, &m) || m.Schema != 1 || m.Version != version ||
		m.Platform != "windows-amd64" || !validTrustDigest(m.HostSHA256) ||
		!validTrustDigest(m.InstallerSHA256) || m.IssuedAt.IsZero() ||
		m.IssuedAt.After(now.Add(5*time.Minute)) || !m.ExpiresAt.After(m.IssuedAt) ||
		m.ExpiresAt.Sub(m.IssuedAt) > 31*24*time.Hour {
		return m, "invalid_manifest"
	}
	if !now.Before(m.ExpiresAt) {
		return m, "expired"
	}
	if m.Revoked {
		return m, "revoked"
	}
	return m, "verified"
}

// CheckReleaseTrust fetches only public release metadata. No file, digest,
// account identifier or transfer information is uploaded. No redirect is
// accepted; the embedded signing key remains the independent trust anchor.
func CheckReleaseTrust(ctx context.Context, key ed25519.PublicKey, version, executable string) TrustResult {
	result := TrustResult{State: "unconfigured", Version: version}
	if len(key) != ed25519.PublicKeySize || !trustVersion.MatchString(version) {
		return result
	}
	client := &http.Client{
		Timeout:       8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, trustBase+version+"/trust.json", nil)
	if err != nil {
		return result
	}
	req.Header.Set("Cache-Control", "no-cache")
	res, err := client.Do(req)
	if err != nil {
		result.State = "unavailable"
		return result
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		result.State = "unavailable"
		if res.StatusCode == http.StatusNotFound {
			result.State = "unpublished"
		}
		return result
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, trustLimit+1))
	if err != nil {
		result.State = "unavailable"
		return result
	}
	m, state := verifyTrustManifest(raw, key, version, time.Now())
	result.State = state
	if state != "verified" {
		return result
	}
	f, err := os.Open(executable)
	if err != nil {
		result.State = "unavailable"
		return result
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, maxInstaller+1))
	expected, _ := hex.DecodeString(m.HostSHA256)
	if err != nil || n > maxInstaller || !bytes.Equal(hash.Sum(nil), expected) {
		result.State = "mismatch"
		return result
	}
	result.ExpiresAt = m.ExpiresAt.UTC().Format(time.RFC3339)
	return result
}
