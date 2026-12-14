//go:build windows

package main

import (
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const nativeTraySupported = true

// The tray icon lives on its own hidden window and message loop. It never
// touches the WebView window, so a failure here cannot hide or break the UI.
var (
	trayUser32         = windows.NewLazySystemDLL("user32.dll")
	trayShell32        = windows.NewLazySystemDLL("shell32.dll")
	trayKernel32       = windows.NewLazySystemDLL("kernel32.dll")
	trayRegisterClass  = trayUser32.NewProc("RegisterClassExW")
	trayCreateWindow   = trayUser32.NewProc("CreateWindowExW")
	trayDestroyWindow  = trayUser32.NewProc("DestroyWindow")
	trayDefWindowProc  = trayUser32.NewProc("DefWindowProcW")
	trayGetMessage     = trayUser32.NewProc("GetMessageW")
	trayTranslate      = trayUser32.NewProc("TranslateMessage")
	trayDispatch       = trayUser32.NewProc("DispatchMessageW")
	trayPostMessage    = trayUser32.NewProc("PostMessageW")
	trayPostQuit       = trayUser32.NewProc("PostQuitMessage")
	trayRegisterMsg    = trayUser32.NewProc("RegisterWindowMessageW")
	trayLoadIcon       = trayUser32.NewProc("LoadIconW")
	trayCreatePopup    = trayUser32.NewProc("CreatePopupMenu")
	trayAppendMenu     = trayUser32.NewProc("AppendMenuW")
	trayTrackPopup     = trayUser32.NewProc("TrackPopupMenu")
	trayDestroyMenu    = trayUser32.NewProc("DestroyMenu")
	traySetForeground  = trayUser32.NewProc("SetForegroundWindow")
	trayGetCursorPos   = trayUser32.NewProc("GetCursorPos")
	trayGetModuleHandl = trayKernel32.NewProc("GetModuleHandleW")
	trayNotify         = trayShell32.NewProc("Shell_NotifyIconW")
)

const (
	trayIconID       = 0x43524f44
	trayCallbackMsg  = 0x8000 + 0x43 // WM_APP + 0x43
	trayWMNull       = 0x0000
	trayWMDestroy    = 0x0002
	trayWMClose      = 0x0010
	trayWMCommand    = 0x0111
	trayWMLButtonUp  = 0x0202
	trayWMRButtonUp  = 0x0205
	trayWMContextMnu = 0x007B
	trayMenuOpen     = 1
	trayMenuQuit     = 2
	trayMFString     = 0x0000
	trayTPRightAlign = 0x0008
	trayTPReturnCmd  = 0x0100
)

type trayWndClass struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type trayMsg struct {
	Window  uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	X, Y    int32
}

type trayPoint struct{ X, Y int32 }

var (
	trayMu       sync.Mutex
	trayWindow   uintptr
	trayOwner    *App
	trayCreated  uint32 // message id broadcast when Explorer restarts
	trayProcOnce sync.Once
	trayProcPtr  uintptr
)

func trayNotifyData(hwnd uintptr) notificationIconData {
	var data notificationIconData
	data.Size = uint32(unsafe.Sizeof(data))
	data.Window = hwnd
	data.ID = trayIconID
	return data
}

func trayAddIcon(hwnd uintptr) bool {
	icon, _, _ := trayLoadIcon.Call(0, 32512) // shared IDI_APPLICATION
	if icon == 0 {
		return false
	}
	data := trayNotifyData(hwnd)
	data.Flags = notifyIcon | notifyTip | 1 // NIF_MESSAGE
	data.Callback = trayCallbackMsg
	data.Icon = icon
	notificationText(data.Tip[:], "CrocCoc")
	ok, _, _ := trayNotify.Call(notifyAdd, uintptr(unsafe.Pointer(&data)))
	return ok != 0
}

func trayWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch {
	case uint32(msg) == trayCallbackMsg:
		trayMu.Lock()
		app := trayOwner
		trayMu.Unlock()
		if app == nil {
			return 0
		}
		switch uint32(lparam & 0xFFFF) {
		case trayWMLButtonUp:
			app.focusWindow()
		case trayWMRButtonUp, trayWMContextMnu:
			trayShowMenu(hwnd, app)
		}
		return 0
	case trayCreated != 0 && uint32(msg) == trayCreated:
		trayAddIcon(hwnd)
		return 0
	case uint32(msg) == trayWMClose:
		trayDestroyWindow.Call(hwnd)
		return 0
	case uint32(msg) == trayWMDestroy:
		trayPostQuit.Call(0)
		return 0
	}
	ret, _, _ := trayDefWindowProc.Call(hwnd, msg, wparam, lparam)
	return ret
}

