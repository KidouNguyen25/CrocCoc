package transfer

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"time"
)

const (
	ResumeCheckpointVersion = 1
	ResumeBlockSize         = int64(1 << 20)
	MaxResumeRetention      = 5 * time.Minute
	maxResumeCheckpointJSON = 4 << 20
)

var ErrResumeCheckpoint = errors.New("RESUME_CHECKPOINT_INVALID: checkpoint không hợp lệ hoặc không còn khả dụng")

// ResumeCheckpoint contains only the authenticated reconnect capability and
// hashes for complete local blocks. It never stores the user's connection
// code. Persist this structure only through an OS-protected secret store.
type ResumeCheckpoint struct {
	Version        int                    `json:"version"`
	TransferID     string                 `json:"transferID"`
	ManifestDigest string                 `json:"manifestDigest"`
	PeerHint       string                 `json:"peerHint"`
	ReconnectRoom  string                 `json:"reconnectRoom"`
	CreatedAt      time.Time              `json:"createdAt"`
	ExpiresAt      time.Time              `json:"expiresAt"`
	Files          []ResumeFileCheckpoint `json:"files"`
}

// ResumeFileCheckpoint stores one SHA-256 per completed 1 MiB block. An empty
// digest means the block is not trusted and must be discarded before resume.
type ResumeFileCheckpoint struct {
	Path        string   `json:"path"`
	SizeBytes   int64    `json:"sizeBytes"`
	BlockHashes []string `json:"blockHashes"`
}

// NewResumeCheckpoint freezes the exact manifest and peer continuity hint.
// peerHint must be a SHA-256 fingerprint supplied by the authenticated worker;
// PAKE must still authenticate the peer again when a resume is attempted.
func NewResumeCheckpoint(
	transferID, peerHint, reconnectRoom string,
	entries []ManifestEntry,
	now time.Time,
	retention time.Duration,
) (ResumeCheckpoint, error) {
	if now.IsZero() || retention <= 0 || retention > MaxResumeRetention ||
		!validResumeHex(transferID, 16) || !validResumeHex(peerHint, 32) ||
		!validResumeHex(reconnectRoom, 32) {
		return ResumeCheckpoint{}, ErrResumeCheckpoint
	}
	if _, err := ValidateManifest(entries); err != nil {
		return ResumeCheckpoint{}, ErrResumeCheckpoint
	}
	files := make([]ResumeFileCheckpoint, 0, len(entries))
	for _, entry := range entries {
		if entry.Directory {
			continue
		}
		blocks := int((entry.SizeBytes + ResumeBlockSize - 1) / ResumeBlockSize)
		files = append(files, ResumeFileCheckpoint{
			Path:      strings.ReplaceAll(entry.Path, "\\", "/"),
			SizeBytes: entry.SizeBytes, BlockHashes: make([]string, blocks),
		})
	}
	sort.Slice(files, func(i, j int) bool {
		return strings.ToUpper(files[i].Path) < strings.ToUpper(files[j].Path)
	})
	digest := fingerprintManifest(entries)
	checkpoint := ResumeCheckpoint{
		Version: ResumeCheckpointVersion, TransferID: transferID,
		ManifestDigest: hex.EncodeToString(digest[:]),
		PeerHint:       peerHint, ReconnectRoom: reconnectRoom,
		CreatedAt: now.UTC(), ExpiresAt: now.Add(retention).UTC(), Files: files,
	}
	return checkpoint, validateResumeCheckpointShape(checkpoint)
}

