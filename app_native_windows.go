//go:build windows

package main

import (
	"encoding/binary"
	"math"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	"croccoc/backend/transfer"

	"golang.org/x/sys/windows"
)

var (
	nativeWinmm    = windows.NewLazySystemDLL("winmm.dll")
	nativePowrprof = windows.NewLazySystemDLL("powrprof.dll")
	nativeKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	nativeUser32   = windows.NewLazySystemDLL("user32.dll")
	nativeShell32  = windows.NewLazySystemDLL("shell32.dll")

	procPlaySound          = nativeWinmm.NewProc("PlaySoundW")
	procSetSuspendState    = nativePowrprof.NewProc("SetSuspendState")
	procPowerCreateRequest = nativeKernel32.NewProc("PowerCreateRequest")
	procPowerSetRequest    = nativeKernel32.NewProc("PowerSetRequest")
	procPowerClearRequest  = nativeKernel32.NewProc("PowerClearRequest")
	procOpenClipboard      = nativeUser32.NewProc("OpenClipboard")
	procCloseClipboard     = nativeUser32.NewProc("CloseClipboard")
	procGetClipboardData   = nativeUser32.NewProc("GetClipboardData")
	procDragQueryFile      = nativeShell32.NewProc("DragQueryFileW")
)

// findSound is a loud two-tone alarm made at first use. PlaySound reads it while
// it plays, so it must stay in memory.
var findSound = sync.OnceValue(func() []byte {
	const rate, seconds = 22050, 1
	samples := rate * seconds
	wave := make([]byte, 44+samples*2)
	copy(wave, "RIFF")
	binary.LittleEndian.PutUint32(wave[4:], uint32(36+samples*2))
	copy(wave[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wave[16:], 16)
	binary.LittleEndian.PutUint16(wave[20:], 1)
	binary.LittleEndian.PutUint16(wave[22:], 1)
	binary.LittleEndian.PutUint32(wave[24:], rate)
	binary.LittleEndian.PutUint32(wave[28:], rate*2)
	binary.LittleEndian.PutUint16(wave[32:], 2)
	binary.LittleEndian.PutUint16(wave[34:], 16)
	copy(wave[36:], "data")
	binary.LittleEndian.PutUint32(wave[40:], uint32(samples*2))
	for i := range samples {
		tone := 880.0
		if i/(rate/4)%2 == 1 {
			tone = 1320
		}
		value := math.Sin(2*math.Pi*tone*float64(i)/rate) * 0.8 * math.MaxInt16
		binary.LittleEndian.PutUint16(wave[44+i*2:], uint16(int16(value)))
	}
	return wave
})

func platformPlayFindSound() {
	const async, noDefault, memory, loop = 0x1, 0x2, 0x4, 0x8
	procPlaySound.Call(uintptr(unsafe.Pointer(&findSound()[0])), 0, async|noDefault|memory|loop)
}

func platformStopSound() { procPlaySound.Call(0, 0, 0) }

var powerRequest struct {
	sync.Mutex
	handle uintptr
}

// platformKeepAwake stops automatic sleep during a transfer. The display may
// still turn off.
func platformKeepAwake(on bool) {
	const systemRequired = 1
	powerRequest.Lock()
	defer powerRequest.Unlock()
	if powerRequest.handle == 0 {
		if !on {
			return
		}
		reason, err := windows.UTF16PtrFromString("CrocCoc file transfer")
		if err != nil {
			return
		}
		// REASON_CONTEXT with POWER_REQUEST_CONTEXT_SIMPLE_STRING. The union is
		// as large as its detailed form.
		context := struct {
			version, flags uint32
			reason         *uint16
			_              [3]uintptr
		}{flags: 1, reason: reason}
		handle, _, _ := procPowerCreateRequest.Call(uintptr(unsafe.Pointer(&context)))
		if handle == 0 || handle == uintptr(windows.InvalidHandle) {
			return
		}
		powerRequest.handle = handle
	}
	if on {
		procPowerSetRequest.Call(powerRequest.handle, systemRequired)
	} else {
		procPowerClearRequest.Call(powerRequest.handle, systemRequired)
	}
}

func platformFinish(action string) {
	switch action {
	case transfer.FinishSleep:
		enableShutdownPrivilege()
		procSetSuspendState.Call(0, 0, 0)
	case transfer.FinishShutdown:
		system, err := windows.GetSystemDirectory()
		if err != nil {
			return
		}
		cmd := exec.Command(filepath.Join(system, "shutdown.exe"), "/s", "/t", "5")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
		_ = cmd.Start()
	}
}

// enableShutdownPrivilege turns on a right that the user already has;
// SetSuspendState needs it.
func enableShutdownPrivilege() {
	var token windows.Token
	if windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token) != nil {
		return
	}
	defer token.Close()
	name, err := windows.UTF16PtrFromString("SeShutdownPrivilege")
	if err != nil {
		return
	}
	privileges := windows.Tokenprivileges{PrivilegeCount: 1}
	privileges.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	if windows.LookupPrivilegeValue(nil, name, &privileges.Privileges[0].Luid) != nil {
		return
	}
	_ = windows.AdjustTokenPrivileges(token, false, &privileges, 0, nil, nil)
}

func platformDownloadsDir() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_Downloads, windows.KF_FLAG_DEFAULT)
}

func platformOpenFolder(dir string) error {
	verb, err := windows.UTF16PtrFromString("explore")
	if err != nil {
		return err
	}
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, path, nil, nil, windows.SW_SHOWNORMAL)
}

func platformClipboardFiles() []string {
	const dropFiles, countAll = 15, 0xFFFFFFFF
	if ok, _, _ := procOpenClipboard.Call(0); ok == 0 {
		return nil
	}
	defer procCloseClipboard.Call()
	drop, _, _ := procGetClipboardData.Call(dropFiles)
	if drop == 0 {
		return nil
	}
	count, _, _ := procDragQueryFile.Call(drop, countAll, 0, 0)
	var paths []string
	for i := range min(count, uintptr(transfer.MaxManifestEntries)) {
		length, _, _ := procDragQueryFile.Call(drop, i, 0, 0)
		if length == 0 {
			continue
		}
		buffer := make([]uint16, length+1)
		procDragQueryFile.Call(drop, i, uintptr(unsafe.Pointer(&buffer[0])), length+1)
		paths = append(paths, windows.UTF16ToString(buffer))
	}
	return paths
}
