//go:build !windows

package main

import "croccoc/backend/updater"

func startUpdateHelper(string, string) error { return updater.ErrUnsupportedInstall }
func handleUpdateHelper() bool               { return false }
func acknowledgeUpdateHealth(*App)           {}
func canApplyUpdate(*App) bool               { return false }
func allowUpdateStartup() bool               { return true }
