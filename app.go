package main

import (
	"context"
	"errors"
	"sync"

	"croccoc/backend/discovery"
	"croccoc/backend/identity"
	"croccoc/backend/transfer"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// App translates Wails binding calls into application-service calls.
type App struct {
	transfers      transfer.Service
	updates        updateState
	notifications  notificationState
	relayEnvLocked bool
	discovery      discovery.Service
	productMu      sync.Mutex
	identityMgr    *identity.Manager
	policyStore    *transfer.RuntimePolicyStore
	sendQueue      *transfer.SendQueue
	productDir     string
	mu             sync.RWMutex
	ctx            context.Context
	lastTransferID string
	shellSend      shellSendQueue
	connect        connectState
	tray           trayState
	confirmClose   func(ctx context.Context, state transfer.State) bool
}

func newApp(transfers transfer.Service) *App {
	return &App{transfers: transfers, connect: newConnectState()}
}

func (a *App) GetCrocInfo() transfer.CrocInfo {
	return a.transfers.GetCrocInfo()
}

// ListResumeSessions exposes only redacted summaries. Connection codes,
// relay credentials and local filesystem paths remain in the native store.
func (a *App) ListResumeSessions() ([]transfer.ResumeSessionSummary, error) {
	return transfer.ListResumeSessions()
}

// ResumeTransfer restores a protected send or receive session after explicit
// user action. The native engine revalidates all source, peer and stage state.
func (a *App) ResumeTransfer(transferID string) (string, error) {
	a.updates.mu.Lock()
	defer a.updates.mu.Unlock()
	if a.updates.closed || a.updates.applying {
		return "", transfer.ErrBusy
	}
	controller, ok := a.transfers.(interface {
		ResumeTransfer(string) (string, error)
	})
	if !ok {
		return "", transfer.ErrNotIntegrated
	}
	id, err := controller.ResumeTransfer(transferID)
	if err == nil && id != "" {
		a.setLastTransferID(id)
	}
	return id, err
}

func (a *App) StartSend(paths []string) (string, error) {
	return a.startSession(func() (string, error) { return a.transfers.StartSend(paths) })
}

// startSession runs start unless the app is closing or updating.
func (a *App) startSession(start func() (string, error)) (string, error) {
	a.updates.mu.Lock()
	defer a.updates.mu.Unlock()
	if a.updates.closed || a.updates.applying {
		return "", transfer.ErrBusy
	}
	if a.updates.cancel != nil {
		a.updates.cancel()
	}
	id, err := start()
	if err == nil && id != "" {
		a.setLastTransferID(id)
	}
	return id, err
}

func (a *App) StartReceive(code, outputDir string) (string, error) {
	outputDir, err := a.organizedDir(outputDir, "")
	if err != nil {
		return "", err
	}
	id, err := a.startSession(func() (string, error) { return a.transfers.StartReceive(code, outputDir) })
	if err == nil && id != "" {
		a.rememberReceiveDir(id, outputDir)
	}
	return id, err
}

func (a *App) CancelTransfer(transferID string) (bool, error) {
	return a.transfers.CancelTransfer(transferID)
}

func (a *App) DecideReceive(transferID, offerID string, accept bool) (bool, error) {
	controller, ok := a.transfers.(transfer.EngineController)
	if !ok {
		return false, transfer.ErrNotIntegrated
	}
	return controller.DecideReceive(transferID, offerID, accept)
}

// DecideReceiveSelected is separate from legacy accept-all consent.
func (a *App) DecideReceiveSelected(transferID, offerID string, paths []string) (bool, error) {
	controller, ok := a.transfers.(interface {
		DecideReceiveSelected(string, string, []string) (bool, error)
	})
	if !ok {
		return false, transfer.ErrNotIntegrated
	}
	return controller.DecideReceiveSelected(transferID, offerID, paths)
}

func (a *App) GetTransferSnapshot(transferID string) *transfer.Update {
	controller, ok := a.transfers.(transfer.EngineController)
	if !ok {
		return nil
	}
	snapshot, found := controller.GetTransferUpdate(transferID)
	if !found {
		return nil
	}
	return &snapshot
}

// CopySendCode writes the active sender code directly to the OS clipboard with
// Windows monitor/history/cloud exclusion markers. It never accepts arbitrary
// text from WebView and fails closed with COPY_UNSAFE when markers fail.
func (a *App) CopySendCode(transferID string) error {
	controller, ok := a.transfers.(transfer.EngineController)
	if !ok {
		return transfer.ErrNotIntegrated
	}
	code, found := controller.GetSendCode(transferID)
	if !found {
		return transfer.ErrCopyUnsafe
	}
	return transfer.CopySecretToProtectedClipboard(code)
}

// ShareSendCode copies a formatted active code using the protected clipboard.
// Only fixed destinations are opened; the code never enters a URL or command line.
func (a *App) ShareSendCode(transferID, channel string) error {
	var destination string
	switch channel {
	case "email":
		destination = "mailto:"
	case "zalo":
		destination = "https://chat.zalo.me/"
	case "messenger":
		destination = "https://www.messenger.com/"
	default:
		return transfer.ErrInvalidInput
	}
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		return transfer.ErrNotIntegrated
	}
	controller, ok := a.transfers.(transfer.EngineController)
	if !ok {
		return transfer.ErrNotIntegrated
	}
	code, found := controller.GetSendCode(transferID)
	if !found || code == "" {
		return transfer.ErrCopyUnsafe
	}
	if err := transfer.CopySecretToProtectedClipboard("Mã CrocCoc của tôi đây nhé: " + code); err != nil {
		return err
	}
	wailsruntime.BrowserOpenURL(ctx, destination)
	return nil
}

