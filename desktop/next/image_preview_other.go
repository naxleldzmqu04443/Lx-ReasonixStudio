//go:build !windows

package main

func openNativeImagePreview(string, string) (bool, error) { return false, nil }
func copyNativeImage(string) (bool, error)                { return false, nil }
