package main

import (
	"sync"

	"croccoc/backend/transfer"
)

// Only the state is used in notification content. Never pass an update,
// path, transfer ID, raw error or connection code to the platform notifier.
func terminalNotification(state transfer.State) string {
	switch state {
	case transfer.AwaitingAcceptance:
		return "Có tệp đang chờ bạn chấp nhận."
	case transfer.Completed:
		return "Phiên truyền tệp đã hoàn tất."
	case transfer.Failed:
		return "Phiên truyền tệp chưa thành công. Mở CrocCoc để kiểm tra."
	case transfer.Cancelled:
		return "Phiên truyền tệp đã được hủy."
	default:
		return ""
	}
}

type notificationState struct {
	mu       sync.Mutex
	enabled  bool
	prefs    transfer.NotificationPrefs
	prefsSet bool
	closed   bool
	quiet    func() bool // quiet hours; nil means never
	seen     map[string]struct{}
	platform platformNotifier
}

func (n *notificationState) allowsState(state transfer.State) bool {
	if !n.prefsSet {
		return n.enabled
	}
	switch state {
	case transfer.AwaitingAcceptance:
		return n.prefs.Allows("incoming")
	case transfer.Completed:
		return n.prefs.Allows("completed")
	case transfer.Failed:
		return n.prefs.Allows("failed")
	case transfer.Cancelled:
		return n.prefs.Allows("cancelled")
	default:
		return false
	}
}

func (n *notificationState) applyPrefs(prefs transfer.NotificationPrefs) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return
	}
	n.prefs = prefs
	n.prefsSet = true
	n.enabled = prefs.Enabled
	if !prefs.Enabled {
		n.platform.close()
	}
}

func (n *notificationState) claim(update transfer.Update) string {
	message := terminalNotification(update.State)
	if message == "" || update.TransferID == "" {
		return ""
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return ""
	}
	if n.seen == nil {
		n.seen = make(map[string]struct{})
	}
	key := update.TransferID
	if update.State == transfer.AwaitingAcceptance {
		key += "|incoming"
	}
	if _, exists := n.seen[key]; exists {
		return ""
	}
	n.seen[key] = struct{}{}
	if !n.allowsState(update.State) || (n.quiet != nil && n.quiet()) {
		return ""
	}
	return message
}

// showText announces a quick text without its content or sender.
func (n *notificationState) showText() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed || !n.enabled || (n.prefsSet && !n.prefs.Allows("incoming")) || (n.quiet != nil && n.quiet()) {
		return
	}
	n.platform.show("Bạn có văn bản mới từ thiết bị đã ghép đôi.")
}

func (n *notificationState) send(update transfer.Update) {
	message := n.claim(update)
	if message == "" {
		return
	}
	go func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		if !n.closed && n.enabled {
			n.platform.show(message)
		}
	}()
}

func (a *App) SetNotificationsEnabled(enabled bool) bool {
	n := &a.notifications
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed || !nativeNotificationsSupported {
		return false
	}
	n.enabled = enabled
	if !enabled {
		n.platform.close()
	}
	return true
}

func (a *App) closeNotifications() {
	n := &a.notifications
	n.mu.Lock()
	defer n.mu.Unlock()
	n.closed = true
	n.enabled = false
	n.platform.close()
}