// ValidateResumeCheckpoint binds a checkpoint to the exact manifest and the
// peer observed after PAKE reauthentication. It does not itself authenticate
// the peer; the worker must complete Croc's PAKE handshake first.
func ValidateResumeCheckpoint(
	checkpoint ResumeCheckpoint,
	entries []ManifestEntry,
	peerHint string,
	now time.Time,
) error {
	if _, err := ValidateManifest(entries); err != nil {
		return ErrResumeCheckpoint
	}
	if err := validateResumeCheckpointShape(checkpoint); err != nil {
		return err
	}
	digest := fingerprintManifest(entries)
	if now.IsZero() || !now.Before(checkpoint.ExpiresAt) ||
		checkpoint.CreatedAt.After(now.Add(time.Minute)) ||
		checkpoint.PeerHint != peerHint ||
		checkpoint.ManifestDigest != hex.EncodeToString(digest[:]) {
		return ErrResumeCheckpoint
	}
	expected := make([]ResumeFileCheckpoint, 0, len(entries))
	for _, entry := range entries {
		if !entry.Directory {
			expected = append(expected, ResumeFileCheckpoint{
				Path: strings.ReplaceAll(entry.Path, "\\", "/"), SizeBytes: entry.SizeBytes,
			})
		}
	}
	sort.Slice(expected, func(i, j int) bool {
		return strings.ToUpper(expected[i].Path) < strings.ToUpper(expected[j].Path)
	})
	if len(expected) != len(checkpoint.Files) {
		return ErrResumeCheckpoint
	}
	for i := range expected {
		if !strings.EqualFold(expected[i].Path, checkpoint.Files[i].Path) ||
			expected[i].SizeBytes != checkpoint.Files[i].SizeBytes ||
			len(checkpoint.Files[i].BlockHashes) != int((expected[i].SizeBytes+ResumeBlockSize-1)/ResumeBlockSize) {
			return ErrResumeCheckpoint
		}
	}
	return nil
}

func validateResumeCheckpointShape(checkpoint ResumeCheckpoint) error {
	if err := validateResumeCheckpointMetadata(checkpoint); err != nil {
		return err
	}
	if err := validateResumeCheckpointFiles(checkpoint.Files); err != nil {
		return err
	}
	return validateResumeCheckpointEncoding(checkpoint)
}

func validateResumeCheckpointMetadata(checkpoint ResumeCheckpoint) error {
	if checkpoint.Version != ResumeCheckpointVersion ||
		!validResumeHex(checkpoint.TransferID, 16) ||
		!validResumeHex(checkpoint.ManifestDigest, 32) ||
		!validResumeHex(checkpoint.PeerHint, 32) ||
		!validResumeHex(checkpoint.ReconnectRoom, 32) ||
		checkpoint.CreatedAt.IsZero() ||
		!checkpoint.ExpiresAt.After(checkpoint.CreatedAt) ||
		checkpoint.ExpiresAt.Sub(checkpoint.CreatedAt) > MaxResumeRetention ||
		len(checkpoint.Files) > MaxManifestEntries {
		return ErrResumeCheckpoint
	}
	return nil
}

func validateResumeCheckpointFiles(files []ResumeFileCheckpoint) error {
	var total int64
	var previous string
	for i, file := range files {
		if err := validateResumeCheckpointFile(file); err != nil {
			return err
		}
		if file.SizeBytes > MaxManifestBytes-total {
			return ErrResumeCheckpoint
		}
		total += file.SizeBytes
		key := strings.ToUpper(file.Path)
		if i > 0 && key <= previous {
			return ErrResumeCheckpoint
		}
		previous = key
	}
	return nil
}

func validateResumeCheckpointFile(file ResumeFileCheckpoint) error {
	parts, ok := safeRelativePath(file.Path)
	if !ok || strings.Join(parts, "/") != file.Path ||
		file.SizeBytes < 0 || file.SizeBytes > MaxManifestBytes {
		return ErrResumeCheckpoint
	}
	expectedBlocks := int((file.SizeBytes + ResumeBlockSize - 1) / ResumeBlockSize)
	if len(file.BlockHashes) != expectedBlocks {
		return ErrResumeCheckpoint
	}
	for _, digest := range file.BlockHashes {
		if digest != "" && !validResumeHex(digest, 32) {
			return ErrResumeCheckpoint
		}
	}
	return nil
}

