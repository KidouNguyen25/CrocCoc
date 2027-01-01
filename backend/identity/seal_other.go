//go:build !windows

package identity

// passthroughSealer relies on OS 0600 file permissions when DPAPI is unavailable.
// Production Android uses AndroidKeyStore inside Kotlin IdentityStore.
type passthroughSealer struct{}

func defaultSealer() KeySealer {
	return passthroughSealer{}
}

func (passthroughSealer) Seal(plain []byte) ([]byte, error) {
	out := make([]byte, len(plain))
	copy(out, plain)
	return out, nil
}

func (passthroughSealer) Open(sealed []byte) ([]byte, error) {
	out := make([]byte, len(sealed))
	copy(out, sealed)
	return out, nil
}
