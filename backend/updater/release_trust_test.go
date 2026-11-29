package updater

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestReleaseTrustVersionChannels(t *testing.T) {
	for _, version := range []string{"0.1.0", "0.1.0-mvp.3", "0.1.0-rc.1", "0.1.0-beta.2"} {
		if !trustVersion.MatchString(version) {
			t.Errorf("expected release version %q to be accepted", version)
		}
	}
	for _, version := range []string{"../0.1.0", "0.1.0-evil.1", "0.1.0-mvp.0", "01.1.0", "0.1.0/../../"} {
		if trustVersion.MatchString(version) {
			t.Errorf("expected release version %q to be rejected", version)
		}
	}
}

func TestReleaseTrustManifest(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	base := trustManifest{Schema: 1, Version: "0.2.0", Platform: "windows-amd64", HostSHA256: strings.Repeat("a", 64), InstallerSHA256: strings.Repeat("b", 64), IssuedAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour)}
	for _, tc := range []struct {
		name, want string
		change     func(*trustManifest)
		tamper     bool
	}{
		{"valid", "verified", nil, false},
		{"revoked", "revoked", func(m *trustManifest) { m.Revoked = true }, false},
		{"expired", "expired", func(m *trustManifest) { m.ExpiresAt = now }, false},
		{"wrong-version", "invalid_manifest", func(m *trustManifest) { m.Version = "0.1.0" }, false},
		{"wrong-platform", "invalid_manifest", func(m *trustManifest) { m.Platform = "linux-amd64" }, false},
		{"invalid-hash", "invalid_manifest", func(m *trustManifest) { m.HostSHA256 = "00" }, false},
		{"too-long", "invalid_manifest", func(m *trustManifest) { m.ExpiresAt = now.Add(32 * 24 * time.Hour) }, false},
		{"tampered", "invalid_signature", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := base
			if tc.change != nil {
				tc.change(&m)
			}
			payload, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			sig := ed25519.Sign(priv, append([]byte(trustDomain), payload...))
			if tc.tamper {
				payload[0] = '['
			}
			raw, err := json.Marshal(trustEnvelope{Payload: payload, Signature: hex.EncodeToString(sig)})
			if err != nil {
				t.Fatal(err)
			}
			_, got := verifyTrustManifest(raw, pub, "0.2.0", now)
			if got != tc.want {
				t.Fatalf("got %s; want %s", got, tc.want)
			}
		})
	}
}
