//go:build !windows

package main

const nativeRelayStorageSupported = false

func readStoredRelay() (relaySecret, bool, error) { return relaySecret{}, false, nil }
func saveStoredRelay(relaySecret) error           { return errRelayConfig }
func clearStoredRelay() error                     { return errRelayConfig }
