//go:build windows

package transfer

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	resumeStoreVersion       = 1
	resumeStoreDirectoryName = "resume"
	resumeStoreExtension     = ".dat"
	maxResumeStorePlainBytes = maxResumeCheckpointJSON + (1 << 20)
	maxResumeStoreCipherSize = maxResumeStorePlainBytes + (64 << 10)
	cryptProtectUIForbidden  = 0x1
)

type resumeStoredRecord struct {
	Version    int
	Checkpoint ResumeCheckpoint
	Data       ResumeSessionData
}

type resumeDataBlob struct {
	Size uint32
	Data *byte
}

var (
	resumeCrypt32          = windows.NewLazySystemDLL("crypt32.dll")
	resumeCryptProtectData = resumeCrypt32.NewProc("CryptProtectData")
	resumeCryptUnprotect   = resumeCrypt32.NewProc("CryptUnprotectData")
	resumeKernel32         = windows.NewLazySystemDLL("kernel32.dll")
	resumeLocalFree        = resumeKernel32.NewProc("LocalFree")
	resumeEntropy          = []byte("CrocCoc.ResumeCheckpoint.v1")
)

// SaveResumeSession encrypts the reconnect capability and connection code
// with Windows DPAPI (current user), then atomically stores the ciphertext in
// a DACL-protected per-user cache directory.
func SaveResumeSession(checkpoint ResumeCheckpoint, data ResumeSessionData) error {
	dir, err := resumeStoreDirectory()
	if err != nil {
		return ErrUnsafeStorage
	}
	return saveResumeSessionAt(dir, checkpoint, data)
}

// LoadResumeSession returns a checkpoint only after DPAPI decryption, strict
// decoding, expiry checks and manifest validation. The caller must still
// reauthenticate the peer with Croc PAKE and compare its continuity hint.
func LoadResumeSession(transferID string) (ResumeCheckpoint, ResumeSessionData, error) {
	dir, err := resumeStoreDirectory()
	if err != nil {
		return ResumeCheckpoint{}, ResumeSessionData{}, ErrUnsafeStorage
	}
	return loadResumeSessionAt(dir, transferID)
}

func DeleteResumeSession(transferID string) error {
	dir, err := resumeStoreDirectory()
	if err != nil {
		return ErrUnsafeStorage
	}
	return deleteResumeSessionAt(dir, transferID)
}

// ListResumeSessions returns summaries only; no secret, reconnect room, relay
// password or absolute path crosses the native UI boundary.
func ListResumeSessions() ([]ResumeSessionSummary, error) {
	dir, err := resumeStoreDirectory()
	if err != nil {
		return nil, ErrUnsafeStorage
	}
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil || secureStageJournalDirectory(dir) != nil {
		return nil, ErrUnsafeStorage
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, ErrUnsafeStorage
	}
	summaries := make([]ResumeSessionSummary, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != resumeStoreExtension {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), resumeStoreExtension)
		if !validResumeHex(id, 16) {
			continue
		}
		checkpoint, data, loadErr := loadResumeSessionAt(dir, id)
		if loadErr != nil {
			continue
		}
		summaries = append(summaries, resumeSessionSummary(checkpoint, data.Role, data.Manifest))
	}
	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].ExpiresAt.Before(summaries[j].ExpiresAt)
	})
	return summaries, nil
}

func resumeStoreDirectory() (string, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil || cacheDir == "" || !filepath.IsAbs(cacheDir) {
		return "", ErrUnsafeStorage
	}
	return filepath.Join(cacheDir, "CrocCoc", resumeStoreDirectoryName), nil
}

func saveResumeSessionAt(dir string, checkpoint ResumeCheckpoint, data ResumeSessionData) error {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir ||
		validateResumeSessionData(checkpoint, data, nowUTC()) != nil {
		return ErrResumeCheckpoint
	}
	if err := ensurePrivateStageJournalDirectory(dir); err != nil {
		return ErrUnsafeStorage
	}
	record := resumeStoredRecord{
		Version:    resumeStoreVersion,
		Checkpoint: checkpoint,
		Data:       data,
	}
	plain, err := json.Marshal(record)
	if err != nil || len(plain) == 0 || len(plain) > maxResumeStorePlainBytes {
		return ErrResumeCheckpoint
	}
	ciphertext, err := protectResumeData(plain)
	clear(plain)
	if err != nil || len(ciphertext) == 0 || len(ciphertext) > maxResumeStoreCipherSize {
		return ErrUnsafeStorage
	}
	path, err := resumeStoreFilePath(dir, checkpoint.TransferID)
	if err != nil {
		return ErrResumeCheckpoint
	}
	return writeResumeBlobAtomic(dir, path, ciphertext)
}

