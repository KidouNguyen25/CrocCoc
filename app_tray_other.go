//go:build !windows

package main

const nativeTraySupported = false

func platformTrayInstall(*App) bool { return false }
func platformTrayRemove()           {}
