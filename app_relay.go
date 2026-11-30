package main

import (
	"errors"
	"strings"

	"croccoc/backend/transfer"
)

var errRelayConfig = errors.New("INVALID_INPUT: cấu hình relay không hợp lệ hoặc không thể lưu an toàn")

type relaySecret struct {
	Address  string `json:"address"`
	Password string `json:"password"`
}

type RelaySettings struct {
	Mode    string `json:"mode"`
	Address string `json:"address,omitempty"`
	Locked  bool   `json:"locked"`
}

func validPrivateRelay(address, password string) bool {
	return transfer.ValidRelayEndpoint(address) && transfer.ValidRelayPassword(password)
}

type relayController interface {
	RelayConfiguration() (address, label string, configured bool)
	ConfigureRelay(address, password, label string, persist func() error) error
}

func (a *App) GetRelaySettings() RelaySettings {
	controller, ok := a.transfers.(relayController)
	if !ok || !nativeRelayStorageSupported {
		return RelaySettings{Mode: "unsupported", Locked: true}
	}
	address, label, configured := controller.RelayConfiguration()
	if !configured {
		return RelaySettings{Mode: "invalid", Locked: a.relayEnvLocked}
	}
	mode := "private"
	if label == "Relay công cộng: "+defaultPublicRelayAddress {
		mode = "default"
	}
	return RelaySettings{Mode: mode, Address: address, Locked: a.relayEnvLocked}
}

// SetRelaySettings stores private credentials using the OS credential store.
// The native engine holds its admission lock throughout persistence and
// publication. No credential is returned, logged, or placed in localStorage.
func (a *App) SetRelaySettings(mode, address, password string) error {
	a.updates.mu.Lock()
	defer a.updates.mu.Unlock()
	if a.updates.closed || a.updates.applying {
		return transfer.ErrBusy
	}
	controller, ok := a.transfers.(relayController)
	if !ok || !nativeRelayStorageSupported || a.relayEnvLocked {
		return errRelayConfig
	}
	switch mode {
	case "default":
		return controller.ConfigureRelay(defaultPublicRelayAddress, defaultPublicRelayPassword,
			"Relay công cộng: "+defaultPublicRelayAddress, clearStoredRelay)
	case "private":
		address = strings.TrimSpace(address)
		if !validPrivateRelay(address, password) {
			return errRelayConfig
		}
		return controller.ConfigureRelay(address, password, "Relay tùy chỉnh", func() error {
			return saveStoredRelay(relaySecret{Address: address, Password: password})
		})
	default:
		return errRelayConfig
	}
}
