package main

import (
	"runtime"

	"croccoc/backend/discovery"
	"croccoc/backend/transfer"
)

func (a *App) SetLANDiscoveryEnabled(enabled bool) error {
	if !enabled {
		a.discovery.Disable()
		return nil
	}
	a.updates.mu.Lock()
	defer a.updates.mu.Unlock()
	if a.updates.closed || a.updates.applying {
		return transfer.ErrBusy
	}
	if runtime.GOOS != "windows" {
		return discovery.ErrUnavailable
	}
	return a.discovery.Enable()
}

func (a *App) GetLANDiscovery() discovery.Snapshot {
	return a.discovery.Snapshot()
}
