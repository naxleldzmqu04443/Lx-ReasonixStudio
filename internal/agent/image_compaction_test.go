package agent

import (
	"strings"
	"testing"

	"reasonix/internal/provider"
)

const onePixelPNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9WlS6QAAAABJRU5ErkJggg=="

func TestImageInputTokensUsesDimensions(t *testing.T) {
	if got := imageInputTokens(onePixelPNG); got != 256 {
		t.Fatalf("imageInputTokens = %d, want 256", got)
	}
}

func TestHistoricalImagePayloadLeavesCanonicalUntouched(t *testing.T) {
	original := provider.Message{
		Role: provider.RoleUser, Content: "inspect this",
		Images: []string{onePixelPNG},
	}
	projected := withoutHistoricalImagePayload(original)
	if len(original.Images) != 1 {
		t.Fatal("canonical image payload was mutated")
	}
	if len(projected.Images) != 0 {
		t.Fatal("historical image payload remained in projection")
	}
	if !strings.Contains(projected.Content, "Originals remain in canonical session history") {
		t.Fatalf("projection marker missing: %q", projected.Content)
	}
}

func TestCheckpointProjectionPreservesOnlyUncompressedSuffixImages(t *testing.T) {
	head := provider.Message{Role: provider.RoleUser, Content: "head", Images: []string{onePixelPNG}}
	kept := provider.Message{Role: provider.RoleUser, Content: "kept", Images: []string{onePixelPNG}}
	suffix := provider.Message{Role: provider.RoleUser, Content: "recent", Images: []string{onePixelPNG}}
	got := checkpointProjectionMessages([]provider.Message{head}, 1, []provider.Message{kept}, []provider.Message{suffix}, "digest")
	if len(got) != 4 {
		t.Fatalf("projection messages = %d, want 4", len(got))
	}
	if len(got[0].Images) != 0 || len(got[2].Images) != 0 {
		t.Fatal("historical image payload survived compaction")
	}
	if len(got[3].Images) != 1 {
		t.Fatal("uncompressed recent suffix lost its image")
	}
}
