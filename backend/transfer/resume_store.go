package transfer

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	ResumeRoleSend    = "send"
	ResumeRoleReceive = "receive"
)

const (
	maxResumeConnectionCodeBytes = 1024
	maxResumeRelayFieldBytes     = 2048
	maxResumeSourcePaths         = MaxManifestEntries
)

// ResumeSessionData is backend-only state encrypted by the platform resume
// store. Never expose this type or its ConnectionCode through Wails bindings,
// events, logs, command-line arguments, or environment variables.
type ResumeSessionData struct {
	Role             string
	ConnectionCode   string
	RelayAddress     string
	RelayPassword    string
	SourcePaths      []string
	DestinationPath  string
	StageJournalPath string
	Manifest         []ManifestEntry
}

// ResumeSessionSummary is safe to show in a resume picker; it contains no
// connection code, reconnect room, relay password, or absolute local path.
type ResumeSessionSummary struct {
	TransferID string
	Role       string
	ExpiresAt  time.Time
	FileCount  int
	TotalBytes string
}

func validateResumeSessionData(checkpoint ResumeCheckpoint, data ResumeSessionData, now time.Time) error {
	if data.Role != ResumeRoleSend && data.Role != ResumeRoleReceive {
		return ErrResumeCheckpoint
	}
	if data.ConnectionCode == "" || len(data.ConnectionCode) > maxResumeConnectionCodeBytes ||
		strings.ContainsAny(data.ConnectionCode, "\r\n\x00") ||
		len(data.RelayAddress) > maxResumeRelayFieldBytes ||
		len(data.RelayPassword) > maxResumeRelayFieldBytes ||
		strings.ContainsAny(data.RelayAddress, "\r\n\x00") ||
		strings.ContainsAny(data.RelayPassword, "\r\n\x00") ||
		!ValidRelayEndpoint(data.RelayAddress) ||
		!ValidRelayPassword(data.RelayPassword) {
		return ErrResumeCheckpoint
	}
	if _, err := ValidateManifest(data.Manifest); err != nil {
		return ErrResumeCheckpoint
	}
	if err := ValidateResumeCheckpoint(checkpoint, data.Manifest, checkpoint.PeerHint, now); err != nil {
		return err
	}
	if len(data.SourcePaths) > maxResumeSourcePaths {
		return ErrResumeCheckpoint
	}
	for _, source := range data.SourcePaths {
		if !filepath.IsAbs(source) || filepath.Clean(source) != source ||
			strings.ContainsRune(source, 0) {
			return ErrResumeCheckpoint
		}
	}
	switch data.Role {
	case ResumeRoleSend:
		if len(data.SourcePaths) == 0 || data.DestinationPath != "" || data.StageJournalPath != "" {
			return ErrResumeCheckpoint
		}
	case ResumeRoleReceive:
		if len(data.SourcePaths) != 0 ||
			!filepath.IsAbs(data.DestinationPath) || filepath.Clean(data.DestinationPath) != data.DestinationPath ||
			!filepath.IsAbs(data.StageJournalPath) || filepath.Clean(data.StageJournalPath) != data.StageJournalPath {
			return ErrResumeCheckpoint
		}
	}
	return nil
}

func resumeSessionSummary(checkpoint ResumeCheckpoint, role string, manifest []ManifestEntry) ResumeSessionSummary {
	summary := ResumeSessionSummary{
		TransferID: checkpoint.TransferID,
		Role:       role,
		ExpiresAt:  checkpoint.ExpiresAt,
	}
	var totalBytes int64
	for _, entry := range manifest {
		if entry.Directory {
			continue
		}
		summary.FileCount++
		totalBytes += entry.SizeBytes
	}
	summary.TotalBytes = strconv.FormatInt(totalBytes, 10)
	return summary
}