func trayShowMenu(hwnd uintptr, app *App) {
	openLabel, quitLabel := app.tray.labels()
	menu, _, _ := trayCreatePopup.Call()
	if menu == 0 {
		return
	}
	defer trayDestroyMenu.Call(menu)
	open, err1 := windows.UTF16PtrFromString(openLabel)
	quit, err2 := windows.UTF16PtrFromString(quitLabel)
	if err1 != nil || err2 != nil {
		return
	}
	trayAppendMenu.Call(menu, trayMFString, trayMenuOpen, uintptr(unsafe.Pointer(open)))
	trayAppendMenu.Call(menu, trayMFString, trayMenuQuit, uintptr(unsafe.Pointer(quit)))
	var pt trayPoint
	trayGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	// The window must be foreground or the menu will not close when the user clicks elsewhere.
	traySetForeground.Call(hwnd)
	cmd, _, _ := trayTrackPopup.Call(menu, trayTPRightAlign|trayTPReturnCmd, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	trayPostMessage.Call(hwnd, trayWMNull, 0, 0)
	switch cmd {
	case trayMenuOpen:
		app.focusWindow()
	case trayMenuQuit:
		go app.quitFromTray()
	}
}

// platformTrayInstall creates the icon and starts its message loop. It reports
// false when the shell refuses the icon, so the caller keeps closing normally.
func platformTrayInstall(app *App) bool {
	trayMu.Lock()
	if trayWindow != 0 {
		trayOwner = app
		trayMu.Unlock()
		return true
	}
	trayMu.Unlock()

	trayProcOnce.Do(func() {
		trayProcPtr = windows.NewCallback(trayWndProc)
		name, err := windows.UTF16PtrFromString("TaskbarCreated")
		if err == nil {
			id, _, _ := trayRegisterMsg.Call(uintptr(unsafe.Pointer(name)))
			trayCreated = uint32(id)
		}
	})

	ready := make(chan bool, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		instance, _, _ := trayGetModuleHandl.Call(0)
		className, err := windows.UTF16PtrFromString("CrocCocTrayWindow")
		if err != nil {
			ready <- false
			return
		}
		class := trayWndClass{WndProc: trayProcPtr, Instance: instance, ClassName: className}
		class.Size = uint32(unsafe.Sizeof(class))
		// Registering twice fails with "class already exists"; that is fine.
		trayRegisterClass.Call(uintptr(unsafe.Pointer(&class)))
		hwnd, _, _ := trayCreateWindow.Call(0, uintptr(unsafe.Pointer(className)), 0, 0, 0, 0, 0, 0, 0, 0, instance, 0)
		if hwnd == 0 || !trayAddIcon(hwnd) {
			if hwnd != 0 {
				trayDestroyWindow.Call(hwnd)
			}
			ready <- false
			return
		}
		trayMu.Lock()
		trayWindow, trayOwner = hwnd, app
		trayMu.Unlock()
		ready <- true

		var msg trayMsg
		for {
			ret, _, _ := trayGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			trayTranslate.Call(uintptr(unsafe.Pointer(&msg)))
			trayDispatch.Call(uintptr(unsafe.Pointer(&msg)))
		}
		trayMu.Lock()
		if trayWindow == hwnd {
			trayWindow, trayOwner = 0, nil
		}
		trayMu.Unlock()
	}()
	return <-ready
}

func platformTrayRemove() {
	trayMu.Lock()
	hwnd := trayWindow
	trayWindow, trayOwner = 0, nil
	trayMu.Unlock()
	if hwnd == 0 {
		return
	}
	data := trayNotifyData(hwnd)
	trayNotify.Call(notifyDelete, uintptr(unsafe.Pointer(&data)))
	// DestroyWindow must run on the owning thread: ask the loop to do it.
	trayPostMessage.Call(hwnd, trayWMClose, 0, 0)
}
