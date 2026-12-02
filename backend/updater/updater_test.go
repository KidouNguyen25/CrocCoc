package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

func signedFixture(t *testing.T, content string) ([]byte, []byte, ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(content))
	raw, err := json.Marshal(Descriptor{
		Version: "0.2.1", Platform: "windows-amd64", Filename: PackageName("0.2.1"),
		Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:]),
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw, []byte(hex.EncodeToString(ed25519.Sign(priv, raw))), pub, priv
}

func TestVerifyDescriptor(t *testing.T) {
	raw, sig, pub, priv := signedFixture(t, "installer")
	if _, err := VerifyDescriptor(raw, sig, pub, "0.2.1", "0.2.0"); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"0.2.0", "0.1.0", "0.2.1-rc.1", "../x", "0.02.1"} {
		if _, err := VerifyDescriptor(raw, sig, pub, version, "0.2.0"); err == nil {
			t.Fatalf("accepted invalid version %q", version)
		}
	}
	if _, err := VerifyDescriptor(raw, sig, nil, "0.2.1", "0.2.0"); !errors.Is(err, ErrTrustNotConfigured) {
		t.Fatalf("unconfigured: %v", err)
	}
	tampered := []byte(strings.Replace(string(raw), "windows-amd64", "windows-arm64", 1))
	if _, err := VerifyDescriptor(tampered, sig, pub, "0.2.1", "0.2.0"); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("tampering: %v", err)
	}
	for _, change := range []string{
		strings.Replace(string(raw), PackageName("0.2.1"), "../bad.exe", 1),
		strings.Replace(string(raw), "windows-amd64", "linux-amd64", 1),
		strings.Replace(string(raw), `"size":9`, `"size":0`, 1),
		string(raw) + "{}",
	} {
		b := []byte(change)
		signed := []byte(hex.EncodeToString(ed25519.Sign(priv, b)))
		if _, err := VerifyDescriptor(b, signed, pub, "0.2.1", "0.2.0"); err == nil {
			t.Fatalf("accepted invalid signed metadata %q", change)
		}
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestStageVerifiesExactBytesAndFixedAssetURLs(t *testing.T) {
	raw, sig, pub, _ := signedFixture(t, "installer")
	for _, tc := range []struct{ name, content string; success bool }{
		{"valid", "installer", true}, {"wrong hash", "tamper123", false},
		{"truncated", "short", false}, {"oversized", "installer extra", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			client := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				requests++
				base := releaseBase + "v0.2.1/"
				var body string
				switch req.URL.String() {
				case base + "update-windows-amd64.json":
					body = string(raw)
				case base + "update-windows-amd64.sig":
					body = string(sig)
				case base + PackageName("0.2.1"):
					body = tc.content
				default:
					t.Fatalf("unexpected URL %s", req.URL)
				}
				return &http.Response{StatusCode: 200, ContentLength: -1, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
			})}
			path, err := Stage(context.Background(), client, pub, "0.2.1", "0.2.0")
			if !tc.success {
				if err == nil || path != "" {
					t.Fatalf("unexpected staged installer: %v", err)
				}
				return
			}
			if err != nil || requests != 3 {
				t.Fatalf("stage: %v, requests %d", err, requests)
			}
			defer Cleanup(path)
			b, err := os.ReadFile(path)
			if err != nil || string(b) != tc.content {
				t.Fatalf("staged file: %v", err)
			}
		})
	}
}

func TestUnconfiguredTrustStopsBeforeNetwork(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("network accessed without trusted key")
		return nil, nil
	})}
	if _, err := Stage(context.Background(), client, nil, "0.2.1", "0.2.0"); !errors.Is(err, ErrTrustNotConfigured) {
		t.Fatal(err)
	}
}