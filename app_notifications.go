package main

import (
	"sync"

	"croccoc/backend/transfer"
)

// Only terminal state is used in notification content. Never pass an update,
// path, transfer ID, raw error or connection code to the platform notifier.
func terminalNotification(state transfer.State) string {
	switch state {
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
	closed   bool
	seen     map[string]struct{}
	platform platformNotifier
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
	if _, exists := n.seen[update.TransferID]; exists {
		return ""
	}
	n.seen[update.TransferID] = struct{}{}
	if !n.enabled {
		return ""
	}
	return message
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
