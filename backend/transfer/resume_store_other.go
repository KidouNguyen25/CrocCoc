//go:build !windows

package transfer

// ListResumeSessions is unavailable on platforms where the native transfer
// engine and DPAPI-backed resume store are not integrated.
func ListResumeSessions() ([]ResumeSessionSummary, error) {
	return nil, ErrNotIntegrated
}
