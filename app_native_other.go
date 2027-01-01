//go:build !windows

package main

import "croccoc/backend/transfer"

func platformPlayFindSound()                {}
func platformStopSound()                    {}
func platformKeepAwake(bool)                {}
func platformFinish(string)                 {}
func platformDownloadsDir() (string, error) { return "", transfer.ErrNotIntegrated }
func platformOpenFolder(string) error       { return transfer.ErrNotIntegrated }
func platformClipboardFiles() []string      { return nil }
