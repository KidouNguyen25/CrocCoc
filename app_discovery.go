package main

import (
	"runtime"

	"croccoc/backend/discovery"
	"croccoc/backend/transfer"
)

func (a *App) SetLANDiscoveryEnabled(enabled bool) error {
	if !enabled {
		a.stopConnect()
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
	if err := a.discovery.Enable(); err != nil {
		return err
	}
	go a.startConnect()
	return nil
}

func (a *App) GetLANDiscovery() discovery.Snapshot {
	return a.discovery.Snapshot()
}
