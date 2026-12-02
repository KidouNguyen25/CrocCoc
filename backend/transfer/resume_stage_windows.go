//go:build windows && !croc_no_tailcat

package transfer

import (
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// openReceiveStageForResume reopens a previously consented, journal-owned
// stage. It performs no writes and does not grant payload access; the caller
// must obtain fresh user consent before prepareResumedStageDirectories and
// ReconcileResumeStage are called.
func openReceiveStageForResume(checkpoint ResumeCheckpoint, data ResumeSessionData) (*DestinationLease, *ReceiveStage, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil || cacheDir == "" {
		return nil, nil, ErrUnsafeStorage
	}
	journalDir := filepath.Join(cacheDir, "CrocCoc", "staging")
	return openReceiveStageForResumeAt(checkpoint, data, journalDir)
}

func openReceiveStageForResumeAt(checkpoint ResumeCheckpoint, data ResumeSessionData, journalDir string) (*DestinationLease, *ReceiveStage, error) {
	if data.Role != ResumeRoleReceive ||
		validateResumeSessionData(checkpoint, data, nowUTC()) != nil {
		return nil, nil, ErrResumeCheckpoint
	}
	journalDir = filepath.Clean(journalDir)
	journalPath := filepath.Clean(data.StageJournalPath)
	if !filepath.IsAbs(journalDir) || !filepath.IsAbs(journalPath) ||
		filepath.Dir(journalPath) != journalDir ||
		secureStageJournalDirectory(journalDir) != nil {
		return nil, nil, ErrUnsafeStorage
	}
	ownership, err := readStageOwnership(journalPath)
	if err != nil || !validStageOwnership(ownership, journalPath) ||
		ownership.Status != "prepared" || ownership.TransferID != checkpoint.TransferID ||
		ownership.Payload.FileIndex == 0 || ownership.DestinationPath != data.DestinationPath {
		return nil, nil, ErrUnsafeStorage
	}
	lockPath := strings.TrimSuffix(journalPath, filepath.Ext(journalPath)) + ".lock"
	lock, err := openStageRecoveryLock(lockPath)
	if err != nil {
		return nil, nil, ErrRecoveryPending
	}
	lease, err := OpenReceiveDestinationLease(data.DestinationPath)
	if err != nil {
		_ = windows.CloseHandle(lock)
		return nil, nil, ErrUnsupportedDestination
	}
	if lease.Identity() != ownership.Destination {
		_ = lease.Close()
		_ = windows.CloseHandle(lock)
		return nil, nil, ErrUnsafeStorage
	}
	root := lease.handles[len(lease.handles)-1]
	stageHandle, stageIdentity, err := openChildDirectory(root, ownership.StageName, ownership.Destination.VolumeSerial)
	if err != nil || stageIdentity != ownership.Stage {
		if stageHandle != 0 {
			_ = windows.CloseHandle(stageHandle)
		}
		_ = lease.Close()
		_ = windows.CloseHandle(lock)
		return nil, nil, ErrUnsafeStorage
	}
	if !stageMarkerMatches(stageHandle, ownership) {
		_ = windows.CloseHandle(stageHandle)
		_ = lease.Close()
		_ = windows.CloseHandle(lock)
		return nil, nil, ErrUnsafeStorage
	}
	payloadHandle, payloadIdentity, err := openChildDirectory(stageHandle, "payload", ownership.Stage.VolumeSerial)
	if err != nil || payloadIdentity != ownership.Payload {
		if payloadHandle != 0 {
			_ = windows.CloseHandle(payloadHandle)
		}
		_ = windows.CloseHandle(stageHandle)
		_ = lease.Close()
		_ = windows.CloseHandle(lock)
		return nil, nil, ErrUnsafeStorage
	}
	entries, err := freezeNativeManifest(data.Manifest)
	if err != nil {
		_ = windows.CloseHandle(payloadHandle)
		_ = windows.CloseHandle(stageHandle)
		_ = lease.Close()
		_ = windows.CloseHandle(lock)
		return nil, nil, ErrResumeCheckpoint
	}
	allowed := make(map[string]ManifestEntry, len(entries))
	for _, entry := range entries {
		allowed[strings.ToUpper(entry.Path)] = entry
	}
	stage := &ReceiveStage{
		StageName: ownership.StageName,
		stage:     stageHandle, payload: payloadHandle,
		journalLock: lock, journalLockPath: lockPath, journalPath: journalPath,
		ownership: ownership, destinationPath: ownership.DestinationPath,
		payloadID: payloadIdentity, manifestDigest: fingerprintManifest(entries),
		allowed: allowed, completed: make(map[string]DirectoryIdentity),
		stageDirectories: make(map[string]DirectoryIdentity), resume: true,
	}
	if err := stage.indexExistingResumeDirectories(entries); err != nil {
		_ = stage.Close()
		_ = lease.Close()
		return nil, nil, err
	}
	if err := stage.verifyExistingResumeTree(); err != nil {
		_ = stage.Close()
		_ = lease.Close()
		return nil, nil, err
	}
	return lease, stage, nil
}

func stageMarkerMatches(stage windows.Handle, ownership StageOwnership) bool {
	marker, err := openDeletionFile(stage, ".croccoc-owner", ownership.Stage.VolumeSerial)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(marker)
	data := make([]byte, len(ownership.MarkerNonce)+1)
	var read uint32
	if windows.ReadFile(marker, data, &read, nil) != nil {
		return false
	}
	return int(read) == len(ownership.MarkerNonce) &&
		string(data[:read]) == ownership.MarkerNonce
}

func (s *ReceiveStage) indexExistingResumeDirectories(entries []ManifestEntry) error {
	directories := make([]ManifestEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Directory {
			directories = append(directories, entry)
		}
	}
	sort.Slice(directories, func(i, j int) bool {
		left := strings.Count(directories[i].Path, "/")
		right := strings.Count(directories[j].Path, "/")
		if left == right {
			return directories[i].Path < directories[j].Path
		}
		return left < right
	})
	missing := make(map[string]bool)
	for _, entry := range directories {
		parts := strings.Split(entry.Path, "/")
		parentPath := strings.Join(parts[:len(parts)-1], "/")
		if missing[parentPath] {
			missing[entry.Path] = true
			continue
		}
		parent, closeParents, err := s.openStageParent(parts[:len(parts)-1])
		if err != nil {
			missing[entry.Path] = true
			continue
		}
		handle, identity, err := openChildDirectory(parent, parts[len(parts)-1], s.ownership.Stage.VolumeSerial)
		closeParents()
		if err != nil {
			fullPath := filepath.Join(s.PayloadPath(), filepath.FromSlash(entry.Path))
			if _, statErr := os.Lstat(fullPath); os.IsNotExist(statErr) {
				missing[entry.Path] = true
				continue
			}
			return ErrUnsafeStorage
		}
		if identity.VolumeSerial != s.ownership.Stage.VolumeSerial || windows.CloseHandle(handle) != nil {
			if handle != 0 {
				_ = windows.CloseHandle(handle)
			}
			return ErrUnsafeStorage
		}
		s.stageDirectories[entry.Path] = identity
	}
	return nil
}

func (s *ReceiveStage) verifyExistingResumeTree() error {
	root := s.PayloadPath()
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return ErrUnsafeStorage
		}
		if path == root {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return ErrUnsafeStorage
		}
		name := filepath.ToSlash(relative)
		expected, ok := s.allowed[strings.ToUpper(name)]
		if !ok || strings.ReplaceAll(expected.Path, "\\", "/") != name {
			return ErrUnsafeStorage
		}
		parts := strings.Split(name, "/")
		parent, closeParents, err := s.openStageParent(parts[:len(parts)-1])
		if err != nil {
			return ErrUnsafeStorage
		}
		handle, err := openStagedRoot(parent, parts[len(parts)-1], expected.Directory, s.ownership.Stage.VolumeSerial)
		closeParents()
		if err != nil {
			return ErrUnsafeStorage
		}
		defer windows.CloseHandle(handle)
		var info windows.ByHandleFileInformation
		if windows.GetFileInformationByHandle(handle, &info) != nil ||
			info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
			info.VolumeSerialNumber != s.ownership.Stage.VolumeSerial {
			return ErrUnsafeStorage
		}
		if expected.Directory {
			identity, found := s.stageDirectories[expected.Path]
			if !found || identity != stagedObjectIdentity(info) {
				return ErrUnsafeStorage
			}
			return nil
		}
		size := uint64(info.FileSizeHigh)<<32 | uint64(info.FileSizeLow)
		if info.NumberOfLinks != 1 || size > uint64(expected.SizeBytes) {
			return ErrUnsafeStorage
		}
		return nil
	})
}

