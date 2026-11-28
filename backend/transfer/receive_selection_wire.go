package transfer

import "encoding/hex"

// EncodeReceiveSelection encodes membership in the immutable offer order.
// The maximum 10,000 entries fit in 2,500 hex characters, below the private
// worker request limit. Encode every selected entry, including ancestors.
func EncodeReceiveSelection(original, selected []ManifestEntry) (string, error) {
	if _, err := ValidateManifest(original); err != nil {
		return "", err
	}
	if _, err := ValidateManifest(selected); err != nil {
		return "", err
	}
	indices := make(map[ManifestEntry]int, len(original))
	for i, entry := range original {
		indices[entry] = i
	}
	bits := make([]byte, (len(original)+7)/8)
	for _, entry := range selected {
		i, ok := indices[entry]
		if !ok {
			return "", ErrUnsafeOffer
		}
		bits[i/8] |= 1 << uint(i%8)
	}
	mask := hex.EncodeToString(bits)
	if _, err := DecodeReceiveSelection(original, mask); err != nil {
		return "", err
	}
	return mask, nil
}

// DecodeReceiveSelection rejects empty, malformed or non-closed subsets.
// A missing mask is reserved for the original accept-all protocol.
func DecodeReceiveSelection(original []ManifestEntry, mask string) ([]ManifestEntry, error) {
	if _, err := ValidateManifest(original); err != nil {
		return nil, err
	}
	if len(mask) != 2*((len(original)+7)/8) {
		return nil, ErrInvalidInput
	}
	bits, err := hex.DecodeString(mask)
	if err != nil {
		return nil, ErrInvalidInput
	}
	if n := len(original) % 8; n != 0 && bits[len(bits)-1]>>uint(n) != 0 {
		return nil, ErrInvalidInput
	}
	selected := make([]ManifestEntry, 0, len(original))
	paths := make([]string, 0, len(original))
	parents := make(map[string]bool, len(original))
	for _, entry := range original {
		for i := len(entry.Path) - 1; i >= 0; i-- {
			if entry.Path[i] == '/' {
				parents[entry.Path[:i]] = true
				break
			}
		}
	}
	for i, entry := range original {
		if bits[i/8]&(1<<uint(i%8)) == 0 {
			continue
		}
		selected = append(selected, entry)
		if !entry.Directory || !parents[entry.Path] {
			paths = append(paths, entry.Path)
		}
	}
	closed, err := SelectReceiveManifest(original, paths)
	if err != nil || fingerprintManifest(closed) != fingerprintManifest(selected) {
		return nil, ErrUnsafeOffer
	}
	return selected, nil
}
