package transfer

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestSelectReceiveManifestKeepsOnlySelectedLeavesAndAncestors(t *testing.T) {
	entries := []ManifestEntry{
		{Path: "docs", Directory: true},
		{Path: "docs\\nested", Directory: true},
		{Path: "docs/nested/selected.txt", SizeBytes: 12},
		{Path: "docs/nested/skipped.txt", SizeBytes: 23},
		{Path: "empty", Directory: true},
		{Path: "skip-empty", Directory: true},
	}
	got, err := SelectReceiveManifest(entries, []string{"docs/nested/selected.txt", "empty"})
	want := []ManifestEntry{
		{Path: "docs", Directory: true},
		{Path: "docs/nested", Directory: true},
		{Path: "docs/nested/selected.txt", SizeBytes: 12},
		{Path: "empty", Directory: true},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, %v; want %#v", got, err, want)
	}
	total, err := ValidateManifest(got)
	if err != nil || total != 12 {
		t.Fatalf("selected size = %d, %v", total, err)
	}
	if entries[1].Path != "docs\\nested" {
		t.Fatal("original manifest mutated")
	}
}

func TestSelectReceiveManifestRejectsInvalidSelections(t *testing.T) {
	entries := []ManifestEntry{
		{Path: "docs", Directory: true},
		{Path: "docs/a.txt", SizeBytes: 1},
		{Path: "empty", Directory: true},
	}
	for _, selected := range [][]string{
		nil, {}, {"unknown"}, {"docs"}, {"docs/a.txt", "docs/a.txt"},
		{"DOCS/a.txt"}, {"docs\\a.txt"}, {"../docs/a.txt"},
	} {
		if got, err := SelectReceiveManifest(entries, selected); !errors.Is(err, ErrInvalidInput) || got != nil {
			t.Errorf("selection %#v: got %#v, %v", selected, got, err)
		}
	}
}

func TestSelectReceiveManifestRejectsMissingAncestor(t *testing.T) {
	if got, err := SelectReceiveManifest([]ManifestEntry{{Path: "docs/a.txt", SizeBytes: 1}}, []string{"docs/a.txt"}); !errors.Is(err, ErrUnsafeOffer) || got != nil {
		t.Fatalf("got %#v, %v", got, err)
	}
}

func TestSelectedReceiveConsentBindsSubsetPermit(t *testing.T) {
	now := time.Now()
	c, waiting := newWaitingReceive(t)
	entries := []ManifestEntry{{Path: "a.txt", SizeBytes: 1}, {Path: "b.txt", SizeBytes: 2}}
	_, offer, err := c.PresentReceiveOffer(waiting.TransferID, entries, now)
	if err != nil {
		t.Fatal(err)
	}
	id := waiting.TransferID
	if _, ok, err := c.decideReceiveSelection(id, offer.OfferID, entries, []string{"missing"}, now); ok || !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid selection consumed offer: %v %v", ok, err)
	}
	tampered := []ManifestEntry{{Path: "a.txt", SizeBytes: 100}, entries[1]}
	if _, ok, err := c.decideReceiveSelection(id, offer.OfferID, tampered, []string{"a.txt"}, now); ok || !errors.Is(err, ErrUnsafeOffer) {
		t.Fatalf("changed manifest accepted: %v %v", ok, err)
	}
	selected, ok, err := c.decideReceiveSelection(id, offer.OfferID, entries, []string{"a.txt"}, now)
	if err != nil || !ok || !reflect.DeepEqual(selected, entries[:1]) {
		t.Fatalf("selection failed: %#v %v %v", selected, ok, err)
	}
	if _, ok := c.DecideReceive(id, offer.OfferID, true, now); ok {
		t.Fatal("accepted offer twice")
	}
	permit := ReceivePermit{transferID: id, offerID: offer.OfferID, digest: fingerprintManifest(entries), stageID: "stage"}
	if _, ok := c.CommitReceivePreflight(id, offer.OfferID, permit, now); ok {
		t.Fatal("full manifest authorized after subset consent")
	}
	permit.digest = fingerprintManifest(selected)
	if snapshot, ok := c.CommitReceivePreflight(id, offer.OfferID, permit, now); !ok || snapshot.State != Transferring {
		t.Fatal("selected manifest permit rejected")
	}
}
