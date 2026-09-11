package main

import (
	"strings"
	"testing"

	"reasonix/internal/appidentity"
)

func TestStudioTaskbarIdentityIsIsolated(t *testing.T) {
	if reasonixStudioAppUserModelID == appidentity.AppUserModelID {
		t.Fatalf("Studio AppUserModelID %q must not share the desktop identity", reasonixStudioAppUserModelID)
	}
	if strings.TrimSpace(reasonixStudioAppUserModelID) != reasonixStudioAppUserModelID || strings.ContainsAny(reasonixStudioAppUserModelID, "\t\r\n") {
		t.Fatalf("invalid Studio AppUserModelID %q", reasonixStudioAppUserModelID)
	}
}
