package transfer

import (
	"fmt"
	"reflect"
	"testing"
)

func TestReceiveSelectionWireRoundTrip(t *testing.T) {
	original := []ManifestEntry{
		{Path: "dir", Directory: true},
		{Path: "dir/a", SizeBytes: 1},
		{Path: "dir/b", SizeBytes: 2},
		{Path: "empty", Directory: true},
	}
	want := []ManifestEntry{original[0], original[2]}
	mask, err := EncodeReceiveSelection(original, want)
	if err != nil || mask != "05" {
		t.Fatalf("mask %q: %v", mask, err)
	}
	got, err := DecodeReceiveSelection(original, mask)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded %#v: %v", got, err)
	}
	for _, mask := range []string{"", "00", "04", "01", "ff", "abc", "gg", "0500"} {
		if _, err := DecodeReceiveSelection(original, mask); err == nil {
			t.Errorf("accepted invalid mask %q", mask)
		}
	}
	if _, err := EncodeReceiveSelection(original, []ManifestEntry{{Path: "dir/b", SizeBytes: 20}}); err == nil {
		t.Fatal("accepted altered metadata")
	}
}

func TestReceiveSelectionWireFitsMaximumManifest(t *testing.T) {
	original := make([]ManifestEntry, MaxManifestEntries)
	for i := range original {
		original[i] = ManifestEntry{Path: fmt.Sprintf("file-%d", i), SizeBytes: 1}
	}
	mask, err := EncodeReceiveSelection(original, original)
	if err != nil || len(mask) != 2500 {
		t.Fatalf("mask length=%d err=%v", len(mask), err)
	}
}
