package main

import (
	"context"
	"crypto/ed25519"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"runtime"
	"strings"
	"sync"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"croccoc/backend/storeauth"
	"croccoc/backend/transfer"
	"croccoc/backend/updater"
)

// Only the public key is embedded. Never accept a key from WebView,
// HTTP or environment variables.
//
//go:embed backend/updater/public-key.hex
var updatePublicKeyHex string

// Enable after signed-release Windows install/restart/rollback acceptance.
const automaticInstallEnabled = false

//go:embed wails.json
var updateBuildConfig []byte

type updateState struct {
	mu       sync.Mutex
	cancel   context.CancelFunc
	path     string
	version  string
	closed   bool
	applying bool
}

type UpdatePreparation struct {
	State      string `json:"state"`
	Version    string `json:"version,omitempty"`
	CanInstall bool   `json:"canInstall"`
}

func localUpdateVersion() string {
	var config struct {
		Info struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	if json.Unmarshal(updateBuildConfig, &config) != nil {
		return ""
	}
	return config.Info.ProductVersion
}

// PrepareUpdate stages an authenticated installer only. No execution is
// permitted by this API. Missing release trust fails closed before networking.
func (a *App) PrepareUpdate(version string) (UpdatePreparation, error) {
	if storeauth.IsCrocCocStorePackage() {
		return UpdatePreparation{State: "managed_by_store"}, nil
	}
	key, err := hex.DecodeString(strings.TrimSpace(updatePublicKeyHex))
	if err != nil || len(key) != ed25519.PublicKeySize || runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return UpdatePreparation{State: "unconfigured"}, nil
	}
	if !updater.IsNewer(version, localUpdateVersion()) {
		return UpdatePreparation{}, updater.ErrInvalidRelease
	}
	s := &a.updates
	s.mu.Lock()
	if active, ok := a.transfers.(interface {
		ActiveTransferSnapshot() (transfer.SessionSnapshot, bool)
	}); ok {
		if _, found := active.ActiveTransferSnapshot(); found {
			s.mu.Unlock()
			return UpdatePreparation{State: "busy"}, nil
		}
	} else {
		s.mu.Unlock()
		return UpdatePreparation{State: "busy"}, nil
	}
	if s.closed || s.applying || s.cancel != nil {
		s.mu.Unlock()
		return UpdatePreparation{State: "busy"}, nil
	}
	if s.path != "" && s.version == version {
		s.mu.Unlock()
		return UpdatePreparation{State: "ready", Version: version, CanInstall: automaticInstallEnabled}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.mu.Unlock()

	path, err := updater.Stage(ctx, nil, ed25519.PublicKey(key), version, localUpdateVersion())
	s.mu.Lock()
	defer s.mu.Unlock()
	interrupted := ctx.Err() != nil
	cancel()
	s.cancel = nil
	if s.closed || interrupted {
		_ = updater.Cleanup(path)
		return UpdatePreparation{State: "busy"}, nil
	}
	if err != nil {
		return UpdatePreparation{}, err
	}
	_ = updater.Cleanup(s.path)
	s.path, s.version = path, version
	return UpdatePreparation{State: "ready", Version: version, CanInstall: automaticInstallEnabled}, nil
}

func (a *App) closeUpdates() {
	s := &a.updates
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.cancel != nil {
		s.cancel()
	}
	_ = updater.Cleanup(s.path)
	s.path = ""
}

// ApplyUpdate requires an explicit confirmation in the UI. Admission is
// locked while handing off to the helper; shutdown must not remove its copy.
func (a *App) ApplyUpdate(version string) error {
	if storeauth.IsCrocCocStorePackage() {
		return updater.ErrUnsupportedInstall
	}
	if !automaticInstallEnabled {
		return updater.ErrUnsupportedInstall
	}
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		return updater.ErrUnsupportedInstall
	}
	s := &a.updates
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.applying || s.cancel != nil || s.path == "" ||
		s.version != version || !canApplyUpdate(a) {
		return transfer.ErrBusy
	}
	s.applying = true
	if err := startUpdateHelper(s.path, version); err != nil {
		s.applying = false
		return err
	}
	go wailsruntime.Quit(ctx)
	return nil
}