// prepareResumedStageDirectories completes the manifest-declared directory
// tree only after the user has explicitly approved resuming this transfer.
func (s *ReceiveStage) prepareResumedStageDirectories(entries []ManifestEntry) error {
	if s == nil {
		return ErrUnsafeStorage
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stage == 0 || s.payload == 0 || s.prepared || !s.resume ||
		s.ownership.Status != "prepared" || s.ownership.TransferID == "" {
		return ErrUnsafeStorage
	}
	if _, err := ValidateManifest(entries); err != nil || len(entries) != len(s.allowed) {
		return ErrUnsafeOffer
	}
	if err := s.verifyStagingIdentity(); err != nil {
		return ErrUnsafeStorage
	}
	for _, entry := range entries {
		entry.Path = strings.ReplaceAll(entry.Path, "\\", "/")
		expected, exists := s.allowed[strings.ToUpper(entry.Path)]
		if !exists || expected != entry {
			return ErrUnsafeOffer
		}
	}
	directories := make([]ManifestEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Directory {
			directories = append(directories, entry)
		}
	}
	sort.Slice(directories, func(i, j int) bool {
		left := strings.Count(directories[i].Path, "/")
		right := strings.Count(directories[j].Path, "/")
		if left == right {
			return directories[i].Path < directories[j].Path
		}
		return left < right
	})
	s.stageDirectories = make(map[string]DirectoryIdentity, len(directories))
	for _, entry := range directories {
		parts := strings.Split(entry.Path, "/")
		parent, closeParents, err := s.openStageParent(parts[:len(parts)-1])
		if err != nil {
			return err
		}
		handle, identity, err := openChildDirectory(parent, parts[len(parts)-1], s.ownership.Stage.VolumeSerial)
		if err != nil {
			handle, identity, err = createChildDirectory(parent, parts[len(parts)-1])
		}
		closeParents()
		if err != nil || identity.VolumeSerial != s.ownership.Stage.VolumeSerial {
			if handle != 0 {
				_ = windows.CloseHandle(handle)
			}
			return ErrUnsafeStorage
		}
		if err := windows.CloseHandle(handle); err != nil {
			return ErrUnsafeStorage
		}
		s.stageDirectories[entry.Path] = identity
	}
	for _, entry := range entries {
		if entry.Directory {
			continue
		}
		parts := strings.Split(entry.Path, "/")
		if len(parts) > 1 {
			if _, closeParents, err := s.openStageParent(parts[:len(parts)-1]); err != nil {
				return err
			} else {
				closeParents()
			}
		}
	}
	s.prepared = true
	s.resume = false
	return nil
}

// ReconcileResumeStage validates every previously completed block and clears
// all unverified blocks before Croc's missing-chunk scan runs. It must be
// called only after the user approves the resume and directories are prepared.
func (s *ReceiveStage) ReconcileResumeStage(checkpoint ResumeCheckpoint, peerHint string) (int64, error) {
	if s == nil {
		return 0, ErrUnsafeStorage
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stage == 0 || s.payload == 0 || !s.prepared ||
		s.ownership.Status != "prepared" ||
		checkpoint.TransferID != s.ownership.TransferID ||
		checkpoint.ManifestDigest != hex.EncodeToString(s.manifestDigest[:]) ||
		validateResumeCheckpointShape(checkpoint) != nil {
		return 0, ErrResumeCheckpoint
	}
	manifest := make([]ManifestEntry, 0, len(s.allowed))
	for _, entry := range s.allowed {
		manifest = append(manifest, entry)
	}
	if err := ValidateResumeCheckpoint(checkpoint, manifest, peerHint, nowUTC()); err != nil {
		return 0, ErrResumeCheckpoint
	}
	if err := s.verifyStagingIdentity(); err != nil {
		return 0, ErrUnsafeStorage
	}
	expectedFiles := 0
	for _, entry := range s.allowed {
		if !entry.Directory {
			expectedFiles++
		}
	}
	if len(checkpoint.Files) != expectedFiles {
		return 0, ErrResumeCheckpoint
	}
	var verifiedBytes int64
	for _, fileCheckpoint := range checkpoint.Files {
		key := strings.ToUpper(fileCheckpoint.Path)
		entry, exists := s.allowed[key]
		if !exists || entry.Directory || entry.SizeBytes != fileCheckpoint.SizeBytes {
			return verifiedBytes, ErrResumeCheckpoint
		}
		parts, safe := safeRelativePath(fileCheckpoint.Path)
		if !safe || strings.Join(parts, "/") != fileCheckpoint.Path {
			return verifiedBytes, ErrResumeCheckpoint
		}
		parent, closeParents, err := s.openStageParent(parts[:len(parts)-1])
		if err != nil {
			return verifiedBytes, err
		}
		file, err := openChildPayloadFileForResume(parent, parts[len(parts)-1], s.ownership.Stage.VolumeSerial)
		if err != nil {
			created, _, createErr := createChildPayloadFile(parent, parts[len(parts)-1], s.ownership.Stage.VolumeSerial)
			if createErr != nil {
				closeParents()
				return verifiedBytes, ErrUnsafeStorage
			}
			if closeErr := created.Close(); closeErr != nil {
				closeParents()
				return verifiedBytes, ErrUnsafeStorage
			}
			file, err = openChildPayloadFileForResume(parent, parts[len(parts)-1], s.ownership.Stage.VolumeSerial)
		}
		if err != nil {
			closeParents()
			return verifiedBytes, ErrUnsafeStorage
		}
		info, statErr := file.Stat()
		if statErr != nil {
			_ = file.Close()
			closeParents()
			return verifiedBytes, ErrUnsafeStorage
		}
		if info.Size() != fileCheckpoint.SizeBytes {
			if err := file.Truncate(fileCheckpoint.SizeBytes); err != nil ||
				zeroResumeFile(file, fileCheckpoint.SizeBytes) != nil {
				_ = file.Close()
				closeParents()
				return verifiedBytes, ErrUnsafeStorage
			}
		} else {
			count, reconcileErr := ReconcileResumeFile(file, file, fileCheckpoint)
			if reconcileErr != nil {
				_ = file.Close()
				closeParents()
				return verifiedBytes, reconcileErr
			}
			verifiedBytes += count
		}
		if err := file.Sync(); err != nil {
			_ = file.Close()
			closeParents()
			return verifiedBytes, ErrUnsafeStorage
		}
		if err := file.Close(); err != nil {
			closeParents()
			return verifiedBytes, ErrUnsafeStorage
		}
		closeParents()
	}
	return verifiedBytes, nil
}

// MarkResumeBlock hashes one worker-confirmed completed block from the
// already-opened native stage. The worker never supplies a trusted hash.
func (s *ReceiveStage) MarkResumeBlock(checkpoint *ResumeCheckpoint, path string, blockIndex int) error {
	if s == nil || checkpoint == nil {
		return ErrResumeCheckpoint
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stage == 0 || s.payload == 0 || !s.prepared || s.resume ||
		s.ownership.Status != "prepared" || checkpoint.TransferID != s.ownership.TransferID {
		return ErrResumeCheckpoint
	}
	manifest := make([]ManifestEntry, 0, len(s.allowed))
	for _, entry := range s.allowed {
		manifest = append(manifest, entry)
	}
	if err := ValidateResumeCheckpoint(*checkpoint, manifest, checkpoint.PeerHint, nowUTC()); err != nil {
		return ErrResumeCheckpoint
	}
	parts, ok := safeRelativePath(path)
	if !ok || strings.Join(parts, "/") != path {
		return ErrUnsafeOffer
	}
	entry, exists := s.allowed[strings.ToUpper(path)]
	if !exists || entry.Directory || blockIndex < 0 {
		return ErrResumeCheckpoint
	}
	parent, closeParents, err := s.openStageParent(parts[:len(parts)-1])
	if err != nil {
		return err
	}
	defer closeParents()
	file, err := openChildPayloadFileForHash(parent, parts[len(parts)-1], s.ownership.Stage.VolumeSerial)
	if err != nil {
		return ErrUnsafeStorage
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() != entry.SizeBytes {
		return ErrUnsafeStorage
	}
	if err := MarkResumeBlock(checkpoint, path, blockIndex, file); err != nil {
		return err
	}
	return nil
}

func openChildPayloadFileForHash(parent windows.Handle, name string, volume uint32) (*os.File, error) {
	if !safeWindowsComponent(name) {
		return nil, ErrUnsafeStorage
	}
	unicodeName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return nil, ErrUnsafeStorage
	}
	attributes := windows.OBJECT_ATTRIBUTES{
		Length: uint32(unsafe.Sizeof(windows.OBJECT_ATTRIBUTES{})),
		RootDirectory: parent, ObjectName: unicodeName,
		Attributes: windows.OBJ_CASE_INSENSITIVE,
	}
	var handle windows.Handle
	var iosb windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&handle,
		windows.FILE_READ_DATA|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		&attributes, &iosb, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		windows.FILE_OPEN,
		windows.FILE_NON_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT,
		0, 0)
	runtime.KeepAlive(unicodeName)
	if err != nil {
		return nil, ErrUnsafeStorage
	}
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(handle, &info) != nil ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		info.VolumeSerialNumber != volume || info.NumberOfLinks != 1 {
		_ = windows.CloseHandle(handle)
		return nil, ErrUnsafeStorage
	}
	return os.NewFile(uintptr(handle), name), nil
}

func openChildPayloadFileForResume(parent windows.Handle, name string, volume uint32) (*os.File, error) {
	if !safeWindowsComponent(name) {
		return nil, ErrUnsafeStorage
	}
	unicodeName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return nil, ErrUnsafeStorage
	}
	attributes := windows.OBJECT_ATTRIBUTES{
		Length:        uint32(unsafe.Sizeof(windows.OBJECT_ATTRIBUTES{})),
		RootDirectory: parent,
		ObjectName:    unicodeName,
		Attributes:    windows.OBJ_CASE_INSENSITIVE,
	}
	var handle windows.Handle
	var iosb windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&handle,
		windows.FILE_READ_DATA|windows.FILE_WRITE_DATA|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		&attributes, &iosb, nil, 0,
		windows.FILE_SHARE_READ,
		windows.FILE_OPEN,
		windows.FILE_NON_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT,
		0, 0)
	runtime.KeepAlive(unicodeName)
	if err != nil {
		return nil, ErrUnsafeStorage
	}
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(handle, &info) != nil ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		info.VolumeSerialNumber != volume || info.NumberOfLinks != 1 {
		_ = windows.CloseHandle(handle)
		return nil, ErrUnsafeStorage
	}
	return os.NewFile(uintptr(handle), name), nil
}

func zeroResumeFile(file *os.File, size int64) error {
	if file == nil || size < 0 || size > MaxManifestBytes {
		return ErrResumeCheckpoint
	}
	zeroes := make([]byte, int(ResumeBlockSize))
	for offset := int64(0); offset < size; {
		length := min(int64(len(zeroes)), size-offset)
		written, err := file.WriteAt(zeroes[:int(length)], offset)
		if err != nil || int64(written) != length {
			return ErrUnsafeStorage
		}
		offset += length
	}
	return nil
}

var _ io.ReaderAt = (*os.File)(nil)
