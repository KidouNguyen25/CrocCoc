package storeauth

import (
	"testing"
)

func TestParseLicenseProbe(t *testing.T) {
	t.Run("active license", func(t *testing.T) {
		probe, err := parseLicenseProbe([]byte(`{"state":"ok","isActive":true,"isTrial":false}`))
		if err != nil {
			t.Fatalf("parseLicenseProbe() error = %v", err)
		}
		result := resultFromLicense(ExpectedPackageFamilyName, probe)
		if result.State != "verified" || !result.LicenseActive || result.Trial {
			t.Fatalf("unexpected result: %#v", result)
		}
	})
	t.Run("trial license", func(t *testing.T) {
		probe, err := parseLicenseProbe([]byte(`{"state":"ok","isActive":true,"isTrial":true}`))
		if err != nil {
			t.Fatalf("parseLicenseProbe() error = %v", err)
		}
		if got := resultFromLicense(ExpectedPackageFamilyName, probe).State; got != "trial" {
			t.Fatalf("state = %q, want trial", got)
		}
	})
	t.Run("inactive license", func(t *testing.T) {
		probe, err := parseLicenseProbe([]byte(`{"state":"ok","isActive":false,"isTrial":false}`))
		if err != nil {
			t.Fatalf("parseLicenseProbe() error = %v", err)
		}
		if got := resultFromLicense(ExpectedPackageFamilyName, probe).State; got != "license_inactive" {
			t.Fatalf("state = %q, want license_inactive", got)
		}
	})
	t.Run("non-ok response", func(t *testing.T) {
		if _, err := parseLicenseProbe([]byte(`{"state":"unavailable"}`)); err == nil {
			t.Fatal("expected unavailable response to fail")
		}
	})
	t.Run("malformed response", func(t *testing.T) {
		if _, err := parseLicenseProbe([]byte("{")); err == nil {
			t.Fatal("expected malformed response to fail")
		}
	})
	t.Run("oversized response", func(t *testing.T) {
		if _, err := parseLicenseProbe(make([]byte, 4097)); err == nil {
			t.Fatal("expected oversized response to fail")
		}
	})
}

func TestExpectedPackageFamilyNameMatchesPartnerCenterIdentity(t *testing.T) {
	const want = "KidouNguyn.CrocCoc_gdcah4yhjdgdw"
	if ExpectedPackageFamilyName != want {
		t.Fatalf("ExpectedPackageFamilyName = %q, want %q", ExpectedPackageFamilyName, want)
	}
}
