package main

import (
	"context"
	"crypto/ed25519"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"os"
	"runtime"
	"strings"

	"croccoc/backend/storeauth"
	"croccoc/backend/updater"
)

// Release version is injected by the reviewed release build. Development builds
// fall back to the base product version from wails.json.
var releaseTrustBuildVersion = "dev"

//go:embed backend/updater/public-key.hex
var releaseTrustPublicKeyHex string

//go:embed wails.json
var releaseTrustBuildConfig []byte

// VerifyRelease is exposed to Wails. The UI cannot provide a path, URL,
// version or public key; those values are chosen by the native backend.
func (a *App) VerifyRelease() updater.TrustResult {
	var config struct {
		Info struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	if json.Unmarshal(releaseTrustBuildConfig, &config) != nil {
		return updater.TrustResult{State: "unconfigured"}
	}
	version := strings.TrimSpace(releaseTrustBuildVersion)
	if version == "" {
		version = config.Info.ProductVersion
	}
	if storeauth.IsCrocCocStorePackage() {
		return updater.TrustResult{State: "store_package", Version: version}
	}
	key, err := hex.DecodeString(strings.TrimSpace(releaseTrustPublicKeyHex))
	if err != nil || len(key) != ed25519.PublicKeySize || runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return updater.TrustResult{State: "unconfigured", Version: version}
	}
	path, err := os.Executable()
	if err != nil {
		return updater.TrustResult{State: "unavailable", Version: version}
	}
	return updater.CheckReleaseTrust(context.Background(), ed25519.PublicKey(key), version, path)
}