func validateResumeCheckpointEncoding(checkpoint ResumeCheckpoint) error {
	encoded, err := json.Marshal(checkpoint)
	if err != nil || len(encoded) > maxResumeCheckpointJSON {
		return ErrResumeCheckpoint
	}
	return nil
}

func validResumeHex(value string, bytes int) bool {
	if len(value) != bytes*2 || strings.ToLower(value) != value {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == bytes
}

// MarkResumeBlock records a block hash after the caller has flushed the
// corresponding stage file to stable storage. It never trusts a caller-supplied
// digest; the hash is computed from the bytes currently in the stage.
func MarkResumeBlock(checkpoint *ResumeCheckpoint, path string, blockIndex int, source io.ReaderAt) error {
	if checkpoint == nil || source == nil || validateResumeCheckpointShape(*checkpoint) != nil {
		return ErrResumeCheckpoint
	}
	path = strings.ReplaceAll(path, "\\", "/")
	index := sort.Search(len(checkpoint.Files), func(i int) bool {
		return strings.ToUpper(checkpoint.Files[i].Path) >= strings.ToUpper(path)
	})
	if index >= len(checkpoint.Files) || !strings.EqualFold(checkpoint.Files[index].Path, path) ||
		blockIndex < 0 || blockIndex >= len(checkpoint.Files[index].BlockHashes) {
		return ErrResumeCheckpoint
	}
	file := &checkpoint.Files[index]
	offset := int64(blockIndex) * ResumeBlockSize
	length := min(ResumeBlockSize, file.SizeBytes-offset)
	data := make([]byte, int(length))
	n, err := source.ReadAt(data, offset)
	if n != len(data) || (err != nil && !errors.Is(err, io.EOF)) {
		return ErrResumeCheckpoint
	}
	digest := sha256.Sum256(data)
	file.BlockHashes[blockIndex] = hex.EncodeToString(digest[:])
	return nil
}

// ReconcileResumeFile verifies every checkpointed block. Incomplete or changed
// blocks are overwritten with zeroes so Croc's zero-block MissingChunks logic
// requests them again. A caller must flush the file after reconciliation.
func ReconcileResumeFile(
	source io.ReaderAt,
	destination io.WriterAt,
	file ResumeFileCheckpoint,
) (int64, error) {
	parts, safePath := safeRelativePath(file.Path)
	if source == nil || destination == nil || !safePath ||
		strings.Join(parts, "/") != file.Path ||
		file.SizeBytes < 0 || file.SizeBytes > MaxManifestBytes ||
		len(file.BlockHashes) != int((file.SizeBytes+ResumeBlockSize-1)/ResumeBlockSize) {
		return 0, ErrResumeCheckpoint
	}
	var verifiedBytes int64
	zeroes := make([]byte, int(ResumeBlockSize))
	for index, expected := range file.BlockHashes {
		if expected != "" && !validResumeHex(expected, 32) {
			return verifiedBytes, ErrResumeCheckpoint
		}
		offset := int64(index) * ResumeBlockSize
		length := min(ResumeBlockSize, file.SizeBytes-offset)
		data := make([]byte, int(length))
		n, readErr := source.ReadAt(data, offset)
		if n != len(data) || (readErr != nil && !errors.Is(readErr, io.EOF)) {
			return verifiedBytes, ErrResumeCheckpoint
		}
		valid := false
		if expected != "" {
			want, decodeErr := hex.DecodeString(expected)
			actual := sha256.Sum256(data)
			valid = decodeErr == nil && len(want) == len(actual) &&
				subtle.ConstantTimeCompare(want, actual[:]) == 1
		}
		if valid {
			verifiedBytes += length
			continue
		}
		written, writeErr := destination.WriteAt(zeroes[:int(length)], offset)
		if writeErr != nil || written != int(length) {
			return verifiedBytes, ErrResumeCheckpoint
		}
	}
	return verifiedBytes, nil
}