func loadResumeSessionAt(dir, transferID string) (ResumeCheckpoint, ResumeSessionData, error) {
	var emptyCheckpoint ResumeCheckpoint
	var emptyData ResumeSessionData
	path, err := resumeStoreFilePath(dir, transferID)
	if err != nil {
		return emptyCheckpoint, emptyData, ErrResumeCheckpoint
	}
	ciphertext, err := readResumeBlob(dir, path)
	if err != nil {
		return emptyCheckpoint, emptyData, err
	}
	plain, err := unprotectResumeData(ciphertext)
	clear(ciphertext)
	if err != nil || len(plain) == 0 || len(plain) > maxResumeStorePlainBytes {
		return emptyCheckpoint, emptyData, ErrResumeCheckpoint
	}
	defer clear(plain)
	var record resumeStoredRecord
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&record) != nil || decoder.Decode(new(json.RawMessage)) != io.EOF ||
		record.Version != resumeStoreVersion || record.Checkpoint.TransferID != transferID ||
		validateResumeSessionData(record.Checkpoint, record.Data, nowUTC()) != nil {
		return emptyCheckpoint, emptyData, ErrResumeCheckpoint
	}
	return record.Checkpoint, record.Data, nil
}

func deleteResumeSessionAt(dir, transferID string) error {
	path, err := resumeStoreFilePath(dir, transferID)
	if err != nil {
		return ErrResumeCheckpoint
	}
	if _, err := readResumeBlob(dir, path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return ErrUnsafeStorage
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrUnsafeStorage
	}
	return nil
}

func resumeStoreFilePath(dir, transferID string) (string, error) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || !validResumeHex(transferID, 16) {
		return "", ErrResumeCheckpoint
	}
	return filepath.Join(dir, transferID+resumeStoreExtension), nil
}

func writeResumeBlobAtomic(dir, path string, ciphertext []byte) (err error) {
	if len(ciphertext) == 0 || len(ciphertext) > maxResumeStoreCipherSize ||
		filepath.Dir(path) != dir {
		return ErrUnsafeStorage
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return ErrUnsafeStorage
	}
	tempPath := filepath.Join(dir, ".resume-"+hex.EncodeToString(random[:])+".tmp")
	file, err := os.OpenFile(tempPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return ErrUnsafeStorage
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tempPath)
		}
	}()
	if _, err := file.Write(ciphertext); err != nil {
		_ = file.Close()
		return ErrUnsafeStorage
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return ErrUnsafeStorage
	}
	if err := file.Close(); err != nil {
		return ErrUnsafeStorage
	}
	if err := applyPrivateResumeFileSecurity(tempPath); err != nil {
		return ErrUnsafeStorage
	}
	// Both paths are children of the same protected directory. Rename replaces
	// only the checkpoint file entry and never follows a target reparse point.
	if err := os.Rename(tempPath, path); err != nil {
		return ErrUnsafeStorage
	}
	committed = true
	return nil
}

func readResumeBlob(dir, path string) ([]byte, error) {
	if filepath.Dir(path) != dir {
		return nil, ErrUnsafeStorage
	}
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	} else if err != nil || secureStageJournalDirectory(dir) != nil {
		return nil, ErrUnsafeStorage
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, ErrUnsafeStorage
	}
	handle, err := windows.CreateFile(name,
		windows.GENERIC_READ|windows.READ_CONTROL,
		windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return nil, os.ErrNotExist
		}
		return nil, ErrUnsafeStorage
	}
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(handle, &info) != nil ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		verifyPrivateResumeHandle(handle) != nil {
		_ = windows.CloseHandle(handle)
		return nil, ErrUnsafeStorage
	}
	file := os.NewFile(uintptr(handle), path)
	metadata, err := file.Stat()
	if err != nil || metadata.Size() <= 0 || metadata.Size() > maxResumeStoreCipherSize {
		_ = file.Close()
		return nil, ErrUnsafeStorage
	}
	data, readErr := io.ReadAll(io.LimitReader(file, maxResumeStoreCipherSize+1))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil || len(data) == 0 || len(data) > maxResumeStoreCipherSize {
		clear(data)
		return nil, ErrUnsafeStorage
	}
	return data, nil
}

