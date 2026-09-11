package main

import (
	"fmt"
	"path/filepath"

	"reasonix/internal/control"
)

// OpenImagePreview asks the desktop host for a real top-level image window.
// Returning false lets the browser build retain its in-page fallback; Windows
// returns true after starting a standalone window which can leave the Studio
// bounds and can be opened repeatedly for the same image.
func (a *App) OpenImagePreview(runtimeID, path string) (bool, error) {
	if a.hub == nil {
		return false, nil
	}
	rt := a.hub.Get(runtimeID)
	if rt == nil {
		return false, fmt.Errorf("runtime %q is no longer open", runtimeID)
	}
	target, err := control.WorkspaceImagePathInRoot(rt.Root, path)
	if err != nil {
		return false, err
	}
	return openNativeImagePreview(target, filepath.Base(target))
}

// CopyImage places image pixels, rather than the source path, on the system
// clipboard. The same confined resolver used by the viewer prevents a page
// from turning this into an arbitrary file reader.
func (a *App) CopyImage(runtimeID, path string) (bool, error) {
	if a.hub == nil {
		return false, nil
	}
	rt := a.hub.Get(runtimeID)
	if rt == nil {
		return false, fmt.Errorf("runtime %q is no longer open", runtimeID)
	}
	target, err := control.WorkspaceImagePathInRoot(rt.Root, path)
	if err != nil {
		return false, err
	}
	return copyNativeImage(target)
}
