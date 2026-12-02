package transfer

import (
	"strings"
	"time"
)

// SelectReceiveManifest returns only the selected files and empty directories,
// plus their necessary ancestors. Selection paths must be exact canonical
// manifest paths. No caller-supplied metadata can enter the resulting manifest.
// A nil selection is not implicit consent to download everything.
func SelectReceiveManifest(entries []ManifestEntry, selected []string) ([]ManifestEntry, error) {
	if _, err := ValidateManifest(entries); err != nil {
		return nil, err
	}
	if len(selected) == 0 || len(selected) > len(entries) {
		return nil, ErrInvalidInput
	}

	byPath := make(map[string]ManifestEntry, len(entries))
	parents := make(map[string]bool, len(entries))
	for _, entry := range entries {
		entry.Path = strings.ReplaceAll(entry.Path, "\\", "/")
		byPath[entry.Path] = entry
		if i := strings.LastIndexByte(entry.Path, '/'); i >= 0 {
			parents[entry.Path[:i]] = true
		}
	}
	// Reject a manifest missing an explicitly declared directory.
	for parent := range parents {
		if entry, ok := byPath[parent]; !ok || !entry.Directory {
			return nil, ErrUnsafeOffer
		}
	}

	keep := make(map[string]bool, len(entries))
	seen := make(map[string]bool, len(selected))
	for _, path := range selected {
		entry, ok := byPath[path]
		if !ok || seen[path] || (entry.Directory && parents[path]) {
			return nil, ErrInvalidInput
		}
		seen[path] = true
		keep[path] = true
		for i := strings.LastIndexByte(path, '/'); i >= 0; i = strings.LastIndexByte(path, '/') {
			path = path[:i]
			keep[path] = true
		}
	}

	result := make([]ManifestEntry, 0, len(keep))
	for _, entry := range entries {
		path := strings.ReplaceAll(entry.Path, "\\", "/")
		if keep[path] {
			result = append(result, byPath[path])
		}
	}
	if _, err := ValidateManifest(result); err != nil {
		return nil, err
	}
	return result, nil
}

// decideReceiveSelection records consent for the exact subset, not the entire
// original offer. The original manifest must still match the authenticated
// offer; a subsequent native stage permit must match the selected digest.
// This method is for the selective worker path, not the legacy accept-all API.
func (c *Coordinator) decideReceiveSelection(id, offerID string, original []ManifestEntry, paths []string, now time.Time) ([]ManifestEntry, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active == nil || c.active.TransferID != id ||
		!c.receiving || c.active.State != AwaitingAcceptance ||
		c.offer == nil || c.offer.OfferID != offerID ||
		c.offer.Expired(now) || c.decided {
		return nil, false, nil
	}
	if fingerprintManifest(original) != c.manifestDigest {
		return nil, false, ErrUnsafeOffer
	}
	selected, err := SelectReceiveManifest(original, paths)
	if err != nil {
		return nil, false, err
	}
	c.manifestDigest = fingerprintManifest(selected)
	c.decided = true
	return selected, true, nil
}