func applyPrivateResumeFileSecurity(path string) error {
	security, err := privateStageSecurity()
	if err != nil {
		return ErrUnsafeStorage
	}
	dacl, _, err := security.DACL()
	if err != nil || dacl == nil {
		return ErrUnsafeStorage
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ErrUnsafeStorage
	}
	handle, err := windows.CreateFile(name,
		windows.READ_CONTROL|windows.WRITE_DAC,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return ErrUnsafeStorage
	}
	defer windows.CloseHandle(handle)
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(handle, &info) != nil ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return ErrUnsafeStorage
	}
	if err := windows.SetSecurityInfo(handle, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil); err != nil {
		return ErrUnsafeStorage
	}
	runtime.KeepAlive(security)
	runtime.KeepAlive(dacl)
	return verifyPrivateResumeHandle(handle)
}

func verifyPrivateResumeHandle(handle windows.Handle) error {
	security, err := privateStageSecurity()
	if err != nil {
		return ErrUnsafeStorage
	}
	expected, _, err := security.DACL()
	if err != nil || expected == nil {
		return ErrUnsafeStorage
	}
	current, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return ErrUnsafeStorage
	}
	control, _, err := current.Control()
	actual, _, daclErr := current.DACL()
	if err != nil || daclErr != nil || actual == nil ||
		control&windows.SE_DACL_PROTECTED == 0 || actual.AceCount != expected.AceCount {
		return ErrUnsafeStorage
	}
	runtime.KeepAlive(security)
	runtime.KeepAlive(expected)
	runtime.KeepAlive(actual)
	return nil
}

func protectResumeData(plain []byte) ([]byte, error) {
	return transformResumeData(plain, true)
}

func unprotectResumeData(ciphertext []byte) ([]byte, error) {
	return transformResumeData(ciphertext, false)
}

func transformResumeData(input []byte, protect bool) ([]byte, error) {
	if len(input) == 0 || len(input) > maxResumeStorePlainBytes+64*1024 {
		return nil, ErrResumeCheckpoint
	}
	if err := resumeCrypt32.Load(); err != nil {
		return nil, ErrUnsafeStorage
	}
	if err := resumeLocalFree.Find(); err != nil {
		return nil, ErrUnsafeStorage
	}
	inputBlob := resumeDataBlob{Size: uint32(len(input)), Data: &input[0]}
	entropyBlob := resumeDataBlob{Size: uint32(len(resumeEntropy)), Data: &resumeEntropy[0]}
	var output resumeDataBlob
	var result uintptr
	if protect {
		result, _, _ = resumeCryptProtectData.Call(
			uintptr(unsafe.Pointer(&inputBlob)), 0,
			uintptr(unsafe.Pointer(&entropyBlob)), 0, 0,
			cryptProtectUIForbidden, uintptr(unsafe.Pointer(&output)),
		)
	} else {
		result, _, _ = resumeCryptUnprotect.Call(
			uintptr(unsafe.Pointer(&inputBlob)), 0,
			uintptr(unsafe.Pointer(&entropyBlob)), 0, 0,
			cryptProtectUIForbidden, uintptr(unsafe.Pointer(&output)),
		)
	}
	runtime.KeepAlive(input)
	runtime.KeepAlive(resumeEntropy)
	if result == 0 || output.Data == nil || output.Size == 0 ||
		output.Size > uint32(maxResumeStorePlainBytes+64*1024) {
		if output.Data != nil {
			_, _, _ = resumeLocalFree.Call(uintptr(unsafe.Pointer(output.Data)))
		}
		return nil, ErrUnsafeStorage
	}
	defer resumeLocalFree.Call(uintptr(unsafe.Pointer(output.Data)))
	return append([]byte(nil), unsafe.Slice(output.Data, int(output.Size))...), nil
}
