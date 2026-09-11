//go:build !windows

package main

func startTray(*App) statusIcon { return nil }