// SelectPaths returns absolute paths from native OS dialogs. Browser File objects
// do not reliably expose paths readable by the desktop transfer engine.
func (a *App) SelectPaths(kind string) ([]string, error) {
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		return nil, errors.New("desktop runtime is not ready")
	}

	switch kind {
	case "sendFiles":
		paths, err := wailsruntime.OpenMultipleFilesDialog(ctx, wailsruntime.OpenDialogOptions{Title: "Chọn tệp để gửi"})
		if paths == nil && err == nil {
			paths = []string{}
		}
		return paths, err
	case "sendDirectory", "receiveDirectory":
		title := "Chọn thư mục để gửi"
		if kind == "receiveDirectory" {
			title = "Chọn thư mục lưu tệp nhận"
		}
		path, err := wailsruntime.OpenDirectoryDialog(ctx, wailsruntime.OpenDialogOptions{Title: title})
		if err != nil {
			return nil, err
		}
		if path == "" {
			return []string{}, nil
		}
		return []string{path}, nil
	default:
		return nil, transfer.ErrInvalidInput
	}
}

func (a *App) setRuntimeContext(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()
}

func (a *App) focusWindow() {
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		return
	}
	wailsruntime.WindowUnminimise(ctx)
	wailsruntime.WindowShow(ctx)
}

func (a *App) setLastTransferID(transferID string) {
	a.mu.Lock()
	a.lastTransferID = transferID
	a.mu.Unlock()
}

func (a *App) getLastTransferID() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.lastTransferID
}

// beforeClose prompts for confirmation when a session is actively transferring
// or finalizing payload data. Returning true prevents window closure.
func (a *App) beforeClose(ctx context.Context) bool {
	// Inspect every live session; one completed transfer must not hide another
	// session which is still transferring or finalizing.
	var snapshots []transfer.SessionSnapshot
	if active, ok := a.transfers.(interface {
		ActiveTransferSnapshots() []transfer.SessionSnapshot
	}); ok {
		snapshots = active.ActiveTransferSnapshots()
	} else if active, ok := a.transfers.(interface {
		ActiveTransferSnapshot() (transfer.SessionSnapshot, bool)
	}); ok {
		if snapshot, found := active.ActiveTransferSnapshot(); found {
			snapshots = []transfer.SessionSnapshot{snapshot}
		}
	} else if lastID := a.getLastTransferID(); lastID != "" {
		if snap := a.GetTransferSnapshot(lastID); snap != nil {
			snapshots = []transfer.SessionSnapshot{{TransferID: lastID, State: snap.State}}
		}
	}
	var state transfer.State
	for _, snapshot := range snapshots {
		if snapshot.State == transfer.Finalizing {
			state = transfer.Finalizing
			break
		}
		if snapshot.State == transfer.Transferring {
			state = transfer.Transferring
		}
	}
	if a.tray.hideInsteadOfClose() {
		// Keep running in the notification area; transfers continue.
		a.hideToTray(ctx)
		return true
	}
	if (state == transfer.Transferring || state == transfer.Finalizing) &&
		!a.confirmActiveClose(ctx, state) {
		a.cancelTrayQuit()
		return true
	}
	a.shutdown()
	return false
}

func closeConfirmationDialogMessage(state transfer.State) (string, string) {
	if state == transfer.Finalizing {
		return "Đang hoàn tất công bố tệp",
			"Phiên truyền đã qua mốc khóa và đang công bố tệp vào đích (không thể hủy phiên ở bước này). Thoát lúc này có thể làm gián đoạn hoàn tất và để lại kết quả một phần. Bạn vẫn muốn đóng ứng dụng?"
	}
	return "Xác nhận đóng CrocCoc",
		"Phiên truyền tệp đang xử lý dữ liệu. Bạn có muốn hủy phiên và thoát ứng dụng không?"
}

func (a *App) confirmActiveClose(ctx context.Context, state transfer.State) bool {
	a.mu.RLock()
	confirm := a.confirmClose
	runtimeCtx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		ctx = runtimeCtx
	}
	if confirm != nil {
		return confirm(ctx, state)
	}
	if ctx == nil {
		return true
	}
	title, message := closeConfirmationDialogMessage(state)
	choice, err := wailsruntime.MessageDialog(ctx, wailsruntime.MessageDialogOptions{
		Type:          wailsruntime.QuestionDialog,
		Title:         title,
		Message:       message,
		Buttons:       []string{"Yes", "No"},
		DefaultButton: "No",
		CancelButton:  "No",
	})
	if err != nil {
		return false
	}
	return choice == "Yes" || choice == "OK"
}

func (a *App) shutdown() {
	a.closeNotifications()
	a.closeTray()
	a.closeUpdates()
	a.stopBackground()
	a.discovery.Disable()
	if controller, ok := a.transfers.(transfer.EngineController); ok {
		controller.Shutdown()
	}
}

func (a *App) emitTransferUpdate(update transfer.Update) {
	a.observeTransfer(update)
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		return
	}
	wailsruntime.EventsEmit(ctx, transfer.UpdateEvent, update)
	// observeTransfer announces an offer, unless it is accepted automatically.
	if update.State != transfer.AwaitingAcceptance {
		a.notifications.send(update)
	}
}

// InspectDroppedPaths only produces a preview; StartSend still enforces all
// source leases, reparse-point checks and manifest limits.
func (a *App) InspectDroppedPaths(paths []string) ([]transfer.DropSource, error) {
	a.updates.mu.Lock()
	busy := a.updates.closed || a.updates.applying
	a.updates.mu.Unlock()
	if busy {
		return nil, transfer.ErrBusy
	}
	return transfer.InspectDroppedSources(paths)
}
