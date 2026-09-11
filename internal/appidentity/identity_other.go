//go:build !windows

package appidentity

func ApplyToCurrentProcess() error { return nil }

func ApplyIDToCurrentProcess(string) error { return nil }

func RepairOwnedShortcuts(string) error { return nil }

func RepairOwnedShortcutsWithID(string, string) error { return nil }
