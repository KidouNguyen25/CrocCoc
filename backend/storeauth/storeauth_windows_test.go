//go:build windows

package storeauth

import "testing"

func TestUnpackagedBuildUsesDirectDistributionChannel(t *testing.T) {
	if IsCrocCocStorePackage() {
		t.Skip("test process already has the CrocCoc Store package identity")
	}
	result := Verify()
	if result.Channel != "direct" || result.State != "not_store_package" {
		t.Fatalf("unpackaged process result = %#v, want direct/not_store_package", result)
	}
}
