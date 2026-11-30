//go:build !windows

package transfer

// Resume persistence is fail-closed on platforms without a native protected
// secret store. Linux/macOS adapters are implemented under CC-210.
func SaveResumeSession(ResumeCheckpoint, ResumeSessionData) error {
	return ErrNotIntegrated
}

func LoadResumeSession(string) (ResumeCheckpoint, ResumeSessionData, error) {
	return ResumeCheckpoint{}, ResumeSessionData{}, ErrNotIntegrated
}

func DeleteResumeSession(string) error {
	return ErrNotIntegrated
}

func ListResumeSessions() ([]ResumeSessionSummary, error) {
	return nil, ErrNotIntegrated
}
