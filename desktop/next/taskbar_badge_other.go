//go:build !windows

package main

func setTaskbarUnreadCount(int) error { return nil }
