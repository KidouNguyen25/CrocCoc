//go:build windows

package main

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

const nativeNotificationsSupported = true

// Win32 notification-area balloon, surfaced by the Windows notification
// system subject to user notification settings and Focus Assist. Use a fixed
// ID and a window verified to belong to this process; no shell/PowerShell.
var (
	notificationUser32       = windows.NewLazySystemDLL("user32.dll")
	notificationShell32      = windows.NewLazySystemDLL("shell32.dll")
	notificationFindWindow   = notificationUser32.NewProc("FindWindowW")
	notificationGetWindowPID = notificationUser32.NewProc("GetWindowThreadProcessId")
	notificationLoadIcon     = notificationUser32.NewProc("LoadIconW")
	notificationNotify       = notificationShell32.NewProc("Shell_NotifyIconW")
)

type notificationIconData struct {
	Size        uint32
	Window      uintptr
	ID          uint32
	Flags       uint32
	Callback    uint32
	Icon        uintptr
	Tip         [128]uint16
	State       uint32
	StateMask   uint32
	Info        [256]uint16
	Timeout     uint32
	Title       [64]uint16
	InfoFlags   uint32
	GUID        windows.GUID
	BalloonIcon uintptr
}

const (
	notificationID = 0x43524f43
	notifyAdd      = 0
	notifyModify   = 1
	notifyDelete   = 2
	notifyIcon     = 2
	notifyTip      = 4
	notifyInfo     = 16
	notifyInfoType = 1
)

type platformNotifier struct {
	window uintptr
}

func notificationWindow() uintptr {
	title, err := windows.UTF16PtrFromString("CrocCoc")
	if err != nil {
		return 0
	}
	hwnd, _, _ := notificationFindWindow.Call(0, uintptr(unsafe.Pointer(title)))
	if hwnd == 0 {
		return 0
	}
	var pid uint32
	thread, _, _ := notificationGetWindowPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if thread == 0 || pid != uint32(os.Getpid()) {
		return 0
	}
	return hwnd
}

func notificationText(dest []uint16, value string) {
	encoded, err := windows.UTF16FromString(value)
	if err != nil || len(encoded) > len(dest) {
		return
	}
	copy(dest, encoded)
}

func notifyData(hwnd uintptr) notificationIconData {
	var data notificationIconData
	data.Size = uint32(unsafe.Sizeof(data))
	data.Window = hwnd
	data.ID = notificationID
	return data
}

func (n *platformNotifier) show(message string) {
	hwnd := notificationWindow()
	if hwnd == 0 {
		return
	}
	if n.window != 0 && n.window != hwnd {
		n.close()
	}
	data := notifyData(hwnd)
	if n.window == 0 {
		icon, _, _ := notificationLoadIcon.Call(0, 32512) // shared IDI_APPLICATION
		if icon == 0 {
			return
		}
		data.Flags, data.Icon = notifyIcon|notifyTip, icon
		notificationText(data.Tip[:], "CrocCoc")
		ok, _, _ := notificationNotify.Call(notifyAdd, uintptr(unsafe.Pointer(&data)))
		if ok == 0 {
			return
		}
		n.window = hwnd
	}
	data = notifyData(hwnd)
	data.Flags = notifyInfo
	data.InfoFlags = notifyInfoType
	data.Timeout = 10000
	notificationText(data.Title[:], "CrocCoc")
	notificationText(data.Info[:], message)
	ok, _, _ := notificationNotify.Call(notifyModify, uintptr(unsafe.Pointer(&data)))
	if ok == 0 {
		// The shell may have restarted. Drop the stale registration; the
		// next terminal session can recreate it without retry spam.
		n.close()
	}
}

func (n *platformNotifier) close() {
	if n.window == 0 {
		return
	}
	data := notifyData(n.window)
	notificationNotify.Call(notifyDelete, uintptr(unsafe.Pointer(&data)))
	n.window = 0
}
