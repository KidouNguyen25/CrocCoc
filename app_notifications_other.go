//go:build !windows

package main

const nativeNotificationsSupported = false

type platformNotifier struct{}

func (*platformNotifier) show(string) {}
func (*platformNotifier) close()      {}
